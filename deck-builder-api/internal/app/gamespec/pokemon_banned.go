package gamespec

// Cartas prohibidas por formato, según la lista oficial de Play! Pokémon
// (https://www.pokemon.com/us/play-pokemon/about/pokemon-tcg-banned-card-list,
// consultada el 23/11/2026): Standard y Unlimited no tienen ninguna.
//
// La lista oficial nombra impresiones concretas; acá van con su id de TCGdex
// (serial_set). TCGdex marca mal varias como legales (Hex Maniac, el
// Marshadow de Shining Legends, el Sableye de Dark Explorers…), por eso la
// lista vive en el GameSpec y no se confía en el dato del proveedor.
var pokemonBanned = map[string]map[string]bool{
	"expanded": setOf(
		"bw3-67", "bw5-110", // Archeops
		"sm10-165",                     // Chip-Chip Ice Axe
		"xy9-98", "xy9-98a", "xy9-98b", // Delinquent
		"sm12-83",                                                       // Duskull
		"sm6-83",                                                        // Flabébé
		"swsh2-22", "swsh4.5sv-SV013", "swsh10tg-TG02", "swshp-SWSH022", // Flapple
		"xy7-74",             // Forest of Giant Plants
		"bw9-101", "bw9-115", // Ghetsis
		"xy7-75", "xy7-75a", // Hex Maniac
		"sm12-194", "sm12-265", // Island Challenge Amulet
		"sm115-58", "sm115-68", // Jessie & James
		"sm10-178", "sm115-60", // Lt. Surge's Strategy
		"xy4-99", "xy4-118", // Lysandre's Trump Card
		"sm3.5-45", "smp-SM85", // Marshadow
		"xy5-133", "xy5-158", // Maxie's Hidden Ball Trick
		"swsh7-83", "swsh7-185", "swsh7-186", // Medicham V
		"xy2-23",           // Milotic
		"sm10-78",          // Mismagius
		"sm5-114",          // Oranguru
		"xy9-109",          // Puzzle of Time
		"xy1-124", "g1-71", // Red Card
		"sm11-206", "sm11-206a", "sm11-253", // Reset Stamp
		"bw5-62",                 // Sableye
		"swsh2-165", "swsh2-207", // Scoop Up Net
		"xy6-77", "xy6-77a", "xy6-106", // Shaymin-EX
		"sm8-90", "sm8-91", // Unown (Lost Thunder 90 y 91)
	),
}

func setOf(items ...string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

// pokemonBannedIn: la impresión está prohibida en el formato.
func pokemonBannedIn(format, serialSet string) bool {
	return pokemonBanned[format][serialSet]
}
