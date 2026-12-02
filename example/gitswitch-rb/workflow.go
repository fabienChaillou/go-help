package gitswitch

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// SwitchBranchWorkflow prend uniquement la branche cible (elle doit exister sur origin).
func SwitchBranchWorkflow(ctx workflow.Context, branch string) (SwitchBranchOutput, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second,
			MaximumAttempts: 3,
		},
	})

	var a *Activities
	var out SwitchBranchOutput
	err := workflow.ExecuteActivity(ctx, a.SwitchBranch, branch).Get(ctx, &out)
	return out, err
}
