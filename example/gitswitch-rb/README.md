Je crée un petit module autonome. Le workflow prend seulement la branche cible. L'activity vérifie l'état du dépôt, ajoute la branche au refspec de `origin`, bascule dessus, et revient à l'état initial (branche et refspec) en cas d'erreur.

Le module est dans `gitswitch.zip`. **Les tests Go n'ont pas encore tourné** : mon environnement ne peut toujours pas télécharger les modules Go, donc rien n'a été compilé ni testé. J'ai seulement vérifié le formatage (`gofmt`) et rejoué à la main, sur un vrai clone `--single-branch`, la séquence git de l'activity et celle du rollback. Les deux se comportent comme prévu.

```bash
go mod tidy && go test ./...
```

Le workflow prend seulement la branche : `SwitchBranchWorkflow(ctx, "feature")`. Le chemin du dépôt est dans la config du worker :

```go
w.RegisterWorkflow(gitswitch.SwitchBranchWorkflow)
w.RegisterActivity(&gitswitch.Activities{Runner: gitswitch.ExecRunner{}, RepoPath: "/data/repo"})
```

**Ce que fait l'activity `SwitchBranch`**

1. **Elle sauvegarde l'état initial** : la branche courante (ou le SHA si HEAD est détaché) et les refspecs de `origin`.
2. **Elle fait des vérifications sans rien modifier.** Ces erreurs ne sont pas relancées par Temporal :
   - modifications locales en cours → `DirtyWorkingTree`
   - branche absente du remote (vérifiée par `git ls-remote`) → `BranchNotOnRemote`
   - nom de branche vide ou commençant par `-` → `InvalidInput`
3. **Elle bascule** :
   - `git remote set-branches --add origin <branch>` : la branche est **ajoutée** au refspec, la branche initiale reste suivie. Rien n'est créé sur le remote.
   - `git fetch` de cette seule branche
   - `git checkout -B <branch> origin/<branch>`
4. **Si l'étape 3 échoue, elle fait un rollback** : `git checkout -f <branche initiale>` et restauration exacte des refspecs d'origine.
   - Le rollback utilise un contexte détaché, pour s'exécuter même si l'activity a dépassé son timeout.
   - Si le rollback réussit, l'erreur reste retryable (une coupure réseau, par exemple), et Temporal relance jusqu'à 3 fois.
   - Si le rollback échoue lui aussi, l'erreur `RollbackFailed` n'est pas relancée, parce que l'état du dépôt est alors incertain.

**Les tests**
- **Tests unitaires** (`activity_test.go`) avec un faux runner qui vérifie la liste exacte des commandes git :
  - succès
  - refspec déjà présent (pas ajouté deux fois)
  - entrée invalide, dépôt modifié, branche absente
  - rollback après l'échec de chacune des 3 étapes
  - rollback depuis un HEAD détaché
  - échec du rollback
- **Tests d'intégration** (`integration_test.go`) avec un vrai git :
  - switch réussi
  - échec injecté sur le checkout, puis retour vérifié sur `main` avec le refspec d'origine
  - branche inexistante, dépôt laissé intact
- **Tests du workflow** (`workflow_test.go`) :
  - succès
  - erreur retryable relancée 3 fois
  - erreur non-retryable arrêtée au premier essai

Si la branche locale cible a été créée juste avant l'échec, le rollback la laisse en place. C'est sans effet sur la branche courante, mais je peux ajouter sa suppression si tu préfères un état strictement identique.