package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"example.com/tfops/gitswitch"
	"example.com/tfops/tffiles"
)

type Action string

const (
	ActionSwitchBranch Action = "switch-branch"
	ActionCopyTFFiles  Action = "copy-tf-files"
)

// switchBranchWorkflowID est fixe : un seul switch à la fois sur le repo.
const switchBranchWorkflowID = "switch-branch"

// WorkflowStarter est le sous-ensemble de client.Client utilisé (mockable en test).
type WorkflowStarter interface {
	ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow interface{}, args ...interface{}) (client.WorkflowRun, error)
}

type Handler struct {
	Temporal  WorkflowStarter
	TaskQueue string
}

type RunWorkflowInput struct {
	Body struct {
		Action     Action `json:"action" enum:"switch-branch,copy-tf-files" doc:"Workflow à lancer"`
		Branch     string `json:"branch,omitempty" doc:"Requis pour switch-branch"`
		SourcePath string `json:"sourcePath,omitempty" doc:"Requis pour copy-tf-files"`
		DestPath   string `json:"destPath,omitempty" doc:"Requis pour copy-tf-files"`
	}
}

type RunWorkflowOutput struct {
	Body struct {
		Action     Action `json:"action"`
		WorkflowID string `json:"workflowId"`
		RunID      string `json:"runId"`
	}
}

func Register(api huma.API, h *Handler) {
	huma.Register(api, huma.Operation{
		OperationID:   "run-workflow",
		Method:        http.MethodPost,
		Path:          "/workflows",
		Summary:       "Lance le workflow switch-branch ou copy-tf-files",
		DefaultStatus: http.StatusAccepted,
	}, h.RunWorkflow)
}

func (h *Handler) RunWorkflow(ctx context.Context, in *RunWorkflowInput) (*RunWorkflowOutput, error) {
	b := in.Body
	opts := client.StartWorkflowOptions{
		TaskQueue:                                h.TaskQueue,
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}

	var wf, arg interface{}
	switch b.Action {
	case ActionSwitchBranch:
		if b.Branch == "" {
			return nil, huma.Error422UnprocessableEntity("branch is required for switch-branch")
		}
		opts.ID = switchBranchWorkflowID
		wf, arg = gitswitch.SwitchBranchWorkflow, b.Branch
	case ActionCopyTFFiles:
		if b.SourcePath == "" || b.DestPath == "" {
			return nil, huma.Error422UnprocessableEntity("sourcePath and destPath are required for copy-tf-files")
		}
		// ID vide : Temporal génère un UUID
		wf, arg = tffiles.CopyTerraformFilesWorkflow, tffiles.CopyInput{SourcePath: b.SourcePath, DestPath: b.DestPath}
	default:
		return nil, huma.Error422UnprocessableEntity("unknown action " + string(b.Action))
	}

	run, err := h.Temporal.ExecuteWorkflow(ctx, opts, wf, arg)
	if err != nil {
		var already *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &already) {
			return nil, huma.Error409Conflict("a workflow is already running for this action")
		}
		return nil, huma.Error500InternalServerError("failed to start workflow", err)
	}

	out := &RunWorkflowOutput{}
	out.Body.Action = b.Action
	out.Body.WorkflowID = run.GetID()
	out.Body.RunID = run.GetRunID()
	return out, nil
}
