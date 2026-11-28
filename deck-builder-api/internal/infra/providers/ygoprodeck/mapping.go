package ygoprodeck

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// card es una carta tal como la devuelve cardinfo.php (con misc=yes).
type card struct {
	ID          int64    `json:"id"` // passcode
	Name        string   `json:"name"`
	Type        string   `json:"type"`      // "Link Monster", "Quick-Play Spell"…
	FrameType   string   `json:"frameType"` // effect, xyz, link, spell, skill…
	Desc        string   `json:"desc"`
	ATK         *int     `json:"atk"` // -1 = "?"
	DEF         *int     `json:"def"` // -1 = "?"; los Link no tienen
	Level       *int     `json:"level"`
	Race        string   `json:"race"` // tipo de monstruo, o subtipo de Spell/Trap
	Attribute   string   `json:"attribute"`
	Archetype   string   `json:"archetype"`
	Scale       *int     `json:"scale"`
	LinkVal     *int     `json:"linkval"`
	LinkMarkers []string `json:"linkmarkers"`
	TypeLine    []string `json:"typeline"`
	CardSets    []struct {
		SetName   string `json:"set_name"`
		SetCode   string `json:"set_code"`
		SetRarity string `json:"set_rarity"`
	} `json:"card_sets"`
	MiscInfo []struct {
		Formats []string `json:"formats"`
		TCGDate string   `json:"tcg_date"`
	} `json:"misc_info"`
}

// Monstruos que van al Extra Deck (también sus versiones Péndulo).
var extraDeckFrames = map[string]bool{"fusion": true, "synchro": true, "xyz": true, "link": true}

func (c *card) tcgLegal() bool {
	return len(c.MiscInfo) > 0 && slices.Contains(c.MiscInfo[0].Formats, "TCG")
}

// toDomain mapea una carta a una impresión por cada (set, rareza). Se
// excluyen Skill Cards, Tokens, cartas que no salieron en el TCG y los
// marcadores de cartas sin anunciar ("???").
func (p *Provider) toDomain(c *card) ([]*domain.Card, error) {
	frame := strings.TrimSuffix(c.FrameType, "_pendulum")
	if frame == "skill" || frame == "token" || c.Name == "???" || !c.tcgLegal() {
		return nil, ports.ErrSkipCard
	}

	attrs := map[string]any{"type_line": typeLine(c)}
	if c.Desc != "" {
		attrs["text"] = c.Desc
	}
	if c.Archetype != "" {
		attrs["archetype"] = c.Archetype
	}
	if c.MiscInfo[0].TCGDate != "" {
		attrs["released_at"] = c.MiscInfo[0].TCGDate
	}

	switch frame {
	case "spell", "trap":
		attrs["card_type"] = map[string]string{"spell": "Spell", "trap": "Trap"}[frame]
		if c.Race != "" {
			attrs["subtype"] = c.Race // Normal, Quick-Play, Field, Continuous, Counter…
		}
	default:
		attrs["card_type"] = "Monster"
		attrs["monster_kind"] = frame // normal, effect, ritual, fusion, synchro, xyz, link
		attrs["extra_deck"] = extraDeckFrames[frame]
		attrs["race"] = c.Race
		attrs["attribute"] = c.Attribute
		setStat(attrs, "atk", c.ATK)
		if frame != "link" {
			setStat(attrs, "def", c.DEF)
		}
		switch {
		case frame == "link":
			if c.LinkVal != nil {
				attrs["link_rating"] = float64(*c.LinkVal)
			}
			if len(c.LinkMarkers) > 0 {
				attrs["link_markers"] = c.LinkMarkers
			}
		case frame == "xyz" && c.Level != nil:
			attrs["rank"] = float64(*c.Level) // YGOPRODeck manda el Rank como level
		case c.Level != nil:
			attrs["level"] = float64(*c.Level)
		}
		if strings.HasSuffix(c.FrameType, "_pendulum") {
			attrs["pendulum"] = true
			if c.Scale != nil {
				attrs["scale"] = float64(*c.Scale)
			}
		}
	}

	image := fmt.Sprintf("%s/ygo/%d.jpg", p.mediaURL, c.ID)
	passcode := strconv.FormatInt(c.ID, 10)

	if len(c.CardSets) == 0 {
		// Sin impresiones listadas (promos sueltas): una sola, por passcode.
		return []*domain.Card{{
			Name: c.Name, SerialSet: passcode, Image: image, Attributes: attrs, ExternalID: passcode,
		}}, nil
	}
	seen := map[string]bool{}
	prints := make([]*domain.Card, 0, len(c.CardSets))
	for _, set := range c.CardSets {
		externalID := passcode + "|" + set.SetCode + "|" + set.SetRarity
		if seen[externalID] {
			continue
		}
		seen[externalID] = true
		printAttrs := make(map[string]any, len(attrs)+2)
		for k, v := range attrs {
			printAttrs[k] = v
		}
		printAttrs["set_name"] = set.SetName
		printAttrs["rarity"] = set.SetRarity
		prints = append(prints, &domain.Card{
			Name: c.Name, SerialSet: set.SetCode, Variant: set.SetRarity,
			Image: image, Attributes: printAttrs, ExternalID: externalID,
		})
	}
	return prints, nil
}

// setStat guarda ATK/DEF; -1 significa "?" y se marca aparte (no es 0).
func setStat(attrs map[string]any, key string, value *int) {
	switch {
	case value == nil:
	case *value < 0:
		attrs[key+"_unknown"] = true
	default:
		attrs[key] = float64(*value)
	}
}

// typeLine: "Fiend / Link / Effect · DARK · LINK-4", "Quick-Play Spell".
func typeLine(c *card) string {
	frame := strings.TrimSuffix(c.FrameType, "_pendulum")
	if frame == "spell" || frame == "trap" {
		return strings.TrimSpace(c.Race + " " + map[string]string{"spell": "Spell", "trap": "Trap"}[frame])
	}
	parts := []string{strings.Join(c.TypeLine, " / ")}
	if c.Attribute != "" {
		parts = append(parts, c.Attribute)
	}
	switch {
	case frame == "link" && c.LinkVal != nil:
		parts = append(parts, fmt.Sprintf("LINK-%d", *c.LinkVal))
	case frame == "xyz" && c.Level != nil:
		parts = append(parts, fmt.Sprintf("Rank %d", *c.Level))
	case c.Level != nil:
		parts = append(parts, fmt.Sprintf("Level %d", *c.Level))
	}
	return strings.Join(parts, " · ")
}
