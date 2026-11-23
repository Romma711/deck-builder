package gamespec

import (
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
)

func pkm(name string, attrs map[string]any) domain.Card {
	return domain.Card{Name: name, SerialSet: "SET-1", Image: "https://x.dev/p.png", Attributes: attrs}
}

var (
	pikachu  = pkm("Pikachu", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Lightning"}, "hp": 70.0, "legal_standard": true, "legal_expanded": true})
	raichu   = pkm("Raichu", map[string]any{"kind": "pokemon", "stage": "Stage1", "types": []any{"Lightning"}, "hp": 120.0, "legal_standard": true, "legal_expanded": true})
	sylveon  = pkm("Sylveon", map[string]any{"kind": "pokemon", "stage": "Stage1", "types": []any{"Fairy"}, "hp": 90.0, "legal_standard": false, "legal_expanded": true})
	radiantA = pkm("Radiant Greninja", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Water"}, "hp": 130.0, "radiant": true})
	radiantB = pkm("Radiant Charizard", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Fire"}, "hp": 160.0, "radiant": true})
	victini  = pkm("Victini ◇", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Fire"}, "hp": 80.0, "prism_star": true})
	ultraBal = pkm("Ultra Ball", map[string]any{"kind": "trainer", "trainer_type": "Item"})
	research = pkm("Professor's Research", map[string]any{"kind": "trainer", "trainer_type": "Supporter"})
	oak      = pkm("Professor's Research (Professor Oak)", map[string]any{"kind": "trainer", "trainer_type": "Supporter"})
	maxRod   = pkm("Max Rod", map[string]any{"kind": "trainer", "ace_spec": true})
	box      = pkm("Secret Box", map[string]any{"kind": "trainer", "ace_spec": true})
	lightE   = pkm("Lightning Energy", map[string]any{"kind": "energy", "energy_kind": "basic"})
	jet      = pkm("Jet Energy", map[string]any{"kind": "energy", "energy_kind": "special"})
)

func pdeck(entries ...domain.CardEntry) *domain.Deck { return &domain.Deck{Cards: entries} }
func e(c domain.Card, q int) domain.CardEntry        { return domain.CardEntry{Card: c, Quantity: q} }

func TestPokemon_EnergiaEspecialTieneLimite(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(lightE, 30), e(jet, 5)), &domain.Format{Code: "standard"}))
	if got["cards.Jet Energy"] != "max=4_copies" || len(got) != 1 {
		t.Errorf("solo la energía básica es ilimitada: %v", got)
	}
}

func TestPokemon_RequierePokemonBasico(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(raichu, 4), e(ultraBal, 4)), nil))
	if got["cards"] != "requires_basic_pokemon" {
		t.Errorf("sin Pokémon Básico: %v", got)
	}
	// Sin etapa (datos incompletos del proveedor) no se rechaza.
	unknown := pkm("Mew", map[string]any{"kind": "pokemon", "types": []any{"Psychic"}, "hp": 60.0})
	if err := (PokemonSpec{}).ValidateDeck(pdeck(e(raichu, 4), e(unknown, 1)), nil); err != nil {
		t.Errorf("etapa desconocida cuenta como posible Básico: %v", err)
	}
}

func TestPokemon_AceSpecYRadiante(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(maxRod, 1), e(box, 1), e(radiantA, 1), e(radiantB, 1)), nil))
	want := map[string]string{
		"cards.Max Rod": "max_one_ace_spec", "cards.Secret Box": "max_one_ace_spec",
		"cards.Radiant Greninja": "max_one_radiant", "cards.Radiant Charizard": "max_one_radiant",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q (%v)", k, got[k], v, got)
		}
	}
	if err := (PokemonSpec{}).ValidateDeck(pdeck(e(pikachu, 4), e(maxRod, 1), e(radiantA, 1)), nil); err != nil {
		t.Errorf("una de cada una es válido: %v", err)
	}
	got = details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(maxRod, 2)), nil))
	if got["cards.Max Rod"] != "max_one_ace_spec" {
		t.Errorf("dos copias de la misma ACE SPEC: %v", got)
	}
}

func TestPokemon_PrismStarUnaCopia(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 1), e(victini, 2)), nil))
	if got["cards.Victini ◇"] != "max=1_copies" {
		t.Errorf("Prism Star admite 1 copia: %v", got)
	}
}

func TestPokemon_PersonajeEntreParentesisCuentaJunto(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 1), e(research, 3), e(oak, 2)), nil))
	if got["cards.Professor's Research"] != "max=4_copies" {
		t.Errorf("Professor's Research cuenta junto con sus variantes: %v", got)
	}
}

