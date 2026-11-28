package gamespec

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// Spec de Pokémon TCG.
//
// Reglas de construcción (TCG Tournament Handbook, revisión del 1/9/2026,
// sección 4): 60 cartas y hasta 4 copias por nombre en inglés, salvo la
// energía básica. Las cartas suman sus propias restricciones impresas: una
// sola ACE SPEC, un solo Pokémon Radiante y una copia por nombre de cada
// Prism Star (◇). El reglamento exige además al menos un Pokémon Básico.
//
// Mismo nombre (Bulbapedia, "Deck (TCG)"): las LV.X y las δ (Delta Species)
// cuentan junto con la carta normal; EX, ex, V, GX… son nombres distintos.
// Las piezas V-UNION: un solo grupo de 4 por nombre, sin mezclar grupos.
var _ ports.GameSpec = (*PokemonSpec)(nil)

type PokemonSpec struct{}

func (PokemonSpec) GameCode() string { return "pokemon" }

func (PokemonSpec) LeaderCountsTowardSize() bool { return false }

var (
	pokemonKinds = []string{"pokemon", "trainer", "energy"}
	// Los 11 tipos de TCGdex (Fairy existió entre XY y Sun & Moon).
	pokemonTypes = []string{
		"Grass", "Fire", "Water", "Lightning", "Psychic", "Fighting",
		"Darkness", "Metal", "Fairy", "Dragon", "Colorless",
	}
	pokemonBasicEnergies = map[string]bool{
		"Grass Energy": true, "Fire Energy": true, "Water Energy": true, "Lightning Energy": true,
		"Psychic Energy": true, "Fighting Energy": true, "Darkness Energy": true, "Metal Energy": true,
		"Fairy Energy": true,
	}
	// Etapas que son Pokémon Básico (las Baby de Neo también lo eran).
	pokemonBasicStages = map[string]bool{"Basic": true, "Baby": true}
)

const pokemonMaxCopies = 4

// ValidateCard: kind obligatorio; si es pokemon → hp > 0 y 1 o 2 tipos.
func (PokemonSpec) ValidateCard(card *domain.Card) error {
	c := newErrorCollector()
	requireOneof(c, card.Attributes, "kind", pokemonKinds)

	kind, _ := attrString(card.Attributes, "kind")
	if kind == "pokemon" {
		if hp, ok := attrFloat(card.Attributes, "hp"); !ok {
			c.add("hp", "required")
		} else if hp <= 0 {
			c.add("hp", "gt=0")
		}
		types, ok := attrStrings(card.Attributes, "types")
		switch {
		case !ok || len(types) == 0:
			c.add("types", "required")
		case len(types) > 2:
			c.add("types", "max=2")
		default:
			for _, t := range types {
				if !slices.Contains(pokemonTypes, t) {
					c.add("types", fmt.Sprintf("oneof=%v", pokemonTypes))
					break
				}
			}
		}
	}
	return c.fail()
}

// pokemonCard es una vista de los atributos de una carta de Pokémon.
type pokemonCard struct {
	name     string // nombre para contar copias
	kind     string
	attrs    map[string]any
	flagged  func(string) bool
	hasStage bool
}

func viewPokemon(card *domain.Card) pokemonCard {
	kind, _ := attrString(card.Attributes, "kind")
	_, hasStage := attrString(card.Attributes, "stage")
	return pokemonCard{
		name: pokemonCopyName(card.Name), kind: kind, attrs: card.Attributes, hasStage: hasStage,
		flagged: func(key string) bool { v, _ := card.Attributes[key].(bool); return v },
	}
}

// basicEnergy: exenta del límite de copias. Sin energy_kind (cartas hechas a
// mano) se reconoce por el nombre.
func (p pokemonCard) basicEnergy() bool {
	if p.kind != "energy" {
		return false
	}
	if kind, ok := attrString(p.attrs, "energy_kind"); ok {
		return kind == "basic"
	}
	return pokemonBasicEnergies[p.name]
}

// basicPokemon: true si es Básico; también si no se sabe la etapa (TCGdex no
// la tiene en algunos sets viejos), para no rechazar un mazo por falta de datos.
func (p pokemonCard) basicPokemon() bool {
	if p.kind != "pokemon" {
		return false
	}
	stage, _ := attrString(p.attrs, "stage")
	return !p.hasStage || pokemonBasicStages[stage]
}

// legalIn: la carta trae la legalidad del formato y es false.
func (p pokemonCard) illegalIn(format string) bool {
	legal, ok := p.attrs["legal_"+format].(bool)
	return ok && !legal
}

