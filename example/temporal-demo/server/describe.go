package server

import (
	"context"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/api/workflowservice/v1"
)

// PendingActivity : activity en cours d'exécution ou en attente de retry.
type PendingActivity struct {
	ActivityID  string         `json:"activityId"`
	Type        string         `json:"type"`
	State       string         `json:"state"`
	Attempt     int32          `json:"attempt"`
	MaxAttempts int32          `json:"maxAttempts" doc:"0 = illimité"`
	LastFailure *WorkflowError `json:"lastFailure,omitempty" doc:"Dernière erreur avant le prochain retry"`
}

// WorkflowState : état d'un workflow tel que vu par le Temporal server.
type WorkflowState struct {
	WorkflowID        string            `json:"workflowId"`
	RunID             string            `json:"runId"`
	Type              string            `json:"type"`
	Status            string            `json:"status" enum:"RUNNING,COMPLETED,FAILED,CANCELED,TERMINATED,CONTINUED_AS_NEW,TIMED_OUT,UNKNOWN"`
	StartTime         *time.Time        `json:"startTime,omitempty"`
	CloseTime         *time.Time        `json:"closeTime,omitempty"`
	HistoryLength     int64             `json:"historyLength"`
	PendingActivities []PendingActivity `json:"pendingActivities,omitempty"`
	Result            any               `json:"result,omitempty" doc:"Présent si COMPLETED"`
	Error             *WorkflowError    `json:"error,omitempty" doc:"Présent si FAILED, TIMED_OUT, CANCELED ou TERMINATED"`
}

var workflowStatuses = map[enumspb.WorkflowExecutionStatus]string{
	enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:          "RUNNING",
	enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:        "COMPLETED",
	enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:           "FAILED",
	enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:         "CANCELED",
	enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:       "TERMINATED",
	enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW: "CONTINUED_AS_NEW",
	enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:        "TIMED_OUT",
}

func statusName(s enumspb.WorkflowExecutionStatus) string {
	if name, ok := workflowStatuses[s]; ok {
		return name
	}
	return "UNKNOWN"
}

// hasOutcome : statuts pour lesquels Get() renvoie immédiatement un résultat ou une erreur.
// RUNNING bloquerait, CONTINUED_AS_NEW suivrait le run suivant.
func hasOutcome(status string) bool {
	switch status {
	case "COMPLETED", "FAILED", "CANCELED", "TERMINATED", "TIMED_OUT":
		return true
	}
	return false
}

// Describe interroge Temporal puis, si le workflow est terminé, récupère son résultat ou son erreur.
func (s *TemporalService) Describe(ctx context.Context, workflowID, runID string) (WorkflowState, error) {
	resp, err := s.c.DescribeWorkflowExecution(ctx, workflowID, runID)
	if err != nil {
		return WorkflowState{}, err // ex : NotFound => 404
	}

	state := toWorkflowState(resp)
	if hasOutcome(state.Status) {
		var result any
		if err := s.c.GetWorkflow(ctx, state.WorkflowID, state.RunID).Get(ctx, &result); err != nil {
			we, _ := Classify(err)
			state.Error = &we
		} else {
			state.Result = result
		}
	}
	return state, nil
}

// toWorkflowState convertit la réponse protobuf de Temporal (fonction pure, testable).
func toWorkflowState(resp *workflowservice.DescribeWorkflowExecutionResponse) WorkflowState {
	info := resp.GetWorkflowExecutionInfo()

	state := WorkflowState{
		WorkflowID:    info.GetExecution().GetWorkflowId(),
		RunID:         info.GetExecution().GetRunId(),
		Type:          info.GetType().GetName(),
		Status:        statusName(info.GetStatus()),
		HistoryLength: info.GetHistoryLength(),
	}
	if ts := info.GetStartTime(); ts != nil {
		t := ts.AsTime()
		state.StartTime = &t
	}
	if ts := info.GetCloseTime(); ts != nil {
		t := ts.AsTime()
		state.CloseTime = &t
	}

	for _, pa := range resp.GetPendingActivities() {
		state.PendingActivities = append(state.PendingActivities, PendingActivity{
			ActivityID:  pa.GetActivityId(),
			Type:        pa.GetActivityType().GetName(),
			State:       pa.GetState().String(),
			Attempt:     pa.GetAttempt(),
			MaxAttempts: pa.GetMaximumAttempts(),
			LastFailure: failureToError(pa.GetLastFailure()),
		})
	}
	return state
}

func failureToError(f *failurepb.Failure) *WorkflowError {
	if f == nil {
		return nil
	}
	we := &WorkflowError{Type: "FAILURE", Message: f.GetMessage(), Retryable: true}
	switch {
	case f.GetApplicationFailureInfo() != nil:
		we.Type = f.GetApplicationFailureInfo().GetType()
		we.Retryable = !f.GetApplicationFailureInfo().GetNonRetryable()
	case f.GetTimeoutFailureInfo() != nil:
		we.Type = "TIMEOUT"
	}
	return we
}
