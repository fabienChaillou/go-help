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

const remote = "origin"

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

type SwitchBranchOutput struct {
	Branch string
	Commit string
}

// Activities porte la config du worker : le repo est déjà cloné à RepoPath.
type Activities struct {
	Runner   CommandRunner
	RepoPath string // chemin du clone existant sur le worker
	Depth    int    // 0 = fetch complet, >0 = fetch shallow
}

// SwitchBranch bascule le clone --single-branch existant sur la branche cible :
//  1. remplace le refspec de fetch du remote par la nouvelle branche
//  2. fetch uniquement cette branche
//  3. checkout -B sur la branche distante (upstream configuré)
func (a *Activities) SwitchBranch(ctx context.Context, branch string) (SwitchBranchOutput, error) {
	if err := validateBranch(branch); err != nil {
		return SwitchBranchOutput{}, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidInput", err)
	}

	git := func(args ...string) (string, error) {
		return a.Runner.Run(ctx, a.RepoPath, "git", args...)
	}

	if _, err := git("remote", "set-branches", remote, branch); err != nil {
		return SwitchBranchOutput{}, err
	}

	fetch := []string{"fetch", "--prune"}
	if a.Depth > 0 {
		fetch = append(fetch, "--depth", strconv.Itoa(a.Depth))
	}
	fetch = append(fetch, remote, fmt.Sprintf("+refs/heads/%s:refs/remotes/%s/%s", branch, remote, branch))
	if _, err := git(fetch...); err != nil {
		return SwitchBranchOutput{}, err
	}

	if _, err := git("checkout", "-B", branch, remote+"/"+branch); err != nil {
		return SwitchBranchOutput{}, err
	}

	sha, err := git("rev-parse", "HEAD")
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	return SwitchBranchOutput{Branch: branch, Commit: strings.TrimSpace(sha)}, nil
}

func validateBranch(branch string) error {
	switch {
	case branch == "":
		return errors.New("branch is required")
	case strings.HasPrefix(branch, "-"):
		return errors.New("branch must not start with '-'")
	}
	return nil
}
