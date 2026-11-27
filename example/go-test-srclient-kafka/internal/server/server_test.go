package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/example/schema-api/internal/server"
	"github.com/example/schema-api/internal/service"
)

// stubService : implémentation minimale pour vérifier le câblage Gin + humagin + middlewares.
type stubService struct{}

func (stubService) Create(context.Context, service.CreateParams) (*service.Schema, error) {
	return &service.Schema{}, nil
}
func (stubService) Get(context.Context, string) (*service.Schema, error) {
	return nil, service.ErrNotFound
}
func (stubService) List(context.Context) ([]string, error)           { return []string{"users"}, nil }
func (stubService) Delete(context.Context, string, bool, bool) error { return nil }

func newServer() *gin.Engine {
	gin.SetMode(gin.TestMode)
	return server.New(stubService{}, server.Config{
		APIKey: "secret",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func do(r http.Handler, method, path, key string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestServer_Wiring(t *testing.T) {
	r := newServer()

	ok := do(r, http.MethodGet, "/schemas", "secret")
	assert.Equal(t, http.StatusOK, ok.Code)
	assert.NotEmpty(t, ok.Header().Get("X-Request-ID"), "middleware Gin appliqué")

	assert.Equal(t, http.StatusUnauthorized, do(r, http.MethodGet, "/schemas", "").Code, "middleware Huma appliqué")
	assert.Equal(t, http.StatusNotFound, do(r, http.MethodGet, "/schemas/x", "secret").Code)

	// La doc OpenAPI n'est pas protégée par la clé.
	assert.Equal(t, http.StatusOK, do(r, http.MethodGet, "/openapi.json", "").Code)
}
