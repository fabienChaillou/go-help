J'ai mis tout le projet dans `tfops.zip`, organisé en trois packages. Je n'ai toujours pas pu lancer `go test` ici, car les modules Go ne se téléchargent pas dans mon environnement. Le code est formaté, mais il n'a été ni compilé ni testé. Chez toi :

```bash
go mod tidy && go test ./...
```

**`tffiles` : copie du tfstate et des tfvars**

Le workflow `CopyTerraformFilesWorkflow(ctx, CopyInput{SourcePath, DestPath})` enchaîne deux activities :
- **`FindTerraformFiles`** liste les `*.tfstate` et `*.tfvars` à la racine du dossier source.
  - Il faut au moins un `.tfstate`, sinon l'erreur est non-retryable. Les `.tfvars` sont optionnels.
  - `.tfstate.backup`, `.tf` et les sous-dossiers sont ignorés.
- **`CopyFiles`** copie ces fichiers vers la destination et crée le dossier si besoin.
  - Chaque copie passe par un fichier temporaire puis un `rename`, pour ne jamais laisser un tfstate à moitié écrit.
  - Les permissions sont conservées : un `0600` reste en `0600`.
  - Sont refusés : une source égale à la destination, et les noms de fichier contenant un chemin (`../x`).

Les tests travaillent sur de vrais dossiers temporaires (`t.TempDir()`) : copie, écrasement d'un fichier existant, permissions, aucun fichier temporaire restant, et cas d'erreur. Les tests du workflow vérifient l'enchaînement des deux activities, et que la copie n'est pas lancée si la recherche échoue.

**`api` : un seul endpoint `POST /workflows`**

```json
{"action": "switch-branch", "branch": "feature"}
{"action": "copy-tf-files", "sourcePath": "/a", "destPath": "/b"}
```

- L'endpoint renvoie **202** avec `workflowId` et `runId`, sans attendre la fin du workflow.
- Il renvoie **422** si l'action est inconnue ou s'il manque un champ.
- Le switch utilise un workflow ID fixe, `switch-branch`. Un deuxième switch lancé pendant qu'un premier tourne reçoit donc un **409** au lieu de se battre pour le verrou git.
- Le client Temporal est derrière une interface `WorkflowStarter`. Les tests utilisent `humatest` avec un faux client, sans serveur Temporal.

**Câblage**

```go
// API
r := chi.NewMux()
api.Register(humachi.New(r, huma.DefaultConfig("TF Ops", "1.0.0")),
	&api.Handler{Temporal: c, TaskQueue: "terraform-task-queue"})

// Worker
w.RegisterWorkflow(gitswitch.SwitchBranchWorkflow)
w.RegisterWorkflow(tffiles.CopyTerraformFilesWorkflow)
w.RegisterActivity(&gitswitch.Activities{Runner: gitswitch.ExecRunner{}, RepoPath: "/data/repo", Depth: 1})
w.RegisterActivity(&tffiles.Activities{})
```

**À vérifier au premier `go test`**
- Remplace `example.com/tfops` par le chemin de ton module.
- `env.AssertNotCalled` dans `tffiles/workflow_test.go` : je ne suis pas sûr que cette méthode existe dans ta version du SDK. Si elle ne compile pas, supprime simplement cette ligne. Le test garde son intérêt, puisque `CopyFiles` n'est pas mocké.
- Les activities lisent et écrivent sur le disque du worker. Les chemins envoyés à l'API doivent donc exister sur la machine du worker, pas sur celle de l'API.
