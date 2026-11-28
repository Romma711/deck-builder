package ports

import "context"

// CardImageStore guarda imágenes de cartas que el proveedor no deja enlazar
// (YGOPRODeck) y devuelve el archivo local, bajándolo la primera vez.
// domain.ErrNotFound si el proveedor no la tiene.
type CardImageStore interface {
	Path(ctx context.Context, id string) (string, error)
}
