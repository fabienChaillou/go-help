package workflows

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/example/temporal-demo/shared"
)

// ---------- Activity ----------

func TestGreetActivity(t *testing.T) {
	tests := []struct {
		name     string
		in       shared.GreetInput
		want     string
		wantType string // type d'ApplicationError attendu ("" = pas d'erreur)
	}{
		{"fr par défaut", shared.GreetInput{Name: "Alice"}, "Bonjour Alice !", ""},
		{"en", shared.GreetInput{Name: "Bob", Lang: "en"}, "Hello Bob !", ""},
		{"nom vide", shared.GreetInput{Name: "  "}, "", shared.ErrTypeInvalidInput},
		{"langue inconnue", shared.GreetInput{Name: "Bob", Lang: "xx"}, "", shared.ErrTypeUnsupportedLang},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var s testsuite.WorkflowTestSuite
			env := s.NewTestActivityEnvironment()
			a := &Activities{}
			env.RegisterActivity(a)

			val, err := env.ExecuteActivity(a.Greet, tt.in)

			if tt.wantType != "" {
				var appErr *temporal.ApplicationError
				require.True(t, errors.As(err, &appErr), "attendu ApplicationError, reçu %v", err)
				assert.Equal(t, tt.wantType, appErr.Type())
				assert.True(t, appErr.NonRetryable())
				return
			}

			require.NoError(t, err)
			var out shared.GreetOutput
			require.NoError(t, val.Get(&out))
			assert.Equal(t, tt.want, out.Message)
		})
	}
}

// ---------- Workflow ----------

func newWorkflowEnv() *testsuite.TestWorkflowEnvironment {
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	env.RegisterActivity(&Activities{})
	return env
}

func TestGreetWorkflow_Success(t *testing.T) {
	env := newWorkflowEnv()

	env.ExecuteWorkflow(GreetWorkflow, shared.GreetInput{Name: "Alice", Lang: "es"})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	var out shared.GreetOutput
	require.NoError(t, env.GetWorkflowResult(&out))
	assert.Equal(t, "Hola Alice !", out.Message)
}

func TestGreetWorkflow_BusinessErrorIsPropagated(t *testing.T) {
	env := newWorkflowEnv()

	env.ExecuteWorkflow(GreetWorkflow, shared.GreetInput{Name: "Alice", Lang: "xx"})

	require.True(t, env.IsWorkflowCompleted())
	err := env.GetWorkflowError()
	require.Error(t, err)

	// Même chaîne d'erreurs que ce que reçoit le client Temporal côté server.
	var wfErr *temporal.WorkflowExecutionError
	assert.True(t, errors.As(err, &wfErr))
	var actErr *temporal.ActivityError
	assert.True(t, errors.As(err, &actErr))
	var appErr *temporal.ApplicationError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, shared.ErrTypeUnsupportedLang, appErr.Type())
}

func TestGreetWorkflow_RetriesTransientErrorThenSucceeds(t *testing.T) {
	env := newWorkflowEnv()
	var a *Activities

	// 2 échecs transitoires puis succès : la RetryPolicy fait le travail.
	env.OnActivity(a.Greet, mock.Anything, mock.Anything).
		Return(shared.GreetOutput{}, errors.New("db down")).Times(2)
	env.OnActivity(a.Greet, mock.Anything, mock.Anything).
		Return(shared.GreetOutput{Message: "ok"}, nil).Once()

	env.ExecuteWorkflow(GreetWorkflow, shared.GreetInput{Name: "Alice"})

	require.NoError(t, env.GetWorkflowError())
	var out shared.GreetOutput
	require.NoError(t, env.GetWorkflowResult(&out))
	assert.Equal(t, "ok", out.Message)
	env.AssertExpectations(t)
}

func TestGreetWorkflow_GivesUpAfterMaxAttempts(t *testing.T) {
	env := newWorkflowEnv()
	var a *Activities

	env.OnActivity(a.Greet, mock.Anything, mock.Anything).
		Return(shared.GreetOutput{}, temporal.NewApplicationError("db down", "TRANSIENT")).Times(3)

	env.ExecuteWorkflow(GreetWorkflow, shared.GreetInput{Name: "Alice"})

	err := env.GetWorkflowError()
	var appErr *temporal.ApplicationError
	require.True(t, errors.As(err, &appErr))
	assert.Equal(t, "TRANSIENT", appErr.Type())
	env.AssertExpectations(t) // exactement 3 tentatives
}
