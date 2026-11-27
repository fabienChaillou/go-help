.PHONY: tidy run test integration up down

tidy:
	go mod tidy

run:
	go run ./cmd/server

test: ## tests unitaires (aucune dépendance externe)
	go test -race -cover ./...

up:
	docker compose up -d --wait

down:
	docker compose down -v

integration: up ## tests d'intégration (Kafka + Schema Registry)
	go test -race -tags=integration -count=1 ./test/integration/...
