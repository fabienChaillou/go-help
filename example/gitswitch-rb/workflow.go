package gitswitch

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// SwitchBranchWorkflow bascule le clone in.RepoPath sur in.Branch (qui doit exister sur origin).
func SwitchBranchWorkflow(ctx workflow.Context, in SwitchBranchInput) (SwitchBranchOutput, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second,
			MaximumAttempts: 3,
		},
	})

	var a *Activities
	var out SwitchBranchOutput
	err := workflow.ExecuteActivity(ctx, a.SwitchBranch, in).Get(ctx, &out)
	return out, err
}
