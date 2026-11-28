package gamespec

import (
	"errors"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
)

func card(attrs map[string]any) *domain.Card {
	return &domain.Card{
		Name: "Carta", SerialSet: "SET-1", Image: "https://x.dev/c.png",
		Attributes: attrs,
	}
}

func TestRegistry_DuplicadoYVacio(t *testing.T) {
	if _, err := NewRegistry(MTGSpec{}, MTGSpec{}); err == nil {
		t.Error("un spec duplicado debió fallar")
	}
	if _, err := NewRegistry(); err != nil {
		t.Errorf("un registry vacío es válido para arrancar: %v", err)
	}

	r, err := NewRegistry(MTGSpec{}, PokemonSpec{}, YuGiOhSpec{}, OnePieceSpec{})
	if err != nil {
		t.Fatalf("NewRegistry falló: %v", err)
	}
	for _, code := range []string{"mtg", "pokemon", "yugioh", "onepiece"} {
		if _, ok := r.Spec(code); !ok {
			t.Errorf("falta el spec para %q", code)
		}
	}
	if _, ok := r.Spec("lorcana"); ok {
		t.Error("lorcana no debería tener spec")
	}
}

func TestMTG_ValidateCard(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		ok    bool
	}{
		{"válida", map[string]any{"colors": []any{"Blue"}, "mana_value": 3.0, "type": "Creature"}, true},
		{"mana_value fuera de rango", map[string]any{"colors": []any{"Blue"}, "mana_value": 21.0, "type": "Land"}, false},
		{"type inválido", map[string]any{"colors": []any{"Blue"}, "mana_value": 1.0, "type": "Tribal"}, false},
		{"color inválido", map[string]any{"colors": []any{"Rainbow"}, "mana_value": 1.0, "type": "Instant"}, false},
		{"sin colors", map[string]any{"mana_value": 1.0, "type": "Instant"}, false},
		{"faltan atributos", map[string]any{}, false},
		{"mana_value no numérico", map[string]any{"colors": []any{"Red"}, "mana_value": "tres", "type": "Sorcery"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := MTGSpec{}.ValidateCard(card(tc.attrs))
			if tc.ok && err != nil {
				t.Errorf("esperaba OK, obtuve %v", err)
			}
			if !tc.ok {
				var ve *domain.ValidationError
				if !errors.As(err, &ve) {
					t.Errorf("esperaba *domain.ValidationError, obtuve %v", err)
				}
			}
		})
	}
}

func TestMTG_ValidateDeck_Copias(t *testing.T) {
	spec := MTGSpec{}
	format := &domain.Format{Code: "standard"}

	okDeck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Forest"}, Quantity: 20}, // básica exenta
		{Card: domain.Card{Name: "Sol Ring"}, Quantity: 4},
	}}
	if err := spec.ValidateDeck(okDeck, format); err != nil {
		t.Errorf("deck válido rechazado: %v", err)
	}

	badDeck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Sol Ring"}, Quantity: 5},
	}}
	err := spec.ValidateDeck(badDeck, format)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("esperaba *domain.ValidationError, obtuve %v", err)
	}
	if ve.Details["cards.Sol Ring"] == "" {
		t.Errorf("detalles = %v, esperaba cards.Sol Ring", ve.Details)
	}
}

func TestMTG_ValidateDeck_Singleton(t *testing.T) {
	spec := MTGSpec{}
	format := &domain.Format{Code: "commander"}

	okDeck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Forest"}, Quantity: 30}, // básica exenta
		{Card: domain.Card{Name: "Sol Ring"}, Quantity: 1},
	}}
	if err := spec.ValidateDeck(okDeck, format); err != nil {
		t.Errorf("deck válido rechazado: %v", err)
	}

	badDeck := &domain.Deck{Cards: []domain.CardEntry{{Card: domain.Card{Name: "Sol Ring"}, Quantity: 2}}}
	var ve *domain.ValidationError
	if err := spec.ValidateDeck(badDeck, format); !errors.As(err, &ve) || ve.Details["cards.Sol Ring"] != "max=1_copies" {
		t.Errorf("esperaba max=1_copies, obtuve %v", err)
	}
}

