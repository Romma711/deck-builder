package ports

import (
	"context"

	"github.com/Romma711/deck-builder/internal/domain"
)

// CardFilter acumula criterios de búsqueda del catálogo (AND).
type CardFilter struct {
	GameCode string // "mtg", "pokemon"...
	Query    string // búsqueda por nombre (subcadena)
	Limit    int    // 0 = default
	Offset   int
}

// CardKey es la identidad de una carta dentro de un juego.
type CardKey struct {
	Name, SerialSet, Variant string
}

// CardRepository gestiona el catálogo de cartas normalizado.
type CardRepository interface {
	// Upsert inserta la carta si no existe (identidad: game_id + name +
	// serial_set) y devuelve siempre el registro persistido con su ID.
	Upsert(ctx context.Context, card *domain.Card) (*domain.Card, error)
	FindByID(ctx context.Context, id string) (*domain.Card, error)
	// FindByIdentities devuelve las cartas del catálogo con esas identidades
	// (nombre + serial_set + variant); las que no existen no vienen.
	FindByIdentities(ctx context.Context, gameID string, keys []CardKey) ([]domain.Card, error)
	// FindByExternalID busca por el id del proveedor; domain.ErrNotFound si no está.
	FindByExternalID(ctx context.Context, gameID, externalID string) (*domain.Card, error)
	Find(ctx context.Context, filter CardFilter) ([]domain.Card, int, error) // cards, total

	// UpsertSynced inserta o ACTUALIZA un lote de cartas del proveedor
	// (identidad: game_id + name + serial_set + variant). Devuelve cuántas
	// filas cambiaron (altas o datos distintos); las iguales no cuentan.
	UpsertSynced(ctx context.Context, cards []domain.Card) (int, error)

	// FindNames devuelve nombres distintos que contienen query, primero los
	// que empiezan con query (para agrupar resultados de búsqueda).
	FindNames(ctx context.Context, gameID, query string, limit int) ([]string, error)

	// FindPrints devuelve todas las impresiones de los nombres dados.
	FindPrints(ctx context.Context, gameID string, names []string) ([]domain.Card, error)

	// CountSynced cuenta las cartas del juego que vinieron de un proveedor.
	CountSynced(ctx context.Context, gameID string) (int, error)

	// RemoveStale borra las cartas sincronizadas del juego cuyo id externo no
	// está en seen (el proveedor ya no las manda). Las que usa algún mazo se
	// conservan (la base lo impide) y se cuentan en kept.
	RemoveStale(ctx context.Context, gameID string, seen []string) (removed, kept int, err error)
}
