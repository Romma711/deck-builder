package gamespec

import (
	"fmt"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// Spec de Magic: The Gathering.
var _ ports.GameSpec = (*MTGSpec)(nil)

type MTGSpec struct{}

func (MTGSpec) GameCode() string { return "mtg" }

// En Commander el comandante es parte de las 100 cartas.
func (MTGSpec) LeaderCountsTowardSize() bool { return true }

var (
	mtgColors = []string{"White", "Blue", "Black", "Red", "Green", "Colorless"}
	mtgTypes  = []string{"Creature", "Instant", "Sorcery", "Artifact", "Enchantment", "Land", "Planeswalker", "Battle"}
	// Básicas exentas del límite de 4 copias.
	mtgBasicLands = map[string]bool{
		"Plains": true, "Island": true, "Swamp": true,
		"Mountain": true, "Forest": true, "Wastes": true,
	}
	// Formatos singleton: una sola copia por carta (básicas exentas).
	mtgSingletonFormats = map[string]bool{"commander": true, "brawl": true}
)

// ValidateCard: mana_value [0,20], type en la lista MTG, colors subconjunto.
func (MTGSpec) ValidateCard(card *domain.Card) error {
	c := newErrorCollector()
	requireFloatRange(c, card.Attributes, "mana_value", 0, 20)
	requireOneof(c, card.Attributes, "type", mtgTypes)

	colors, ok := attrStrings(card.Attributes, "colors")
	if !ok || len(colors) == 0 {
		c.add("colors", "required")
	} else {
		for _, color := range colors {
			valid := false
			for _, allowed := range mtgColors {
				if color == allowed {
					valid = true
					break
				}
			}
			if !valid {
				c.add("colors", fmt.Sprintf("oneof=%v", mtgColors))
				break
			}
		}
	}
	return c.fail()
}

// Annotate agrega las marcas de Commander/Brawl (elegibilidad, partner,
// copias permitidas) que usa el front. Se recalculan al validar.
func (MTGSpec) Annotate(card *domain.Card) { annotateMTG(card) }

// ValidateDeck: máximo 4 copias por nombre, 1 en formatos singleton (básicas
// exentas, y las cartas que permiten más copias por su texto). En Commander y
// Brawl, además: comandante elegible, partner válido, identidad de color y el
// comandante cuenta como una copia más.
func (MTGSpec) ValidateDeck(deck *domain.Deck, format *domain.Format) error {
	limit := 4
	if format != nil && mtgSingletonFormats[format.Code] {
		limit = 1
	}

	type copies struct {
		card mtgCard
		qty  int
	}
	quantities := map[string]*copies{}
	order := []string{}
	count := func(card *domain.Card, qty int) {
		if existing, ok := quantities[card.Name]; ok {
			existing.qty += qty
			return
		}
		quantities[card.Name] = &copies{card: viewMTG(card), qty: qty}
		order = append(order, card.Name)
	}
	for i := range deck.Cards {
		count(&deck.Cards[i].Card, deck.Cards[i].Quantity)
	}

	c := newErrorCollector()
	commanderFormat := format != nil && (format.Code == "commander" || format.Code == "brawl")
	if commanderFormat {
		// El comandante no puede repetirse entre las otras 99 (CR 903.5b).
		for _, commander := range []*domain.Card{deck.LeaderCard, deck.PartnerCard} {
			if commander != nil {
				if entry, ok := quantities[commander.Name]; ok && !entry.card.isBasic() && entry.card.deckLimit() == 0 {
					c.add("cards."+commander.Name, "is_commander")
				}
			}
		}
		validateCommander(c, deck, format.Code == "brawl")
	}

	for _, name := range order {
		entry := quantities[name]
		if entry.card.isBasic() {
			continue
		}
		max := limit
		if own := entry.card.deckLimit(); own == unlimitedCopies {
			continue
		} else if own > 0 {
			max = own
		}
		if entry.qty > max {
			c.add("cards."+name, fmt.Sprintf("max=%d_copies", max))
		}
	}
	return c.fail()
}
