package gamespec

import (
	"testing"

	"github.com/Romma711/deck-builder/internal/domain"
)

func ygo(name, cardType, kind string) domain.Card {
	attrs := map[string]any{"card_type": cardType}
	if cardType == "Monster" {
		attrs["monster_kind"] = kind
		attrs["extra_deck"] = kind == "fusion" || kind == "synchro" || kind == "xyz" || kind == "link"
	}
	return domain.Card{Name: name, SerialSet: "SET-EN001", Image: "https://x.dev/y.jpg", Attributes: attrs}
}

func ze(c domain.Card, q int, zone string) domain.CardEntry {
	return domain.CardEntry{Card: c, Quantity: q, Zone: zone}
}

var (
	ygoAdvanced = &domain.Format{Code: "standard"}
	ashBlossom  = ygo("Ash Blossom & Joyous Spring", "Monster", "effect")
	dwellerXyz  = ygo("Abyss Dweller", "Monster", "xyz")
	knightmare  = ygo("Knightmare Unicorn", "Monster", "link")
	quickPlay   = ygo("Called by the Grave", "Spell", "")
	trap        = ygo("Infinite Impermanence", "Trap", "")
	maxxC       = ygo(`Maxx "C"`, "Monster", "effect")
	whiteBinder = ygo("Maliss <Q> White Binder", "Monster", "link")
	dormouse    = ygo("Maliss <P> Dormouse", "Monster", "effect")
	ferret      = ygo("Ice Ryzeal", "Monster", "effect")
)

func TestYuGiOh_ExtraDeck(t *testing.T) {
	got := details(t, YuGiOhSpec{}.ValidateDeck(&domain.Deck{Cards: []domain.CardEntry{
		ze(ashBlossom, 3, "main"), ze(knightmare, 1, "main"), ze(trap, 1, "extra"),
	}}, nil))
	if got["cards.Knightmare Unicorn"] != "extra_deck_monster_in_main" || got["cards.Infinite Impermanence"] != "not_an_extra_deck_card" {
		t.Errorf("Link en el Main y trampa en el Extra: %v", got)
	}
	// En el Side puede ir cualquier carta.
	if err := (YuGiOhSpec{}).ValidateDeck(&domain.Deck{Cards: []domain.CardEntry{
		ze(ashBlossom, 2, "main"), ze(knightmare, 1, "extra"), ze(knightmare, 1, "side"), ze(trap, 2, "side"),
	}}, nil); err != nil {
		t.Errorf("mazo válido: %v", err)
	}
}

func TestYuGiOh_TamanosDeExtraYSide(t *testing.T) {
	deck := &domain.Deck{}
	for i := range 16 {
		deck.Cards = append(deck.Cards, ze(ygo(string(rune('A'+i))+" Synchro", "Monster", "synchro"), 1, "extra"))
		deck.Cards = append(deck.Cards, ze(ygo(string(rune('a'+i))+" Trap", "Trap", ""), 1, "side"))
	}
	got := details(t, YuGiOhSpec{}.ValidateDeck(deck, nil))
	if got["extra_deck"] != "max=15_cards" || got["side_deck"] != "max=15_cards" {
		t.Errorf("Extra y Side de 16: %v", got)
	}
}

func TestYuGiOh_TresCopiasSumandoLasTresPartes(t *testing.T) {
	got := details(t, YuGiOhSpec{}.ValidateDeck(&domain.Deck{Cards: []domain.CardEntry{
		ze(ashBlossom, 2, "main"), ze(ashBlossom, 2, "side"),
	}}, nil))
	if got["cards.Ash Blossom & Joyous Spring"] != "max=3_copies" {
		t.Errorf("2 en el Main + 2 en el Side: %v", got)
	}
}

func TestYuGiOh_ForbiddenLimited(t *testing.T) {
	deck := &domain.Deck{Cards: []domain.CardEntry{
		ze(maxxC, 1, "side"),        // prohibida
		ze(quickPlay, 1, "main"),    // Called by the Grave: prohibida
		ze(dwellerXyz, 1, "extra"),  // prohibida
		ze(whiteBinder, 1, "extra"), // prohibida (YGOPRODeck no la marca)
		ze(dormouse, 2, "main"),     // limitada
		ze(ferret, 3, "main"),       // semilimitada
		ze(ashBlossom, 3, "main"),   // sin restricción
	}}
	got := details(t, YuGiOhSpec{}.ValidateDeck(deck, ygoAdvanced))
	want := map[string]string{
		`cards.Maxx "C"`:                "forbidden",
		"cards.Called by the Grave":     "forbidden",
		"cards.Abyss Dweller":           "forbidden",
		"cards.Maliss <Q> White Binder": "forbidden",
		"cards.Maliss <P> Dormouse":     "max=1_copies",
		"cards.Ice Ryzeal":              "max=2_copies",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("errores de más: %v", got)
	}
	// Fuera del formato con banlist, solo el máximo de 3.
	if err := (YuGiOhSpec{}).ValidateDeck(deck, &domain.Format{Code: "casual"}); err != nil {
		t.Errorf("sin la lista: %v", err)
	}
}

func TestYuGiOh_AnnotateBanlist(t *testing.T) {
	c := ygo("Maliss <P> White Rabbit", "Monster", "effect")
	YuGiOhSpec{}.Annotate(&c)
	if c.Attributes["ban_tcg"] != "Limited" {
		t.Errorf("White Rabbit es limitada: %v", c.Attributes)
	}
}
