package optcg

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// entry es una impresión tal como la devuelve optcgapi. No trae un id único:
// la misma carta (card_set_id) aparece una vez por cada arte o promo.
type entry struct {
	CardName    string  `json:"card_name"`
	SetName     string  `json:"set_name"`
	CardText    string  `json:"card_text"`
	SetID       string  `json:"set_id"`
	Rarity      string  `json:"rarity"`
	CardSetID   string  `json:"card_set_id"` // número de carta: OP01-001
	CardColor   string  `json:"card_color"`  // "Red", "Green Red"…
	CardType    string  `json:"card_type"`   // Leader | Character | Event | Stage
	Life        *string `json:"life"`
	CardCost    *string `json:"card_cost"`
	CardPower   *string `json:"card_power"`
	SubTypes    string  `json:"sub_types"`
	Counter     *int    `json:"counter_amount"`
	Attribute   string  `json:"attribute"`
	CardImageID string  `json:"card_image_id"` // OP01-001, OP01-001_p1…
	CardImage   string  `json:"card_image"`
}

type mapped struct {
	card *domain.Card
	err  error
}

// Alias de personaje que son parte del nombre impreso ("Mr.3 (Galdino)").
// Cualquier otro paréntesis o corchete al final es la descripción de la
// impresión ("(Parallel)", "(Offline Regional 2024 Vol. 3) [Winner]").
var nameAliases = map[string]bool{
	"Daz.Bonez": true, "Galdino": true, "Bentham": true, "Zala": true, "Marianne": true,
	"Babe": true, "Drophy": true, "Brownbeard": true, "Grandma Nyon": true,
}

var (
	// Un grupo al final del nombre: (…) con un nivel de paréntesis adentro,
	// […], o una referencia "- OP01-016" / "-PRB02-004".
	trailingGroup = regexp.MustCompile(`\s*(\(([^()]*(?:\([^()]*\)[^()]*)*)\)|\[([^\]]*)\]|-\s*([A-Z]{1,4}\d*-\d+[a-z0-9_]*)|-)\s*$`)
	// Descripciones que solo desambiguan: "(001)" o un número de carta.
	plainReference = regexp.MustCompile(`^(\d{1,3}|[A-Z]{1,4}\d*-\d+[a-z0-9_]*)$`)
	// card_set_id de algunas promos trae el sufijo del arte ("P-059_p1").
	artSuffix        = regexp.MustCompile(`_[a-z]+\d*$`)
	spaceBeforeParen = regexp.MustCompile(`\s*\(`)
)

// splitName separa el nombre de la carta de la descripción de la impresión.
func splitName(raw string) (name string, labels []string) {
	name = strings.TrimSpace(raw)
	for {
		m := trailingGroup.FindStringSubmatchIndex(name)
		if m == nil {
			break
		}
		inner := ""
		for _, g := range []int{2, 3, 4} {
			if m[2*g] >= 0 {
				inner = strings.TrimSpace(name[m[2*g]:m[2*g+1]])
				break
			}
		}
		if nameAliases[inner] {
			break
		}
		if inner != "" && !plainReference.MatchString(inner) {
			labels = append([]string{inner}, labels...)
		}
		name = strings.TrimSpace(name[:m[0]])
	}
	return spaceBeforeParen.ReplaceAllString(name, " ("), labels
}

// cardNumber: el número de carta sin el sufijo del arte.
func cardNumber(e *entry) string {
	return artSuffix.ReplaceAllString(strings.TrimSpace(e.CardSetID), "")
}

// canonicalNames elige un nombre por número de carta: el de la impresión
// normal (imagen = número), que es la más confiable. optcgapi tiene errores en
// algunas variantes ("Sakazuk", o "Buggy" en el número de Zoro-Juurou).
func canonicalNames(entries []entry) map[string]string {
	names := map[string]string{}
	counts := map[string]map[string]int{}
	for i := range entries {
		e := &entries[i]
		number := cardNumber(e)
		name, _ := splitName(e.CardName)
		if name == "" {
			continue
		}
		if e.CardImageID == number {
			if current, ok := names[number]; !ok || len(name) < len(current) {
				names[number] = name
			}
			continue
		}
		if counts[number] == nil {
			counts[number] = map[string]int{}
		}
		counts[number][name]++
	}
	for number, byName := range counts {
		if _, ok := names[number]; ok {
			continue
		}
		best, bestN := "", 0
		for name, n := range byName {
			if n > bestN || (n == bestN && name < best) {
				best, bestN = name, n
			}
		}
		names[number] = best
	}
	return names
}

