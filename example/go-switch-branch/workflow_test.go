package gitswitch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
)

func TestSwitchBranchWorkflow_Success(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)

	in := SwitchBranchInput{RepoPath: "/repo", Branch: "feature"}
	env.OnActivity(a.SwitchBranch, mock.Anything, in).
		Return(SwitchBranchOutput{Branch: "feature", Commit: "abc123"}, nil)

	env.ExecuteWorkflow(SwitchBranchWorkflow, in)

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var out SwitchBranchOutput
	require.NoError(t, env.GetWorkflowResult(&out))
	assert.Equal(t, "abc123", out.Commit)
	env.AssertExpectations(t)
}

func TestSwitchBranchWorkflow_RetriesThenFails(t *testing.T) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)

	env.OnActivity(a.SwitchBranch, mock.Anything, mock.Anything).
		Return(SwitchBranchOutput{}, errors.New("network down")).Times(3)

	env.ExecuteWorkflow(SwitchBranchWorkflow, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"})

	require.True(t, env.IsWorkflowCompleted())
	require.Error(t, env.GetWorkflowError())
	env.AssertExpectations(t)
}
