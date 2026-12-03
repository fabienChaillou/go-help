package server

import (
	"context"
	"errors"
	"net/http"

	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"
)

// WorkflowError est la représentation JSON d'une erreur Temporal.
type WorkflowError struct {
	Type      string `json:"type"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// APIError implémente huma.StatusError : Huma l'écrit en JSON avec GetStatus().
type APIError struct {
	status     int
	WorkflowID string        `json:"workflowId,omitempty"`
	Failure    WorkflowError `json:"error"`
}

func (e *APIError) Error() string  { return e.Failure.Type + ": " + e.Failure.Message }
func (e *APIError) GetStatus() int { return e.status }

func newAPIError(err error, workflowID string) *APIError {
	we, status := Classify(err)
	return &APIError{status: status, WorkflowID: workflowID, Failure: we}
}

// Classify traduit une erreur Temporal en erreur lisible + code HTTP.
// errors.As parcourt toute la chaîne d'erreurs, donc une ApplicationError
// levée dans une activity est retrouvée même si elle est enveloppée dans
// WorkflowExecutionError et ActivityError.
func Classify(err error) (WorkflowError, int) {
	var (
		alreadyStarted *serviceerror.WorkflowExecutionAlreadyStarted
		notFound       *serviceerror.NotFound
		appErr         *temporal.ApplicationError
		timeoutErr     *temporal.TimeoutError
		canceledErr    *temporal.CanceledError
		terminatedErr  *temporal.TerminatedError
	)

	switch {
	// --- erreurs au démarrage / à la lecture (côté Temporal server) ---
	case errors.As(err, &alreadyStarted):
		return WorkflowError{Type: "ALREADY_STARTED", Message: err.Error()}, http.StatusConflict
	case errors.As(err, &notFound):
		return WorkflowError{Type: "NOT_FOUND", Message: err.Error()}, http.StatusNotFound

	// --- erreurs d'exécution du workflow (côté worker) ---
	case errors.As(err, &appErr):
		return WorkflowError{
			Type:      appErr.Type(),
			Message:   appErr.Message(),
			Retryable: !appErr.NonRetryable(),
		}, http.StatusUnprocessableEntity
	case errors.As(err, &timeoutErr):
		return WorkflowError{Type: "TIMEOUT", Message: timeoutErr.Error(), Retryable: true}, http.StatusGatewayTimeout
	case errors.As(err, &canceledErr):
		return WorkflowError{Type: "CANCELED", Message: err.Error()}, http.StatusConflict
	case errors.As(err, &terminatedErr):
		return WorkflowError{Type: "TERMINATED", Message: err.Error()}, http.StatusConflict

	// --- le client HTTP a abandonné / délai dépassé ---
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return WorkflowError{Type: "CLIENT_TIMEOUT", Message: err.Error(), Retryable: true}, http.StatusGatewayTimeout

	default:
		return WorkflowError{Type: "INTERNAL", Message: err.Error()}, http.StatusInternalServerError
	}
}