func TestPokemon_LegalidadPorFormato(t *testing.T) {
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(sylveon, 2)), &domain.Format{Code: "standard"}))
	if got["cards.Sylveon"] != "not_legal_in_format" || len(got) != 1 {
		t.Errorf("Sylveon (XY) no es legal en Standard: %v", got)
	}
	if err := (PokemonSpec{}).ValidateDeck(pdeck(e(pikachu, 4), e(sylveon, 2)), &domain.Format{Code: "expanded"}); err != nil {
		t.Errorf("Sylveon es legal en Expanded: %v", err)
	}
	// Sin el dato (carta hecha a mano) no se rechaza.
	if err := (PokemonSpec{}).ValidateDeck(pdeck(e(pikachu, 4), e(ultraBal, 4)), &domain.Format{Code: "standard"}); err != nil {
		t.Errorf("sin legal_standard no se rechaza: %v", err)
	}
}

func TestPokemon_ProhibidasEnExpanded(t *testing.T) {
	hex := pkm("Hex Maniac", map[string]any{"kind": "trainer", "trainer_type": "Supporter", "legal_expanded": true})
	hex.SerialSet = "xy7-75" // TCGdex la marca legal, pero está prohibida
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(hex, 1)), &domain.Format{Code: "expanded"}))
	if got["cards.Hex Maniac"] != "banned_in_format" {
		t.Errorf("Hex Maniac está prohibida en Expanded: %v", got)
	}
	// En Standard no hay prohibidas (ahí la frena la legalidad, no la lista).
	if got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(pikachu, 4), e(hex, 1)), &domain.Format{Code: "standard"})); got["cards.Hex Maniac"] == "banned_in_format" {
		t.Errorf("Standard no tiene prohibidas: %v", got)
	}

	annotated := pkm("Hex Maniac", map[string]any{"kind": "trainer", "legal_expanded": true})
	annotated.SerialSet = "xy7-75"
	PokemonSpec{}.Annotate(&annotated)
	if annotated.Attributes["legal_expanded"] != false || annotated.Attributes["banned_expanded"] != true {
		t.Errorf("Annotate marca la prohibida: %v", annotated.Attributes)
	}
}

func TestPokemon_MismoNombreParaContarCopias(t *testing.T) {
	cases := map[string]string{
		"Shaymin EX":                           "Shaymin-EX",
		"Shaymin-EX":                           "Shaymin-EX",
		"Pikachu & Zekrom GX":                  "Pikachu & Zekrom-GX",
		"Pikachu ex":                           "Pikachu ex", // otra mecánica
		"Gengar LV.X":                          "Gengar",
		"Beedrill δ":                           "Beedrill",
		"Professor's Research (Professor Oak)": "Professor's Research",
		"Roseanne’s Research":                  "Roseanne's Research",
	}
	for in, want := range cases {
		if got := pokemonCopyName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}

	shayminXY := pkm("Shaymin EX", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Colorless"}, "hp": 110.0})
	shayminBW := pkm("Shaymin-EX", map[string]any{"kind": "pokemon", "stage": "Basic", "types": []any{"Colorless"}, "hp": 110.0})
	got := details(t, PokemonSpec{}.ValidateDeck(pdeck(e(shayminXY, 3), e(shayminBW, 2)), nil))
	if got["cards.Shaymin-EX"] != "max=4_copies" {
		t.Errorf("las dos grafías cuentan juntas: %v", got)
	}
}

func TestPokemon_VUnionUnSoloGrupo(t *testing.T) {
	piece := func(serial string) domain.Card {
		c := pkm("Mewtwo V-UNION", map[string]any{"kind": "pokemon", "stage": "V-UNION", "types": []any{"Psychic"}, "hp": 310.0})
		c.SerialSet = serial
		return c
	}
	group := pdeck(e(pikachu, 4), e(piece("swshp-SWSH159"), 1), e(piece("swshp-SWSH160"), 1), e(piece("swshp-SWSH161"), 1), e(piece("swshp-SWSH162"), 1))
	if err := (PokemonSpec{}).ValidateDeck(group, nil); err != nil {
		t.Errorf("un grupo completo es válido: %v", err)
	}
	mixed := pdeck(e(pikachu, 4), e(piece("swshp-SWSH159"), 1), e(piece("swshp-SWSH160"), 1), e(piece("swshp-SWSH215"), 1))
	if got := details(t, PokemonSpec{}.ValidateDeck(mixed, nil)); got["cards.Mewtwo V-UNION"] != "v_union_mixed_groups" {
		t.Errorf("piezas de dos grupos: %v", got)
	}
}
