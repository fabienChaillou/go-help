package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/example/temporal-demo/shared"
	"github.com/example/temporal-demo/workflows"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantType   string
		wantStatus int
	}{
		{
			"erreur métier enveloppée",
			fmt.Errorf("wrapped: %w", temporal.NewNonRetryableApplicationError("bad lang", shared.ErrTypeUnsupportedLang, nil)),
			shared.ErrTypeUnsupportedLang, http.StatusUnprocessableEntity,
		},
		{"timeout temporal", temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, nil), "TIMEOUT", http.StatusGatewayTimeout},
		{"annulé", temporal.NewCanceledError(), "CANCELED", http.StatusConflict},
		{"déjà démarré", serviceerror.NewWorkflowExecutionAlreadyStarted("exists", "req", "run"), "ALREADY_STARTED", http.StatusConflict},
		{"introuvable", serviceerror.NewNotFound("nope"), "NOT_FOUND", http.StatusNotFound},
		{"délai client", context.DeadlineExceeded, "CLIENT_TIMEOUT", http.StatusGatewayTimeout},
		{"inconnu", errors.New("boom"), "INTERNAL", http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			we, status := Classify(tt.err)
			assert.Equal(t, tt.wantType, we.Type)
			assert.Equal(t, tt.wantStatus, status)
		})
	}
}

// Vérifie le mapping sur la VRAIE chaîne d'erreurs produite par le workflow
// (WorkflowExecutionError -> ActivityError -> ApplicationError).
func TestClassify_RealWorkflowError(t *testing.T) {
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	env.RegisterActivity(&workflows.Activities{})

	env.ExecuteWorkflow(workflows.GreetWorkflow, shared.GreetInput{Name: "Alice", Lang: "xx"})
	err := env.GetWorkflowError()
	require.Error(t, err)

	we, status := Classify(err)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Equal(t, shared.ErrTypeUnsupportedLang, we.Type)
	assert.Equal(t, `unsupported language: "xx"`, we.Message)
	assert.False(t, we.Retryable)
}
