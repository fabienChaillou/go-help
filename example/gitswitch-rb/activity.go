package gitswitch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
)

const Remote = "origin"

// Types d'erreurs non-retryables (visibles côté workflow via ApplicationError.Type()).
const (
	ErrInvalidInput      = "InvalidInput"
	ErrDirtyWorkingTree  = "DirtyWorkingTree"
	ErrBranchNotOnRemote = "BranchNotOnRemote"
	ErrRollbackFailed    = "RollbackFailed"
)

const rollbackTimeout = 30 * time.Second

// Activities porte les dépendances injectées au démarrage du worker.
type Activities struct {
	Runner CommandRunner
}

type SwitchBranchInput struct {
	RepoPath string // chemin du clone existant sur le worker
	Branch   string // branche cible, doit exister sur origin
}

type SwitchBranchOutput struct {
	PreviousRef string // branche (ou SHA si HEAD détaché) avant le switch
	Branch      string
	Commit      string
}

// SwitchBranch bascule le clone --single-branch sur une branche existante du remote.
//
//  1. sauvegarde l'état initial (branche courante + refspecs de origin)
//  2. vérifie : working tree propre, branche présente sur origin
//  3. ajoute la branche au refspec de origin, fetch, checkout
//  4. en cas d'échec à l'étape 3 : retour sur la branche initiale et restauration des refspecs
func (a *Activities) SwitchBranch(ctx context.Context, in SwitchBranchInput) (SwitchBranchOutput, error) {
	if err := validate(in); err != nil {
		return SwitchBranchOutput{}, nonRetryable(ErrInvalidInput, err)
	}
	branch := in.Branch
	r := repo{runner: a.Runner, path: in.RepoPath}

	// 1. état initial
	initial, err := r.currentRef(ctx)
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	refspecs, err := r.fetchRefspecs(ctx)
	if err != nil {
		return SwitchBranchOutput{}, err
	}

	// 2. vérifications (rien n'a encore été modifié)
	status, err := r.git(ctx, "status", "--porcelain")
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	if strings.TrimSpace(status) != "" {
		return SwitchBranchOutput{}, nonRetryable(ErrDirtyWorkingTree, errors.New("working tree has local changes"))
	}
	heads, err := r.git(ctx, "ls-remote", "--heads", Remote, "refs/heads/"+branch)
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	if strings.TrimSpace(heads) == "" {
		return SwitchBranchOutput{}, nonRetryable(ErrBranchNotOnRemote, fmt.Errorf("branch %q not found on %s", branch, Remote))
	}

	// 3. switch, avec rollback si une étape échoue
	commit, err := r.switchTo(ctx, branch, refspecs)
	if err != nil {
		if rbErr := r.rollback(ctx, initial, refspecs); rbErr != nil {
			return SwitchBranchOutput{}, nonRetryable(ErrRollbackFailed,
				fmt.Errorf("switch to %q failed and rollback to %q failed: %w", branch, initial, errors.Join(err, rbErr)))
		}
		// rollback OK : l'erreur reste retryable (ex. réseau)
		return SwitchBranchOutput{}, fmt.Errorf("switch to %q failed, rolled back to %q: %w", branch, initial, err)
	}

	return SwitchBranchOutput{PreviousRef: initial, Branch: branch, Commit: commit}, nil
}

func (r repo) switchTo(ctx context.Context, branch string, refspecs []string) (string, error) {
	refspec := fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", branch, Remote, branch)
	if !slices.Contains(refspecs, refspec) {
		if _, err := r.git(ctx, "remote", "set-branches", "--add", Remote, branch); err != nil {
			return "", err
		}
	}
	if _, err := r.git(ctx, "fetch", Remote, refspec); err != nil {
		return "", err
	}
	if _, err := r.git(ctx, "checkout", "-B", branch, Remote+"/"+branch); err != nil {
		return "", err
	}
	sha, err := r.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(sha), nil
}

// rollback utilise un contexte détaché : il doit s'exécuter même si l'activity a timeout.
func (r repo) rollback(ctx context.Context, initial string, refspecs []string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()

	var errs []error
	if _, err := r.git(ctx, "checkout", "-f", initial); err != nil {
		errs = append(errs, err)
	}
	if _, err := r.git(ctx, "config", "--unset-all", "remote."+Remote+".fetch"); err != nil {
		errs = append(errs, err)
	}
	for _, v := range refspecs {
		if _, err := r.git(ctx, "config", "--add", "remote."+Remote+".fetch", v); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// currentRef renvoie la branche courante, ou le SHA si HEAD est détaché.
func (r repo) currentRef(ctx context.Context) (string, error) {
	ref, err := r.git(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	if ref = strings.TrimSpace(ref); ref != "HEAD" {
		return ref, nil
	}
	sha, err := r.git(ctx, "rev-parse", "HEAD")
	return strings.TrimSpace(sha), err
}

func (r repo) fetchRefspecs(ctx context.Context) ([]string, error) {
	out, err := r.git(ctx, "config", "--get-all", "remote."+Remote+".fetch")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// repo regroupe le runner et le chemin du clone pour une exécution donnée.
type repo struct {
	runner CommandRunner
	path   string
}

func (r repo) git(ctx context.Context, args ...string) (string, error) {
	return r.runner.Run(ctx, r.path, "git", args...)
}

func validate(in SwitchBranchInput) error {
	branch := in.Branch
	switch {
	case in.RepoPath == "":
		return errors.New("repoPath is required")
	case branch == "":
		return errors.New("branch is required")
	case strings.HasPrefix(branch, "-"):
		return errors.New("branch must not start with '-'")
	}
	return nil
}

func nonRetryable(errType string, err error) error {
	return temporal.NewNonRetryableApplicationError(err.Error(), errType, err)
}
