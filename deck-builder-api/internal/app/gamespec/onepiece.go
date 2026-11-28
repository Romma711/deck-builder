package gamespec

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// Spec de One Piece Card Game.
//
// Construcción (Comprehensive Rules v1.2.1, 28/8/2026, 5-1-2): 1 Leader y un
// mazo de 50 cartas de tipo Character, Event o Stage (5-1-2-1), solo de los
// colores del Leader (5-1-2-2; una carta multicolor es de cada uno de sus
// colores, 2-3-5) y hasta 4 copias por número de carta (5-1-2-3). Los textos
// "Under the rules of this game…" reemplazan esas reglas (5-1-2-4). En
// torneos oficiales rige además la lista de prohibidas (onepiece_banned.go).
var _ ports.GameSpec = (*OnePieceSpec)(nil)

type OnePieceSpec struct {
	// Now permite fijar la fecha en los tests (las prohibiciones tienen fecha
	// de vigencia). nil = time.Now.
	Now func() time.Time
}

func (OnePieceSpec) GameCode() string { return "onepiece" }

// En One Piece el líder va aparte de las cartas del mazo.
func (OnePieceSpec) LeaderCountsTowardSize() bool { return false }

var (
	onepieceCardTypes = []string{"Leader", "Character", "Event", "Stage"}
	onepieceColors    = []string{"Red", "Green", "Blue", "Purple", "Black", "Yellow"}
)

const onepieceMaxCopies = 4

// ValidateCard: card_type y colores obligatorios; el Leader necesita vida y el
// poder, si viene, tiene que ser razonable.
func (OnePieceSpec) ValidateCard(card *domain.Card) error {
	c := newErrorCollector()
	requireOneof(c, card.Attributes, "card_type", onepieceCardTypes)

	colors, ok := attrStrings(card.Attributes, "colors")
	switch {
	case !ok || len(colors) == 0:
		c.add("colors", "required")
	default:
		for _, color := range colors {
			if !slices.Contains(onepieceColors, color) {
				c.add("colors", fmt.Sprintf("oneof=%v", onepieceColors))
				break
			}
		}
	}

	cardType, _ := attrString(card.Attributes, "card_type")
	if cardType == "Leader" {
		requireFloatRange(c, card.Attributes, "life", 1, 10)
	}
	if _, has := card.Attributes["power"]; has {
		requireFloatRange(c, card.Attributes, "power", 0, 20000)
	}
	return c.fail()
}

var (
	opUnlimited   = regexp.MustCompile(`(?i)you may have any number of this card in your deck`)
	opMaxCost     = regexp.MustCompile(`(?i)you cannot include cards with a cost of (\d+) or more in your deck`)
	opMaxEventCst = regexp.MustCompile(`(?i)you cannot include Events with a cost of (\d+) or more in your deck`)
	opOnlyType    = regexp.MustCompile(`(?i)you can only include "([^"]+)" type cards in your deck`)
)

// leaderRules: restricciones que impone el texto del Leader (5-1-2-4).
type leaderRules struct {
	maxCost      int    // 0 = sin límite; si no, costo < maxCost
	maxEventCost int    // idem para Events
	onlyType     string // "" = sin restricción
}

func parseLeaderRules(text string) leaderRules {
	var r leaderRules
	if m := opMaxCost.FindStringSubmatch(text); m != nil {
		r.maxCost, _ = strconv.Atoi(m[1])
	}
	if m := opMaxEventCst.FindStringSubmatch(text); m != nil {
		r.maxEventCost, _ = strconv.Atoi(m[1])
	}
	if m := opOnlyType.FindStringSubmatch(text); m != nil {
		r.onlyType = m[1]
	}
	return r
}

