package gamespec

import (
	"fmt"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// Spec de Yu-Gi-Oh! (TCG).
//
// Construcción (Official Rulebook v10, "Things you need to Duel", y
// https://www.yugioh-card.com/en/limited/):
//   - Main Deck de 40 a 60 cartas (lo cubre el tamaño del formato, que cuenta
//     solo el principal); Extra Deck de 0 a 15 y Side Deck de 0 a 15.
//   - El Extra Deck lleva solo monstruos Fusión, Sincronía, Xyz y Link
//     (también sus versiones Péndulo); esos monstruos no van en el Main.
//   - Hasta 3 copias por nombre sumando Main, Extra y Side; la lista
//     Forbidden & Limited baja ese máximo a 0, 1 o 2 (ver yugioh_banlist.go).
var (
	_ ports.GameSpec  = (*YuGiOhSpec)(nil)
	_ ports.ZonedSpec = (*YuGiOhSpec)(nil)
)

type YuGiOhSpec struct{}

func (YuGiOhSpec) GameCode() string { return "yugioh" }

func (YuGiOhSpec) LeaderCountsTowardSize() bool { return false }

// Zones: Main, Extra y Side Deck.
func (YuGiOhSpec) Zones() []string {
	return []string{domain.ZoneMain, domain.ZoneExtra, domain.ZoneSide}
}

var yugiohCardTypes = []string{"Monster", "Spell", "Trap"}

const (
	ygoMaxCopies   = 3
	ygoMaxExtra    = 15
	ygoMaxSide     = 15
	ygoForbidden   = 0
	ygoLimited     = 1
	ygoSemiLimited = 2
	// Formato donde rige la lista Forbidden & Limited del TCG (Advanced).
	ygoBanlistFormat = "standard"
)

// ValidateCard: card_type obligatorio. En los monstruos, ATK y DEF pueden
// faltar ("?" o, en los Link, sin DEF); los Link tienen Link Rating y los
// Péndulo, escala.
func (YuGiOhSpec) ValidateCard(card *domain.Card) error {
	c := newErrorCollector()
	requireOneof(c, card.Attributes, "card_type", yugiohCardTypes)

	cardType, _ := attrString(card.Attributes, "card_type")
	if cardType != "Monster" {
		return c.fail()
	}
	for _, stat := range []string{"atk", "def"} {
		if _, has := card.Attributes[stat]; has {
			requireFloatRange(c, card.Attributes, stat, 0, 99999)
		}
	}
	if kind, _ := attrString(card.Attributes, "monster_kind"); kind == "link" {
		requireFloatRange(c, card.Attributes, "link_rating", 1, 8)
	}
	for _, key := range []string{"level", "rank", "scale"} {
		if _, has := card.Attributes[key]; has {
			requireFloatRange(c, card.Attributes, key, 0, 13)
		}
	}
	return c.fail()
}

// ygoBanKey: nombre como lo publica Konami (mayúsculas, apóstrofo recto).
func ygoBanKey(name string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(name), "’", "'"))
}

// ygoLimit: copias permitidas de una carta en el formato.
func ygoLimit(name string, format *domain.Format) int {
	if format != nil && format.Code == ygoBanlistFormat {
		if limit, listed := ygoBanlist[ygoBanKey(name)]; listed {
			return limit
		}
	}
	return ygoMaxCopies
}

// isExtraDeckMonster: Fusión, Sincronía, Xyz o Link. Con el dato del
// proveedor (extra_deck) o, en cartas hechas a mano, por monster_kind.
func isExtraDeckMonster(card *domain.Card) bool {
	if extra, ok := card.Attributes["extra_deck"].(bool); ok {
		return extra
	}
	kind, _ := attrString(card.Attributes, "monster_kind")
	return kind == "fusion" || kind == "synchro" || kind == "xyz" || kind == "link"
}

// ValidateDeck aplica partes del mazo, copias por nombre y la lista
// Forbidden & Limited.
func (YuGiOhSpec) ValidateDeck(deck *domain.Deck, format *domain.Format) error {
	c := newErrorCollector()

	quantities := map[string]int{}
	order := []string{}
	zoneTotals := map[string]int{}
	for i := range deck.Cards {
		entry := &deck.Cards[i]
		card := &entry.Card
		zone := entry.EntryZone()
		zoneTotals[zone] += entry.Quantity
		if _, seen := quantities[card.Name]; !seen {
			order = append(order, card.Name)
		}
		quantities[card.Name] += entry.Quantity

		switch {
		case zone == domain.ZoneMain && isExtraDeckMonster(card):
			c.add("cards."+card.Name, "extra_deck_monster_in_main")
		case zone == domain.ZoneExtra && !isExtraDeckMonster(card):
			c.add("cards."+card.Name, "not_an_extra_deck_card")
		}
	}

	if zoneTotals[domain.ZoneExtra] > ygoMaxExtra {
		c.add("extra_deck", fmt.Sprintf("max=%d_cards", ygoMaxExtra))
	}
	if zoneTotals[domain.ZoneSide] > ygoMaxSide {
		c.add("side_deck", fmt.Sprintf("max=%d_cards", ygoMaxSide))
	}

	for _, name := range order {
		limit := ygoLimit(name, format)
		switch {
		case limit == ygoForbidden:
			c.add("cards."+name, "forbidden")
		case quantities[name] > limit:
			c.add("cards."+name, fmt.Sprintf("max=%d_copies", limit))
		}
	}
	return c.fail()
}

// Annotate marca el estado en la lista Forbidden & Limited (para el front).
func (YuGiOhSpec) Annotate(card *domain.Card) {
	if card.Attributes == nil {
		return
	}
	if limit, listed := ygoBanlist[ygoBanKey(card.Name)]; listed {
		card.Attributes["ban_tcg"] = map[int]string{
			ygoForbidden: "Forbidden", ygoLimited: "Limited", ygoSemiLimited: "Semi-Limited",
		}[limit]
	}
}
