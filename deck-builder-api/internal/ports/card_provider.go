package ports

import (
	"context"
	"errors"

	"github.com/Romma711/deck-builder/internal/domain"
)

// ErrSkipCard indica que el proveedor excluye una carta a propósito (tokens,
// cartas solo digitales, art series...): no es un error ni va a cuarentena.
var ErrSkipCard = errors.New("carta excluida por el proveedor")

// CardProvider es la fuente externa de cartas de UN juego (Strategy, como los
// GameSpec). Devuelve cartas ya mapeadas al esquema de attributes del juego;
// la validación final la hace el GameSpec.
type CardProvider interface {
	// Name identifica al proveedor ("scryfall").
	Name() string
	// GameCode es el juego que provee ("mtg").
	GameCode() string

	// Each recorre el catálogo completo del proveedor (sincronización
	// masiva) llamando a fn por cada carta. Las cartas excluidas a propósito
	// llegan con err == ErrSkipCard. Si fn devuelve error, se corta.
	Each(ctx context.Context, fn func(card *domain.Card, err error) error) error

	// Search busca en vivo por nombre (respaldo para cartas aún no
	// sincronizadas). Devuelve todas las impresiones de las coincidencias.
	Search(ctx context.Context, query string, limit int) ([]domain.Card, error)

	// Fetch trae una impresión por su id externo (para importarla).
	Fetch(ctx context.Context, externalID string) (*domain.Card, error)
}
