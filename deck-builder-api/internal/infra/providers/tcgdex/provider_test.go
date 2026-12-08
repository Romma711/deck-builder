package tcgdex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// fakeTCGdex responde la consulta de sets y la de cartas con respuestas
// reales grabadas en noviembre de 2026 (testdata/), sin red.
func fakeTCGdex(t *testing.T) *httptest.Server {
	t.Helper()
	sets, err := os.ReadFile("testdata/sets.json")
	if err != nil {
		t.Fatal(err)
	}
	cards, err := os.ReadFile("testdata/cards.json")
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(body.Query, "sets {"):
			_, _ = w.Write(sets)
		case strings.Contains(body.Query, "card(id:"):
			// Busca la carta pedida dentro del lote grabado.
			var all struct {
				Data struct {
					Cards []json.RawMessage `json:"cards"`
				} `json:"data"`
			}
			_ = json.Unmarshal(cards, &all)
			for _, raw := range all.Data.Cards {
				var c struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal(raw, &c)
				if c.ID == body.Variables["id"] {
					_, _ = w.Write([]byte(`{"data":{"card":` + string(raw) + `}}`))
					return
				}
			}
			_, _ = w.Write([]byte(`{"data":{"card":null}}`))
		default:
			_, _ = w.Write(cards)
		}
	}))
}

func syncAll(t *testing.T) (map[string]*domain.Card, int) {
	t.Helper()
	srv := fakeTCGdex(t)
	defer srv.Close()
	byID := map[string]*domain.Card{}
	skipped := 0
	err := New(srv.URL, "").Each(context.Background(), func(c *domain.Card, err error) error {
		if errors.Is(err, ports.ErrSkipCard) {
			skipped++
			return nil
		}
		if err != nil {
			return err
		}
		byID[c.ExternalID] = c
		return nil
	})
	if err != nil {
		t.Fatalf("Each: %v", err)
	}
	return byID, skipped
}

func TestEach_MapeaYExcluyeTCGPocket(t *testing.T) {
	cards, skipped := syncAll(t)
	if skipped != 1 || cards["A3b-033"] != nil {
		t.Errorf("TCG Pocket se excluye: skipped=%d", skipped)
	}

	sylveon := cards["xy3-72"]
	if sylveon == nil {
		t.Fatal("falta Sylveon (xy3-72)")
	}
	a := sylveon.Attributes
	if sylveon.Name != "Sylveon" || sylveon.SerialSet != "xy3-72" || a["kind"] != "pokemon" ||
		a["hp"] != 90.0 || a["type_line"] != "Stage 1 Pokémon — Fairy" || a["set_name"] != "Furious Fists" ||
		a["legal_standard"] != false || a["legal_expanded"] != true || a["released_at"] == nil {
		t.Errorf("Sylveon mal mapeada: %+v", sylveon)
	}
	if sylveon.Image != "https://assets.tcgdex.net/en/xy/xy3/72/low.webp" {
		t.Errorf("imagen: %q", sylveon.Image)
	}
	if types, _ := a["types"].([]string); len(types) != 1 || types[0] != "Fairy" {
		t.Errorf("types: %v", a["types"])
	}

	if dual, _ := cards["ex11-1"].Attributes["types"].([]string); len(dual) != 2 {
		t.Errorf("Beedrill δ tiene dos tipos: %v", dual)
	}
	if ex := cards["sv10-003"].Attributes; ex["suffix"] != "ex" || !strings.Contains(ex["type_line"].(string), "Pokémon ex") {
		t.Errorf("Pokémon ex: %v", ex)
	}
	if cards["sm7.5-7"].Attributes["prism_star"] != true || cards["swsh10-046"].Attributes["radiant"] != true {
		t.Error("faltan las marcas de Prism Star y Radiante")
	}
	if _, hasStage := cards["sm12-1"].Attributes["stage"]; hasStage {
		t.Error("sm12-1 viene sin etapa en TCGdex: no se inventa")
	}
	if cards["tk-hs-r-1"].Image != "" {
		t.Error("una carta sin imagen queda con imagen vacía")
	}
}

func TestEach_NombresNormalizados(t *testing.T) {
	cards, _ := syncAll(t)
	oak := cards["cel25-23"]
	if oak.Name != "Professor's Research" || oak.Attributes["character"] != "Professor Oak" {
		t.Errorf("personaje entre paréntesis: %q %v", oak.Name, oak.Attributes["character"])
	}
	if cards["pop8-11"].Name != "Roseanne's Research" {
		t.Errorf("apóstrofo tipográfico: %q", cards["pop8-11"].Name)
	}
	if cards["sm12-1"].Name != "Venusaur & Snivy-GX" {
		t.Errorf("sufijo GX con guion, como en la carta: %q", cards["sm12-1"].Name)
	}
	if cards["sv10-003"].Name != "Yanmega ex" {
		t.Errorf("los ex de Scarlet & Violet no se tocan: %q", cards["sv10-003"].Name)
	}
}

