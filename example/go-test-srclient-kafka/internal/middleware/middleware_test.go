package middleware_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/example/schema-api/internal/middleware"
)

func init() { gin.SetMode(gin.TestMode) }

// ---- Middlewares Gin ----

func newGin() *gin.Engine {
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.Logger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, c.GetString(middleware.RequestIDHeader)) })
	return r
}

func TestRequestID_Generated(t *testing.T) {
	rec := httptest.NewRecorder()
	newGin().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

	id := rec.Header().Get(middleware.RequestIDHeader)
	assert.NotEmpty(t, id)
	assert.Equal(t, id, rec.Body.String())
}

func TestRequestID_Propagated(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(middleware.RequestIDHeader, "abc-123")
	rec := httptest.NewRecorder()
	newGin().ServeHTTP(rec, req)

	assert.Equal(t, "abc-123", rec.Header().Get(middleware.RequestIDHeader))
}

// ---- Middleware Huma (testé avec humatest) ----

func newHuma(t *testing.T, key string) humatest.TestAPI {
	_, api := humatest.New(t)
	api.UseMiddleware(middleware.APIKey(api, key))
	huma.Get(api, "/secure", func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	return api
}

func TestAPIKey(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		header []any
		want   int
	}{
		{"désactivé", "", nil, http.StatusNoContent},
		{"clé absente", "secret", nil, http.StatusUnauthorized},
		{"mauvaise clé", "secret", []any{"X-API-Key: wrong"}, http.StatusUnauthorized},
		{"bonne clé", "secret", []any{"X-API-Key: secret"}, http.StatusNoContent},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := newHuma(t, tc.key).Get("/secure", tc.header...)
			assert.Equal(t, tc.want, resp.Code)
		})
	}
}
