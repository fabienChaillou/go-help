package api

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"example.com/tfops/gitswitch"
	"example.com/tfops/tffiles"
)

// fakeRun implémente client.WorkflowRun (seuls GetID/GetRunID sont utilisés).
type fakeRun struct {
	client.WorkflowRun
	id, runID string
}

func (r fakeRun) GetID() string    { return r.id }
func (r fakeRun) GetRunID() string { return r.runID }

type fakeStarter struct {
	called bool
	opts   client.StartWorkflowOptions
	wf     interface{}
	args   []interface{}
	err    error
}

func (f *fakeStarter) ExecuteWorkflow(_ context.Context, opts client.StartWorkflowOptions, wf interface{}, args ...interface{}) (client.WorkflowRun, error) {
	f.called, f.opts, f.wf, f.args = true, opts, wf, args
	if f.err != nil {
		return nil, f.err
	}
	id := opts.ID
	if id == "" {
		id = "generated-id"
	}
	return fakeRun{id: id, runID: "run-1"}, nil
}

func sameFunc(a, b interface{}) bool {
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

func setup(t *testing.T, starter *fakeStarter) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t)
	Register(api, &Handler{Temporal: starter, TaskQueue: "terraform-task-queue"})
	return api
}

func TestRunWorkflow_SwitchBranch(t *testing.T) {
	s := &fakeStarter{}
	api := setup(t, s)

	resp := api.Post("/workflows", map[string]any{"action": "switch-branch", "branch": "feature"})

	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	assert.JSONEq(t, `{"action":"switch-branch","workflowId":"switch-branch","runId":"run-1"}`, resp.Body.String())
	assert.True(t, sameFunc(gitswitch.SwitchBranchWorkflow, s.wf))
	assert.Equal(t, []interface{}{"feature"}, s.args)
	assert.Equal(t, "terraform-task-queue", s.opts.TaskQueue)
	assert.True(t, s.opts.WorkflowExecutionErrorWhenAlreadyStarted)
}

func TestRunWorkflow_CopyTFFiles(t *testing.T) {
	s := &fakeStarter{}
	api := setup(t, s)

	resp := api.Post("/workflows", map[string]any{"action": "copy-tf-files", "sourcePath": "/src", "destPath": "/dst"})

	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	assert.JSONEq(t, `{"action":"copy-tf-files","workflowId":"generated-id","runId":"run-1"}`, resp.Body.String())
	assert.True(t, sameFunc(tffiles.CopyTerraformFilesWorkflow, s.wf))
	assert.Equal(t, []interface{}{tffiles.CopyInput{SourcePath: "/src", DestPath: "/dst"}}, s.args)
}

func TestRunWorkflow_ValidationErrors(t *testing.T) {
	cases := map[string]map[string]any{
		"unknown action":        {"action": "delete-everything"},
		"missing action":        {"branch": "feature"},
		"switch without branch": {"action": "switch-branch"},
		"copy without dest":     {"action": "copy-tf-files", "sourcePath": "/src"},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			s := &fakeStarter{}
			api := setup(t, s)

			resp := api.Post("/workflows", body)

			assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
			assert.False(t, s.called, "aucun workflow ne doit être lancé")
		})
	}
}

func TestRunWorkflow_AlreadyRunningReturns409(t *testing.T) {
	s := &fakeStarter{err: serviceerror.NewWorkflowExecutionAlreadyStarted("already started", "", "run-0")}
	api := setup(t, s)

	resp := api.Post("/workflows", map[string]any{"action": "switch-branch", "branch": "feature"})

	assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
}

func TestRunWorkflow_TemporalErrorReturns500(t *testing.T) {
	s := &fakeStarter{err: errors.New("temporal unavailable")}
	api := setup(t, s)

	resp := api.Post("/workflows", map[string]any{"action": "switch-branch", "branch": "feature"})

	assert.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
}
