package main

import (
	"log/slog"
	"os"
	"strings"

	"github.com/IBM/sarama"
	"github.com/riferrei/srclient"

	"github.com/example/schema-api/internal/server"
	"github.com/example/schema-api/internal/service"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	brokers := strings.Split(getenv("KAFKA_BROKERS", "localhost:9092"), ",")
	registryURL := getenv("SCHEMA_REGISTRY_URL", "http://localhost:8081")
	addr := getenv("HTTP_ADDR", ":8080")

	// Client Kafka admin (sarama)
	cfg := sarama.NewConfig()
	cfg.Version = sarama.V3_6_0_0
	admin, err := sarama.NewClusterAdmin(brokers, cfg)
	if err != nil {
		log.Error("kafka admin", "err", err)
		os.Exit(1)
	}
	defer admin.Close()

	// Client Schema Registry (srclient)
	registry := srclient.CreateSchemaRegistryClient(registryURL)

	svc := service.New(registry, admin)
	r := server.New(svc, server.Config{APIKey: os.Getenv("API_KEY"), Logger: log})

	log.Info("listening", "addr", addr)
	if err := r.Run(addr); err != nil {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
