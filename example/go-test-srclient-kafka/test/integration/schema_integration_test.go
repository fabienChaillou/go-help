//go:build integration

// Tests d'intégration : vrais Kafka + Schema Registry (docker compose up -d).
//
//	make integration
package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/IBM/sarama"
	"github.com/gin-gonic/gin"
	"github.com/riferrei/srclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/example/schema-api/internal/server"
	"github.com/example/schema-api/internal/service"
)

const apiKey = "it-secret"

const userSchema = `{"type":"record","name":"User","fields":[{"name":"id","type":"string"}]}`

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// setup démarre l'API (vrais clients) dans un httptest.Server.
func setup(t *testing.T) (*httptest.Server, sarama.ClusterAdmin) {
	t.Helper()
	brokers := strings.Split(getenv("KAFKA_BROKERS", "localhost:9092"), ",")
	registryURL := getenv("SCHEMA_REGISTRY_URL", "http://localhost:8081")

	cfg := sarama.NewConfig()
	cfg.Version = sarama.V3_6_0_0
	admin, err := sarama.NewClusterAdmin(brokers, cfg)
	require.NoError(t, err, "Kafka joignable ? (docker compose up -d)")
	t.Cleanup(func() { _ = admin.Close() })

	registry := srclient.CreateSchemaRegistryClient(registryURL)
	registry.CachingEnabled(false) // on veut voir l'état réel du registry

	gin.SetMode(gin.TestMode)
	r := server.New(service.New(registry, admin), server.Config{
		APIKey: apiKey,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	ts := httptest.NewServer(r)
	t.Cleanup(ts.Close)
	return ts, admin
}

func call(t *testing.T, ts *httptest.Server, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func topicExists(t *testing.T, admin sarama.ClusterAdmin, topic string) bool {
	topics, err := admin.ListTopics()
	require.NoError(t, err)
	_, ok := topics[topic]
	return ok
}

func TestSchemaCRUD(t *testing.T) {
	ts, admin := setup(t)
	topic := fmt.Sprintf("it-users-%d", time.Now().UnixNano())

	// CREATE
	resp, body := call(t, ts, http.MethodPost, "/schemas", map[string]any{
		"topic": topic, "schemaType": "AVRO", "schema": userSchema, "partitions": 1, "replicationFactor": 1,
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode, string(body))
	assert.Contains(t, string(body), `"subject":"`+topic+`-value"`)
	assert.Contains(t, string(body), `"version":1`)
	assert.Eventually(t, func() bool { return topicExists(t, admin, topic) }, 10*time.Second, 200*time.Millisecond,
		"le topic doit être créé par sarama")

	// GET
	resp, body = call(t, ts, http.MethodGet, "/schemas/"+topic, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	assert.Contains(t, string(body), `"schemaType":"AVRO"`)

	// LIST
	resp, body = call(t, ts, http.MethodGet, "/schemas", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, string(body), `"`+topic+`"`)

	// DELETE (subject hard delete + topic)
	resp, body = call(t, ts, http.MethodDelete, "/schemas/"+topic+"?permanent=true&deleteTopic=true", nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, string(body))

	// GET après suppression -> 404
	resp, _ = call(t, ts, http.MethodGet, "/schemas/"+topic, nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.Eventually(t, func() bool { return !topicExists(t, admin, topic) }, 10*time.Second, 200*time.Millisecond,
		"le topic doit être supprimé")
}

func TestGetUnknown_404(t *testing.T) {
	ts, _ := setup(t)
	resp, _ := call(t, ts, http.MethodGet, "/schemas/does-not-exist", nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestUnauthorized_401(t *testing.T) {
	ts, _ := setup(t)
	resp, err := http.Get(ts.URL + "/schemas")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}
