package gamespec

import "time"

// Lista oficial de cartas prohibidas de One Piece Card Game
// (https://en.onepiece-cardgame.com/news/restriction.html, anuncio del
// 17/11/2026, vigente desde el 27/11/2026). Rige en torneos oficiales: se
// aplica al formato "standard". Incluye las paralelas, porque se identifican
// por número de carta. Hoy no hay cartas restringidas (máximo 1 copia).

// onepieceBannedFormat es el formato de torneo donde rige la lista.
const onepieceBannedFormat = "standard"

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Cartas prohibidas en cualquier mazo (líder incluido).
var onepieceBanned = map[string]time.Time{
	"OP06-047": {}, // Charlotte Pudding
	"OP03-040": {}, // Nami
	"OP06-086": {}, // Gecko Moria
	"ST10-001": {}, // Trafalgar Law (Leader)
	"OP06-116": {}, // Reject
	"OP14-020": {}, // Dracule Mihawk
}

// Pares prohibidos: A y B no pueden estar en el mismo mazo.
var onepieceBannedPairs = []struct {
	a, b string
	from time.Time
}{
	{"OP07-115", "EB04-058", time.Time{}}, // I Re-Quasar Helllp!! / Borsalino
	{"OP11-040", "OP11-067", time.Time{}}, // Monkey.D.Luffy / Charlotte Katakuri
	{"OP11-040", "OP08-069", time.Time{}}, // Monkey.D.Luffy / Charlotte Linlin
	// Nuevos desde el 27/11/2026: Jewelry Bonney con estos líderes.
	{"EB05-001", "OP13-001", date("2026-11-27")}, // Jewelry Bonney / Monkey.D.Luffy
	{"EB05-001", "OP01-002", date("2026-11-27")}, // Jewelry Bonney / Trafalgar Law
}

// onepieceBannedAt: la carta está prohibida en esa fecha.
func onepieceBannedAt(number string, now time.Time) bool {
	from, banned := onepieceBanned[number]
	return banned && !now.Before(from)
}

// onepieceBannedWith: números con los que la carta forma un par prohibido.
func onepieceBannedWith(number string, now time.Time) []string {
	var out []string
	for _, pair := range onepieceBannedPairs {
		if now.Before(pair.from) {
			continue
		}
		switch number {
		case pair.a:
			out = append(out, pair.b)
		case pair.b:
			out = append(out, pair.a)
		}
	}
	return out
}
