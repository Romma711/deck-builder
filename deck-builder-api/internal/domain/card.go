package domain

// Card es una carta del catálogo multi-TCG.
//
// Modelo HÍBRIDO (decisión de la Fase 4):
//   - Columnas comunes consultables: Name, SerialSet, Image.
//   - Attributes (JSONB): lo específico de cada juego — mana_value/colors de
//     MTG, hp/types de Pokémon, atk/def de Yu-Gi-Oh, power/type de
//     One Piece. Su esquema lo define el GameSpec de cada juego.
//
// Los tags json definen el esquema persistido en la columna attributes.
type Card struct {
	ID         string
	GameID     string
	Name       string
	SerialSet  string
	Variant    string // "" = impresión normal; artes alternativos/paralelos
	Image      string
	Attributes map[string]any
	// ExternalID es el id de la carta en su proveedor (p. ej. Scryfall).
	// Vacío en cartas creadas a mano desde el editor.
	ExternalID string
}

// CardEntry es una carta del mazo con su cantidad.
type CardEntry struct {
	Card     Card   `json:"card"`
	Quantity int    `json:"quantity"`
	Zone     string `json:"zone"` // parte del mazo: ZoneMain, ZoneExtra o ZoneSide
}

// Partes de un mazo. Casi todos los juegos usan solo el principal; Yu-Gi-Oh!
// suma el Extra Deck y el Side Deck. El tamaño del formato cuenta solo el
// principal.
const (
	ZoneMain  = "main"
	ZoneExtra = "extra"
	ZoneSide  = "side"
)

// EntryZone devuelve la parte de la entrada ("" = principal).
func (e CardEntry) EntryZone() string {
	if e.Zone == "" {
		return ZoneMain
	}
	return e.Zone
}
