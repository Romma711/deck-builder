package gamespec

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
)

// Reglas de Commander y Brawl (Comprehensive Rules 903 y 702.124, vigentes
// desde el 6 de noviembre de 2026).
//
// Todo se calcula a partir de los atributos de la carta (type_line,
// supertipos, tipos, subtipos, fuerza, oracle_text, color_identity). Las
// marcas que agrega Annotate son solo para el front: al validar un mazo se
// recalculan, nunca se confía en ellas.

// Atributos que agrega MTGSpec.Annotate.
const (
	attrCanBeCommander      = "can_be_commander"
	attrCanBeBrawlCommander = "can_be_brawl_commander"
	attrPartner             = "partner"
	attrDeckLimit           = "deck_limit"
)

// Valores de attrPartner. Además de estos, "partner—<texto>" y
// "partner with <nombre>" (CR 702.124i y 702.124j).
const (
	partnerPlain     = "partner"
	partnerChooser   = "choose a background"
	partnerBack      = "background"
	partnerCompanion = "doctor's companion"
	partnerDoctor    = "doctor"
	partnerTextPref  = "partner—"
	partnerWithPref  = "partner with "
)

// unlimitedCopies en deck_limit: "A deck can have any number of cards named…".
const unlimitedCopies = -1

var (
	reminderText = regexp.MustCompile(`\([^)]*\)`)
	// Grist, the Hunger Tide: "As long as Grist isn't on the battlefield, it's
	// a 1/1 Insect creature…": fuera del campo es una carta de criatura.
	creatureOffBattlefield = regexp.MustCompile(`(?i)isn't on the battlefield, it's an? [^.]*\bcreature\b`)
	anyNumberOfCopies      = regexp.MustCompile(`(?i)a deck can have any number of cards named`)
	onlyOneCopy            = regexp.MustCompile(`(?i)a deck can have only one card named`)
	upToCopies             = regexp.MustCompile(`(?i)a deck can have up to (\w+) cards named`)
	numberWords            = map[string]int{
		"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
		"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12,
	}
)

// mtgCard es una vista de los atributos de una carta de Magic.
type mtgCard struct {
	name       string
	typeLine   string
	supertypes []string
	types      []string
	subtypes   []string
	hasPower   bool
	oracle     string // solo la cara frontal, sin texto recordatorio
	identity   []string
	known      bool // false: carta hecha a mano sin type_line (no se puede evaluar)
}

func viewMTG(card *domain.Card) mtgCard {
	attrs := card.Attributes
	v := mtgCard{name: card.Name}
	v.typeLine, v.known = attrString(attrs, "type_line")
	v.known = v.known && v.typeLine != ""
	v.supertypes, _ = attrStrings(attrs, "supertypes")
	v.types, _ = attrStrings(attrs, "types")
	v.subtypes, _ = attrStrings(attrs, "subtypes")
	_, v.hasPower = attrString(attrs, "power")

	oracle, _ := attrString(attrs, "oracle_text")
	front, _, _ := strings.Cut(oracle, "\n//\n")
	v.oracle = reminderText.ReplaceAllString(front, "")

	if identity, ok := attrStrings(attrs, "color_identity"); ok {
		v.identity = identity
	} else if colors, ok := attrStrings(attrs, "colors"); ok {
		// Carta hecha a mano: la identidad más cercana son sus colores.
		v.identity = slices.DeleteFunc(slices.Clone(colors), func(c string) bool { return c == "Colorless" })
	}
	return v
}

func (v mtgCard) is(supertype string) bool { return slices.Contains(v.supertypes, supertype) }
func (v mtgCard) hasType(t string) bool    { return slices.Contains(v.types, t) }
func (v mtgCard) hasSubtype(t string) bool { return slices.Contains(v.subtypes, t) }

// isBasic: tierra básica (también las nevadas). Las cartas hechas a mano sin
// supertipos se reconocen por nombre.
func (v mtgCard) isBasic() bool {
	return v.is("Basic") || mtgBasicLands[v.name]
}

