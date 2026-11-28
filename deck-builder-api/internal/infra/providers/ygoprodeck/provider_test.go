package ygoprodeck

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

const mediaURL = "https://api.test/media"

// fakeYGOPRODeck responde cardinfo.php con cartas reales grabadas en
// noviembre de 2026 (testdata/, sin precios), filtrando por id o por nombre
// como la API real; sin coincidencias responde 400, igual que YGOPRODeck.
func fakeYGOPRODeck(t *testing.T) *httptest.Server {
	t.Helper()
	raw, err := os.ReadFile("testdata/cardinfo.json")
	if err != nil {
		t.Fatal(err)
	}
	var all struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cardinfo.php" || r.Header.Get("User-Agent") == "" {
			http.NotFound(w, r)
			return
		}
		id, fname := r.URL.Query().Get("id"), strings.ToLower(r.URL.Query().Get("fname"))
		out := []json.RawMessage{}
		for _, item := range all.Data {
			var c struct {
				ID   json.Number `json:"id"`
				Name string      `json:"name"`
			}
			_ = json.Unmarshal(item, &c)
			if (id == "" || c.ID.String() == id) && (fname == "" || strings.Contains(strings.ToLower(c.Name), fname)) {
				out = append(out, item)
			}
		}
		if len(out) == 0 {
			http.Error(w, `{"error":"No card matching your query was found in the database."}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
}

func syncAll(t *testing.T) (map[string]*domain.Card, int) {
	t.Helper()
	srv := fakeYGOPRODeck(t)
	defer srv.Close()
	byID := map[string]*domain.Card{}
	skipped := 0
	err := New(srv.URL, "", mediaURL).Each(context.Background(), func(c *domain.Card, err error) error {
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

func byName(cards map[string]*domain.Card, name string) *domain.Card {
	for _, c := range cards {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestEach_ExcluyeLoQueNoSeJuegaEnElTCG(t *testing.T) {
	cards, skipped := syncAll(t)
	// Skill Card, Token, el marcador "???" y una carta solo OCG.
	if skipped != 4 {
		t.Errorf("excluidas = %d, esperaba 4", skipped)
	}
	for _, name := range []string{"Ancient Fusion", "Ancient Gear Token", "???", "Amazoness Chain Master - Brink of Death Chain Dance"} {
		if byName(cards, name) != nil {
			t.Errorf("%s no debería sincronizarse", name)
		}
	}
}

func TestEach_UnaImpresionPorSetYRareza(t *testing.T) {
	cards, _ := syncAll(t)
	prints := 0
	for _, c := range cards {
		if c.Name == "Dark Magician" {
			prints++
			if c.SerialSet == "" || c.Variant == "" || c.Attributes["set_name"] == nil || c.Attributes["rarity"] != c.Variant {
				t.Errorf("impresión incompleta: %+v", c)
			}
			// La imagen es nuestra, nunca la de YGOPRODeck (prohíbe enlazarlas).
			if c.Image != mediaURL+"/ygo/46986420.jpg" {
				t.Errorf("imagen: %q", c.Image)
			}
		}
	}
	if prints < 10 {
		t.Errorf("Dark Magician tiene decenas de impresiones, vinieron %d", prints)
	}
	if solo := byName(cards, "Anotherverse Solaria"); solo == nil || solo.SerialSet != "63028558" {
		t.Errorf("sin sets: una impresión por passcode: %+v", solo)
	}
}

func TestEach_CasosDeMonstruos(t *testing.T) {
	cards, _ := syncAll(t)

	link := byName(cards, "A Bao A Qu, the Lightless Shadow").Attributes
	if link["monster_kind"] != "link" || link["extra_deck"] != true || link["link_rating"] != 4.0 || link["def"] != nil {
		t.Errorf("Link: %v", link)
	}
	if markers, _ := link["link_markers"].([]string); len(markers) != 4 {
		t.Errorf("flechas Link: %v", link["link_markers"])
	}

	xyz := byName(cards, "Abyss Dweller").Attributes
	if xyz["rank"] != 4.0 || xyz["level"] != nil || xyz["extra_deck"] != true {
		t.Errorf("Xyz: el nivel de YGOPRODeck es el Rank: %v", xyz)
	}

	pendulum := byName(cards, "Abyss Actor - Comic Relief").Attributes
	if pendulum["pendulum"] != true || pendulum["scale"] != 8.0 || pendulum["extra_deck"] != false || pendulum["level"] != 3.0 {
		t.Errorf("Péndulo: %v", pendulum)
	}
	if fp := byName(cards, "Arktos XII - Chronochasm Vaylantz").Attributes; fp["pendulum"] != true || fp["extra_deck"] != true {
		t.Errorf("Fusión Péndulo va al Extra Deck: %v", fp)
	}

	joker := byName(cards, "Arcana Triumph Joker").Attributes
	if joker["atk"] != nil || joker["atk_unknown"] != true {
		t.Errorf("ATK ? no es 0: %v", joker)
	}

	spell := byName(cards, "\"A\" Cell Recombination Device").Attributes
	if spell["card_type"] != "Spell" || spell["subtype"] != "Quick-Play" || spell["type_line"] != "Quick-Play Spell" {
		t.Errorf("Spell: %v", spell)
	}
	if trap := byName(cards, "A Feint Plan").Attributes; trap["card_type"] != "Trap" {
		t.Errorf("Trap: %v", trap)
	}
}

func TestSearchYFetch(t *testing.T) {
	srv := fakeYGOPRODeck(t)
	defer srv.Close()
	p := New(srv.URL, "", mediaURL)

	found, err := p.Search(context.Background(), "magician", 0)
	if err != nil || len(found) == 0 {
		t.Fatalf("Search: %v %d", err, len(found))
	}
	if none, err := p.Search(context.Background(), "zzzz", 0); err != nil || len(none) != 0 {
		t.Errorf("sin coincidencias (400 de la API): %v %v", none, err)
	}

	card, err := p.Fetch(context.Background(), found[0].ExternalID)
	if err != nil || card.ExternalID != found[0].ExternalID {
		t.Fatalf("Fetch: %v %+v", err, card)
	}
	if _, err := p.Fetch(context.Background(), "46986420|NO-EXISTE|Rara"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Fetch de una impresión inexistente: %v", err)
	}
}
