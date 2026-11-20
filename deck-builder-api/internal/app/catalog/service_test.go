package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Romma711/deck-builder/internal/app/gamespec"
	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// --- fakes ---

type fakeGames struct{}

func (fakeGames) FindByCode(_ context.Context, code string) (*domain.Game, error) {
	if code != "mtg" {
		return nil, domain.ErrNotFound
	}
	return &domain.Game{ID: "game-mtg", Code: "mtg"}, nil
}
func (fakeGames) FindActive(context.Context) ([]domain.Game, error) { return nil, nil }

type fakeCards struct {
	byExternal map[string]domain.Card
	inUse      map[string]bool // cartas que usa algún mazo
	batches    int
}

func newFakeCards() *fakeCards {
	return &fakeCards{byExternal: map[string]domain.Card{}, inUse: map[string]bool{}}
}

func (f *fakeCards) Upsert(_ context.Context, c *domain.Card) (*domain.Card, error) { return c, nil }
func (f *fakeCards) FindByID(context.Context, string) (*domain.Card, error) {
	return nil, domain.ErrNotFound
}
func (f *fakeCards) Find(context.Context, ports.CardFilter) ([]domain.Card, int, error) {
	return nil, 0, nil
}
func (f *fakeCards) FindByExternalID(_ context.Context, _, ext string) (*domain.Card, error) {
	if c, ok := f.byExternal[ext]; ok {
		c.ID = "id-" + ext
		return &c, nil
	}
	return nil, domain.ErrNotFound
}
func (f *fakeCards) FindByIdentities(context.Context, string, []ports.CardKey) ([]domain.Card, error) {
	return nil, nil
}
func (f *fakeCards) UpsertSynced(_ context.Context, cards []domain.Card) (int, error) {
	f.batches++
	changed := 0
	for _, c := range cards {
		if old, ok := f.byExternal[c.ExternalID]; !ok || old.Name != c.Name || old.Image != c.Image {
			changed++
		}
		f.byExternal[c.ExternalID] = c
	}
	return changed, nil
}
func (f *fakeCards) FindNames(_ context.Context, _, q string, _ int) ([]string, error) {
	seen := map[string]bool{}
	var names []string
	for _, c := range f.byExternal {
		if strings.Contains(strings.ToLower(c.Name), strings.ToLower(q)) && !seen[c.Name] {
			seen[c.Name] = true
			names = append(names, c.Name)
		}
	}
	return names, nil
}
func (f *fakeCards) FindPrints(_ context.Context, _ string, names []string) ([]domain.Card, error) {
	var out []domain.Card
	for _, c := range f.byExternal {
		for _, n := range names {
			if c.Name == n {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (f *fakeCards) CountSynced(context.Context, string) (int, error) { return len(f.byExternal), nil }
func (f *fakeCards) RemoveStale(_ context.Context, _ string, seen []string) (int, int, error) {
	keep := map[string]bool{}
	for _, id := range seen {
		keep[id] = true
	}
	removed, kept := 0, 0
	for id := range f.byExternal {
		if keep[id] {
			continue
		}
		if f.inUse[id] {
			kept++
			continue
		}
		delete(f.byExternal, id)
		removed++
	}
	return removed, kept, nil
}

type fakeSyncs struct {
	finished   *ports.SyncRun
	quarantine []ports.QuarantinedCard
}

func (f *fakeSyncs) StartRun(_ context.Context, r *ports.SyncRun) error { r.ID = "run-1"; return nil }
func (f *fakeSyncs) FinishRun(_ context.Context, r *ports.SyncRun) error {
	copied := *r
	f.finished = &copied
	return nil
}
func (f *fakeSyncs) ReplaceQuarantine(_ context.Context, _, _ string, cards []ports.QuarantinedCard, _ time.Time) error {
	f.quarantine = cards
	return nil
}

// fakeProvider emite cartas preparadas y responde búsquedas en vivo.
type fakeProvider struct {
	cards  []*domain.Card
	errs   []error
	search []domain.Card
	failed bool
}

func (p *fakeProvider) Name() string     { return "fake" }
func (p *fakeProvider) GameCode() string { return "mtg" }
func (p *fakeProvider) Each(_ context.Context, fn func(*domain.Card, error) error) error {
	for i, c := range p.cards {
		if err := fn(c, p.errs[i]); err != nil {
			return err
		}
	}
	return nil
}
func (p *fakeProvider) Search(context.Context, string, int) ([]domain.Card, error) {
	if p.failed {
		return nil, errors.New("proveedor caído")
	}
	return p.search, nil
}
func (p *fakeProvider) Fetch(_ context.Context, id string) (*domain.Card, error) {
	for _, c := range p.search {
		if c.ExternalID == id {
			copied := c
			return &copied, nil
		}
	}
	return nil, domain.ErrNotFound
}

func mtgCard(ext, name, typ string) *domain.Card {
	return &domain.Card{Name: name, SerialSet: "SET-" + ext, Image: "https://img/" + ext, ExternalID: ext,
		Attributes: map[string]any{"type": typ, "colors": []string{"Red"}, "mana_value": 1.0}}
}

func newService(t *testing.T, p *fakeProvider) (*Service, *fakeCards, *fakeSyncs) {
	t.Helper()
	specs, err := gamespec.NewRegistry(gamespec.MTGSpec{})
	if err != nil {
		t.Fatal(err)
	}
	cards, syncs := newFakeCards(), &fakeSyncs{}
	return NewService(fakeGames{}, cards, syncs, specs, nil, p), cards, syncs
}

// --- tests ---

func TestSync_CuentaExcluyeYCuarentena(t *testing.T) {
	p := &fakeProvider{
		cards: []*domain.Card{
			mtgCard("1", "Lightning Bolt", "Instant"),
			mtgCard("1", "Lightning Bolt", "Instant"), // repetida por el proveedor
			mtgCard("2", "Goblin", "Token"),
			mtgCard("3", "Carta Rara", "Conspiracy"), // tipo no soportado
			{Name: strings.Repeat("x", 201), ExternalID: "4"},
		},
		errs: []error{nil, nil, ports.ErrSkipCard, nil, nil},
	}
	svc, cards, syncs := newService(t, p)

	run, err := svc.Sync(context.Background(), "mtg")
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if run.Status != "ok" || run.Seen != 5 || run.Skipped != 1 || run.Changed != 1 || run.Quarantined != 2 {
		t.Fatalf("corrida = %+v", run)
	}
	if syncs.finished == nil || syncs.finished.Status != "ok" {
		t.Error("la corrida debe quedar registrada como ok")
	}
	if cards.byExternal["1"].GameID != "game-mtg" {
		t.Error("la carta sincronizada debe quedar asociada al juego")
	}
	reasons := map[string]string{}
	for _, q := range syncs.quarantine {
		reasons[q.ExternalID] = q.Reason
	}
	if !strings.Contains(reasons["3"], "type") || !strings.Contains(reasons["4"], "200") {
		t.Errorf("motivos de cuarentena = %v", reasons)
	}

	// Idempotencia: una segunda corrida igual no cambia nada.
	run2, _ := svc.Sync(context.Background(), "mtg")
	if run2.Changed != 0 {
		t.Errorf("segunda corrida cambió %d cartas, esperaba 0", run2.Changed)
	}
}

func TestLookup_CatalogoYRespaldoEnVivo(t *testing.T) {
	ext := *mtgCard("9", "Fresh Card", "Creature")
	p := &fakeProvider{search: []domain.Card{ext}}
	svc, cards, _ := newService(t, p)
	cards.byExternal["1"] = *mtgCard("1", "Lightning Bolt", "Instant")
	ctx := context.Background()

	res, err := svc.Lookup(ctx, "mtg", "bolt")
	if err != nil || res.Source != "catalog" || len(res.Groups) != 1 || res.Groups[0].Name != "Lightning Bolt" {
		t.Fatalf("lookup en catálogo = %+v, %v", res, err)
	}

	res, err = svc.Lookup(ctx, "mtg", "fresh")
	if err != nil || res.Source != "external" || len(res.Groups) != 1 {
		t.Fatalf("respaldo en vivo = %+v, %v", res, err)
	}

	if _, err := svc.Lookup(ctx, "mtg", "x"); err == nil {
		t.Error("una búsqueda de 1 letra debe rechazarse")
	}

	p.failed = true
	res, err = svc.Lookup(ctx, "mtg", "otra")
	if err != nil || !res.ExternalError {
		t.Errorf("proveedor caído: %+v, %v; esperaba ExternalError sin fallar", res, err)
	}
}

func TestImport_GuardaYReutiliza(t *testing.T) {
	ext := *mtgCard("9", "Fresh Card", "Creature")
	p := &fakeProvider{search: []domain.Card{ext}}
	svc, cards, _ := newService(t, p)
	ctx := context.Background()

	card, err := svc.Import(ctx, "mtg", "9")
	if err != nil || card.ID == "" || card.Name != "Fresh Card" {
		t.Fatalf("Import = %+v, %v", card, err)
	}
	before := cards.batches
	if _, err := svc.Import(ctx, "mtg", "9"); err != nil || cards.batches != before {
		t.Error("importar una carta ya guardada no debe volver a escribirla")
	}
	if _, err := svc.Import(ctx, "mtg", "no-existe"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, esperaba ErrNotFound", err)
	}
}

func TestSync_BorraLasQueYaNoEstanSalvoLasEnUso(t *testing.T) {
	p := &fakeProvider{
		cards: []*domain.Card{mtgCard("1", "A", "Instant"), mtgCard("2", "B", "Instant"), mtgCard("3", "C", "Instant")},
		errs:  []error{nil, nil, nil},
	}
	svc, cards, _ := newService(t, p)
	ctx := context.Background()
	if _, err := svc.Sync(ctx, "mtg"); err != nil {
		t.Fatal(err)
	}

	// El proveedor deja de mandar B y C; C la usa un mazo.
	p.cards, p.errs = p.cards[:1], p.errs[:1]
	p.cards = append(p.cards, mtgCard("4", "D", "Instant"))
	p.errs = append(p.errs, nil)
	cards.inUse["3"] = true

	run, err := svc.Sync(ctx, "mtg")
	if err != nil {
		t.Fatal(err)
	}
	if run.Removed != 1 || run.KeptInUse != 1 {
		t.Errorf("borradas = %d, conservadas = %d; esperaba 1 y 1", run.Removed, run.KeptInUse)
	}
	if _, ok := cards.byExternal["2"]; ok {
		t.Error("B ya no la manda el proveedor: debía borrarse")
	}
	if _, ok := cards.byExternal["3"]; !ok {
		t.Error("C la usa un mazo: debía conservarse")
	}
}

func TestSync_NoBorraSiLaCorridaVinoIncompleta(t *testing.T) {
	p := &fakeProvider{}
	for i := range 10 {
		p.cards = append(p.cards, mtgCard(string(rune('a'+i)), string(rune('A'+i)), "Instant"))
		p.errs = append(p.errs, nil)
	}
	svc, cards, _ := newService(t, p)
	ctx := context.Background()
	if _, err := svc.Sync(ctx, "mtg"); err != nil {
		t.Fatal(err)
	}

	// Una descarga cortada trae solo 3 de 10: no se borra nada.
	p.cards, p.errs = p.cards[:3], p.errs[:3]
	run, err := svc.Sync(ctx, "mtg")
	if err != nil || run.Removed != 0 || len(cards.byExternal) != 10 {
		t.Errorf("borradas = %d, quedan %d, err %v; esperaba no borrar nada", run.Removed, len(cards.byExternal), err)
	}
}
