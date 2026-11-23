// Package catalog implementa el catálogo de cartas alimentado por
// proveedores externos (Fase 7): sincronización masiva, búsqueda agrupada
// por carta con sus impresiones, y respaldo en vivo para cartas nuevas.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Romma711/deck-builder/internal/app/gamespec"
	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

const (
	syncBatchSize = 500
	maxNameLength = 200
)

// ConflictError lo devuelve el repositorio cuando cartas del lote chocan con
// otra de igual nombre, serial_set y variant: van a cuarentena.
type ConflictError interface {
	error
	ConflictingIDs() []string
}

type Service struct {
	games     ports.GameRepository
	cards     ports.CardRepository
	syncs     ports.CatalogSyncRepository
	specs     *gamespec.Registry
	providers map[string]ports.CardProvider // por código de juego
	logger    *slog.Logger
	now       func() time.Time
}

func NewService(
	games ports.GameRepository,
	cards ports.CardRepository,
	syncs ports.CatalogSyncRepository,
	specs *gamespec.Registry,
	logger *slog.Logger,
	providers ...ports.CardProvider,
) *Service {
	byGame := make(map[string]ports.CardProvider, len(providers))
	for _, p := range providers {
		byGame[p.GameCode()] = p
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		games: games, cards: cards, syncs: syncs, specs: specs, providers: byGame, logger: logger,
		now: func() time.Time { return time.Now().UTC() },
	}
}

// Provider devuelve el proveedor del juego, si hay.
func (s *Service) Provider(gameCode string) (ports.CardProvider, bool) {
	p, ok := s.providers[gameCode]
	return p, ok
}

// --- Sincronización ---

// Sync recorre el catálogo completo del proveedor del juego y lo vuelca al
// catálogo propio. Las cartas que el GameSpec rechaza van a cuarentena con
// el motivo; no frenan la corrida. Devuelve el registro de la corrida.
func (s *Service) Sync(ctx context.Context, gameCode string) (*ports.SyncRun, error) {
	provider, ok := s.providers[gameCode]
	if !ok {
		return nil, fmt.Errorf("%w: sin proveedor para %q", domain.ErrNotFound, gameCode)
	}
	game, err := s.games.FindByCode(ctx, gameCode)
	if err != nil {
		return nil, err
	}
	spec, ok := s.specs.Spec(gameCode)
	if !ok {
		return nil, fmt.Errorf("%w: sin GameSpec para %q", domain.ErrInternal, gameCode)
	}

	run := &ports.SyncRun{GameID: game.ID, Provider: provider.Name(), StartedAt: s.now()}
	if err := s.syncs.StartRun(ctx, run); err != nil {
		return nil, err
	}

	var (
		batch      []domain.Card
		inBatch    = map[string]bool{}
		quarantine []ports.QuarantinedCard
		// seen: cartas válidas de esta corrida. Las sincronizadas que no
		// estén acá se borran al final (el proveedor ya no las manda).
		seen []string
	)
	reject := func(card *domain.Card, reason string) {
		quarantine = append(quarantine, ports.QuarantinedCard{ExternalID: card.ExternalID, Name: card.Name, Reason: reason})
	}
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		changed, err := s.cards.UpsertSynced(ctx, batch)
		run.Changed += changed
		var conflict ConflictError
		if errors.As(err, &conflict) {
			for _, id := range conflict.ConflictingIDs() {
				quarantine = append(quarantine, ports.QuarantinedCard{
					ExternalID: id, Name: nameByID(batch, id),
					Reason: "otra carta del catálogo ya tiene ese nombre, serial_set y variant",
				})
			}
			err = nil
		}
		batch, inBatch = batch[:0], map[string]bool{}
		return err
	}

	eachErr := provider.Each(ctx, func(card *domain.Card, mapErr error) error {
		run.Seen++
		if run.Seen%20000 == 0 {
			s.logger.Info("sincronizando", "provider", provider.Name(), "leídas", run.Seen, "cambios", run.Changed)
		}
		switch {
		case errors.Is(mapErr, ports.ErrSkipCard):
			run.Skipped++
			return nil
		case mapErr != nil:
			reject(card, "no se pudo mapear: "+mapErr.Error())
			return nil
		case card.ExternalID == "":
			reject(card, "sin id externo")
			return nil
		case utf8.RuneCountInString(card.Name) > maxNameLength:
			reject(card, fmt.Sprintf("nombre de más de %d caracteres", maxNameLength))
			return nil
		}
		card.GameID = game.ID
		if err := spec.ValidateCard(card); err != nil {
			reject(card, describeValidation(err))
			return nil
		}
		annotate(spec, card)
		if inBatch[card.ExternalID] { // el proveedor repitió la carta
			return nil
		}
		inBatch[card.ExternalID] = true
		seen = append(seen, card.ExternalID)
		batch = append(batch, *card)
		if len(batch) >= syncBatchSize {
			return flush()
		}
		return nil
	})
	if eachErr == nil {
		eachErr = flush()
	}

	run.Quarantined = len(quarantine)
	finished := s.now()
	run.FinishedAt = &finished
	// El cierre usa un contexto propio: si la corrida se canceló, igual se registra.
	closeCtx := context.WithoutCancel(ctx)
	if eachErr != nil {
		run.Status, run.Error = "failed", eachErr.Error()
		_ = s.syncs.FinishRun(closeCtx, run)
		return run, eachErr
	}
	if err := s.removeStale(closeCtx, run, seen); err != nil {
		run.Status, run.Error = "failed", err.Error()
		_ = s.syncs.FinishRun(closeCtx, run)
		return run, err
	}
	if err := s.syncs.ReplaceQuarantine(closeCtx, game.ID, provider.Name(), quarantine, finished); err != nil {
		run.Status, run.Error = "failed", err.Error()
		_ = s.syncs.FinishRun(closeCtx, run)
		return run, err
	}
	run.Status = "ok"
	return run, s.syncs.FinishRun(closeCtx, run)
}

