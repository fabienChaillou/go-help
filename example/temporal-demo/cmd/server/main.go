package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"go.temporal.io/sdk/client"

	"github.com/example/temporal-demo/server"
)

func main() {
	c, err := client.Dial(client.Options{HostPort: getenv("TEMPORAL_ADDRESS", client.DefaultHostPort)})
	if err != nil {
		log.Fatalf("connexion Temporal impossible: %v", err)
	}
	defer c.Close()

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Greeting API", "1.0.0"))
	server.Register(api, server.NewHandler(server.NewTemporalService(c), 10*time.Second))

	addr := getenv("HTTP_ADDR", ":8080")
	log.Printf("server HTTP sur %s (docs: http://localhost%s/docs)", addr, addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