func TestOnePiece_ValidateDeck_CopiasPorNumeroDeCarta(t *testing.T) {
	spec := OnePieceSpec{}
	format := &domain.Format{Code: "standard"}

	// Mismo nombre, distinto número: son cartas diferentes.
	okDeck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Luffy", SerialSet: "OP01-003"}, Quantity: 4},
		{Card: domain.Card{Name: "Luffy", SerialSet: "OP05-119"}, Quantity: 4},
	}}
	if err := spec.ValidateDeck(okDeck, format); err != nil {
		t.Errorf("deck válido rechazado: %v", err)
	}

	badDeck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Luffy", SerialSet: "OP01-003"}, Quantity: 5},
	}}
	var ve *domain.ValidationError
	if err := spec.ValidateDeck(badDeck, format); !errors.As(err, &ve) || ve.Details["cards.OP01-003"] != "max=4_copies" {
		t.Errorf("esperaba max=4_copies, obtuve %v", err)
	}
}

func TestPokemon_ValidateCard(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		ok    bool
	}{
		{"pokémon válida", map[string]any{"kind": "pokemon", "hp": 120.0, "types": []any{"Lightning"}}, true},
		{"fairy (XY)", map[string]any{"kind": "pokemon", "hp": 90.0, "types": []any{"Fairy"}}, true},
		{"dos tipos", map[string]any{"kind": "pokemon", "hp": 70.0, "types": []any{"Water", "Grass"}}, true},
		{"hp alto, sin tope", map[string]any{"kind": "pokemon", "hp": 380.0, "types": []any{"Water"}}, true},
		{"trainer sin hp", map[string]any{"kind": "trainer"}, true},
		{"energy sin hp", map[string]any{"kind": "energy", "energy_kind": "basic"}, true},
		{"hp cero", map[string]any{"kind": "pokemon", "hp": 0.0, "types": []any{"Water"}}, false},
		{"tres tipos", map[string]any{"kind": "pokemon", "hp": 60.0, "types": []any{"Water", "Grass", "Fire"}}, false},
		{"tipo inválido", map[string]any{"kind": "pokemon", "hp": 60.0, "types": []any{"Rayo"}}, false},
		{"kind inválido", map[string]any{"kind": "amuleto"}, false},
		{"pokemon sin tipos", map[string]any{"kind": "pokemon", "hp": 60.0}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := PokemonSpec{}.ValidateCard(card(tc.attrs))
			if tc.ok && err != nil {
				t.Errorf("esperaba OK, obtuve %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("esperaba error, obtuve OK")
			}
		})
	}
}

func TestPokemon_EnergiasExentasDeLimite(t *testing.T) {
	spec := PokemonSpec{}
	format := &domain.Format{Code: "standard"}

	deck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Pikachu", Attributes: map[string]any{"kind": "pokemon", "stage": "Basic"}}, Quantity: 4},
		{Card: domain.Card{Name: "Lightning Energy", Attributes: map[string]any{"kind": "energy"}}, Quantity: 20},
	}}
	if err := spec.ValidateDeck(deck, format); err != nil {
		t.Errorf("deck válido rechazado: %v", err)
	}

	deck.Cards[0].Quantity = 5
	if err := spec.ValidateDeck(deck, format); err == nil {
		t.Error("5 pikachus debieron fallar")
	}
}

func TestYuGiOh_ValidateCard(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		ok    bool
	}{
		{"monstruo válido", map[string]any{"card_type": "Monster", "atk": 3000.0, "def": 2500.0}, true},
		{"hechizo válido", map[string]any{"card_type": "Spell"}, true},
		// ATK "?" (YGOPRODeck manda -1): el proveedor no guarda atk y marca atk_unknown.
		{"monstruo con ATK ?", map[string]any{"card_type": "Monster", "atk_unknown": true, "def": 100.0}, true},
		{"link sin DEF", map[string]any{"card_type": "Monster", "monster_kind": "link", "atk": 2800.0, "link_rating": 4.0}, true},
		{"link sin link_rating", map[string]any{"card_type": "Monster", "monster_kind": "link", "atk": 2800.0}, false},
		{"xyz con rank", map[string]any{"card_type": "Monster", "monster_kind": "xyz", "atk": 1700.0, "def": 1400.0, "rank": 4.0}, true},
		{"péndulo escala 13", map[string]any{"card_type": "Monster", "pendulum": true, "atk": 0.0, "def": 0.0, "scale": 13.0}, true},
		{"escala 14", map[string]any{"card_type": "Monster", "pendulum": true, "scale": 14.0}, false},
		{"card_type inválido", map[string]any{"card_type": "Trap Card"}, false},
		{"atk negativo", map[string]any{"card_type": "Monster", "atk": -1.0, "def": 0.0}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := YuGiOhSpec{}.ValidateCard(card(tc.attrs))
			if tc.ok && err != nil {
				t.Errorf("esperaba OK, obtuve %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("esperaba error, obtuve OK")
			}
		})
	}
}

