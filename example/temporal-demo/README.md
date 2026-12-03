# temporal-demo

Deux applications :

- **server** (`cmd/server`) : API HTTP Huma qui démarre le workflow `GreetWorkflow` et récupère son résultat ou son erreur.
- **worker** (`cmd/worker`) : écoute la task queue `greeting-task-queue` et exécute le workflow et l'activity `Greet`.

Le server n'importe pas le code du worker : il ne connaît que le contrat défini dans `shared/` (nom du workflow, task queue, types, types d'erreurs).

```
shared/      contrat server <-> worker
workflows/   workflow + activity (code du worker) + tests
server/      service Temporal, mapping des erreurs, API Huma + tests
cmd/server   main du server
cmd/worker   main du worker
```

## Lancer

```bash
go mod tidy
temporal server start-dev          # Temporal + UI sur http://localhost:8233
go run ./cmd/worker                # terminal 2
go run ./cmd/server                # terminal 3 (docs OpenAPI : http://localhost:8080/docs)
```

## Tests

```bash
go test ./...
```

Aucun serveur Temporal n'est nécessaire : les workflows et activities sont testés avec `testsuite`, et l'API avec `humatest` plus un faux `Service`.

## Utilisation

```bash
# Synchrone : attend le résultat (10 s max, sinon 202 RUNNING)
curl -s -XPOST 'localhost:8080/greetings?wait=true' -d '{"name":"Alice","lang":"en"}'
# 200 {"workflowId":"...","status":"COMPLETED","result":{"message":"Hello Alice !"}}

curl -s -XPOST 'localhost:8080/greetings?wait=true' -d '{"name":"Alice","lang":"xx"}'
# 422 {"workflowId":"...","error":{"type":"UNSUPPORTED_LANG","message":"unsupported language: \"xx\"","retryable":false}}

# Asynchrone : démarre puis on poll
curl -s -XPOST 'localhost:8080/greetings' -d '{"id":"greet-1","name":"Alice"}'
# 202 {"workflowId":"greet-1","status":"RUNNING"}
curl -s localhost:8080/greetings/greet-1
# 200 {"workflowId":"greet-1","status":"COMPLETED","result":{...}}  ou  status FAILED + error
```

### Consulter l'état Temporal d'un workflow

`GET /workflows/{id}[?runId=...]` appelle `DescribeWorkflowExecution`. Si le workflow est terminé, la route appelle aussi `Get` pour récupérer son résultat ou son erreur.

```bash
curl -s localhost:8080/workflows/greet-1
```

- `RUNNING` : `pendingActivities` liste les activities en cours, avec leur tentative et la `lastFailure` du dernier retry.
- `COMPLETED` : `result` contient le résultat.
- `FAILED`, `TIMED_OUT`, `CANCELED`, `TERMINATED` : `error` contient `{type, message, retryable}`.
- Workflow inconnu : 404.

```json
{
  "workflowId": "greet-1", "runId": "…", "type": "GreetWorkflow",
  "status": "RUNNING", "startTime": "…", "historyLength": 11,
  "pendingActivities": [{
    "activityId": "5", "type": "Greet", "state": "Scheduled",
    "attempt": 2, "maxAttempts": 3,
    "lastFailure": {"type": "TRANSIENT", "message": "db down", "retryable": true}
  }]
}
```

## Mapping des erreurs

| Erreur Temporal                                | Type                 | HTTP |
|------------------------------------------------|----------------------|------|
| `ApplicationError` (levée dans activity/workflow) | `Type()` de l'erreur | 422  |
| `TimeoutError`                                 | `TIMEOUT`            | 504  |
| `CanceledError` / `TerminatedError`            | `CANCELED` / `TERMINATED` | 409 |
| `WorkflowExecutionAlreadyStarted`              | `ALREADY_STARTED`    | 409  |
| `NotFound`                                     | `NOT_FOUND`          | 404  |
| autre                                          | `INTERNAL`           | 500  |

---

ask
Je te construis un mini-projet Go complet : un serveur HTTP avec Huma, un worker Temporal, et des tests. Je vérifie d'abord l'environnement.

proxy.golang.org est en no_proxy mais ne résout pas en direct ; je force le passage par le proxy pour Go.

Maintenant le côté server : service Temporal, classification des erreurs, et API Huma.

Le projet est dans `temporal-demo.zip`. Je n'ai pas pu lancer `go test` : cet environnement n'a pas accès à proxy.golang.org, donc les dépendances n'ont pas pu être téléchargées. Le code est formaté avec gofmt et sa syntaxe est valide, mais ni la compilation ni les tests n'ont tourné. Lance `go mod tidy && go test ./...` chez toi en premier.

## Pourquoi tu ne reçois pas les erreurs aujourd'hui

`ExecuteWorkflow` ne fait qu'**envoyer** le workflow à Temporal. Il renvoie un `WorkflowRun` tout de suite, sans attendre que le worker ait exécuté quoi que ce soit. Pour avoir le résultat ou l'erreur, il faut appeler `Get` :

```go
run, err := c.ExecuteWorkflow(ctx, opts, "GreetWorkflow", in) // erreur d'ENVOI seulement
var out GreetOutput
err = run.Get(ctx, &out) // bloque jusqu'à la fin → résultat OU erreur du worker
```

