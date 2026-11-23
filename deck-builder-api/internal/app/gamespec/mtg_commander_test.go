package gamespec

import (
	"errors"
	"strings"
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
)

// mtg arma una carta con los atributos que guarda el proveedor Scryfall.
func mtg(name, typeLine, oracle string, identity ...string) *domain.Card {
	left, right, _ := strings.Cut(typeLine, " — ")
	super, types := []string{}, []string{}
	for _, word := range strings.Fields(left) {
		if word == "Legendary" || word == "Basic" || word == "Snow" {
			super = append(super, word)
		} else {
			types = append(types, word)
		}
	}
	colors := identity
	if len(colors) == 0 {
		colors = []string{"Colorless"}
	}
	attrs := map[string]any{
		"type": types[0], "type_line": typeLine, "supertypes": super, "types": types,
		"subtypes": strings.Fields(right), "mana_value": float64(3), "colors": colors,
		"color_identity": append([]string{}, identity...), "oracle_text": oracle,
	}
	return &domain.Card{Name: name, SerialSet: "SET-1", Image: "https://x.dev/c.png", Attributes: attrs}
}

func withPower(c *domain.Card) *domain.Card {
	c.Attributes["power"], c.Attributes["toughness"] = "3", "3"
	return c
}

var (
	atraxa  = withPower(mtg("Atraxa, Praetors' Voice", "Legendary Creature — Phyrexian Angel Horror", "Flying, vigilance, deathtouch, lifelink", "White", "Blue", "Black", "Green"))
	grist   = mtg("Grist, the Hunger Tide", "Legendary Planeswalker — Grist", "As long as Grist isn't on the battlefield, it's a 1/1 Insect creature in addition to its other types.", "Black", "Green")
	teferi  = mtg("Teferi, Hero of Dominaria", "Legendary Planeswalker — Teferi", "+1: Draw a card.", "White", "Blue")
	unlucky = mtg("The Unluckiest Planeswalker", "Legendary Planeswalker — Unlucky", "Rulebreaker — A deck with this commander can have Aura cards of any color identity and any basic land cards.\nThe Unluckiest Planeswalker can be your commander.", "Red")
	copter  = withPower(mtg("Parhelion II", "Legendary Artifact — Vehicle", "Flying, vigilance\nCrew 4"))
	ship    = withPower(mtg("Hearthhull, the Worldseed", "Legendary Artifact — Spacecraft", "Station"))
	station = mtg("Sunstar Lightsmith Station", "Legendary Artifact — Spacecraft", "Station") // sin fuerza/resistencia
	ring    = mtg("The One Ring", "Legendary Artifact", "Indestructible")

	thrasios = withPower(mtg("Thrasios, Triton Hero", "Legendary Creature — Merfolk Wizard", "{4}: Scry 1.\nPartner (You can have two commanders if both have partner.)", "Green", "Blue"))
	tymna    = withPower(mtg("Tymna the Weaver", "Legendary Creature — Human Cleric", "Lifelink\nPartner (You can have two commanders if both have partner.)", "White", "Black"))
	pir      = withPower(mtg("Pir, Imaginative Rascal", "Legendary Creature — Human", "Partner with Toothy, Imaginary Friend (When this creature enters, target player may put Toothy into their hand from their library, then shuffle.)", "Green"))
	toothy   = withPower(mtg("Toothy, Imaginary Friend", "Legendary Creature — Illusion", "Partner with Pir, Imaginative Rascal (When this creature enters, target player may put Pir into their hand from their library, then shuffle.)", "Blue"))
	will     = withPower(mtg("Will the Wise", "Legendary Creature — Human Wizard", "Partner—Friends forever (You can have two commanders if both have this ability.)", "Black"))
	dustin   = withPower(mtg("Dustin, Gadget Genius", "Legendary Creature — Human", "Partner—Friends forever (You can have two commanders if both have this ability.)", "Blue"))
	cloud    = withPower(mtg("Cloud Strife", "Legendary Creature — Human Soldier", "Partner—Character select (You can have two commanders if both have this ability.)", "Red"))
	wilson   = withPower(mtg("Wilson, Refined Grizzly", "Legendary Creature — Bear Warrior", "Reach, vigilance, trample\nChoose a Background (You can have a Background as a second commander.)", "Green"))
	sage     = mtg("Candlekeep Sage", "Legendary Enchantment — Background", "Commander creatures you own have \"When this creature enters, draw a card.\"", "Blue")
	rose     = withPower(mtg("Rose Tyler", "Legendary Creature — Human", "Doctor's companion (You can have two commanders if the other is the Doctor.)", "White"))
	doctor   = withPower(mtg("The Tenth Doctor", "Legendary Creature — Time Lord Doctor", "Allons-y!", "Red", "Blue"))

	forest   = mtg("Forest", "Basic Land — Forest", "", "Green")
	island   = mtg("Island", "Basic Land — Island", "", "Blue")
	snowy    = mtg("Snow-Covered Forest", "Basic Snow Land — Forest", "", "Green")
	wastes   = mtg("Wastes", "Basic Land", "{T}: Add {C}.")
	bolt     = mtg("Lightning Bolt", "Instant", "Lightning Bolt deals 3 damage to any target.", "Red")
	solRing  = mtg("Sol Ring", "Artifact", "{T}: Add {C}{C}.")
	rats     = withPower(mtg("Relentless Rats", "Creature — Rat", "A deck can have any number of cards named Relentless Rats.", "Black"))
	dwarves  = withPower(mtg("Seven Dwarves", "Creature — Dwarf", "A deck can have up to seven cards named Seven Dwarves.", "Red"))
	aura     = mtg("Rancor", "Enchantment — Aura", "Enchant creature", "Green")
	cultivat = mtg("Cultivate", "Sorcery", "Search your library for up to two basic land cards.", "Green")
)

