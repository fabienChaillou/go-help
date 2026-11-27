// Package server assemble Gin + Huma (via humagin) + middlewares + handlers.
package server

import (
	"log/slog"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"

	"github.com/example/schema-api/internal/api"
	"github.com/example/schema-api/internal/middleware"
)

type Config struct {
	APIKey string
	Logger *slog.Logger
}

func New(svc api.SchemaService, cfg Config) *gin.Engine {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	r := gin.New()
	// Middlewares Gin : s'appliquent à toutes les routes (y compris /docs).
	r.Use(gin.Recovery(), middleware.RequestID(), middleware.Logger(cfg.Logger))

	// Adapter Huma pour Gin.
	humaAPI := humagin.New(r, huma.DefaultConfig("Schema API", "1.0.0"))

	// Middleware Huma : s'applique aux opérations Huma uniquement.
	humaAPI.UseMiddleware(middleware.APIKey(humaAPI, cfg.APIKey))

	api.NewHandler(svc).Register(humaAPI)
	return r
}
