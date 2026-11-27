package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/example/schema-api/internal/api"
	"github.com/example/schema-api/internal/service"
)

// ---- Mock du service (testify/mock) ----

type mockService struct{ mock.Mock }

func (m *mockService) Create(ctx context.Context, p service.CreateParams) (*service.Schema, error) {
	args := m.Called(ctx, p)
	s, _ := args.Get(0).(*service.Schema)
	return s, args.Error(1)
}

func (m *mockService) Get(ctx context.Context, topic string) (*service.Schema, error) {
	args := m.Called(ctx, topic)
	s, _ := args.Get(0).(*service.Schema)
	return s, args.Error(1)
}

func (m *mockService) List(ctx context.Context) ([]string, error) {
	args := m.Called(ctx)
	t, _ := args.Get(0).([]string)
	return t, args.Error(1)
}

func (m *mockService) Delete(ctx context.Context, topic string, permanent, deleteTopic bool) error {
	return m.Called(ctx, topic, permanent, deleteTopic).Error(0)
}

// ---- Helper : API Huma de test (humatest) ----

func setup(t *testing.T) (humatest.TestAPI, *mockService) {
	t.Helper()
	_, testAPI := humatest.New(t)
	svc := &mockService{}
	api.NewHandler(svc).Register(testAPI)
	t.Cleanup(func() { svc.AssertExpectations(t) })
	return testAPI, svc
}

var sample = &service.Schema{
	ID: 1, Version: 1, Topic: "users", Subject: "users-value", Type: "AVRO", Definition: `"string"`,
}

func TestCreate_201(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Create", mock.Anything, service.CreateParams{
		Topic: "users", Type: "AVRO", Definition: `"string"`, Partitions: 3, ReplicationFactor: 1,
	}).Return(sample, nil)

	resp := testAPI.Post("/schemas", map[string]any{
		"topic": "users", "schemaType": "AVRO", "schema": `"string"`,
		"partitions": 3, "replicationFactor": 1,
	})

	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var body api.SchemaBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	assert.Equal(t, "users-value", body.Subject)
	assert.Equal(t, 1, body.Version)
}

func TestCreate_422_ValidationByHuma(t *testing.T) {
	testAPI, _ := setup(t) // le service ne doit PAS être appelé

	resp := testAPI.Post("/schemas", map[string]any{"topic": "bad topic!", "schema": ""})

	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code)
}

func TestCreate_422_InvalidInputFromService(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Create", mock.Anything, mock.Anything).Return(nil, service.ErrInvalidInput)

	resp := testAPI.Post("/schemas", map[string]any{"topic": "users", "schema": `"string"`})

	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code)
}

func TestGet_200(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Get", mock.Anything, "users").Return(sample, nil)

	resp := testAPI.Get("/schemas/users")

	assert.Equal(t, http.StatusOK, resp.Code)
	assert.Contains(t, resp.Body.String(), `"subject":"users-value"`)
}

func TestGet_404(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Get", mock.Anything, "nope").Return(nil, service.ErrNotFound)

	resp := testAPI.Get("/schemas/nope")

	assert.Equal(t, http.StatusNotFound, resp.Code)
}

func TestList_200(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("List", mock.Anything).Return([]string{"users", "orders"}, nil)

	resp := testAPI.Get("/schemas")

	assert.Equal(t, http.StatusOK, resp.Code)
	assert.JSONEq(t, `{"topics":["users","orders"]}`, extractJSON(t, resp.Body.Bytes(), "topics"))
}

func TestList_500(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("List", mock.Anything).Return(nil, errors.New("registry down"))

	resp := testAPI.Get("/schemas")

	assert.Equal(t, http.StatusInternalServerError, resp.Code)
}

func TestDelete_204(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Delete", mock.Anything, "users", true, true).Return(nil)

	resp := testAPI.Delete("/schemas/users?permanent=true&deleteTopic=true")

	assert.Equal(t, http.StatusNoContent, resp.Code)
}

func TestDelete_404(t *testing.T) {
	testAPI, svc := setup(t)
	svc.On("Delete", mock.Anything, "nope", false, false).Return(service.ErrNotFound)

	resp := testAPI.Delete("/schemas/nope")

	assert.Equal(t, http.StatusNotFound, resp.Code)
}

// extractJSON garde uniquement la clé demandée (Huma ajoute un champ "$schema").
func extractJSON(t *testing.T, raw []byte, key string) string {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	out, _ := json.Marshal(map[string]any{key: m[key]})
	return string(out)
}
