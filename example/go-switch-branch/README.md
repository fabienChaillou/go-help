Je prépare un petit package Go (activity + workflow + tests) et je vérifie que les tests passent.

proxy.golang.org est dans NO_PROXY mais n'est pas résolvable en direct ; je force le passage par le proxy pour Go.

Voici le package `gitswitch` en 4 fichiers. Attention : **je n'ai pas pu lancer `go test`**. Mon environnement bloque le téléchargement des modules Go (proxy.golang.org, go.temporal.io et sum.golang.org). Ce que j'ai vérifié : le code passe `gofmt`, et j'ai rejoué à la main la séquence git exacte sur un vrai clone `--single-branch`. Le HEAD arrive bien sur le bon commit, l'upstream est `origin/feature` et le refspec est bien remplacé.

**Ce que fait l'activity `SwitchBranch`**

Un clone `--single-branch` n'a qu'un seul refspec de fetch. Un simple `git checkout autre-branche` échoue donc. L'activity enchaîne trois commandes :
1. `git remote set-branches origin <branch>` remplace le refspec par la nouvelle branche.
2. `git fetch --prune [--depth N] origin +refs/heads/<b>:refs/remotes/origin/<b>` récupère seulement cette branche.
3. `git checkout -B <b> origin/<b>` crée ou réinitialise la branche locale, avec l'upstream configuré.

Elle renvoie ensuite la branche et le SHA du HEAD.

**Pourquoi c'est facile à tester**
- Les commandes passent par une interface `CommandRunner`. En prod, on injecte `ExecRunner`. En test unitaire, un `fakeRunner` enregistre les commandes, ce qui permet de vérifier la séquence exacte sans git.
- Si l'entrée est invalide (chemin vide, branche vide ou commençant par `-`, depth négatif), l'activity renvoie une erreur **non-retryable**. Temporal ne relance donc pas pour rien, et ça empêche aussi l'injection d'options git.
- `activity_test.go` contient les tests unitaires et un test d'intégration avec un vrai git (dépôt local, clone single-branch, puis switch).
- `workflow_test.go` teste le workflow avec `testsuite` et une activity mockée : un cas de succès, et un cas où les 3 retries échouent.

**Câblage du worker**
```go
w := worker.New(c, "git-ops", worker.Options{})
w.RegisterWorkflow(gitswitch.SwitchBranchWorkflow)
w.RegisterActivity(&gitswitch.Activities{Runner: gitswitch.ExecRunner{}})
```

**Pour l'installer chez toi**
```bash
go mod init <ton-module>
go get go.temporal.io/sdk github.com/stretchr/testify
go test ./...
```

**À garder en tête**
- L'activity travaille sur le disque local. Elle doit donc s'exécuter sur le worker qui possède le clone : prévois une task queue dédiée par hôte, ou une session Temporal.
- Deux switches en parallèle sur le même dépôt vont entrer en conflit sur le verrou git. Si ça peut arriver, sérialise-les, par exemple avec un workflow ID dérivé du chemin du dépôt.