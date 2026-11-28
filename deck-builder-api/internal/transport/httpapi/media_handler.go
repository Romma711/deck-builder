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

// passcode de Yu-Gi-Oh!: solo dígitos (nunca se arma una ruta con otra cosa).
var ygoImageFile = regexp.MustCompile(`^(\d{1,12})\.jpg$`)

// RegisterMediaRoutes sirve las imágenes de Yu-Gi-Oh!:
//
//	GET /media/ygo/{passcode}.jpg (público)
//
// La primera vez la baja del proveedor; después sale del disco. Los
// navegadores la guardan 30 días (la imagen de una carta no cambia).
func RegisterMediaRoutes(engine *gin.Engine, ygo ports.CardImageStore) {
	engine.GET(mediaPathPrefix+"ygo/:file", func(c *gin.Context) {
		m := ygoImageFile.FindStringSubmatch(c.Param("file"))
		if m == nil {
			c.Status(http.StatusNotFound)
			return
		}
		path, err := ygo.Path(c.Request.Context(), m[1])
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
	})
}

// isMediaPath: la ruta es una imagen propia.
func isMediaPath(path string) bool { return strings.HasPrefix(path, mediaPathPrefix) }