// canBeCommander aplica CR 903.3 (Commander) o 903.12c (Brawl).
func (v mtgCard) canBeCommander(brawl bool) bool {
	if !v.known {
		return true // sin datos para decidir: lo decide quien carga la carta
	}
	if strings.Contains(strings.ToLower(v.oracle), "can be your commander") {
		return true
	}
	if !v.is("Legendary") {
		return false
	}
	switch {
	case v.hasType("Creature"), creatureOffBattlefield.MatchString(v.oracle):
		return true
	case v.hasSubtype("Vehicle"):
		return true
	case v.hasSubtype("Spacecraft") && v.hasPower:
		return true
	case brawl && v.hasType("Planeswalker"):
		return true
	}
	return false
}

// partnerAbilities devuelve las habilidades de partner (CR 702.124) y los
// roles que completan un par: "background" (Background legendario) y
// "doctor" (criatura legendaria Time Lord Doctor sin otros tipos).
func (v mtgCard) partnerAbilities() []string {
	out := []string{}
	for _, line := range strings.Split(v.oracle, "\n") {
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, partnerWithPref):
			out = append(out, partnerWithPref+strings.TrimSpace(line[len(partnerWithPref):]))
		case strings.HasPrefix(lower, partnerTextPref):
			out = append(out, partnerTextPref+strings.TrimSpace(lower[len(partnerTextPref):]))
		case lower == partnerChooser:
			out = append(out, partnerChooser)
		case lower == partnerCompanion:
			out = append(out, partnerCompanion)
		default:
			// "Partner" solo o dentro de una lista de palabras clave ("Flying, partner").
			for _, keyword := range strings.Split(lower, ",") {
				if strings.TrimSpace(keyword) == partnerPlain {
					out = append(out, partnerPlain)
					break
				}
			}
		}
	}
	if v.is("Legendary") && v.hasType("Enchantment") && v.hasSubtype("Background") {
		out = append(out, partnerBack)
	}
	if v.is("Legendary") && v.hasType("Creature") &&
		slices.Equal(v.subtypes, []string{"Time", "Lord", "Doctor"}) {
		out = append(out, partnerDoctor)
	}
	return out
}

// canPair: dos cartas pueden ser comandantes juntas (CR 702.124h-m). Las
// variantes no se combinan entre sí (702.124f).
func canPair(a, b mtgCard) bool {
	pa, pb := a.partnerAbilities(), b.partnerAbilities()
	has := func(list []string, ability string) bool { return slices.Contains(list, ability) }

	if has(pa, partnerPlain) && has(pb, partnerPlain) {
		return true
	}
	for _, ability := range pa {
		if strings.HasPrefix(ability, partnerTextPref) && has(pb, ability) {
			return true
		}
	}
	if has(pa, partnerWithPref+b.name) && has(pb, partnerWithPref+a.name) {
		return true
	}
	if (has(pa, partnerChooser) && has(pb, partnerBack)) || (has(pb, partnerChooser) && has(pa, partnerBack)) {
		return true
	}
	if (has(pa, partnerCompanion) && has(pb, partnerDoctor)) || (has(pb, partnerCompanion) && has(pa, partnerDoctor)) {
		return a.hasType("Creature") && b.hasType("Creature")
	}
	return false
}

// pairedBackground: un Background solo puede ser comandante junto a una
// carta con "Choose a Background" (CR 702.124k).
func pairedBackground(card, other mtgCard) bool {
	return slices.Contains(card.partnerAbilities(), partnerBack) &&
		slices.Contains(other.partnerAbilities(), partnerChooser)
}

// deckLimit: copias permitidas por el texto de la carta (Relentless Rats,
// Seven Dwarves, Once More with Feeling…). 0 = sin regla propia.
func (v mtgCard) deckLimit() int {
	if anyNumberOfCopies.MatchString(v.oracle) {
		return unlimitedCopies
	}
	if onlyOneCopy.MatchString(v.oracle) {
		return 1
	}
	if m := upToCopies.FindStringSubmatch(v.oracle); m != nil {
		word := strings.ToLower(m[1])
		if n, ok := numberWords[word]; ok {
			return n
		}
		if n, err := strconv.Atoi(word); err == nil {
			return n
		}
	}
	return 0
}

