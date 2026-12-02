package tffiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func newEnv(t *testing.T) (*testsuite.TestActivityEnvironment, *Activities) {
	t.Helper()
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestActivityEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)
	return env, a
}

func writeFile(t *testing.T, dir, name, content string, perm os.FileMode) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), perm))
}

func requireNonRetryable(t *testing.T, err error) {
	t.Helper()
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	assert.True(t, appErr.NonRetryable())
}

func TestFindTerraformFiles_ReturnsStateAndVars(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "terraform.tfstate", "{}", 0o600)
	writeFile(t, src, "prod.tfvars", "a=1", 0o644)
	writeFile(t, src, "terraform.tfstate.backup", "{}", 0o600)            // ignoré
	writeFile(t, src, "main.tf", "", 0o644)                               // ignoré
	require.NoError(t, os.Mkdir(filepath.Join(src, "sub.tfvars"), 0o755)) // dossier ignoré

	env, a := newEnv(t)
	val, err := env.ExecuteActivity(a.FindTerraformFiles, src)
	require.NoError(t, err)

	var files []string
	require.NoError(t, val.Get(&files))
	assert.Equal(t, []string{"prod.tfvars", "terraform.tfstate"}, files)
}

func TestFindTerraformFiles_NoStateIsNonRetryable(t *testing.T) {
	src := t.TempDir()
	writeFile(t, src, "prod.tfvars", "a=1", 0o644)

	env, a := newEnv(t)
	_, err := env.ExecuteActivity(a.FindTerraformFiles, src)
	requireNonRetryable(t, err)
}

func TestFindTerraformFiles_MissingDirIsNonRetryable(t *testing.T) {
	env, a := newEnv(t)
	_, err := env.ExecuteActivity(a.FindTerraformFiles, filepath.Join(t.TempDir(), "nope"))
	requireNonRetryable(t, err)
}

func TestCopyFiles_CopiesContentAndPermissions(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "nested", "dest") // créé par l'activity
	writeFile(t, src, "terraform.tfstate", `{"version":4}`, 0o600)
	writeFile(t, src, "prod.tfvars", "a=1", 0o644)

	env, a := newEnv(t)
	val, err := env.ExecuteActivity(a.CopyFiles, CopyFilesInput{
		SourcePath: src, DestPath: dst, Files: []string{"prod.tfvars", "terraform.tfstate"},
	})
	require.NoError(t, err)

	var copied []string
	require.NoError(t, val.Get(&copied))
	assert.Equal(t, []string{"prod.tfvars", "terraform.tfstate"}, copied)

	got, err := os.ReadFile(filepath.Join(dst, "terraform.tfstate"))
	require.NoError(t, err)
	assert.Equal(t, `{"version":4}`, string(got))

	info, err := os.Stat(filepath.Join(dst, "terraform.tfstate"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	entries, err := os.ReadDir(dst)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "aucun fichier temporaire ne doit rester")
}

func TestCopyFiles_OverwritesExistingFile(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writeFile(t, src, "terraform.tfstate", "new", 0o600)
	writeFile(t, dst, "terraform.tfstate", "old", 0o600)

	env, a := newEnv(t)
	_, err := env.ExecuteActivity(a.CopyFiles, CopyFilesInput{SourcePath: src, DestPath: dst, Files: []string{"terraform.tfstate"}})
	require.NoError(t, err)

	got, err := os.ReadFile(filepath.Join(dst, "terraform.tfstate"))
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
}

func TestCopyFiles_InvalidInputIsNonRetryable(t *testing.T) {
	src := t.TempDir()
	cases := map[string]CopyFilesInput{
		"empty dest":     {SourcePath: src, Files: []string{"terraform.tfstate"}},
		"same paths":     {SourcePath: src, DestPath: src + "/", Files: []string{"terraform.tfstate"}},
		"path traversal": {SourcePath: src, DestPath: t.TempDir(), Files: []string{"../secret.tfstate"}},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			env, a := newEnv(t)
			_, err := env.ExecuteActivity(a.CopyFiles, in)
			requireNonRetryable(t, err)
		})
	}
}