L'erreur reçue est une chaîne `WorkflowExecutionError → ActivityError → ApplicationError`. `errors.As(err, &appErr)` parcourt toute la chaîne. Tu retrouves donc côté server le `Type()` et le `Message()` levés dans l'activity par le worker.

Trois pièges que le projet évite :
- **Pas de `MaximumAttempts` dans la `RetryPolicy`** : une erreur retryable est retentée à l'infini, et `Get` ne rend jamais la main. C'est souvent la vraie cause du « je ne reçois pas l'erreur ».
- **Erreurs métier** : il faut les lever avec `temporal.NewNonRetryableApplicationError(msg, "TYPE", nil)` pour qu'elles remontent tout de suite, avec un type exploitable.
- **ID de workflow déjà utilisé** : par défaut, `ExecuteWorkflow` renvoie le run existant sans erreur. Avec `WorkflowExecutionErrorWhenAlreadyStarted: true`, tu obtiens une vraie erreur 409.

## Ce que fait le projet

| Endpoint | Comportement |
|---|---|
| `POST /greetings?wait=true` | Attend le résultat (10 s max). Renvoie 200 avec le résultat, une erreur mappée (422 / 504 / 409…), ou 202 `RUNNING` si le workflow dure trop longtemps |
| `POST /greetings` | Asynchrone : renvoie 202 avec le `workflowId` |
| `GET /greetings/{id}` | Renvoie `RUNNING`, `COMPLETED` avec `result`, ou `FAILED` avec `error {type, message, retryable}` |

Le server ne connaît que le contrat défini dans `shared/` (nom du workflow, task queue, types) et n'importe pas le code du worker.

**Tests** (aucun serveur Temporal nécessaire) :
- `workflows/` : l'activity (succès et erreurs métier), le workflow (succès, propagation de l'erreur, retry transitoire puis succès, abandon après 3 tentatives).
- `server/errors_test.go` : le mapping des erreurs, y compris sur la **vraie** chaîne d'erreurs produite par le workflow dans `testsuite`.
- `server/api_test.go` : les handlers Huma via `humatest` avec un faux `Service` (async, sync OK, erreur métier, timeout → 202, 409, 404, validation).

Pour le lancer en local : `temporal server start-dev`, puis `go run ./cmd/worker` et `go run ./cmd/server`. Le README contient des exemples `curl`.

Si un test casse à cause d'une différence de version du SDK, colle-moi l'erreur et je corrige.

J'ajoute une route `GET /workflows/{id}` qui interroge l'API de Temporal (`DescribeWorkflowExecution`) et renvoie l'état complet du workflow. Si le workflow est terminé, elle renvoie aussi son résultat ou son erreur. S'il tourne encore, elle renvoie les activities en cours avec leur dernière erreur de retry.

J'ai ajouté la route `GET /workflows/{id}` (avec un paramètre `?runId=` optionnel) ; le projet mis à jour est dans `temporal-demo.zip`. Comme avant, je n'ai pas pu compiler ni lancer les tests ici, car les dépendances Go ne se téléchargent pas dans cet environnement. Le code est seulement formaté avec gofmt. Lance `go mod tidy && go test ./...` chez toi.

## Ce que fait la route

1. Elle appelle **`DescribeWorkflowExecution`** sur Temporal pour lire le statut, les dates de début et de fin, et la liste des activities en cours.
2. **Si le workflow est terminé**, elle appelle aussi `GetWorkflow(...).Get()`, qui répond immédiatement dans ce cas, pour récupérer le résultat ou l'erreur. L'erreur passe par le même `Classify` que le reste du server.

| Statut Temporal | Ce que contient la réponse |
|---|---|
| `RUNNING` | `pendingActivities` avec `attempt`, `maxAttempts` et `lastFailure` |
| `COMPLETED` | `result` |
| `FAILED`, `TIMED_OUT`, `CANCELED`, `TERMINATED` | `error {type, message, retryable}` |
| `CONTINUED_AS_NEW` | statut seul (`Get` suivrait le run suivant et pourrait bloquer) |
| workflow inconnu | 404 `NOT_FOUND` |

Le cas le plus utile est `RUNNING` : une activity qui échoue et se fait retenter n'apparaît pas encore comme une erreur du workflow. Grâce à `lastFailure`, tu vois quand même l'erreur en cours, par exemple `"TRANSIENT: db down"`, tentative 2 sur 3.

## Fichiers modifiés

- **`server/describe.go`** (nouveau) : les types `WorkflowState` et `PendingActivity`, la méthode `TemporalService.Describe`, et la conversion de la réponse protobuf en JSON (`toWorkflowState`, `failureToError`).
- **`server/service.go`** : `Describe` ajouté à l'interface `Service`.
- **`server/api.go`** : la route et son handler.
- **`server/describe_test.go`** (nouveau) :
  - la conversion protobuf, testée sur une vraie réponse Temporal construite à la main (workflow en cours avec une activity en retry, et chaque statut) ;
  - `failureToError` et `hasOutcome` ;
  - la route : en cours, terminée, échouée, 404, et le passage de `runId`.
- **README** : exemple de réponse.

`GET /greetings/{id}` est conservée telle quelle. La nouvelle route en est la version générique et plus détaillée. Si tu préfères n'en garder qu'une, je peux faire reposer `/greetings/{id}` sur `Describe`.
