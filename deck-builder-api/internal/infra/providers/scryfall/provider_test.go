package scryfall

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// La muestra de testdata son cartas reales de Scryfall (respuestas grabadas)
// que cubren los casos raros: dos caras, divididas, batallas, vehículos,
// incoloras, y tres que se excluyen (token, art series, solo digital).
const fixture = "testdata/default-cards.jsonl.gz"

func fakeScryfall(t *testing.T) *httptest.Server {
	t.Helper()
	gz, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	cards := readFixture(t)

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/bulk-data/default-cards", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || r.Header.Get("Accept") == "" {
			http.Error(w, "Scryfall exige User-Agent y Accept", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"jsonl_download_uri": srv.URL + "/file/default-cards.jsonl.gz"})
	})
	mux.HandleFunc("/file/default-cards.jsonl.gz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(gz)
	})
	mux.HandleFunc("/cards/search", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "nada game:paper" {
			http.Error(w, `{"object":"error","code":"not_found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": cards})
	})
	mux.HandleFunc("/cards/", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[len("/cards/"):]
		for _, c := range cards {
			if c["id"] == id {
				_ = json.NewEncoder(w).Encode(c)
				return
			}
		}
		http.NotFound(w, r)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func readFixture(t *testing.T) []map[string]any {
	t.Helper()
	f, err := os.Open(fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var c map[string]any
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func eachAll(t *testing.T, p *Provider) (map[string]*domain.Card, []string) {
	t.Helper()
	got := map[string]*domain.Card{}
	var skipped []string
	err := p.Each(context.Background(), func(c *domain.Card, err error) error {
		switch {
		case errors.Is(err, ports.ErrSkipCard):
			skipped = append(skipped, c.Name)
		case err != nil:
			t.Fatalf("error inesperado en %s: %v", c.Name, err)
		default:
			got[c.Name] = c
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Each: %v", err)
	}
	return got, skipped
}

func TestEach_MapeaYExcluye(t *testing.T) {
	p := New(fakeScryfall(t).URL, "")
	got, skipped := eachAll(t, p)

	// 14 cartas pero 13 nombres: la reversible se llama "Sol Ring", igual que
	// el Sol Ring común de la muestra (cuentan juntas para el límite de copias).
	if len(got) != 13 || len(skipped) != 5 {
		t.Fatalf("nombres = %d, excluidas = %v; esperaba 13 y 5 (token, art series, digital, 2 resultados de meld)", len(got), skipped)
	}

	bolt := got["Lightning Bolt"]
	if bolt.SerialSet != "MSC-806" || bolt.ExternalID == "" || bolt.Image == "" {
		t.Errorf("Lightning Bolt = %+v", bolt)
	}
	if bolt.Attributes["type"] != "Instant" || bolt.Attributes["mana_value"] != 1.0 {
		t.Errorf("atributos de Lightning Bolt = %v", bolt.Attributes)
	}
	if !slices.Equal(bolt.Attributes["colors"].([]string), []string{"Red"}) {
		t.Errorf("colors = %v, esperaba [Red]", bolt.Attributes["colors"])
	}
}

func TestEach_CasosRaros(t *testing.T) {
	got, _ := eachAll(t, New(fakeScryfall(t).URL, ""))

	// Dos caras: tipo e imagen de la cara frontal; texto de ambas.
	delver := got["Delver of Secrets // Insectile Aberration"]
	if delver.Attributes["type"] != "Creature" || delver.Image == "" {
		t.Errorf("Delver: type = %v, image = %q", delver.Attributes["type"], delver.Image)
	}
	if delver.Attributes["power"] != "1" {
		t.Errorf("Delver: power = %v, esperaba el de la cara frontal (1)", delver.Attributes["power"])
	}

	// Batalla: tipo propio (el GameSpec debe aceptarlo).
	if got["Invasion of Zendikar // Awakened Skyclave"].Attributes["type"] != "Battle" {
		t.Error("Invasion of Zendikar debía mapear a Battle")
	}

	// Vehículo legendario: supertipo y fuerza/resistencia (Sprint 7.2).
	parhelion := got["Parhelion II"]
	if !slices.Contains(parhelion.Attributes["supertypes"].([]string), "Legendary") ||
		!slices.Contains(parhelion.Attributes["subtypes"].([]string), "Vehicle") ||
		parhelion.Attributes["power"] == nil {
		t.Errorf("Parhelion II = %v", parhelion.Attributes)
	}

	// Incolora: colors = [Colorless] (lo exige el GameSpec) e identidad vacía.
	copter := got["Smuggler's Copter"]
	if !slices.Equal(copter.Attributes["colors"].([]string), []string{"Colorless"}) ||
		len(copter.Attributes["color_identity"].([]string)) != 0 {
		t.Errorf("Smuggler's Copter: colors = %v, identidad = %v",
			copter.Attributes["colors"], copter.Attributes["color_identity"])
	}

	// Identidad de color con nombres, para el Sprint 7.2.
	atraxa := got["Atraxa, Praetors' Voice"].Attributes["color_identity"].([]string)
	if !slices.Equal(atraxa, []string{"Black", "Green", "Blue", "White"}) {
		t.Errorf("identidad de Atraxa = %v", atraxa)
	}
}

func TestSearch_YFetch(t *testing.T) {
	p := New(fakeScryfall(t).URL, "")
	ctx := context.Background()

	results, err := p.Search(ctx, "bolt", 0)
	if err != nil || len(results) != 14 {
		t.Fatalf("Search = %d resultados, err %v; esperaba 14 (sin los excluidos)", len(results), err)
	}
	if none, err := p.Search(ctx, "nada", 0); err != nil || len(none) != 0 {
		t.Errorf("Search sin resultados = %v, %v; esperaba vacío sin error (Scryfall responde 404)", none, err)
	}

	card, err := p.Fetch(ctx, results[0].ExternalID)
	if err != nil || card.Name != results[0].Name {
		t.Errorf("Fetch = %v, %v", card, err)
	}
	if _, err := p.Fetch(ctx, "no-existe"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Fetch inexistente: err = %v, esperaba ErrNotFound", err)
	}
}

func TestEach_CarasMeldYReversibles(t *testing.T) {
	got, skipped := eachAll(t, New(fakeScryfall(t).URL, ""))

	// Meld: el resultado se excluye en todas sus impresiones (la de Secret
	// Lair apunta al id de otra impresión); las partes (Gisela) sí son cartas.
	brisela := 0
	for _, name := range skipped {
		if name == "Brisela, Voice of Nightmares" {
			brisela++
		}
	}
	if brisela != 2 {
		t.Errorf("las 2 impresiones de Brisela debían excluirse; excluidas = %v", skipped)
	}
	if got["Gisela, the Broken Blade"] == nil {
		t.Error("Gisela (parte de un meld) es una carta jugable")
	}

	// Reversible con la misma carta en las dos caras: un solo nombre.
	solRing := got["Sol Ring"]
	if solRing == nil {
		t.Fatalf("la reversible debía guardarse como \"Sol Ring\"; nombres = %v", keys(got))
	}
	if faces, _ := solRing.Attributes["faces"].([]map[string]any); len(faces) != 2 {
		t.Errorf("la reversible tiene dos artes: faces = %v", solRing.Attributes["faces"])
	}

	// Modal de dos caras: imagen de cada cara para poder dar vuelta la carta.
	agadeem := got["Agadeem's Awakening // Agadeem, the Undercrypt"]
	faces, _ := agadeem.Attributes["faces"].([]map[string]any)
	if len(faces) != 2 || faces[1]["image"] == "" || faces[1]["name"] != "Agadeem, the Undercrypt" {
		t.Errorf("MDFC: faces = %v", agadeem.Attributes["faces"])
	}

	// Habitación (dividida): una sola imagen con las dos mitades, sin faces.
	room := got["Ticket Booth // Tunnel of Hate"]
	if room.Attributes["faces"] != nil || room.Image == "" || room.Attributes["type"] != "Enchantment" {
		t.Errorf("Room = %v", room.Attributes)
	}
	if !slices.Contains(room.Attributes["subtypes"].([]string), "Room") {
		t.Errorf("subtypes de la Room = %v", room.Attributes["subtypes"])
	}
}

func keys(m map[string]*domain.Card) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestDedupeRepeatedName(t *testing.T) {
	cases := map[string]string{
		"Sol Ring // Sol Ring": "Sol Ring",
		"Bloomvine Regent // Claim Territory // Bloomvine Regent": "Bloomvine Regent // Claim Territory",
		"A // B // A // B": "A // B",
		"Fire // Ice":      "Fire // Ice", // caras distintas: se conserva
		"Sol Ring":         "Sol Ring",
	}
	for in, want := range cases {
		if got := dedupeRepeatedName(in); got != want {
			t.Errorf("dedupeRepeatedName(%q) = %q, esperaba %q", in, got, want)
		}
	}
}