var (
	commanderFmt = &domain.Format{Code: "commander"}
	brawlFmt     = &domain.Format{Code: "brawl"}
)

func cmdDeck(leader, partner *domain.Card, cards ...*domain.Card) *domain.Deck {
	deck := &domain.Deck{LeaderCard: leader, PartnerCard: partner}
	for _, c := range cards {
		deck.Cards = append(deck.Cards, domain.CardEntry{Card: *c, Quantity: 1})
	}
	return deck
}

func details(t *testing.T, err error) map[string]string {
	t.Helper()
	if err == nil {
		return map[string]string{}
	}
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("se esperaba ValidationError, vino %v", err)
	}
	return ve.Details
}

func TestMTG_ElegibilidadDeComandante(t *testing.T) {
	cases := []struct {
		card             *domain.Card
		commander, brawl bool
	}{
		{atraxa, true, true},
		{grist, true, true},     // criatura fuera del campo
		{teferi, false, true},   // planeswalker: solo en Brawl
		{unlucky, true, true},   // "can be your commander"
		{copter, true, true},    // Vehicle legendario
		{ship, true, true},      // Spacecraft con fuerza/resistencia
		{station, false, false}, // Spacecraft sin fuerza/resistencia
		{ring, false, false},    // otro artefacto legendario
		{sage, false, false},    // Background solo: necesita "Choose a Background"
		{bolt, false, false},
		{rats, false, false}, // criatura no legendaria
	}
	for _, tc := range cases {
		v := viewMTG(tc.card)
		if got := v.canBeCommander(false); got != tc.commander {
			t.Errorf("%s en Commander: got %v, want %v", tc.card.Name, got, tc.commander)
		}
		if got := v.canBeCommander(true); got != tc.brawl {
			t.Errorf("%s en Brawl: got %v, want %v", tc.card.Name, got, tc.brawl)
		}
	}
}

func TestMTG_ComandanteNoElegible(t *testing.T) {
	got := details(t, MTGSpec{}.ValidateDeck(cmdDeck(teferi, nil, island), commanderFmt))
	if got["leader"] != "not_commander_eligible" {
		t.Errorf("Teferi no puede ser comandante en Commander: %v", got)
	}
	if err := (MTGSpec{}).ValidateDeck(cmdDeck(teferi, nil, island), brawlFmt); err != nil {
		t.Errorf("Teferi sí puede ser comandante en Brawl: %v", err)
	}
}

