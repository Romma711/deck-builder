package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// UpsertSynced inserta o actualiza un lote de cartas de un proveedor.
//
// Identidad: el id externo (external_id). En una transacción:
//  1. Adopta las cartas creadas a mano con la misma identidad visible
//     (nombre + serial_set + variant) que aún no tienen external_id: así no
//     se duplican las que el editor ya guardó antes de sincronizar.
//  2. Inserta o actualiza por external_id. Solo cuenta las filas que
//     cambiaron (el WHERE ... IS DISTINCT FROM evita reescribir iguales).
//
// Si el lote choca con la identidad visible de otra carta (caso raro: un
// renombre que pisa otra fila), se reintenta carta por carta y las que
// fallan se devuelven como error para mandarlas a cuarentena.
func (r *CardRepository) UpsertSynced(ctx context.Context, cards []domain.Card) (int, error) {
	if len(cards) == 0 {
		return 0, nil
	}
	changed := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		changed, err = upsertSyncedBatch(tx, cards)
		return err
	})
	if err == nil || !isUniqueViolation(err) {
		return changed, err
	}

	// Reintento de a una carta para aislar la que choca.
	changed = 0
	var failed []string
	for _, card := range cards {
		var n int
		err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = upsertSyncedBatch(tx, []domain.Card{card})
			return err
		})
		if err != nil {
			failed = append(failed, card.ExternalID)
			continue
		}
		changed += n
	}
	if len(failed) > 0 {
		return changed, &SyncConflictError{ExternalIDs: failed}
	}
	return changed, nil
}

// SyncConflictError lista las cartas que chocaron con otra de igual nombre,
// serial_set y variant.
type SyncConflictError struct {
	ExternalIDs []string
}

// ConflictingIDs implementa catalog.ConflictError.
func (e *SyncConflictError) ConflictingIDs() []string { return e.ExternalIDs }

func (e *SyncConflictError) Error() string {
	return fmt.Sprintf("%d cartas chocan con otra de igual identidad", len(e.ExternalIDs))
}

func upsertSyncedBatch(tx *gorm.DB, cards []domain.Card) (int, error) {
	gameID, err := toUUID(cards[0].GameID)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()

	// 1. Adopción de cartas creadas a mano.
	adopt := make([]string, 0, len(cards))
	adoptArgs := make([]any, 0, len(cards)*4+1)
	for _, c := range cards {
		adopt = append(adopt, "(?::text, ?::text, ?::text, ?::text)")
		adoptArgs = append(adoptArgs, c.ExternalID, c.Name, c.SerialSet, c.Variant)
	}
	adoptArgs = append(adoptArgs, gameID)
	if err := tx.Exec(`
		UPDATE cards SET external_id = v.ext
		FROM (VALUES `+strings.Join(adopt, ", ")+`) AS v(ext, name, serial, variant)
		WHERE cards.game_id = ? AND cards.external_id IS NULL
		  AND cards.name = v.name AND cards.serial_set = v.serial AND cards.variant = v.variant
		  AND NOT EXISTS (SELECT 1 FROM cards c2 WHERE c2.game_id = cards.game_id AND c2.external_id = v.ext)`,
		adoptArgs...).Error; err != nil {
		return 0, fmt.Errorf("adoptar cartas existentes: %w", err)
	}

	// 2. Upsert por external_id.
	rows := make([]string, 0, len(cards))
	args := make([]any, 0, len(cards)*9)
	for _, c := range cards {
		attrs, err := marshalAttributes(c.Attributes)
		if err != nil {
			return 0, err
		}
		rows = append(rows, "(?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?)")
		args = append(args, uuid.Must(uuid.NewV7()), gameID, c.Name, c.SerialSet, c.Variant,
			c.Image, string(attrs), c.ExternalID, now, now)
	}
	res := tx.Exec(`
		INSERT INTO cards (id, game_id, name, serial_set, variant, image, attributes, external_id, created_at, updated_at)
		VALUES `+strings.Join(rows, ", ")+`
		ON CONFLICT (game_id, external_id) WHERE external_id IS NOT NULL DO UPDATE SET
			name = EXCLUDED.name, serial_set = EXCLUDED.serial_set, variant = EXCLUDED.variant,
			image = EXCLUDED.image, attributes = EXCLUDED.attributes, updated_at = EXCLUDED.updated_at
		WHERE (cards.name, cards.serial_set, cards.variant, cards.image, cards.attributes)
			IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.serial_set, EXCLUDED.variant, EXCLUDED.image, EXCLUDED.attributes)`,
		args...)
	if res.Error != nil {
		return 0, fmt.Errorf("upsert del lote: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

func (r *CardRepository) FindByExternalID(ctx context.Context, gameID, externalID string) (*domain.Card, error) {
	gid, err := toUUID(gameID)
	if err != nil {
		return nil, err
	}
	var model CardModel
	err = r.db.WithContext(ctx).Where("game_id = ? AND external_id = ?", gid, externalID).Take(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("buscar carta por id externo: %w", err)
	}
	return cardModelToDomain(model)
}

// FindByIdentities trae las cartas de un mazo en una sola consulta (tupla IN).
func (r *CardRepository) FindByIdentities(ctx context.Context, gameID string, keys []ports.CardKey) ([]domain.Card, error) {
	gid, err := toUUID(gameID)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, nil
	}
	tuples := make([][]any, len(keys))
	for i, k := range keys {
		tuples[i] = []any{k.Name, k.SerialSet, k.Variant}
	}
	var models []CardModel
	err = r.db.WithContext(ctx).
		Where("game_id = ? AND (name, serial_set, variant) IN ?", gid, tuples).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("buscar cartas por identidad: %w", err)
	}
	cards := make([]domain.Card, 0, len(models))
	for _, m := range models {
		card, err := cardModelToDomain(m)
		if err != nil {
			return nil, err
		}
		cards = append(cards, *card)
	}
	return cards, nil
}

func (r *CardRepository) CountSynced(ctx context.Context, gameID string) (int, error) {
	gid, err := toUUID(gameID)
	if err != nil {
		return 0, err
	}
	var n int64
	err = r.db.WithContext(ctx).Model(&CardModel{}).
		Where("game_id = ? AND external_id IS NOT NULL", gid).Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("contar cartas sincronizadas: %w", err)
	}
	return int(n), nil
}

