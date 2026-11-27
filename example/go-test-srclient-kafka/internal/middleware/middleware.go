// Package middleware contient :
//   - des middlewares Gin (appliqués à tout le routeur, via humagin) ;
//   - un middleware Huma (appliqué uniquement aux opérations Huma).
package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
)

const RequestIDHeader = "X-Request-ID"

// RequestID (Gin) : réutilise ou génère un X-Request-ID et le renvoie dans la réponse.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(RequestIDHeader)
		if id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		c.Set(RequestIDHeader, id)
		c.Header(RequestIDHeader, id)
		c.Next()
	}
}

// Logger (Gin) : log structuré de chaque requête.
func Logger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("http request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"duration", time.Since(start),
			"request_id", c.GetString(RequestIDHeader),
		)
	}
}

const APIKeyHeader = "X-API-Key"

// APIKey (Huma) : refuse les appels sans la bonne clé. Désactivé si key == "".
// Il ne s'applique pas à /docs ni /openapi.json (qui ne sont pas des opérations Huma).
func APIKey(api huma.API, key string) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if key == "" || ctx.Header(APIKeyHeader) == key {
			next(ctx)
			return
		}
		_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "missing or invalid API key")
	}
}
