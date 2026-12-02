package tffiles

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func TestCopyTerraformFilesWorkflow_ChainsActivities(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)

	files := []string{"prod.tfvars", "terraform.tfstate"}
	env.OnActivity(a.FindTerraformFiles, mock.Anything, "/src").Return(files, nil)
	env.OnActivity(a.CopyFiles, mock.Anything, CopyFilesInput{SourcePath: "/src", DestPath: "/dst", Files: files}).
		Return(files, nil)

	env.ExecuteWorkflow(CopyTerraformFilesWorkflow, CopyInput{SourcePath: "/src", DestPath: "/dst"})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var out CopyOutput
	require.NoError(t, env.GetWorkflowResult(&out))
	assert.Equal(t, files, out.Files)
	env.AssertExpectations(t)
}

func TestCopyTerraformFilesWorkflow_StopsWhenFindFails(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)

	env.OnActivity(a.FindTerraformFiles, mock.Anything, "/src").
		Return(nil, temporal.NewNonRetryableApplicationError("no .tfstate", "InvalidInput", nil))

	env.ExecuteWorkflow(CopyTerraformFilesWorkflow, CopyInput{SourcePath: "/src", DestPath: "/dst"})

	require.True(t, env.IsWorkflowCompleted())
	require.Error(t, env.GetWorkflowError())
	env.AssertNotCalled(t, "CopyFiles", mock.Anything, mock.Anything)
}
