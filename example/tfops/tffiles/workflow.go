package tffiles

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

func CopyTerraformFilesWorkflow(ctx workflow.Context, in CopyInput) (CopyOutput, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 2 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second,
			MaximumAttempts: 3,
		},
	})

	var a *Activities

	var files []string
	if err := workflow.ExecuteActivity(ctx, a.FindTerraformFiles, in.SourcePath).Get(ctx, &files); err != nil {
		return CopyOutput{}, err
	}

	var copied []string
	err := workflow.ExecuteActivity(ctx, a.CopyFiles, CopyFilesInput{
		SourcePath: in.SourcePath,
		DestPath:   in.DestPath,
		Files:      files,
	}).Get(ctx, &copied)
	return CopyOutput{Files: copied}, err
}
