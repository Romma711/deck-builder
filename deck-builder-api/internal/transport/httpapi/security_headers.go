package httpapi

import "github.com/gin-gonic/gin"

// securityHeaders agrega los headers de seguridad de una API JSON (y de las
// imágenes de /media). En producción Caddy también los pone, pero la API no
// depende de eso: si alguna vez queda expuesta sin el proxy, siguen ahí.
// HSTS lo agrega solo quien termina TLS (Caddy), no la API.
func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		// El navegador respeta el Content-Type: un JSON nunca se ejecuta como script.
		h.Set("X-Content-Type-Options", "nosniff")
		// Ninguna respuesta de la API se muestra dentro de un iframe.
		h.Set("X-Frame-Options", "DENY")
		// Las respuestas no cargan nada: si alguien abre una en el navegador,
		// no puede ejecutar ni pedir recursos.
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		c.Next()
	}
}