// RemoveStale borra las cartas que el proveedor dejó de mandar.
//
// Las claves foráneas desde mazos son ON DELETE RESTRICT (migración 00007):
// la base rechaza borrar una carta en uso, también si el mazo es privado y
// la sincronización no lo ve por RLS. Se intenta en bloque; si alguna está
// en uso, se reintenta de a una y las rechazadas cuentan como conservadas.
func (r *CardRepository) RemoveStale(ctx context.Context, gameID string, seen []string) (int, int, error) {
	gid, err := toUUID(gameID)
	if err != nil {
		return 0, 0, err
	}

	var stale []uuid.UUID
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TEMP TABLE sync_seen (id text PRIMARY KEY) ON COMMIT DROP`).Error; err != nil {
			return fmt.Errorf("tabla temporal: %w", err)
		}
		const chunk = 1000
		for start := 0; start < len(seen); start += chunk {
			ids := seen[start:min(start+chunk, len(seen))]
			rows := make([]string, len(ids))
			args := make([]any, len(ids))
			for i, id := range ids {
				rows[i], args[i] = "(?)", id
			}
			if err := tx.Exec(`INSERT INTO sync_seen VALUES `+strings.Join(rows, ", ")+` ON CONFLICT DO NOTHING`, args...).Error; err != nil {
				return fmt.Errorf("cargar ids vistos: %w", err)
			}
		}
		return tx.Raw(`
			SELECT c.id FROM cards c
			WHERE c.game_id = ? AND c.external_id IS NOT NULL
			  AND NOT EXISTS (SELECT 1 FROM sync_seen s WHERE s.id = c.external_id)`, gid).
			Scan(&stale).Error
	})
	if err != nil {
		return 0, 0, fmt.Errorf("buscar cartas obsoletas: %w", err)
	}
	if len(stale) == 0 {
		return 0, 0, nil
	}

	res := r.db.WithContext(ctx).Exec(`DELETE FROM cards WHERE id IN ?`, stale)
	if res.Error == nil {
		return int(res.RowsAffected), 0, nil
	}
	if !isInUseViolation(res.Error) {
		return 0, 0, fmt.Errorf("borrar cartas obsoletas: %w", res.Error)
	}

	removed, kept := 0, 0
	for _, id := range stale {
		err := r.db.WithContext(ctx).Exec(`DELETE FROM cards WHERE id = ?`, id).Error
		switch {
		case err == nil:
			removed++
		case isInUseViolation(err):
			kept++
		default:
			return removed, kept, fmt.Errorf("borrar carta obsoleta: %w", err)
		}
	}
	return removed, kept, nil
}

// isInUseViolation: la carta está referenciada por un mazo. Con ON DELETE
// RESTRICT Postgres responde 23001 (restrict_violation), no 23503.
func isInUseViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "23001" || pgErr.Code == "23503")
}

// FindNames: nombres distintos que contienen query. Orden: coincidencia
// exacta, después los que empiezan con query, después los más cortos.
func (r *CardRepository) FindNames(ctx context.Context, gameID, query string, limit int) ([]string, error) {
	gid, err := toUUID(gameID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := strings.TrimSpace(query)
	pattern := escapeLike(q)
	var names []string
	err = r.db.WithContext(ctx).Raw(`
		SELECT name FROM cards
		WHERE game_id = ? AND name ILIKE ?
		GROUP BY name
		ORDER BY lower(name) = lower(?) DESC, name ILIKE ? DESC, length(name), name
		LIMIT ?`, gid, "%"+pattern+"%", q, pattern+"%", limit).Scan(&names).Error
	if err != nil {
		return nil, fmt.Errorf("buscar nombres: %w", err)
	}
	return names, nil
}

// FindPrints: todas las impresiones de los nombres dados, las más nuevas
// primero (released_at de los attributes cuando el proveedor lo informa).
func (r *CardRepository) FindPrints(ctx context.Context, gameID string, names []string) ([]domain.Card, error) {
	if len(names) == 0 {
		return nil, nil
	}
	gid, err := toUUID(gameID)
	if err != nil {
		return nil, err
	}
	var models []CardModel
	err = r.db.WithContext(ctx).
		Where("game_id = ? AND name IN ?", gid, names).
		Order("name, attributes->>'released_at' DESC NULLS LAST, serial_set, variant").
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("buscar impresiones: %w", err)
	}
	cards := make([]domain.Card, 0, len(models))
	for _, model := range models {
		card, err := cardModelToDomain(model)
		if err != nil {
			return nil, err
		}
		cards = append(cards, *card)
	}
	return cards, nil
}

// --- corridas y cuarentena ---

// CatalogSyncRepository adapta ports.CatalogSyncRepository a PostgreSQL.
type CatalogSyncRepository struct {
	db *gorm.DB
}

var _ ports.CatalogSyncRepository = (*CatalogSyncRepository)(nil)

func NewCatalogSyncRepository(db *gorm.DB) *CatalogSyncRepository {
	return &CatalogSyncRepository{db: db}
}

func (r *CatalogSyncRepository) StartRun(ctx context.Context, run *ports.SyncRun) error {
	gid, err := toUUID(run.GameID)
	if err != nil {
		return err
	}
	id := uuid.Must(uuid.NewV7())
	if err := r.db.WithContext(ctx).Exec(
		`INSERT INTO card_sync_runs (id, game_id, provider, status, started_at) VALUES (?, ?, ?, 'running', ?)`,
		id, gid, run.Provider, run.StartedAt).Error; err != nil {
		return fmt.Errorf("registrar corrida: %w", err)
	}
	run.ID = id.String()
	run.Status = "running"
	return nil
}

func (r *CatalogSyncRepository) FinishRun(ctx context.Context, run *ports.SyncRun) error {
	rid, err := toUUID(run.ID)
	if err != nil {
		return err
	}
	var errText *string
	if run.Error != "" {
		errText = &run.Error
	}
	res := r.db.WithContext(ctx).Exec(`
		UPDATE card_sync_runs SET status = ?, seen = ?, skipped = ?, changed = ?, quarantined = ?,
			removed = ?, kept_in_use = ?, error = ?, finished_at = ?
		WHERE id = ?`,
		run.Status, run.Seen, run.Skipped, run.Changed, run.Quarantined,
		run.Removed, run.KeptInUse, errText, run.FinishedAt, rid)
	if res.Error != nil {
		return fmt.Errorf("cerrar corrida: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return errors.New("corrida inexistente")
	}
	return nil
}

func (r *CatalogSyncRepository) ReplaceQuarantine(ctx context.Context, gameID, provider string, cards []ports.QuarantinedCard, at time.Time) error {
	gid, err := toUUID(gameID)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM card_quarantine WHERE game_id = ? AND provider = ?`, gid, provider).Error; err != nil {
			return fmt.Errorf("limpiar cuarentena: %w", err)
		}
		const batch = 500
		for start := 0; start < len(cards); start += batch {
			end := min(start+batch, len(cards))
			rows := make([]string, 0, end-start)
			args := make([]any, 0, (end-start)*6)
			for _, c := range cards[start:end] {
				rows = append(rows, "(?, ?, ?, ?, ?, ?)")
				args = append(args, gid, provider, c.ExternalID, truncate(c.Name, 200), c.Reason, at)
			}
			if err := tx.Exec(`
				INSERT INTO card_quarantine (game_id, provider, external_id, name, reason, seen_at)
				VALUES `+strings.Join(rows, ", ")+`
				ON CONFLICT (provider, external_id) DO UPDATE SET reason = EXCLUDED.reason, seen_at = EXCLUDED.seen_at`,
				args...).Error; err != nil {
				return fmt.Errorf("guardar cuarentena: %w", err)
			}
		}
		return nil
	})
}

func truncate(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}
