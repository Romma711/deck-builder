package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

func syncedCard(gameID, ext, name, serial string) domain.Card {
	return domain.Card{
		GameID: gameID, Name: name, SerialSet: serial, Image: "https://img/" + ext, ExternalID: ext,
		Attributes: map[string]any{"type": "Instant", "colors": []string{"Red"}, "mana_value": 1.0, "released_at": "2020-01-01"},
	}
}

func TestIntegration_CardRepository_UpsertSynced(t *testing.T) {
	db := setupTestDB(t)
	repo := NewCardRepository(db)
	ctx := context.Background()
	mtg := gameIDByCode(t, db, "mtg")

	// Una carta creada a mano desde el editor, antes de sincronizar.
	manual, err := repo.Upsert(ctx, &domain.Card{
		GameID: mtg, Name: "Lightning Bolt", SerialSet: "MSC-806", Image: "https://manual",
		Attributes: map[string]any{"type": "Instant"},
	})
	if err != nil {
		t.Fatalf("Upsert manual: %v", err)
	}

	batch := []domain.Card{
		syncedCard(mtg, "sf-1", "Lightning Bolt", "MSC-806"), // misma identidad que la manual
		syncedCard(mtg, "sf-2", "Lightning Bolt", "LEA-161"),
		syncedCard(mtg, "sf-3", "Lightning Helix", "RAV-213"),
	}
	changed, err := repo.UpsertSynced(ctx, batch)
	if err != nil || changed != 3 {
		t.Fatalf("primer lote: changed = %d, err %v; esperaba 3", changed, err)
	}

	// La manual fue adoptada (mismo id), no duplicada, y quedó actualizada.
	adopted, err := repo.FindByExternalID(ctx, mtg, "sf-1")
	if err != nil || adopted.ID != manual.ID || adopted.Image != "https://img/sf-1" {
		t.Fatalf("adopción: %+v, %v (id manual %s)", adopted, err, manual.ID)
	}

	// Idempotencia: el mismo lote no cambia nada.
	if changed, err := repo.UpsertSynced(ctx, batch); err != nil || changed != 0 {
		t.Errorf("segundo lote igual: changed = %d, err %v; esperaba 0", changed, err)
	}

	// Renombre en el proveedor: se actualiza por id externo.
	renamed := syncedCard(mtg, "sf-3", "Lightning Helix (renombrada)", "RAV-213")
	if changed, err := repo.UpsertSynced(ctx, []domain.Card{renamed}); err != nil || changed != 1 {
		t.Errorf("renombre: changed = %d, err %v", changed, err)
	}

	// Conflicto: otra carta con la identidad visible de una existente.
	clash := syncedCard(mtg, "sf-99", "Lightning Bolt", "LEA-161")
	ok := syncedCard(mtg, "sf-4", "Chain Lightning", "LEG-137")
	changed, err = repo.UpsertSynced(ctx, []domain.Card{clash, ok})
	var conflict *SyncConflictError
	if !errors.As(err, &conflict) || len(conflict.ExternalIDs) != 1 || conflict.ExternalIDs[0] != "sf-99" || changed != 1 {
		t.Fatalf("conflicto: changed = %d, err %v; esperaba aislar sf-99 y guardar sf-4", changed, err)
	}

	// Búsqueda agrupada: exacta primero, después prefijo, después contiene.
	names, err := repo.FindNames(ctx, mtg, "lightning", 10)
	if err != nil || len(names) < 2 || names[0] != "Lightning Bolt" {
		t.Fatalf("FindNames = %v, %v", names, err)
	}
	if exact, _ := repo.FindNames(ctx, mtg, "Lightning Bolt", 10); len(exact) == 0 || exact[0] != "Lightning Bolt" {
		t.Errorf("la coincidencia exacta debe ir primero: %v", exact)
	}
	prints, err := repo.FindPrints(ctx, mtg, []string{"Lightning Bolt"})
	if err != nil || len(prints) != 2 {
		t.Errorf("FindPrints = %d impresiones, %v; esperaba 2", len(prints), err)
	}
}

func TestIntegration_CatalogSyncRepository(t *testing.T) {
	db := setupTestDB(t)
	repo := NewCatalogSyncRepository(db)
	ctx := context.Background()
	mtg := gameIDByCode(t, db, "mtg")
	now := time.Now().UTC()

	run := &ports.SyncRun{GameID: mtg, Provider: "scryfall", StartedAt: now}
	if err := repo.StartRun(ctx, run); err != nil || run.ID == "" {
		t.Fatalf("StartRun: %v", err)
	}
	run.Status, run.Seen, run.Changed, run.Quarantined, run.FinishedAt = "ok", 10, 8, 2, &now
	if err := repo.FinishRun(ctx, run); err != nil {
		t.Fatalf("FinishRun: %v", err)
	}

	first := []ports.QuarantinedCard{{ExternalID: "a", Name: "A", Reason: "type"}, {ExternalID: "b", Name: "B", Reason: "colors"}}
	if err := repo.ReplaceQuarantine(ctx, mtg, "scryfall", first, now); err != nil {
		t.Fatalf("ReplaceQuarantine: %v", err)
	}
	// La segunda corrida reemplaza: "a" se corrigió y ya no figura.
	if err := repo.ReplaceQuarantine(ctx, mtg, "scryfall", first[1:], now); err != nil {
		t.Fatalf("ReplaceQuarantine 2: %v", err)
	}
	var count int64
	db.Raw("SELECT count(*) FROM card_quarantine WHERE provider = 'scryfall'").Scan(&count)
	if count != 1 {
		t.Errorf("cuarentena = %d filas, esperaba 1", count)
	}
}