func TestEach_Energias(t *testing.T) {
	cards, _ := syncAll(t)
	if cards["tk-sm-r-1"].Attributes["energy_kind"] != "basic" || cards["sv09-159"].Attributes["energy_kind"] != "special" {
		t.Error("energy_kind mal mapeado")
	}
	// TCGdex marca no legal una impresión vieja de energía básica; las básicas
	// del mismo nombre son la misma carta.
	if cards["tk-sm-r-1"].Attributes["legal_standard"] != true {
		t.Error("Lightning Energy (tk-sm-r-1) es legal por su reimpresión")
	}
}

func TestEach_ReimpresionesYAceSpec(t *testing.T) {
	cards, _ := syncAll(t)

	// Mismo nombre y mismo texto que una reimpresión legal: legal.
	if cards["sv04.5-091"].Attributes["legal_standard"] != true {
		t.Error("Ultra Ball (sv04.5) tiene el texto de la reimpresión legal me01-131")
	}
	// Texto reformulado: no se puede asegurar que sea idéntico; queda como lo marca TCGdex.
	if cards["bw5-102"].Attributes["legal_standard"] != false {
		t.Error("Ultra Ball (bw5) tiene otro texto")
	}

	// ACE SPEC: por rareza (SV) o por serie y nombre (BW). Los homónimos viejos no.
	if cards["sv05-153"].Attributes["ace_spec"] != true || cards["bw7-137"].Attributes["ace_spec"] != true {
		t.Error("Master Ball (SV) y Computer Search (BW) son ACE SPEC")
	}
	if cards["ex16-78"].Attributes["ace_spec"] != nil || cards["base1-71"].Attributes["ace_spec"] != nil {
		t.Error("Master Ball (EX) y Computer Search (Base Set) son otras cartas")
	}
	if cards["ex16-78"].Attributes["legal_standard"] != false {
		t.Error("Master Ball (EX) no hereda la legalidad de la ACE SPEC")
	}
}

func TestSearchYFetch(t *testing.T) {
	srv := fakeTCGdex(t)
	defer srv.Close()
	p := New(srv.URL, "")

	found, err := p.Search(context.Background(), "ball", 0)
	if err != nil || len(found) == 0 {
		t.Fatalf("Search: %v, %d", err, len(found))
	}
	for _, c := range found {
		if c.ExternalID == "A3b-033" {
			t.Error("Search no devuelve cartas de TCG Pocket")
		}
	}

	card, err := p.Fetch(context.Background(), "xy3-72")
	if err != nil || card.Name != "Sylveon" {
		t.Fatalf("Fetch: %v %+v", err, card)
	}
	if _, err := p.Fetch(context.Background(), "no-existe"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Fetch inexistente: %v", err)
	}
	if _, err := p.Fetch(context.Background(), "A3b-033"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Fetch de TCG Pocket: %v", err)
	}
}

func TestIsBasicEnergy_EspecialesMarcadasNormal(t *testing.T) {
	cases := []struct {
		c    card
		want bool
	}{
		{card{Category: "Energy", Name: "Lightning Energy", EnergyType: "Normal"}, true},
		{card{Category: "Energy", Name: "Basic Lightning Energy", EnergyType: "Normal"}, true},
		{card{Category: "Energy", Name: "Lightning Energy"}, true}, // sin energyType (tk-sm-r-1)
		// TCGdex marca "Normal" a estas especiales: tienen texto de efecto.
		{card{Category: "Energy", Name: "Prism Energy", EnergyType: "Normal", Effect: "As long as this card is attached…"}, false},
		{card{Category: "Energy", Name: "Voltaic Lightning Energy", EnergyType: "Normal", Effect: "As long as this card…"}, false},
		{card{Category: "Energy", Name: "Reversal Energy", EnergyType: "Normal"}, false}, // nombre que no es de básica
		{card{Category: "Energy", Name: "Lightning Energy", EnergyType: "Special"}, false},
		{card{Category: "Trainer", Name: "Lightning Energy"}, false},
	}
	for _, tc := range cases {
		name, _ := cardName(tc.c.Name)
		if got := isBasicEnergy(&tc.c, name); got != tc.want {
			t.Errorf("%s (%q, efecto %t): got %v, want %v", tc.c.Name, tc.c.EnergyType, tc.c.Effect != "", got, tc.want)
		}
	}
}