// rulebreaker: el comandante cambia las reglas de construcción (CR 903.5e).
// Cada Rulebreaker es distinto, así que con uno no se valida la identidad.
func (v mtgCard) rulebreaker() bool {
	for _, line := range strings.Split(v.oracle, "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "rulebreaker") {
			return true
		}
	}
	return false
}

// basicLandType: el tipo de tierra básica de una básica ("Forest"), o "".
func (v mtgCard) basicLandType() string {
	for _, t := range []string{"Plains", "Island", "Swamp", "Mountain", "Forest"} {
		if v.hasSubtype(t) || v.name == t {
			return t
		}
	}
	return ""
}

// validateCommander aplica las reglas de Commander/Brawl al mazo y deja los
// errores en c. Las copias por nombre ya incluyen al o los comandantes.
func validateCommander(c *errorCollector, deck *domain.Deck, brawl bool) {
	if deck.LeaderCard == nil {
		return // el servicio ya exige el líder en estos formatos
	}
	leader := viewMTG(deck.LeaderCard)
	commanders := []mtgCard{leader}

	var partner mtgCard
	if deck.PartnerCard != nil {
		partner = viewMTG(deck.PartnerCard)
		commanders = append(commanders, partner)
	}

	if !leader.canBeCommander(brawl) && !(deck.PartnerCard != nil && pairedBackground(leader, partner)) {
		c.add("leader", "not_commander_eligible")
	}
	if deck.PartnerCard != nil {
		switch {
		case !partner.canBeCommander(brawl) && !pairedBackground(partner, leader):
			c.add("partner", "not_commander_eligible")
		case leader.known && partner.known && !canPair(leader, partner):
			c.add("partner", "invalid_pair")
		}
	}

	// Identidad de color (CR 903.5c/d): la de los comandantes combinada.
	for _, commander := range commanders {
		if commander.rulebreaker() {
			return
		}
	}
	identity := map[string]bool{}
	for _, commander := range commanders {
		for _, color := range commander.identity {
			identity[color] = true
		}
	}

	// Brawl con comandante incoloro: básicas de UN tipo a elección (903.12e).
	basicTypeCopies := map[string]int{}
	colorlessBrawl := brawl && len(identity) == 0

	for _, entry := range deck.Cards {
		card := viewMTG(&entry.Card)
		if colorlessBrawl && card.isBasic() && card.basicLandType() != "" {
			basicTypeCopies[card.basicLandType()] += entry.Quantity
			continue
		}
		for _, color := range card.identity {
			if !identity[color] {
				c.add("cards."+card.name, "outside_color_identity")
				break
			}
		}
	}
	if len(basicTypeCopies) > 1 {
		// Se queda el tipo con más copias; el resto queda marcado.
		chosen := ""
		for t, n := range basicTypeCopies {
			if chosen == "" || n > basicTypeCopies[chosen] || (n == basicTypeCopies[chosen] && t < chosen) {
				chosen = t
			}
		}
		for _, entry := range deck.Cards {
			card := viewMTG(&entry.Card)
			if card.isBasic() && card.basicLandType() != "" && card.basicLandType() != chosen {
				c.add("cards."+card.name, "brawl_one_basic_type")
			}
		}
	}
}

// Annotate agrega las marcas de Commander/Brawl que usa el front para
// mostrar solo las acciones posibles. Ver MTGSpec.Annotate.
func annotateMTG(card *domain.Card) {
	if card.Attributes == nil {
		return
	}
	v := viewMTG(card)
	if !v.known {
		return
	}
	card.Attributes[attrCanBeCommander] = v.canBeCommander(false)
	card.Attributes[attrCanBeBrawlCommander] = v.canBeCommander(true)
	if abilities := v.partnerAbilities(); len(abilities) > 0 {
		card.Attributes[attrPartner] = abilities
	}
	if limit := v.deckLimit(); limit != 0 {
		card.Attributes[attrDeckLimit] = limit
	}
}