const maxVariant = 50

// mapAll mapea todas las entradas. Las repetidas (misma imagen y misma
// descripción) se emiten una sola vez; si dos artes distintos quedan con la
// misma variante ("Parallel" en _p1 y _p2), se les agrega el código del arte.
func mapAll(entries []entry, mediaURL string) []mapped {
	names := canonicalNames(entries)
	seen := map[string]bool{}
	identities := map[string]string{} // número|variante → id externo
	out := make([]mapped, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		card, err := toDomain(e, names[cardNumber(e)], mediaURL)
		if err == nil {
			if seen[card.ExternalID] {
				continue
			}
			seen[card.ExternalID] = true
			identity := card.SerialSet + "|" + card.Variant
			if other, taken := identities[identity]; taken && other != card.ExternalID {
				suffix := strings.TrimPrefix(strings.TrimPrefix(e.CardImageID, card.SerialSet), "_")
				if suffix == "" {
					suffix = strconv.Itoa(i)
				}
				card.Variant = truncate(strings.TrimSpace(card.Variant+" · "+suffix), maxVariant)
				identity = card.SerialSet + "|" + card.Variant
			}
			identities[identity] = card.ExternalID
		}
		out = append(out, mapped{card: card, err: err})
	}
	return out
}

// toDomain mapea una impresión al esquema del GameSpec de One Piece.
func toDomain(e *entry, name, mediaURL string) (*domain.Card, error) {
	number := cardNumber(e)
	if number == "" || name == "" {
		return nil, ports.ErrSkipCard
	}
	_, labels := splitName(e.CardName)

	variant := truncate(strings.Join(labels, " · "), maxVariant)
	if variant == "" && e.CardImageID != number {
		variant = strings.TrimPrefix(strings.TrimPrefix(e.CardImageID, number), "_")
	}
	externalID := e.CardImageID
	if variant != "" {
		externalID += "|" + variant
	}

	attrs := map[string]any{
		"card_type": e.CardType,
		"colors":    strings.Fields(e.CardColor),
		"rarity":    e.Rarity,
		"set_name":  e.SetName,
		"set_id":    e.SetID,
	}
	if e.CardText != "" {
		attrs["text"] = e.CardText
	}
	if e.SubTypes != "" {
		// Los tipos vienen unidos por espacios y pueden tener varias palabras
		// ("Arlong Pirates East Blue"): se guardan tal cual.
		attrs["types_text"] = e.SubTypes
	}
	if e.Attribute != "" {
		attrs["attribute"] = e.Attribute
	}
	setNumber(attrs, "cost", e.CardCost)
	setNumber(attrs, "power", e.CardPower)
	setNumber(attrs, "life", e.Life)
	if e.Counter != nil {
		attrs["counter"] = float64(*e.Counter)
	}
	attrs["type_line"] = typeLine(e)

	return &domain.Card{
		Name:       name,
		SerialSet:  number,
		Variant:    variant,
		Image:      ownImage(e.CardImage, mediaURL),
		Attributes: attrs,
		ExternalID: externalID,
	}, nil
}

// typeLine: "Leader — Red/Green · Straw Hat Crew", "Character — Blue · Navy".
func typeLine(e *entry) string {
	line := e.CardType
	if colors := strings.Fields(e.CardColor); len(colors) > 0 {
		line += " — " + strings.Join(colors, "/")
	}
	if e.SubTypes != "" {
		line += " · " + e.SubTypes
	}
	return line
}

// Imágenes de optcgapi: se sirven desde /media/op/ (ver internal/infra/media).
const optcgImagePrefix = "https://optcgapi.com/media/static/Card_Images/"

var safeImageStem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$`)

// ownImage cambia la URL de optcgapi por la de /media/op/ de esta API. Si no
// hay mediaURL, o la URL no tiene la forma esperada, se deja como viene.
func ownImage(original, mediaURL string) string {
	stem, ok := strings.CutPrefix(original, optcgImagePrefix)
	if !ok || mediaURL == "" {
		return original
	}
	stem, ok = strings.CutSuffix(stem, ".jpg")
	if !ok || !safeImageStem.MatchString(stem) || strings.Contains(stem, "..") {
		return original
	}
	return mediaURL + "/op/" + stem + ".jpg"
}

func setNumber(attrs map[string]any, key string, value *string) {
	if value == nil {
		return
	}
	if n, err := strconv.ParseFloat(strings.TrimSpace(*value), 64); err == nil {
		attrs[key] = n
	}
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