func TestMTG_Partners(t *testing.T) {
	cases := []struct {
		name            string
		leader, partner *domain.Card
		want            string // "" = válido
	}{
		{"partner + partner", thrasios, tymna, ""},
		{"partner with recíproco", pir, toothy, ""},
		{"partner with con otra carta", pir, thrasios, "invalid_pair"},
		{"friends forever", will, dustin, ""},
		{"variantes distintas no se combinan", will, cloud, "invalid_pair"},
		{"partner con partner—texto", thrasios, will, "invalid_pair"},
		{"choose a background", wilson, sage, ""},
		{"background primero", sage, wilson, ""},
		{"doctor's companion", rose, doctor, ""},
		{"companion sin doctor", rose, atraxa, "invalid_pair"},
		{"sin habilidad", atraxa, tymna, "invalid_pair"},
		{"partner no elegible", thrasios, ring, "not_commander_eligible"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := details(t, MTGSpec{}.ValidateDeck(cmdDeck(tc.leader, tc.partner), commanderFmt))
			if got["partner"] != tc.want {
				t.Errorf("partner: got %q, want %q (%v)", got["partner"], tc.want, got)
			}
			if _, bad := got["leader"]; bad {
				t.Errorf("el líder no debería fallar: %v", got)
			}
		})
	}
}

func TestMTG_IdentidadDeColor(t *testing.T) {
	// Thrasios (UG) + Tymna (WB): identidad combinada WUBG, sin rojo.
	got := details(t, MTGSpec{}.ValidateDeck(cmdDeck(thrasios, tymna, forest, island, solRing, bolt, aura, wastes), commanderFmt))
	if got["cards.Lightning Bolt"] != "outside_color_identity" {
		t.Errorf("Lightning Bolt está fuera de la identidad: %v", got)
	}
	if len(got) != 1 {
		t.Errorf("solo Lightning Bolt debería fallar: %v", got)
	}

	// Comandante incoloro: solo cartas incoloras (las básicas también cuentan).
	got = details(t, MTGSpec{}.ValidateDeck(cmdDeck(copter, nil, solRing, wastes, forest), commanderFmt))
	if got["cards.Forest"] != "outside_color_identity" || len(got) != 1 {
		t.Errorf("Forest no entra con un comandante incoloro: %v", got)
	}
}

func TestMTG_Rulebreaker_NoValidaIdentidad(t *testing.T) {
	if err := (MTGSpec{}).ValidateDeck(cmdDeck(unlucky, nil, aura, island), commanderFmt); err != nil {
		t.Errorf("con Rulebreaker no se valida la identidad: %v", err)
	}
}

func TestMTG_BrawlIncoloro_BasicasDeUnTipo(t *testing.T) {
	deck := cmdDeck(copter, nil, solRing)
	deck.Cards = append(deck.Cards,
		domain.CardEntry{Card: *forest, Quantity: 20},
		domain.CardEntry{Card: *snowy, Quantity: 2},
	)
	if err := (MTGSpec{}).ValidateDeck(deck, brawlFmt); err != nil {
		t.Errorf("Brawl incoloro admite básicas de un tipo: %v", err)
	}

	deck.Cards = append(deck.Cards, domain.CardEntry{Card: *island, Quantity: 3})
	got := details(t, MTGSpec{}.ValidateDeck(deck, brawlFmt))
	if got["cards.Island"] != "brawl_one_basic_type" || len(got) != 1 {
		t.Errorf("solo un tipo de básica (gana Forest, el de más copias): %v", got)
	}

	// En Commander la excepción no existe.
	got = details(t, MTGSpec{}.ValidateDeck(cmdDeck(copter, nil, forest), commanderFmt))
	if got["cards.Forest"] != "outside_color_identity" {
		t.Errorf("en Commander el Forest no entra con un comandante incoloro: %v", got)
	}
}

