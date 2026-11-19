package scryfall

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// card es el subconjunto de la carta de Scryfall que usamos.
type card struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Lang            string     `json:"lang"`
	Layout          string     `json:"layout"`
	Digital         bool       `json:"digital"`
	Games           []string   `json:"games"`
	Set             string     `json:"set"`
	SetName         string     `json:"set_name"`
	SetType         string     `json:"set_type"`
	CollectorNumber string     `json:"collector_number"`
	Rarity          string     `json:"rarity"`
	ReleasedAt      string     `json:"released_at"`
	ManaCost        string     `json:"mana_cost"`
	CMC             float64    `json:"cmc"`
	TypeLine        string     `json:"type_line"`
	OracleText      string     `json:"oracle_text"`
	Power           string     `json:"power"`
	Toughness       string     `json:"toughness"`
	Colors          []string   `json:"colors"`
	ColorIdentity   []string   `json:"color_identity"`
	ImageURIs       *imageURIs `json:"image_uris"`
	CardFaces       []face     `json:"card_faces"`
	AllParts        []part     `json:"all_parts"`
}

// part relaciona cartas: en meld, el resultado (p. ej. Brisela) figura con
// component "meld_result".
type part struct {
	Name      string `json:"name"`
	Component string `json:"component"`
}

type face struct {
	Name       string     `json:"name"`
	ManaCost   string     `json:"mana_cost"`
	TypeLine   string     `json:"type_line"`
	OracleText string     `json:"oracle_text"`
	Power      string     `json:"power"`
	Toughness  string     `json:"toughness"`
	Colors     []string   `json:"colors"`
	ImageURIs  *imageURIs `json:"image_uris"`
}

type imageURIs struct {
	Normal string `json:"normal"`
	Large  string `json:"large"`
}

// Layouts que no son cartas de un mazo construido.
var skippedLayouts = map[string]bool{
	"token": true, "double_faced_token": true, "emblem": true, "art_series": true,
	"planar": true, "scheme": true, "vanguard": true,
}

// mainTypes en orden de prioridad para el atributo `type` (oneof del GameSpec):
// "Artifact Creature" → Creature, "Battle — Siege" → Battle.
var mainTypes = []string{"Creature", "Battle", "Planeswalker", "Land", "Artifact", "Enchantment", "Instant", "Sorcery"}

var supertypes = map[string]bool{"Basic": true, "Legendary": true, "Snow": true, "World": true, "Ongoing": true}

var colorNames = map[string]string{"W": "White", "U": "Blue", "B": "Black", "R": "Red", "G": "Green"}

// toDomain mapea una carta de Scryfall al catálogo. Devuelve
// ports.ErrSkipCard para las que no van en un mazo de papel (tokens,
// digitales, art series, memorabilia, sin tipo jugable). El GameSpec valida
// el resultado después; lo que rechace es un caso a revisar (cuarentena).
func toDomain(c *card) (*domain.Card, error) {
	if c.Digital || !slices.Contains(c.Games, "paper") || skippedLayouts[c.Layout] || c.SetType == "memorabilia" {
		return nil, ports.ErrSkipCard
	}
	// El resultado de un meld (Brisela = Gisela + Bruna) no existe como carta
	// suelta: no puede ir en un mazo ni ser comandante.
	// Se compara por nombre: algunas impresiones (p. ej. Secret Lair) apuntan
	// al id de otra impresión del resultado, no al propio.
	if slices.ContainsFunc(c.AllParts, func(p part) bool { return p.Component == "meld_result" && p.Name == c.Name }) {
		return nil, ports.ErrSkipCard
	}

	// En cartas de dos caras, tipo, fuerza y colores salen de la cara frontal.
	front := face{
		ManaCost: c.ManaCost, TypeLine: c.TypeLine, Power: c.Power, Toughness: c.Toughness,
		Colors: c.Colors, ImageURIs: c.ImageURIs,
	}
	if len(c.CardFaces) > 0 {
		f := c.CardFaces[0]
		front.TypeLine = f.TypeLine
		front.Power, front.Toughness = f.Power, f.Toughness
		if front.ManaCost == "" {
			front.ManaCost = f.ManaCost
		}
		if front.Colors == nil {
			front.Colors = f.Colors
		}
		if front.ImageURIs == nil {
			front.ImageURIs = f.ImageURIs
		}
	}

	image := ""
	if front.ImageURIs != nil {
		image = front.ImageURIs.Normal
	}

	super, types, subtypes := parseTypeLine(front.TypeLine)
	// Sin ningún tipo jugable (Conspiracy, Hero, Dungeon, hojas de stickers,
	// cartas sustitutas, contadores): no va en un mazo construido.
	if !slices.ContainsFunc(types, func(t string) bool { return slices.Contains(mainTypes, t) }) {
		return nil, ports.ErrSkipCard
	}

	attrs := map[string]any{
		"type":             mainType(types),
		"type_line":        c.TypeLine,
		"supertypes":       super,
		"types":            types,
		"subtypes":         subtypes,
		"mana_cost":        front.ManaCost,
		"mana_value":       c.CMC,
		"colors":           colorList(front.Colors, true),
		"color_identity":   colorList(c.ColorIdentity, false),
		"oracle_text":      oracleText(c),
		"rarity":           c.Rarity,
		"set_name":         c.SetName,
		"collector_number": c.CollectorNumber,
		"released_at":      c.ReleasedAt,
		"layout":           c.Layout,
	}
	if front.Power != "" || front.Toughness != "" {
		attrs["power"] = front.Power
		attrs["toughness"] = front.Toughness
	}

	if faces := faceList(c); faces != nil {
		attrs["faces"] = faces
	}

	return &domain.Card{
		Name:       cardName(c),
		SerialSet:  fmt.Sprintf("%s-%s", strings.ToUpper(c.Set), c.CollectorNumber),
		Image:      image,
		Attributes: attrs,
		ExternalID: c.ID,
	}, nil
}