func TestYuGiOh_TresCopiasMax(t *testing.T) {
	spec := YuGiOhSpec{}
	format := &domain.Format{Code: "master"}

	deck := &domain.Deck{Cards: []domain.CardEntry{
		{Card: domain.Card{Name: "Blue-Eyes White Dragon", Attributes: map[string]any{"card_type": "Monster", "monster_kind": "normal"}}, Quantity: 3},
	}}
	if err := spec.ValidateDeck(deck, format); err != nil {
		t.Errorf("deck válido rechazado: %v", err)
	}
	deck.Cards[0].Quantity = 4
	if err := spec.ValidateDeck(deck, format); err == nil {
		t.Error("4 copias debieron fallar")
	}
}

func TestOnePiece_ValidateCard(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		ok    bool
	}{
		{"líder válido", map[string]any{"card_type": "Leader", "life": 5.0, "colors": []any{"Red"}}, true},
		{"líder de dos colores", map[string]any{"card_type": "Leader", "life": 4.0, "colors": []any{"Green", "Red"}}, true},
		{"personaje válido", map[string]any{"card_type": "Character", "power": 5000.0, "colors": []any{"Blue"}}, true},
		{"personaje de 13000", map[string]any{"card_type": "Character", "power": 13000.0, "colors": []any{"Red"}}, true},
		{"personaje sin power", map[string]any{"card_type": "Character", "colors": []any{"Red"}}, true},
		{"evento sin power", map[string]any{"card_type": "Event", "colors": []any{"Red"}}, true},
		{"líder sin life", map[string]any{"card_type": "Leader", "colors": []any{"Red"}}, false},
		{"líder con vida 5000 (error del proveedor)", map[string]any{"card_type": "Leader", "life": 5000.0, "colors": []any{"Blue"}}, false},
		{"sin colores", map[string]any{"card_type": "Event"}, false},
		{"color inválido (Character)", map[string]any{"card_type": "Event", "colors": []any{"Character"}}, false},
		{"card_type inválido", map[string]any{"card_type": "Ship", "colors": []any{"Red"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := OnePieceSpec{}.ValidateCard(card(tc.attrs))
			if tc.ok && err != nil {
				t.Errorf("esperaba OK, obtuve %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("esperaba error, obtuve OK")
			}
		})
	}
}

func TestOnePiece_LiderDebeSerTipoLeader(t *testing.T) {
	spec := OnePieceSpec{}
	format := &domain.Format{Code: "standard", RequiresLeader: true}

	deck := &domain.Deck{LeaderCard: card(map[string]any{"card_type": "Character", "power": 1000.0, "colors": []any{"Red"}})}
	err := spec.ValidateDeck(deck, format)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("esperaba *domain.ValidationError, obtuve %v", err)
	}
	if ve.Details["leader"] != "not_a_leader" {
		t.Errorf("detalles = %v, esperaba leader: not_a_leader", ve.Details)
	}

	deck.LeaderCard = card(map[string]any{"card_type": "Leader", "life": 5.0, "colors": []any{"Red"}})
	if err := spec.ValidateDeck(deck, format); err != nil {
		t.Errorf("líder válido rechazado: %v", err)
	}
}

func TestMTG_ValidateCard_Batalla(t *testing.T) {
	battle := &domain.Card{Name: "Invasion of Zendikar", Attributes: map[string]any{
		"type": "Battle", "colors": []string{"Green"}, "mana_value": 4.0,
	}}
	if err := (MTGSpec{}).ValidateCard(battle); err != nil {
		t.Errorf("una Batalla es un tipo legal: %v", err)
	}
}
