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
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// fakeRunner enregistre les commandes et renvoie des réponses prédéfinies.
type fakeRunner struct {
	calls  []string
	failOn string // préfixe de commande qui doit échouer
}

func (f *fakeRunner) Run(_ context.Context, _ string, name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, cmd)
	if f.failOn != "" && strings.HasPrefix(cmd, f.failOn) {
		return "", errors.New("boom")
	}
	if strings.HasPrefix(cmd, "git rev-parse") {
		return "abc123\n", nil
	}
	return "", nil
}

func runActivity(t *testing.T, a *Activities, in SwitchBranchInput) (SwitchBranchOutput, error) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	env.RegisterActivity(a)
	val, err := env.ExecuteActivity(a.SwitchBranch, in)
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	var out SwitchBranchOutput
	require.NoError(t, val.Get(&out))
	return out, nil
}

func TestSwitchBranch_Commands(t *testing.T) {
	r := &fakeRunner{}
	out, err := runActivity(t, &Activities{Runner: r}, SwitchBranchInput{RepoPath: "/repo", Branch: "feature", Depth: 1})

	require.NoError(t, err)
	assert.Equal(t, SwitchBranchOutput{Branch: "feature", Commit: "abc123"}, out)
	assert.Equal(t, []string{
		"git remote set-branches origin feature",
		"git fetch --prune --depth 1 origin +refs/heads/feature:refs/remotes/origin/feature",
		"git checkout -B feature origin/feature",
		"git rev-parse HEAD",
	}, r.calls)
}

func TestSwitchBranch_FetchError(t *testing.T) {
	r := &fakeRunner{failOn: "git fetch"}
	_, err := runActivity(t, &Activities{Runner: r}, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"})

	require.Error(t, err)
	assert.Len(t, r.calls, 2, "doit s'arrêter après l'échec du fetch")
}

func TestSwitchBranch_InvalidInputIsNonRetryable(t *testing.T) {
	cases := []SwitchBranchInput{
		{Branch: "main"},
		{RepoPath: "/repo"},
		{RepoPath: "/repo", Branch: "--upload-pack=evil"},
		{RepoPath: "/repo", Branch: "main", Depth: -1},
	}
	for _, in := range cases {
		r := &fakeRunner{}
		_, err := runActivity(t, &Activities{Runner: r}, in)

		var appErr *temporal.ApplicationError
		require.ErrorAs(t, err, &appErr, "input %+v", in)
		assert.True(t, appErr.NonRetryable())
		assert.Empty(t, r.calls)
	}
}

// Test d'intégration avec un vrai git : clone --single-branch de main puis switch sur feature.
func TestSwitchBranch_RealGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin")
	clone := filepath.Join(tmp, "clone")

	sh := func(dir string, args ...string) string {
		t.Helper()
		out, err := ExecRunner{}.Run(context.Background(), dir, "git", args...)
		require.NoError(t, err)
		return strings.TrimSpace(out)
	}
	sh(tmp, "init", "-b", "main", origin)
	sh(origin, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--allow-empty", "-m", "init")
	sh(origin, "checkout", "-b", "feature")
	sh(origin, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--allow-empty", "-m", "feat")
	featureSHA := sh(origin, "rev-parse", "HEAD")
	sh(origin, "checkout", "main")

	sh(tmp, "clone", "--single-branch", "--branch", "main", "file://"+origin, clone)

	out, err := runActivity(t, &Activities{Runner: ExecRunner{}}, SwitchBranchInput{RepoPath: clone, Branch: "feature", Depth: 1})
	require.NoError(t, err)

	assert.Equal(t, featureSHA, out.Commit)
	assert.Equal(t, "feature", sh(clone, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.Equal(t, "origin/feature", sh(clone, "rev-parse", "--abbrev-ref", "@{u}"))
	assert.Equal(t, "+refs/heads/feature:refs/remotes/origin/feature", sh(clone, "config", "remote.origin.fetch"))
}
