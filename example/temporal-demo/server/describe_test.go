package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/example/temporal-demo/shared"
)

// ---------- conversion protobuf -> WorkflowState ----------

func TestToWorkflowState_RunningWithRetryingActivity(t *testing.T) {
	start := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	resp := &workflowservice.DescribeWorkflowExecutionResponse{
		WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{
			Execution:     &commonpb.WorkflowExecution{WorkflowId: "wf-1", RunId: "run-1"},
			Type:          &commonpb.WorkflowType{Name: shared.GreetWorkflowName},
			Status:        enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING,
			StartTime:     timestamppb.New(start),
			HistoryLength: 12,
		},
		PendingActivities: []*workflowpb.PendingActivityInfo{{
			ActivityId:      "5",
			ActivityType:    &commonpb.ActivityType{Name: "Greet"},
			State:           enumspb.PENDING_ACTIVITY_STATE_SCHEDULED,
			Attempt:         2,
			MaximumAttempts: 3,
			LastFailure: &failurepb.Failure{
				Message: "db down",
				FailureInfo: &failurepb.Failure_ApplicationFailureInfo{
					ApplicationFailureInfo: &failurepb.ApplicationFailureInfo{Type: "TRANSIENT"},
				},
			},
		}},
	}

	st := toWorkflowState(resp)

	assert.Equal(t, "wf-1", st.WorkflowID)
	assert.Equal(t, "run-1", st.RunID)
	assert.Equal(t, shared.GreetWorkflowName, st.Type)
	assert.Equal(t, "RUNNING", st.Status)
	require.NotNil(t, st.StartTime)
	assert.True(t, start.Equal(*st.StartTime))
	assert.Nil(t, st.CloseTime)
	assert.EqualValues(t, 12, st.HistoryLength)

	require.Len(t, st.PendingActivities, 1)
	pa := st.PendingActivities[0]
	assert.Equal(t, "Greet", pa.Type)
	assert.EqualValues(t, 2, pa.Attempt)
	assert.EqualValues(t, 3, pa.MaxAttempts)
	require.NotNil(t, pa.LastFailure)
	assert.Equal(t, "TRANSIENT", pa.LastFailure.Type)
	assert.Equal(t, "db down", pa.LastFailure.Message)
	assert.True(t, pa.LastFailure.Retryable)
}

func TestToWorkflowState_Statuses(t *testing.T) {
	tests := map[enumspb.WorkflowExecutionStatus]string{
		enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:   "COMPLETED",
		enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:      "FAILED",
		enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:   "TIMED_OUT",
		enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:  "TERMINATED",
		enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED: "UNKNOWN",
	}
	for status, want := range tests {
		resp := &workflowservice.DescribeWorkflowExecutionResponse{
			WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{
				Status:    status,
				CloseTime: timestamppb.Now(),
			},
		}
		st := toWorkflowState(resp)
		assert.Equal(t, want, st.Status)
		assert.NotNil(t, st.CloseTime)
	}
}

func TestFailureToError(t *testing.T) {
	assert.Nil(t, failureToError(nil))

	nonRetryable := failureToError(&failurepb.Failure{
		Message: "bad lang",
		FailureInfo: &failurepb.Failure_ApplicationFailureInfo{
			ApplicationFailureInfo: &failurepb.ApplicationFailureInfo{
				Type: shared.ErrTypeUnsupportedLang, NonRetryable: true,
			},
		},
	})
	assert.Equal(t, shared.ErrTypeUnsupportedLang, nonRetryable.Type)
	assert.False(t, nonRetryable.Retryable)

	timeout := failureToError(&failurepb.Failure{
		Message:     "activity timeout",
		FailureInfo: &failurepb.Failure_TimeoutFailureInfo{TimeoutFailureInfo: &failurepb.TimeoutFailureInfo{}},
	})
	assert.Equal(t, "TIMEOUT", timeout.Type)
}

func TestHasOutcome(t *testing.T) {
	for _, s := range []string{"COMPLETED", "FAILED", "CANCELED", "TERMINATED", "TIMED_OUT"} {
		assert.True(t, hasOutcome(s), s)
	}
	for _, s := range []string{"RUNNING", "CONTINUED_AS_NEW", "UNKNOWN"} {
		assert.False(t, hasOutcome(s), s)
	}
}

// ---------- GET /workflows/{id} ----------

func TestDescribeRoute(t *testing.T) {
	tests := []struct {
		name  string
		state WorkflowState
		check func(t *testing.T, st WorkflowState)
	}{
		{
			name: "en cours avec retry",
			state: WorkflowState{
				WorkflowID: "wf-1", Status: "RUNNING",
				PendingActivities: []PendingActivity{{
					Type: "Greet", Attempt: 2,
					LastFailure: &WorkflowError{Type: "TRANSIENT", Message: "db down", Retryable: true},
				}},
			},
			check: func(t *testing.T, st WorkflowState) {
				require.Len(t, st.PendingActivities, 1)
				assert.Equal(t, "TRANSIENT", st.PendingActivities[0].LastFailure.Type)
			},
		},
		{
			name: "terminé avec résultat",
			state: WorkflowState{
				WorkflowID: "wf-1", Status: "COMPLETED",
				Result: map[string]any{"message": "Bonjour Alice !"},
			},
			check: func(t *testing.T, st WorkflowState) {
				assert.Equal(t, map[string]any{"message": "Bonjour Alice !"}, st.Result)
				assert.Nil(t, st.Error)
			},
		},
		{
			name: "échoué",
			state: WorkflowState{
				WorkflowID: "wf-1", Status: "FAILED",
				Error: &WorkflowError{Type: shared.ErrTypeUnsupportedLang, Message: "bad lang"},
			},
			check: func(t *testing.T, st WorkflowState) {
				require.NotNil(t, st.Error)
				assert.Equal(t, shared.ErrTypeUnsupportedLang, st.Error.Type)
				assert.Nil(t, st.Result)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotID, gotRunID string
			api := newTestAPI(t, &fakeService{
				describe: func(_ context.Context, id, runID string) (WorkflowState, error) {
					gotID, gotRunID = id, runID
					return tt.state, nil
				},
			})

			resp := api.Get("/workflows/wf-1?runId=run-1")

			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			assert.Equal(t, "wf-1", gotID)
			assert.Equal(t, "run-1", gotRunID)
			st := decode[WorkflowState](t, resp.Body.Bytes())
			assert.Equal(t, tt.state.Status, st.Status)
			tt.check(t, st)
		})
	}
}

func TestDescribeRoute_NotFound(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		describe: func(context.Context, string, string) (WorkflowState, error) {
			return WorkflowState{}, serviceerror.NewNotFound("workflow not found")
		},
	})

	resp := api.Get("/workflows/unknown")

	require.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	apiErr := decode[APIError](t, resp.Body.Bytes())
	assert.Equal(t, "NOT_FOUND", apiErr.Failure.Type)
	assert.Equal(t, "unknown", apiErr.WorkflowID)
}
