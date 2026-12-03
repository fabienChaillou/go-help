package gitswitch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func newWorkflowEnv() (*testsuite.TestWorkflowEnvironment, *Activities) {
	var ts testsuite.WorkflowTestSuite
	env := ts.NewTestWorkflowEnvironment()
	a := &Activities{}
	env.RegisterActivity(a)
	return env, a
}

func TestSwitchBranchWorkflow_Success(t *testing.T) {
	env, a := newWorkflowEnv()
	env.OnActivity(a.SwitchBranch, mock.Anything, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"}).
		Return(SwitchBranchOutput{PreviousRef: "main", Branch: "feature", Commit: "abc123"}, nil)

	env.ExecuteWorkflow(SwitchBranchWorkflow, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var out SwitchBranchOutput
	require.NoError(t, env.GetWorkflowResult(&out))
	assert.Equal(t, "abc123", out.Commit)
	env.AssertExpectations(t)
}

func TestSwitchBranchWorkflow_RetryableErrorIsRetried(t *testing.T) {
	env, a := newWorkflowEnv()
	env.OnActivity(a.SwitchBranch, mock.Anything, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"}).
		Return(SwitchBranchOutput{}, errors.New("fetch failed, rolled back")).Times(3)

	env.ExecuteWorkflow(SwitchBranchWorkflow, SwitchBranchInput{RepoPath: "/repo", Branch: "feature"})

	require.True(t, env.IsWorkflowCompleted())
	require.Error(t, env.GetWorkflowError())
	env.AssertExpectations(t)
}

func TestSwitchBranchWorkflow_NonRetryableErrorStopsImmediately(t *testing.T) {
	env, a := newWorkflowEnv()
	env.OnActivity(a.SwitchBranch, mock.Anything, SwitchBranchInput{RepoPath: "/repo", Branch: "nope"}).
		Return(SwitchBranchOutput{}, temporal.NewNonRetryableApplicationError("not found", ErrBranchNotOnRemote, nil)).Once()

	env.ExecuteWorkflow(SwitchBranchWorkflow, SwitchBranchInput{RepoPath: "/repo", Branch: "nope"})

	require.True(t, env.IsWorkflowCompleted())
	err := env.GetWorkflowError()
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, ErrBranchNotOnRemote, appErr.Type())
	env.AssertExpectations(t)
}
