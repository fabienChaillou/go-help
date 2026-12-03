package gitswitch

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
)

// Tests avec un vrai git : origin local avec main + feature, clone --single-branch sur main.

type gitRepo struct {
	t       *testing.T
	clone   string
	featSHA string
}

func (g gitRepo) git(args ...string) string {
	g.t.Helper()
	out, err := ExecRunner{}.Run(context.Background(), g.clone, "git", args...)
	require.NoError(g.t, err)
	return strings.TrimSpace(out)
}

func setupRepo(t *testing.T) gitRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin")
	clone := filepath.Join(tmp, "clone")

	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := ExecRunner{}.Run(context.Background(), dir, "git", args...)
		require.NoError(t, err)
		return strings.TrimSpace(out)
	}
	commit := []string{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "--allow-empty", "-m"}

	run(tmp, "init", "-b", "main", origin)
	run(origin, append(commit, "init")...)
	run(origin, "checkout", "-b", "feature")
	run(origin, append(commit, "feat")...)
	featSHA := run(origin, "rev-parse", "HEAD")
	run(origin, "checkout", "main")
	run(tmp, "clone", "--single-branch", "--branch", "main", "file://"+origin, clone)

	return gitRepo{t: t, clone: clone, featSHA: featSHA}
}

// failingRunner exécute les vraies commandes mais injecte une erreur sur un préfixe donné.
type failingRunner struct {
	CommandRunner
	failOn string
}

func (r failingRunner) Run(ctx context.Context, dir, name string, args ...string) (string, error) {
	if strings.HasPrefix(name+" "+strings.Join(args, " "), r.failOn) {
		return "", errors.New("injected failure")
	}
	return r.CommandRunner.Run(ctx, dir, name, args...)
}

func execute(t *testing.T, r CommandRunner, repo, branch string) (SwitchBranchOutput, error) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	a := &Activities{Runner: r}
	env.RegisterActivity(a)
	val, err := env.ExecuteActivity(a.SwitchBranch, SwitchBranchInput{RepoPath: repo, Branch: branch})
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	var out SwitchBranchOutput
	require.NoError(t, val.Get(&out))
	return out, nil
}

func TestIntegration_Switch(t *testing.T) {
	g := setupRepo(t)

	out, err := execute(t, ExecRunner{}, g.clone, "feature")

	require.NoError(t, err)
	assert.Equal(t, g.featSHA, out.Commit)
	assert.Equal(t, "main", out.PreviousRef)
	assert.Equal(t, "feature", g.git("rev-parse", "--abbrev-ref", "HEAD"))
	assert.Equal(t, "origin/feature", g.git("rev-parse", "--abbrev-ref", "@{u}"))
	assert.Equal(t,
		"+refs/heads/main:refs/remotes/origin/main\n+refs/heads/feature:refs/remotes/origin/feature",
		g.git("config", "--get-all", "remote.origin.fetch"))
}

func TestIntegration_RollbackRestoresBranchAndRefspec(t *testing.T) {
	g := setupRepo(t)
	refspecBefore := g.git("config", "--get-all", "remote.origin.fetch")

	_, err := execute(t, failingRunner{CommandRunner: ExecRunner{}, failOn: "git checkout -B"}, g.clone, "feature")

	require.Error(t, err)
	assert.Equal(t, "main", g.git("rev-parse", "--abbrev-ref", "HEAD"))
	assert.Equal(t, refspecBefore, g.git("config", "--get-all", "remote.origin.fetch"))
}

func TestIntegration_BranchNotOnRemoteLeavesRepoUntouched(t *testing.T) {
	g := setupRepo(t)
	refspecBefore := g.git("config", "--get-all", "remote.origin.fetch")

	_, err := execute(t, ExecRunner{}, g.clone, "does-not-exist")

	assert.Equal(t, ErrBranchNotOnRemote, appError(t, err).Type())
	assert.Equal(t, "main", g.git("rev-parse", "--abbrev-ref", "HEAD"))
	assert.Equal(t, refspecBefore, g.git("config", "--get-all", "remote.origin.fetch"))
}