// Una carta que usa un mazo PRIVADO no se borra aunque el proveedor ya no la
// mande: la limpieza corre con el rol de la app (sujeto a RLS, no ve el mazo)
// y la protege la clave foránea RESTRICT, que no pasa por RLS.
func TestIntegration_CardRepository_RemoveStale_RespetaMazosPrivados(t *testing.T) {
	db := setupTestDB(t)
	ensureRestrictedRole(t, db)
	ctx := context.Background()
	mtg := gameIDByCode(t, db, "mtg")

	admin := NewCardRepository(db)
	if _, err := admin.UpsertSynced(ctx, []domain.Card{
		syncedCard(mtg, "keep", "Carta Vigente", "SET-1"),
		syncedCard(mtg, "gone", "Carta Retirada", "SET-2"),
		syncedCard(mtg, "used", "Carta En Uso", "SET-3"),
	}); err != nil {
		t.Fatalf("UpsertSynced: %v", err)
	}
	used, _ := admin.FindByExternalID(ctx, mtg, "used")

	owner := integrationUser(t, db, "stale_owner")
	deck := &domain.Deck{
		OwnerID: owner.ID, GameID: mtg, GameCode: "mtg", IsPrivate: true,
		Name: "Mazo privado", DeckSize: 60, Format: "standard",
		Cards:     []domain.CardEntry{{Card: *used, Quantity: 4}},
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := NewDeckRepository(db).Create(ctx, deck); err != nil {
		t.Fatalf("crear mazo privado: %v", err)
	}

	// Limpieza con el rol de la app: el proveedor solo manda "keep".
	repo := NewCardRepository(openRestrictedDB(t))
	removed, kept, err := repo.RemoveStale(ctx, mtg, []string{"keep"})
	if err != nil || removed != 1 || kept != 1 {
		t.Fatalf("RemoveStale = borradas %d, conservadas %d, err %v; esperaba 1 y 1", removed, kept, err)
	}
	if _, err := admin.FindByExternalID(ctx, mtg, "gone"); !errors.Is(err, domain.ErrNotFound) {
		t.Error("la carta retirada debía borrarse")
	}
	if _, err := admin.FindByExternalID(ctx, mtg, "used"); err != nil {
		t.Error("la carta del mazo privado debía conservarse")
	}
	var quantity int
	db.Raw("SELECT quantity FROM deck_cards WHERE deck_id = ?", deck.ID).Scan(&quantity)
	if quantity != 4 {
		t.Errorf("el mazo privado perdió su carta: quantity = %d", quantity)
	}
}

func TestIntegration_CardRepository_FindByIdentities(t *testing.T) {
	db := setupTestDB(t)
	repo := NewCardRepository(db)
	ctx := context.Background()
	mtg := gameIDByCode(t, db, "mtg")

	batch := []domain.Card{
		syncedCard(mtg, "sf-1", "Lightning Bolt", "LEA-161"),
		syncedCard(mtg, "sf-2", "Lightning Bolt", "M10-146"),
		syncedCard(mtg, "sf-3", "Lightning Helix", "RAV-213"),
	}
	if _, err := repo.UpsertSynced(ctx, batch); err != nil {
		t.Fatal(err)
	}

	found, err := repo.FindByIdentities(ctx, mtg, []ports.CardKey{
		{Name: "Lightning Bolt", SerialSet: "M10-146"},
		{Name: "Lightning Helix", SerialSet: "RAV-213"},
		{Name: "Lightning Helix", SerialSet: "LEA-161"}, // combinación inexistente
		{Name: "Lightning Bolt", SerialSet: "M10-146", Variant: "foil"},
	})
	if err != nil {
		t.Fatalf("FindByIdentities: %v", err)
	}
	got := map[string]bool{}
	for _, c := range found {
		got[c.Name+"|"+c.SerialSet] = true
		if c.Attributes["type"] != "Instant" {
			t.Errorf("faltan atributos en %s: %v", c.Name, c.Attributes)
		}
	}
	if len(found) != 2 || !got["Lightning Bolt|M10-146"] || !got["Lightning Helix|RAV-213"] {
		t.Errorf("esperaba solo las dos identidades exactas, vino %v", got)
	}

	if none, err := repo.FindByIdentities(ctx, mtg, nil); err != nil || len(none) != 0 {
		t.Errorf("sin claves: %v, %v", none, err)
	}
}
