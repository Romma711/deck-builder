package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Romma711/deck-builder/internal/domain"
	"github.com/Romma711/deck-builder/internal/ports"
)

// mediaPathPrefix: imágenes propias, con su propio cupo de rate limit (una
// búsqueda pide decenas de miniaturas juntas).
const mediaPathPrefix = "/media/"

// Claves válidas por proveedor: nunca se arma una ruta con barras ni "..".
var (
	// passcode de Yu-Gi-Oh!: solo dígitos.
	ygoImageFile = regexp.MustCompile(`^(\d{1,12})\.jpg$`)
	// Nombre del archivo en optcgapi ("OP01-001_p1", "El_Thor_Premium_…_Vol._2-_img").
	opImageFile = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{0,150})\.jpg$`)
)

// MediaStores son los cachés de imágenes que sirve la API (nil = sin ruta).
type MediaStores struct {
	YuGiOh   ports.CardImageStore
	OnePiece ports.CardImageStore
}

// RegisterMediaRoutes sirve las imágenes guardadas (públicas):
//
//	GET /media/ygo/{passcode}.jpg
//	GET /media/op/{archivo}.jpg
//
// La primera vez la baja del proveedor; después sale del disco. Los
// navegadores la guardan 30 días (la imagen de una carta no cambia).
func RegisterMediaRoutes(engine *gin.Engine, stores MediaStores) {
	if stores.YuGiOh != nil {
		engine.GET(mediaPathPrefix+"ygo/:file", serveImage(stores.YuGiOh, ygoImageFile))
	}
	if stores.OnePiece != nil {
		engine.GET(mediaPathPrefix+"op/:file", serveImage(stores.OnePiece, opImageFile))
	}
}

func serveImage(store ports.CardImageStore, pattern *regexp.Regexp) gin.HandlerFunc {
	return func(c *gin.Context) {
		m := pattern.FindStringSubmatch(c.Param("file"))
		if m == nil || strings.Contains(m[1], "..") {
			c.Status(http.StatusNotFound)
			return
		}
		path, err := store.Path(c.Request.Context(), m[1])
		switch {
		case errors.Is(err, domain.ErrNotFound):
			c.Status(http.StatusNotFound)
			return
		case err != nil:
			c.Status(http.StatusBadGateway)
			return
		}
		c.Header("Cache-Control", "public, max-age=2592000, immutable")
		c.Header("Content-Type", "image/jpeg")
		c.File(path)
	}
}

// isMediaPath: la ruta es una imagen propia.
func isMediaPath(path string) bool { return strings.HasPrefix(path, mediaPathPrefix) }
