package tcgdex

import (
	"regexp"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// card es una carta tal como la devuelve la consulta GraphQL de TCGdex.
type card struct {
	ID             string   `json:"id"`
	LocalID        string   `json:"localId"`
	Name           string   `json:"name"`
	Category       string   `json:"category"` // Pokemon | Trainer | Energy
	HP             *float64 `json:"hp"`
	Types          []string `json:"types"`
	Stage          string   `json:"stage"` // Basic, Stage1, Stage2, VMAX, MEGA…
	EvolveFrom     string   `json:"evolveFrom"`
	Suffix         string   `json:"suffix"`     // ex, EX, V, GX…
	EnergyType     string   `json:"energyType"` // Normal | Special
	TrainerType    string   `json:"trainerType"`
	RegulationMark string   `json:"regulationMark"`
	Rarity         string   `json:"rarity"`
	Image          string   `json:"image"`
	Effect         string   `json:"effect"` // texto de entrenadores y energías especiales
	Legal          struct {
		Standard bool `json:"standard"`
		Expanded bool `json:"expanded"`
	} `json:"legal"`
	Set struct {
		ID string `json:"id"`
	} `json:"set"`
}

type setInfo struct {
	Name        string
	Serie       string
	ReleaseDate string
}

// pocketSerie es Pokémon TCG Pocket: otro juego (digital, mazos de 20).
const pocketSerie = "tcgp"

// Nombres con el personaje entre paréntesis: para el reglamento son la misma
// carta ("Professor's Research (Professor Oak)" = "Professor's Research").
var characterVariants = []string{"Professor's Research", "Boss's Orders"}

// ACE SPEC de la era Black & White: TCGdex no las marca en la rareza (las de
// Scarlet & Violet sí: "ACE SPEC Rare").
var bwAceSpecs = map[string]bool{
	"Computer Search": true, "Crystal Edge": true, "Crystal Wall": true, "Dowsing Machine": true,
	"Gold Potion": true, "Life Dew": true, "Master Ball": true, "Rock Guard": true,
	"Scoop Up Cyclone": true, "Scramble Switch": true, "G Booster": true, "G Scope": true,
	"Victory Piece": true,
}

var basicEnergyNames = map[string]bool{
	"Grass Energy": true, "Fire Energy": true, "Water Energy": true, "Lightning Energy": true,
	"Psychic Energy": true, "Fighting Energy": true, "Darkness Energy": true, "Metal Energy": true,
	"Fairy Energy": true,
}

// isBasicEnergy: si la energía es básica (sin límite de copias).
//
// No alcanza con energyType: TCGdex marca "Normal" a energías especiales
// nuevas (Prism Energy sv10.5b-086, Voltaic Lightning Energy me05-084…). Una
// energía básica no tiene texto de efecto y se llama "<Tipo> Energy" (en las
// impresiones nuevas, "Basic <Tipo> Energy").
func isBasicEnergy(c *card, name string) bool {
	if c.Category != "Energy" || c.EnergyType == "Special" || strings.TrimSpace(c.Effect) != "" {
		return false
	}
	return basicEnergyNames[strings.TrimPrefix(name, "Basic ")]
}

// exSuffix: TCGdex escribe "Shaymin EX" en unos sets y "Shaymin-EX" en otros;
// la carta impresa dice "Shaymin-EX" (lo mismo con GX). Los "ex" en minúscula
// de Scarlet & Violet son otra mecánica y van con espacio.
var exSuffix = regexp.MustCompile(` (EX|GX)$`)

// cardName normaliza el nombre: apóstrofo tipográfico, sufijo EX/GX y
// personaje entre paréntesis. Devuelve también el personaje, si lo había.
func cardName(raw string) (name, character string) {
	name = strings.TrimSpace(strings.ReplaceAll(raw, "’", "'"))
	name = exSuffix.ReplaceAllString(name, "-$1")
	for _, base := range characterVariants {
		if rest, ok := strings.CutPrefix(name, base+" ("); ok && strings.HasSuffix(rest, ")") {
			return base, strings.TrimSuffix(rest, ")")
		}
	}
	return name, ""
}

// printGroup reúne las impresiones que el reglamento trata como la misma
// carta (regla de reimpresiones, Tournament Handbook 4.1.3): mismo nombre y
// texto funcionalmente idéntico. Se compara el texto normalizado, así que una
// reformulación cuenta como otra carta: más estricto que el reglamento, pero
// nunca habilita una carta distinta con el mismo nombre (Computer Search de
// Base Set no es la ACE SPEC de Black & White).
type printGroup struct {
	aceSpec            bool
	standard, expanded bool // alguna impresión del grupo es legal
}

var spaces = regexp.MustCompile(`\s+`)

// groupKey: entrenadores y energías especiales por nombre + texto; energías
// básicas por nombre (no tienen texto); Pokémon y cartas sin texto, solos.
func groupKey(c *card, name string) string {
	switch {
	case isBasicEnergy(c, name):
		return "basic|" + name
	case c.Category == "Pokemon" || strings.TrimSpace(c.Effect) == "":
		return "print|" + c.ID
	}
	text := strings.ToLower(strings.ReplaceAll(c.Effect, "’", "'"))
	return "text|" + name + "|" + strings.TrimSpace(spaces.ReplaceAllString(text, " "))
}

// isAceSpec: las de Scarlet & Violet en adelante lo dicen en la rareza; las
// de Black & White, por nombre dentro de esa serie.
func isAceSpec(c *card, name string, set setInfo) bool {
	return c.Rarity == "ACE SPEC Rare" || (set.Serie == "bw" && bwAceSpecs[name])
}

// aggregate calcula las reglas de cada grupo sobre todas las impresiones.
func aggregate(cards []card, sets map[string]setInfo) map[string]*printGroup {
	groups := map[string]*printGroup{}
	for i := range cards {
		c := &cards[i]
		set := sets[c.Set.ID]
		if set.Serie == pocketSerie {
			continue
		}
		name, _ := cardName(c.Name)
		key := groupKey(c, name)
		g := groups[key]
		if g == nil {
			g = &printGroup{}
			groups[key] = g
		}
		g.aceSpec = g.aceSpec || isAceSpec(c, name, set)
		g.standard = g.standard || c.Legal.Standard
		g.expanded = g.expanded || c.Legal.Expanded
	}
	return groups
}

// toDomain mapea una carta de TCGdex al esquema del GameSpec de Pokémon.
func toDomain(c *card, sets map[string]setInfo, groups map[string]*printGroup) (*domain.Card, error) {
	set := sets[c.Set.ID]
	if set.Serie == pocketSerie {
		return nil, ports.ErrSkipCard
	}
	kind := strings.ToLower(c.Category)
	if kind != "pokemon" && kind != "trainer" && kind != "energy" {
		return nil, ports.ErrSkipCard
	}

	name, character := cardName(c.Name)
	group := groups[groupKey(c, name)]
	if group == nil {
		group = &printGroup{}
	}

	// Legalidad: TCGdex la marca por impresión (según la marca de regulación);
	// una reimpresión legal habilita a las otras impresiones de su grupo.
	standard := c.Legal.Standard || group.standard
	expanded := c.Legal.Expanded || group.expanded
	aceSpec := isAceSpec(c, name, set) || group.aceSpec

	attrs := map[string]any{
		"kind":           kind,
		"type_line":      typeLine(c, kind, name),
		"rarity":         c.Rarity,
		"set_name":       set.Name,
		"local_id":       c.LocalID,
		"legal_standard": standard,
		"legal_expanded": expanded,
	}
	if set.ReleaseDate != "" {
		attrs["released_at"] = set.ReleaseDate
	}
	if mark := strings.ToUpper(c.RegulationMark); mark != "" && mark != "NONE" {
		attrs["regulation_mark"] = mark
	}
	if character != "" {
		attrs["character"] = character
	}

	switch kind {
	case "pokemon":
		if c.HP != nil {
			attrs["hp"] = *c.HP
		}
		types := c.Types
		if types == nil {
			types = []string{}
		}
		attrs["types"] = types
		if c.Stage != "" {
			attrs["stage"] = c.Stage
		}
		if c.EvolveFrom != "" {
			attrs["evolves_from"] = c.EvolveFrom
		}
		if c.Suffix != "" {
			attrs["suffix"] = c.Suffix
		}
		if strings.HasPrefix(name, "Radiant ") {
			attrs["radiant"] = true
		}
		if strings.Contains(name, "◇") {
			attrs["prism_star"] = true
		}
	case "trainer":
		if c.TrainerType != "" {
			attrs["trainer_type"] = c.TrainerType
		}
		if aceSpec {
			attrs["ace_spec"] = true
		}
		if strings.Contains(name, "◇") {
			attrs["prism_star"] = true
		}
	case "energy":
		if isBasicEnergy(c, name) {
			attrs["energy_kind"] = "basic"
		} else {
			attrs["energy_kind"] = "special"
		}
		if aceSpec {
			attrs["ace_spec"] = true
		}
	}

	image := ""
	if c.Image != "" {
		// TCGdex recomienda "low" para listas de imágenes chicas (245×342,
		// ~16 KB contra ~63 KB de "high"); la más grande del front mide 160 px.
		image = c.Image + "/low.webp"
	}
	return &domain.Card{
		Name:       name,
		SerialSet:  c.ID,
		Image:      image,
		Attributes: attrs,
		ExternalID: c.ID,
	}, nil
}

var stageLabels = map[string]string{"Stage1": "Stage 1", "Stage2": "Stage 2", "LEVEL-UP": "Level-Up"}

// typeLine: "Stage 1 Pokémon ex — Fire", "Trainer — Supporter", "Basic Energy".
func typeLine(c *card, kind, name string) string {
	switch kind {
	case "pokemon":
		parts := []string{}
		if c.Stage != "" {
			stage := c.Stage
			if label, ok := stageLabels[stage]; ok {
				stage = label
			}
			parts = append(parts, stage)
		}
		parts = append(parts, "Pokémon")
		if c.Suffix != "" {
			parts = append(parts, c.Suffix)
		}
		line := strings.Join(parts, " ")
		if len(c.Types) > 0 {
			line += " — " + strings.Join(c.Types, "/")
		}
		return line
	case "trainer":
		if c.TrainerType != "" {
			return "Trainer — " + c.TrainerType
		}
		return "Trainer"
	default:
		if isBasicEnergy(c, name) {
			return "Basic Energy"
		}
		return "Special Energy"
	}
}