func TestMTG_ComandanteRepetido(t *testing.T) {
	got := details(t, MTGSpec{}.ValidateDeck(cmdDeck(atraxa, nil, atraxa), commanderFmt))
	if got["cards.Atraxa, Praetors' Voice"] != "is_commander" {
		t.Errorf("el comandante no puede repetirse entre las 99: %v", got)
	}
}

func TestMTG_CopiasPorTextoDeLaCarta(t *testing.T) {
	kenrith := withPower(mtg("Kenrith, the Returned King", "Legendary Creature — Human Noble", "", "White", "Blue", "Black", "Red", "Green"))
	deck := &domain.Deck{LeaderCard: kenrith, Cards: []domain.CardEntry{
		{Card: *rats, Quantity: 30},
		{Card: *dwarves, Quantity: 7},
		{Card: *snowy, Quantity: 5}, // básica nevada: exenta
		{Card: *cultivat, Quantity: 2},
	}}
	got := details(t, MTGSpec{}.ValidateDeck(deck, commanderFmt))
	if got["cards.Cultivate"] != "max=1_copies" || len(got) != 1 {
		t.Errorf("solo Cultivate supera su límite: %v", got)
	}

	deck.Cards[1].Quantity = 8
	got = details(t, MTGSpec{}.ValidateDeck(deck, commanderFmt))
	if got["cards.Seven Dwarves"] != "max=7_copies" {
		t.Errorf("Seven Dwarves admite hasta 7: %v", got)
	}

	// En un formato de 60 cartas, una carta con "only one" se limita a 1.
	once := mtg("Once More with Feeling", "Sorcery", "A deck can have only one card named Once More with Feeling.", "White")
	modern := &domain.Deck{Cards: []domain.CardEntry{{Card: *once, Quantity: 2}}}
	got = details(t, MTGSpec{}.ValidateDeck(modern, &domain.Format{Code: "vintage"}))
	if got["cards.Once More with Feeling"] != "max=1_copies" {
		t.Errorf("Once More with Feeling admite 1: %v", got)
	}
}

func TestMTG_Annotate(t *testing.T) {
	cases := []struct {
		card             *domain.Card
		commander, brawl bool
		partner          []string
	}{
		{teferi, false, true, nil},
		{pir, true, true, []string{"partner with Toothy, Imaginary Friend"}},
		{will, true, true, []string{"partner—friends forever"}},
		{sage, false, false, []string{"background"}},
		{doctor, true, true, []string{"doctor"}},
	}
	for _, tc := range cases {
		c := *tc.card
		c.Attributes = map[string]any{}
		for k, v := range tc.card.Attributes {
			c.Attributes[k] = v
		}
		MTGSpec{}.Annotate(&c)
		if c.Attributes[attrCanBeCommander] != tc.commander || c.Attributes[attrCanBeBrawlCommander] != tc.brawl {
			t.Errorf("%s: elegibilidad %v/%v", c.Name, c.Attributes[attrCanBeCommander], c.Attributes[attrCanBeBrawlCommander])
		}
		got, _ := c.Attributes[attrPartner].([]string)
		if strings.Join(got, "|") != strings.Join(tc.partner, "|") {
			t.Errorf("%s: partner %v, want %v", c.Name, got, tc.partner)
		}
	}

	limited := *rats
	limited.Attributes = map[string]any{}
	for k, v := range rats.Attributes {
		limited.Attributes[k] = v
	}
	MTGSpec{}.Annotate(&limited)
	if limited.Attributes[attrDeckLimit] != unlimitedCopies {
		t.Errorf("Relentless Rats: deck_limit %v", limited.Attributes[attrDeckLimit])
	}
}

func TestMTG_CartaHechaAMano_SinDatosNoSeRechaza(t *testing.T) {
	manual := card(map[string]any{"mana_value": float64(3), "type": "Creature", "colors": []string{"Red"}})
	if err := (MTGSpec{}).ValidateDeck(cmdDeck(manual, nil, solRing), commanderFmt); err != nil {
		t.Errorf("sin type_line no se puede decidir la elegibilidad: %v", err)
	}
}
