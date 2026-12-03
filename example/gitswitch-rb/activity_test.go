package gitswitch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// fakeRunner enregistre les commandes, renvoie des sorties prédéfinies
// et échoue sur les commandes dont le préfixe est dans fail.
type fakeRunner struct {
	calls []string
	out   map[string]string
	fail  []string
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{out: map[string]string{
		"git rev-parse --abbrev-ref HEAD":                 "main\n",
		"git config --get-all remote.origin.fetch":        "+refs/heads/main:refs/remotes/origin/main\n",
		"git ls-remote --heads origin refs/heads/feature": "abc123\trefs/heads/feature\n",
		"git rev-parse HEAD":                              "abc123\n",
	}}
}

func (f *fakeRunner) Run(_ context.Context, _ string, name string, args ...string) (string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, cmd)
	for _, prefix := range f.fail {
		if strings.HasPrefix(cmd, prefix) {
			return "", errors.New("boom: " + cmd)
		}
	}
	return f.out[cmd], nil
}

var (
	checks = []string{
		"git rev-parse --abbrev-ref HEAD",
		"git config --get-all remote.origin.fetch",
		"git status --porcelain",
		"git ls-remote --heads origin refs/heads/feature",
	}
	rollbackToMain = []string{
		"git checkout -f main",
		"git config --unset-all remote.origin.fetch",
		"git config --add remote.origin.fetch +refs/heads/main:refs/remotes/origin/main",
	}
)

func concat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func runActivity(t *testing.T, r CommandRunner, branch string) (SwitchBranchOutput, error) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	a := &Activities{Runner: r}
	env.RegisterActivity(a)
	val, err := env.ExecuteActivity(a.SwitchBranch, SwitchBranchInput{RepoPath: "/repo", Branch: branch})
	if err != nil {
		return SwitchBranchOutput{}, err
	}
	var out SwitchBranchOutput
	require.NoError(t, val.Get(&out))
	return out, nil
}

func appError(t *testing.T, err error) *temporal.ApplicationError {
	t.Helper()
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	return appErr
}

func TestSwitchBranch_Success(t *testing.T) {
	r := newFakeRunner()
	out, err := runActivity(t, r, "feature")

	require.NoError(t, err)
	assert.Equal(t, SwitchBranchOutput{PreviousRef: "main", Branch: "feature", Commit: "abc123"}, out)
	assert.Equal(t, concat(checks, []string{
		"git remote set-branches --add origin feature",
		"git fetch origin +refs/heads/feature:refs/remotes/origin/feature",
		"git checkout -B feature origin/feature",
		"git rev-parse HEAD",
	}), r.calls)
}

func TestSwitchBranch_RefspecAlreadyPresentIsNotAddedTwice(t *testing.T) {
	r := newFakeRunner()
	r.out["git config --get-all remote.origin.fetch"] =
		"+refs/heads/main:refs/remotes/origin/main\n+refs/heads/feature:refs/remotes/origin/feature\n"

	_, err := runActivity(t, r, "feature")

	require.NoError(t, err)
	assert.NotContains(t, r.calls, "git remote set-branches --add origin feature")
}

func TestSwitchBranch_InvalidBranch(t *testing.T) {
	for _, branch := range []string{"", "--upload-pack=evil"} {
		r := newFakeRunner()
		_, err := runActivity(t, r, branch)

		appErr := appError(t, err)
		assert.True(t, appErr.NonRetryable())
		assert.Equal(t, ErrInvalidInput, appErr.Type())
		assert.Empty(t, r.calls)
	}
}

func TestSwitchBranch_MissingRepoPath(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	r := newFakeRunner()
	a := &Activities{Runner: r}
	env.RegisterActivity(a)

	_, err := env.ExecuteActivity(a.SwitchBranch, SwitchBranchInput{Branch: "feature"})

	appErr := appError(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.Equal(t, ErrInvalidInput, appErr.Type())
	assert.Empty(t, r.calls)
}

func TestSwitchBranch_DirtyWorkingTree(t *testing.T) {
	r := newFakeRunner()
	r.out["git status --porcelain"] = " M main.tf\n"

	_, err := runActivity(t, r, "feature")

	appErr := appError(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.Equal(t, ErrDirtyWorkingTree, appErr.Type())
	assert.Equal(t, checks[:3], r.calls, "rien ne doit être modifié")
}

func TestSwitchBranch_BranchNotOnRemote(t *testing.T) {
	r := newFakeRunner()
	delete(r.out, "git ls-remote --heads origin refs/heads/feature")

	_, err := runActivity(t, r, "feature")

	appErr := appError(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.Equal(t, ErrBranchNotOnRemote, appErr.Type())
	assert.Equal(t, checks, r.calls, "rien ne doit être modifié")
}

func TestSwitchBranch_RollbackOnFailure(t *testing.T) {
	cases := map[string]struct {
		failOn string
		before []string
	}{
		"set-branches fails": {
			failOn: "git remote set-branches",
			before: []string{"git remote set-branches --add origin feature"},
		},
		"fetch fails": {
			failOn: "git fetch",
			before: []string{
				"git remote set-branches --add origin feature",
				"git fetch origin +refs/heads/feature:refs/remotes/origin/feature",
			},
		},
		"checkout fails": {
			failOn: "git checkout -B",
			before: []string{
				"git remote set-branches --add origin feature",
				"git fetch origin +refs/heads/feature:refs/remotes/origin/feature",
				"git checkout -B feature origin/feature",
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := newFakeRunner()
			r.fail = []string{tc.failOn}

			_, err := runActivity(t, r, "feature")

			appErr := appError(t, err)
			assert.False(t, appErr.NonRetryable(), "rollback réussi : l'erreur reste retryable")
			assert.Contains(t, err.Error(), `rolled back to "main"`)
			assert.Equal(t, concat(checks, tc.before, rollbackToMain), r.calls)
		})
	}
}

func TestSwitchBranch_RollbackFromDetachedHead(t *testing.T) {
	r := newFakeRunner()
	r.out["git rev-parse --abbrev-ref HEAD"] = "HEAD\n"
	r.out["git rev-parse HEAD"] = "deadbeef\n"
	r.fail = []string{"git fetch"}

	_, err := runActivity(t, r, "feature")

	require.Error(t, err)
	assert.Contains(t, r.calls, "git checkout -f deadbeef")
}

func TestSwitchBranch_RollbackFailsIsNonRetryable(t *testing.T) {
	r := newFakeRunner()
	r.fail = []string{"git fetch", "git checkout -f"}

	_, err := runActivity(t, r, "feature")

	appErr := appError(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.Equal(t, ErrRollbackFailed, appErr.Type())
	// les refspecs sont quand même restaurés malgré l'échec du checkout
	assert.Contains(t, r.calls, "git config --add remote.origin.fetch +refs/heads/main:refs/remotes/origin/main")
}
