package optcg

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// fakeOPTCG sirve los tres listados con respuestas reales grabadas en
// noviembre de 2026 (testdata/, sin precios), sin red.
func fakeOPTCG(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(r.URL.Path, "/")
		raw, err := os.ReadFile("testdata/" + name + ".json")
		if err != nil || r.Header.Get("User-Agent") == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
}

func syncAll(t *testing.T) []*domain.Card {
	t.Helper()
	srv := fakeOPTCG(t)
	defer srv.Close()
	var cards []*domain.Card
	err := New(srv.URL, "", "https://api.test/media").Each(context.Background(), func(c *domain.Card, err error) error {
		if err != nil {
			return err
		}
		cards = append(cards, c)
		return nil
	})
	if err != nil {
		t.Fatalf("Each: %v", err)
	}
	return cards
}

func find(cards []*domain.Card, externalID string) *domain.Card {
	for _, c := range cards {
		if c.ExternalID == externalID {
			return c
		}
	}
	return nil
}

func TestEach_VariantesDeUnaCarta(t *testing.T) {
	cards := syncAll(t)
	zoro := []*domain.Card{}
	for _, c := range cards {
		if c.SerialSet == "OP01-001" {
			zoro = append(zoro, c)
		}
	}
	variants := map[string]bool{}
	for _, c := range zoro {
		if c.Name != "Roronoa Zoro" {
			t.Errorf("nombre sin sufijos: %q", c.Name)
		}
		variants[c.Variant] = true
	}
	if !variants[""] || !variants["Parallel"] || !variants["Alternate Art"] {
		t.Errorf("variantes de OP01-001: %v", variants)
	}

	leader := find(cards, "OP01-001")
	a := leader.Attributes
	if a["card_type"] != "Leader" || a["life"] != 5.0 || a["power"] != 5000.0 || leader.Image == "" {
		t.Errorf("líder mal mapeado: %+v", leader)
	}
	if colors, _ := a["colors"].([]string); len(colors) != 1 || colors[0] != "Red" {
		t.Errorf("colores: %v", a["colors"])
	}
}

func TestEach_NombresYErroresDelProveedor(t *testing.T) {
	cards := syncAll(t)

	// Alias de personaje: es parte del nombre impreso.
	for _, c := range cards {
		if c.SerialSet == "OP02-063" && c.Name != "Mr.1 (Daz.Bonez)" {
			t.Errorf("OP02-063: %q", c.Name)
		}
	}
	// optcgapi pone "Buggy" en una variante del número de Zoro-Juurou: manda
	// el nombre de la impresión normal.
	for _, c := range cards {
		if c.SerialSet == "OP05-067" && c.Name != "Zoro-Juurou" {
			t.Errorf("OP05-067 con nombre %q", c.Name)
		}
	}
	// Referencia al número dentro del nombre: "Nami - OP01-016 (Alternate Art)".
	for _, c := range cards {
		if c.SerialSet == "OP01-016" && c.Name != "Nami" {
			t.Errorf("OP01-016: %q", c.Name)
		}
	}
	// card_set_id con sufijo del arte en promos: "P-059_p1" es la carta P-059.
	for _, c := range cards {
		if strings.Contains(c.SerialSet, "_") {
			t.Errorf("número de carta con sufijo de arte: %q", c.SerialSet)
		}
	}
}

func TestEach_IdentidadesUnicas(t *testing.T) {
	ids, identities := map[string]bool{}, map[string]bool{}
	for _, c := range syncAll(t) {
		if ids[c.ExternalID] {
			t.Errorf("id externo repetido: %s", c.ExternalID)
		}
		ids[c.ExternalID] = true
		key := c.Name + "|" + c.SerialSet + "|" + c.Variant
		if identities[key] {
			t.Errorf("identidad repetida: %s", key)
		}
		identities[key] = true
		if len([]rune(c.Variant)) > maxVariant || len(c.ExternalID) > 100 {
			t.Errorf("variante o id demasiado largos: %q %q", c.Variant, c.ExternalID)
		}
	}
}

func TestEach_DatosParaLasReglas(t *testing.T) {
	cards := syncAll(t)
	if colors, _ := find(cards, "OP13-001").Attributes["colors"].([]string); len(colors) != 2 {
		t.Errorf("líder de dos colores: %v", colors)
	}
	if text, _ := find(cards, "OP12-001").Attributes["text"].(string); !strings.Contains(text, "cost of 5 or more") {
		t.Errorf("el texto del líder se guarda para sus reglas: %q", text)
	}
	if types, _ := find(cards, "P-117").Attributes["types_text"].(string); types == "" {
		t.Error("faltan los tipos")
	}
	// Datos inválidos del proveedor: los rechaza el GameSpec (cuarentena).
	// Una impresión de Barrier!! (OP04-095) llega con color "Character".
	bad := false
	for _, c := range cards {
		if colors, _ := c.Attributes["colors"].([]string); c.SerialSet == "OP04-095" && len(colors) == 1 && colors[0] == "Character" {
			bad = true
		}
	}
	if !bad {
		t.Error("se esperaba la impresión con el color mal cargado")
	}
}

func TestSearchYFetch_SinRespaldoEnVivo(t *testing.T) {
	p := New("http://127.0.0.1:1", "", "")
	if found, err := p.Search(context.Background(), "luffy", 10); err != nil || len(found) != 0 {
		t.Errorf("Search: %v %v", found, err)
	}
	if _, err := p.Fetch(context.Background(), "OP01-001"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Fetch: %v", err)
	}
	var _ ports.CardProvider = p
}

func TestOwnImage_ImagenesServidasPorLaAPI(t *testing.T) {
	cases := map[string]string{
		optcgImagePrefix + "OP01-001_p1.jpg":                                                 "https://api.test/media/op/OP01-001_p1.jpg",
		optcgImagePrefix + "El_Thor_Premium_Card_Collection_-Best_Selection_Vol._2-_img.jpg": "https://api.test/media/op/El_Thor_Premium_Card_Collection_-Best_Selection_Vol._2-_img.jpg",
		optcgImagePrefix + "../../x.jpg":                                                     optcgImagePrefix + "../../x.jpg", // forma inesperada: se deja igual
		"https://otro.sitio/OP01-001.jpg":                                                    "https://otro.sitio/OP01-001.jpg",
		"":                                                                                   "",
	}
	for in, want := range cases {
		if got := ownImage(in, "https://api.test/media"); got != want {
			t.Errorf("ownImage(%q) = %q, esperaba %q", in, got, want)
		}
	}
	if got := ownImage(optcgImagePrefix+"OP01-001.jpg", ""); got != optcgImagePrefix+"OP01-001.jpg" {
		t.Errorf("sin mediaURL se enlaza el original: %q", got)
	}
	for _, c := range syncAll(t) {
		if c.Image != "" && !strings.HasPrefix(c.Image, "https://api.test/media/op/") && !strings.HasPrefix(c.Image, optcgImagePrefix) {
			t.Errorf("imagen inesperada: %q", c.Image)
		}
	}
}
