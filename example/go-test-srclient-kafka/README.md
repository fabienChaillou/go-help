# schema-api

CRUD HTTP (Huma v2 + Gin via `humagin`) pour gérer des schémas Kafka :
- **sarama** (`IBM/sarama`) crée / supprime le topic Kafka ;
- **srclient** (`riferrei/srclient`) enregistre / lit / supprime le schéma dans le Schema Registry
  (subject = `<topic>-value`, TopicNameStrategy).

## Arborescence

```
cmd/server/main.go          # point d'entrée : construit les clients sarama + srclient
internal/service/           # logique métier (aucune notion HTTP)
internal/api/               # handlers Huma + modèles I/O (dépendent d'une interface)
internal/middleware/        # middlewares Gin (RequestID, Logger) + Huma (APIKey)
internal/server/            # assemblage Gin + humagin + middlewares + routes
test/integration/           # tests d'intégration (build tag `integration`)
```

Dépendances : `api` → interface `SchemaService` ← `service` → `srclient.ISchemaRegistryClient` + `TopicAdmin` (sous-ensemble de `sarama.ClusterAdmin`).

## Endpoints

| Méthode | Route | Description |
|---|---|---|
| POST | `/schemas` | crée le topic (si absent) et enregistre le schéma |
| GET | `/schemas` | liste les topics ayant un schéma |
| GET | `/schemas/{topic}` | dernière version du schéma |
| DELETE | `/schemas/{topic}?permanent=true&deleteTopic=true` | supprime le subject (soft/hard) et optionnellement le topic |

Doc OpenAPI : http://localhost:8080/docs

## Lancer

```bash
go mod tidy
make up                 # Kafka (KRaft) + Schema Registry
API_KEY=secret make run

curl -X POST localhost:8080/schemas -H 'X-API-Key: secret' -H 'Content-Type: application/json' \
  -d '{"topic":"users","schemaType":"AVRO","schema":"{\"type\":\"record\",\"name\":\"User\",\"fields\":[{\"name\":\"id\",\"type\":\"string\"}]}"}'
curl localhost:8080/schemas/users -H 'X-API-Key: secret'
curl -X DELETE 'localhost:8080/schemas/users?permanent=true&deleteTopic=true' -H 'X-API-Key: secret'
```

## Tests

```bash
make test         # unitaires : service (mock srclient + fake admin), handlers (humatest + testify/mock),
                  # middlewares (gin + humatest), câblage serveur
make integration  # démarre docker compose puis lance les tests taggés `integration`
```