// cardName: las reversibles de Secret Lair tienen la misma carta en las dos
// caras y Scryfall repite el nombre: "Sol Ring // Sol Ring", o
// "Bloomvine Regent // Claim Territory // Bloomvine Regent" cuando la carta
// ya tiene dos mitades. Se guarda el nombre de la carta ("Sol Ring",
// "Bloomvine Regent // Claim Territory") para que se agrupe y cuente copias
// junto con el resto de sus impresiones.
func cardName(c *card) string {
	if c.Layout != "reversible_card" {
		return c.Name
	}
	return dedupeRepeatedName(c.Name)
}

// dedupeRepeatedName quita la repetición final: [A B A] → "A // B".
func dedupeRepeatedName(name string) string {
	parts := strings.Split(name, " // ")
	for k := 1; k < len(parts); k++ {
		tail := parts[k:]
		if len(tail) <= k && slices.Equal(tail, parts[:len(tail)]) {
			return strings.Join(parts[:k], " // ")
		}
	}
	return name
}

// faceList describe cada cara cuando tienen imagen propia (dos caras,
// modales, reversibles), para poder mostrar el reverso. Las divididas,
// habitaciones y aventuras comparten una sola imagen: no hace falta.
func faceList(c *card) []map[string]any {
	if len(c.CardFaces) < 2 || c.CardFaces[1].ImageURIs == nil {
		return nil
	}
	faces := make([]map[string]any, 0, len(c.CardFaces))
	for _, f := range c.CardFaces {
		image := ""
		if f.ImageURIs != nil {
			image = f.ImageURIs.Normal
		}
		faces = append(faces, map[string]any{"name": f.Name, "type_line": f.TypeLine, "image": image})
	}
	return faces
}

// parseTypeLine separa "Legendary Artifact Creature — Human Wizard".
func parseTypeLine(line string) (super, types, subtypes []string) {
	super, types, subtypes = []string{}, []string{}, []string{}
	left, right, _ := strings.Cut(line, "—")
	for _, word := range strings.Fields(left) {
		if supertypes[word] {
			super = append(super, word)
		} else {
			types = append(types, word)
		}
	}
	subtypes = append(subtypes, strings.Fields(right)...)
	return super, types, subtypes
}

func mainType(types []string) string {
	for _, t := range mainTypes {
		if slices.Contains(types, t) {
			return t
		}
	}
	return "" // inalcanzable: toDomain excluye las cartas sin tipo jugable
}

// colorList pasa letras (W, U...) a nombres. Si colorless, devuelve
// ["Colorless"] (lo exige el GameSpec) o [] para la identidad de color.
func colorList(letters []string, colorlessName bool) []string {
	names := make([]string, 0, len(letters))
	for _, l := range letters {
		if n, ok := colorNames[l]; ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 && colorlessName {
		return []string{"Colorless"}
	}
	return names
}

// oracleText une el texto de todas las caras ("cara 1\n//\ncara 2").
func oracleText(c *card) string {
	if len(c.CardFaces) == 0 {
		return c.OracleText
	}
	parts := make([]string, 0, len(c.CardFaces))
	for _, f := range c.CardFaces {
		parts = append(parts, f.OracleText)
	}
	return strings.Join(parts, "\n//\n")
}
