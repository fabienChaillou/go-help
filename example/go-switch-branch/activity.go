package gitswitch

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"go.temporal.io/sdk/temporal"
)

// CommandRunner abstrait l'exécution des commandes pour pouvoir la mocker en test.
type CommandRunner interface {
	Run(ctx context.Context, dir string, name string, args ...string) (string, error)
}

// ExecRunner exécute réellement les commandes via os/exec.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

type SwitchBranchInput struct {
	RepoPath string // chemin du clone sur le worker
	Branch   string // branche cible
	Remote   string // défaut: "origin"
	Depth    int    // 0 = fetch complet, >0 = fetch shallow
}

type SwitchBranchOutput struct {
	Branch string
	Commit string
}

// Activities porte les dépendances des activities (injectées au démarrage du worker).
type Activities struct {
	Runner CommandRunner
}

// SwitchBranch bascule un clone --single-branch sur une autre branche :
//  1. remplace le refspec de fetch du remote par la nouvelle branche
//  2. fetch uniquement cette branche
//  3. checkout -B sur la branche distante (upstream configuré)
func (a *Activities) SwitchBranch(ctx context.Context, in SwitchBranchInput) (SwitchBranchOutput, error) {
	if err := validate(in); err != nil {
		return SwitchBranchOutput{}, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidInput", err)
	}
	remote := in.Remote
	if remote == "" {
		remote = "origin"
	}

	git := func(args ...string) (string, error) {
		return a.Runner.Run(ctx, in.RepoPath, "git", args...)
	}

	if _, err := git("remote", "set-branches", remote, in.Branch); err != nil {
		return SwitchBranchOutput{}, err
	}

	fetch := []string{"fetch", "--prune"}
	if in.Depth > 0 {
		fetch = append(fetch, "--depth", strconv.Itoa(in.Depth))
	}
	refspec := fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", in.Branch, remote, in.Branch)
	fetch = append(fetch, remote, refspec)
	if _, err := git(fetch...); err != nil {
		return SwitchBranchOutput{}, err
	}

	if _, err := git("checkout", "-B", in.Branch, remote+"/"+in.Branch); err != nil {
		return SwitchBranchOutput{}, err
	}

	sha, err := git("rev-parse", "HEAD")
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	return SwitchBranchOutput{Branch: in.Branch, Commit: strings.TrimSpace(sha)}, nil
}

func validate(in SwitchBranchInput) error {
	switch {
	case in.RepoPath == "":
		return errors.New("repoPath is required")
	case in.Branch == "":
		return errors.New("branch is required")
	case strings.HasPrefix(in.Branch, "-"), strings.HasPrefix(in.Remote, "-"):
		return errors.New("branch/remote must not start with '-'")
	case in.Depth < 0:
		return errors.New("depth must be >= 0")
	}
	return nil
}