// ValidateDeck aplica las reglas de construcción y, en el formato oficial,
// la lista de prohibidas. Los errores van por número de carta.
func (s OnePieceSpec) ValidateDeck(deck *domain.Deck, format *domain.Format) error {
	c := newErrorCollector()

	// Exactamente 1 Leader (5-1-2): One Piece no tiene segundo líder.
	if deck.PartnerCard != nil {
		c.add("partner", "not_allowed_in_game")
	}

	leader := deck.LeaderCard
	var leaderColors []string
	var rules leaderRules
	if leader != nil {
		if kind, _ := attrString(leader.Attributes, "card_type"); kind != "Leader" {
			c.add("leader", "not_a_leader")
		}
		leaderColors, _ = attrStrings(leader.Attributes, "colors")
		text, _ := attrString(leader.Attributes, "text")
		rules = parseLeaderRules(text)
	}

	quantities := map[string]int{}
	order := []string{}
	unlimited := map[string]bool{}
	for i := range deck.Cards {
		card := &deck.Cards[i].Card
		number := card.SerialSet
		if _, seen := quantities[number]; !seen {
			order = append(order, number)
		}
		quantities[number] += deck.Cards[i].Quantity
		text, _ := attrString(card.Attributes, "text")
		if opUnlimited.MatchString(text) {
			unlimited[number] = true
		}

		kind, _ := attrString(card.Attributes, "card_type")
		if kind == "Leader" {
			c.add("cards."+number, "leader_not_allowed_in_deck")
			continue
		}
		if colors, ok := attrStrings(card.Attributes, "colors"); ok && len(leaderColors) > 0 {
			for _, color := range colors {
				if !slices.Contains(leaderColors, color) {
					c.add("cards."+number, "color_not_in_leader")
					break
				}
			}
		}
		cost, hasCost := attrFloat(card.Attributes, "cost")
		switch {
		case rules.maxCost > 0 && hasCost && cost >= float64(rules.maxCost):
			c.add("cards."+number, fmt.Sprintf("leader_max_cost=%d", rules.maxCost))
		case rules.maxEventCost > 0 && kind == "Event" && hasCost && cost >= float64(rules.maxEventCost):
			c.add("cards."+number, fmt.Sprintf("leader_max_event_cost=%d", rules.maxEventCost))
		}
		if rules.onlyType != "" {
			if types, _ := attrString(card.Attributes, "types_text"); !strings.Contains(types, rules.onlyType) {
				c.add("cards."+number, "leader_only_type="+rules.onlyType)
			}
		}
	}

	for _, number := range order {
		if !unlimited[number] && quantities[number] > onepieceMaxCopies {
			c.add("cards."+number, fmt.Sprintf("max=%d_copies", onepieceMaxCopies))
		}
	}

	if format != nil && format.Code == onepieceBannedFormat {
		s.checkBanned(c, deck)
	}
	return c.fail()
}

func (s OnePieceSpec) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// checkBanned marca las cartas prohibidas y los pares prohibidos.
func (s OnePieceSpec) checkBanned(c *errorCollector, deck *domain.Deck) {
	now := s.now()
	present := map[string]string{} // número → clave del error
	if deck.LeaderCard != nil {
		present[deck.LeaderCard.SerialSet] = "leader"
	}
	for i := range deck.Cards {
		number := deck.Cards[i].Card.SerialSet
		if _, ok := present[number]; !ok {
			present[number] = "cards." + number
		}
	}
	for number, key := range present {
		if onepieceBannedAt(number, now) {
			c.add(key, "banned")
		}
	}
	for _, pair := range onepieceBannedPairs {
		if now.Before(pair.from) {
			continue
		}
		keyA, hasA := present[pair.a]
		keyB, hasB := present[pair.b]
		if hasA && hasB {
			c.add(keyA, "banned_pair="+pair.b)
			c.add(keyB, "banned_pair="+pair.a)
		}
	}
}

// Annotate marca las cartas prohibidas y las de copias ilimitadas para el front.
func (s OnePieceSpec) Annotate(card *domain.Card) {
	if card.Attributes == nil {
		return
	}
	now := s.now()
	if onepieceBannedAt(card.SerialSet, now) {
		card.Attributes["banned"] = true
	}
	if others := onepieceBannedWith(card.SerialSet, now); len(others) > 0 {
		card.Attributes["banned_with"] = others
	}
	if text, _ := attrString(card.Attributes, "text"); opUnlimited.MatchString(text) {
		card.Attributes["deck_limit"] = unlimitedCopies
	}
}