// ValidateDeck aplica las reglas de construcción y la legalidad del formato.
func (PokemonSpec) ValidateDeck(deck *domain.Deck, format *domain.Format) error {
	c := newErrorCollector()

	quantities := map[string]int{}
	order := []string{}
	views := map[string]pokemonCard{}
	aceSpecs, radiants := []string{}, []string{}
	aceCount, radiantCount := 0, 0
	hasBasic := false

	for i := range deck.Cards {
		entry := &deck.Cards[i]
		card := viewPokemon(&entry.Card)
		if _, seen := quantities[card.name]; !seen {
			order = append(order, card.name)
			views[card.name] = card
		}
		quantities[card.name] += entry.Quantity

		hasBasic = hasBasic || card.basicPokemon()
		if card.flagged("ace_spec") {
			aceCount += entry.Quantity
			aceSpecs = append(aceSpecs, card.name)
		}
		if card.flagged("radiant") {
			radiantCount += entry.Quantity
			radiants = append(radiants, card.name)
		}
		if format != nil && card.illegalIn(format.Code) {
			c.add("cards."+card.name, "not_legal_in_format")
		}
	}

	for _, name := range order {
		card := views[name]
		limit := pokemonMaxCopies
		switch {
		case card.basicEnergy():
			continue
		case card.flagged("prism_star"):
			limit = 1
		}
		if quantities[name] > limit {
			c.add("cards."+name, fmt.Sprintf("max=%d_copies", limit))
		}
	}

	// Restricciones impresas en las cartas: una sola en todo el mazo.
	if aceCount > 1 {
		for _, name := range aceSpecs {
			c.add("cards."+name, "max_one_ace_spec")
		}
	}
	if radiantCount > 1 {
		for _, name := range radiants {
			c.add("cards."+name, "max_one_radiant")
		}
	}
	// Cartas prohibidas (lista oficial; ver pokemon_banned.go).
	if format != nil {
		for i := range deck.Cards {
			if pokemonBannedIn(format.Code, deck.Cards[i].Card.SerialSet) {
				c.add("cards."+viewPokemon(&deck.Cards[i].Card).name, "banned_in_format")
			}
		}
	}

	// V-UNION: todas las piezas de un nombre tienen que ser del mismo grupo
	// (mismo set y números consecutivos).
	for name, serials := range vUnionPieces(deck) {
		if !sameVUnionGroup(serials) {
			c.add("cards."+name, "v_union_mixed_groups")
		}
	}

	if len(deck.Cards) > 0 && !hasBasic {
		c.add("cards", "requires_basic_pokemon")
	}
	return c.fail()
}

// Annotate marca como no legales las impresiones prohibidas (TCGdex no
// siempre lo hace), para que el front avise al buscarlas.
func (PokemonSpec) Annotate(card *domain.Card) {
	if card.Attributes == nil {
		return
	}
	for format := range pokemonBanned {
		if pokemonBannedIn(format, card.SerialSet) {
			card.Attributes["legal_"+format] = false
			card.Attributes["banned_"+format] = true
		}
	}
}

var (
	// "Shaymin EX" y "Shaymin-EX" son la misma carta: TCGdex escribe las dos.
	pokemonEXSuffix = regexp.MustCompile(`[ -](EX|GX)$`)
	// "Gengar LV.X" y "Beedrill δ" cuentan como "Gengar" y "Beedrill".
	pokemonSameNameSuffix = regexp.MustCompile(` (LV\.X|δ)$`)
	pokemonLocalNumber    = regexp.MustCompile(`(\d+)[a-z]?$`)
)

// pokemonCopyName: el nombre con el que se cuentan las copias.
func pokemonCopyName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "’", "'"))
	for _, base := range []string{"Professor's Research", "Boss's Orders"} {
		if strings.HasPrefix(name, base+" (") {
			return base
		}
	}
	name = pokemonSameNameSuffix.ReplaceAllString(name, "")
	return pokemonEXSuffix.ReplaceAllString(name, "-$1")
}

// vUnionPieces: serial_set de las piezas V-UNION del mazo, por nombre.
func vUnionPieces(deck *domain.Deck) map[string][]string {
	pieces := map[string][]string{}
	for i := range deck.Cards {
		card := &deck.Cards[i].Card
		if stage, _ := attrString(card.Attributes, "stage"); stage == "V-UNION" {
			name := viewPokemon(card).name
			pieces[name] = append(pieces[name], card.SerialSet)
		}
	}
	return pieces
}

// sameVUnionGroup: mismo set y números dentro de un bloque de 4 consecutivos.
func sameVUnionGroup(serials []string) bool {
	set := ""
	low, high := -1, -1
	for _, serial := range serials {
		cut := strings.LastIndex(serial, "-")
		if cut < 0 {
			return true // sin formato set-número (hecha a mano): no se puede decidir
		}
		if set != "" && serial[:cut] != set {
			return false
		}
		set = serial[:cut]
		m := pokemonLocalNumber.FindStringSubmatch(serial[cut+1:])
		if m == nil {
			return true
		}
		n, _ := strconv.Atoi(m[1])
		if low < 0 || n < low {
			low = n
		}
		if n > high {
			high = n
		}
	}
	return high-low <= 3
}