// minSeenRatio protege contra corridas incompletas (descarga cortada,
// proveedor que devuelve un catálogo parcial): si llegan menos de la mitad de
// las cartas que ya hay, no se borra nada.
const minSeenRatio = 0.5

func (s *Service) removeStale(ctx context.Context, run *ports.SyncRun, seen []string) error {
	existing, err := s.cards.CountSynced(ctx, run.GameID)
	if err != nil {
		return err
	}
	if existing > 0 && float64(len(seen)) < float64(existing)*minSeenRatio {
		s.logger.Warn("limpieza omitida: la corrida trajo muchas menos cartas que las existentes",
			"provider", run.Provider, "vistas", len(seen), "existentes", existing)
		return nil
	}
	run.Removed, run.KeptInUse, err = s.cards.RemoveStale(ctx, run.GameID, seen)
	return err
}

func nameByID(cards []domain.Card, id string) string {
	for _, c := range cards {
		if c.ExternalID == id {
			return c.Name
		}
	}
	return id
}

// describeValidation resume un ValidationError del GameSpec en una línea
// legible para la cuarentena ("type: oneof=[...]; colors: required").
func describeValidation(err error) string {
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Details) == 0 {
		return err.Error()
	}
	parts := make([]string, 0, len(ve.Details))
	for field, reason := range ve.Details {
		parts = append(parts, field+": "+reason)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

// --- Búsqueda ---

// CardGroup es una carta (por nombre) con todas sus impresiones.
type CardGroup struct {
	Name   string
	Prints []domain.Card
}

// LookupResult agrupa los resultados y dice de dónde salieron.
type LookupResult struct {
	Groups []CardGroup
	// Source: "catalog" (catálogo propio) o "external" (respaldo en vivo:
	// las cartas no tienen id hasta importarlas).
	Source string
	// ExternalError: el respaldo en vivo falló; se devolvió lo que había.
	ExternalError bool
}

const maxLookupNames = 20

// Lookup busca por nombre en el catálogo y, si no hay nada y el juego tiene
// respaldo en vivo, en el proveedor.
func (s *Service) Lookup(ctx context.Context, gameCode, query string) (*LookupResult, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < 2 {
		return nil, &domain.ValidationError{Details: map[string]string{"q": "min=2"}}
	}
	game, err := s.games.FindByCode(ctx, gameCode)
	if err != nil {
		return nil, err
	}
	names, err := s.cards.FindNames(ctx, game.ID, query, maxLookupNames)
	if err != nil {
		return nil, err
	}
	if len(names) > 0 {
		prints, err := s.cards.FindPrints(ctx, game.ID, names)
		if err != nil {
			return nil, err
		}
		return &LookupResult{Groups: groupByName(names, prints), Source: "catalog"}, nil
	}

	provider, ok := s.providers[gameCode]
	if !ok {
		return &LookupResult{Source: "catalog"}, nil
	}
	found, err := provider.Search(ctx, query, 0)
	if err != nil {
		s.logger.Warn("respaldo en vivo falló", "provider", provider.Name(), "error", err)
		return &LookupResult{Source: "catalog", ExternalError: true}, nil
	}
	if spec, ok := s.specs.Spec(gameCode); ok {
		for i := range found {
			annotate(spec, &found[i])
		}
	}
	order := make([]string, 0)
	seen := map[string]bool{}
	for _, c := range found {
		if !seen[c.Name] {
			seen[c.Name] = true
			order = append(order, c.Name)
		}
	}
	if len(order) > maxLookupNames {
		order = order[:maxLookupNames]
	}
	return &LookupResult{Groups: groupByName(order, found), Source: "external"}, nil
}

// Prints devuelve todas las impresiones de una carta por nombre exacto.
func (s *Service) Prints(ctx context.Context, gameCode, name string) ([]domain.Card, error) {
	game, err := s.games.FindByCode(ctx, gameCode)
	if err != nil {
		return nil, err
	}
	return s.cards.FindPrints(ctx, game.ID, []string{strings.TrimSpace(name)})
}

// Import trae una impresión del proveedor (respaldo en vivo), la valida con
// el GameSpec y la guarda en el catálogo. Si ya estaba, la devuelve.
func (s *Service) Import(ctx context.Context, gameCode, externalID string) (*domain.Card, error) {
	provider, ok := s.providers[gameCode]
	if !ok {
		return nil, fmt.Errorf("%w: sin proveedor para %q", domain.ErrNotFound, gameCode)
	}
	game, err := s.games.FindByCode(ctx, gameCode)
	if err != nil {
		return nil, err
	}
	if existing, err := s.cards.FindByExternalID(ctx, game.ID, externalID); err == nil {
		return existing, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	card, err := provider.Fetch(ctx, externalID)
	if err != nil {
		return nil, err
	}
	card.GameID = game.ID
	spec, ok := s.specs.Spec(gameCode)
	if !ok {
		return nil, fmt.Errorf("%w: sin GameSpec para %q", domain.ErrInternal, gameCode)
	}
	if err := spec.ValidateCard(card); err != nil {
		return nil, err
	}
	annotate(spec, card)
	if _, err := s.cards.UpsertSynced(ctx, []domain.Card{*card}); err != nil {
		return nil, err
	}
	return s.cards.FindByExternalID(ctx, game.ID, externalID)
}

// annotate agrega los atributos derivados del GameSpec, si los tiene.
func annotate(spec ports.GameSpec, card *domain.Card) {
	if annotator, ok := spec.(ports.CardAnnotator); ok {
		annotator.Annotate(card)
	}
}

func groupByName(names []string, prints []domain.Card) []CardGroup {
	byName := make(map[string][]domain.Card, len(names))
	for _, p := range prints {
		byName[p.Name] = append(byName[p.Name], p)
	}
	groups := make([]CardGroup, 0, len(names))
	for _, n := range names {
		if ps := byName[n]; len(ps) > 0 {
			groups = append(groups, CardGroup{Name: n, Prints: ps})
		}
	}
	return groups
}
