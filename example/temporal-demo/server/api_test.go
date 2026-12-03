package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"

	"github.com/example/temporal-demo/shared"
)

// fakeService remplace Temporal dans les tests de l'API.
type fakeService struct {
	start     func(ctx context.Context, id string, in shared.GreetInput) (Execution, error)
	wait      func(ctx context.Context, id, runID string) (shared.GreetOutput, error)
	isRunning func(ctx context.Context, id string) (bool, error)
	describe  func(ctx context.Context, id, runID string) (WorkflowState, error)
}

func (f *fakeService) Describe(ctx context.Context, id, runID string) (WorkflowState, error) {
	return f.describe(ctx, id, runID)
}

func (f *fakeService) Start(ctx context.Context, id string, in shared.GreetInput) (Execution, error) {
	if f.start != nil {
		return f.start(ctx, id, in)
	}
	return Execution{WorkflowID: "wf-1", RunID: "run-1"}, nil
}

func (f *fakeService) Wait(ctx context.Context, id, runID string) (shared.GreetOutput, error) {
	return f.wait(ctx, id, runID)
}

func (f *fakeService) IsRunning(ctx context.Context, id string) (bool, error) {
	return f.isRunning(ctx, id)
}

func newTestAPI(t *testing.T, svc Service) humatest.TestAPI {
	_, api := humatest.New(t)
	Register(api, NewHandler(svc, 50*time.Millisecond))
	return api
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(body, &v))
	return v
}

var businessErr = temporal.NewNonRetryableApplicationError(
	`unsupported language: "xx"`, shared.ErrTypeUnsupportedLang, nil)

// ---------- POST /greetings ----------

func TestStart_Async(t *testing.T) {
	var gotInput shared.GreetInput
	api := newTestAPI(t, &fakeService{
		start: func(_ context.Context, _ string, in shared.GreetInput) (Execution, error) {
			gotInput = in
			return Execution{WorkflowID: "wf-1", RunID: "run-1"}, nil
		},
	})

	resp := api.Post("/greetings", map[string]any{"name": "Alice", "lang": "en"})

	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	res := decode[ExecutionResult](t, resp.Body.Bytes())
	assert.Equal(t, "wf-1", res.WorkflowID)
	assert.Equal(t, StatusRunning, res.Status)
	assert.Equal(t, shared.GreetInput{Name: "Alice", Lang: "en"}, gotInput)
}

func TestStart_SyncSuccess(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		wait: func(context.Context, string, string) (shared.GreetOutput, error) {
			return shared.GreetOutput{Message: "Hello Alice !"}, nil
		},
	})

	resp := api.Post("/greetings?wait=true", map[string]any{"name": "Alice"})

	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	res := decode[ExecutionResult](t, resp.Body.Bytes())
	assert.Equal(t, StatusCompleted, res.Status)
	require.NotNil(t, res.Result)
	assert.Equal(t, "Hello Alice !", res.Result.Message)
}

func TestStart_SyncBusinessError(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		wait: func(context.Context, string, string) (shared.GreetOutput, error) {
			return shared.GreetOutput{}, businessErr
		},
	})

	resp := api.Post("/greetings?wait=true", map[string]any{"name": "Alice", "lang": "xx"})

	require.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	apiErr := decode[APIError](t, resp.Body.Bytes())
	assert.Equal(t, "wf-1", apiErr.WorkflowID)
	assert.Equal(t, shared.ErrTypeUnsupportedLang, apiErr.Failure.Type)
	assert.False(t, apiErr.Failure.Retryable)
}

func TestStart_SyncTimeoutReturnsRunning(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		wait: func(ctx context.Context, _, _ string) (shared.GreetOutput, error) {
			<-ctx.Done() // workflow trop long
			return shared.GreetOutput{}, ctx.Err()
		},
	})

	resp := api.Post("/greetings?wait=true", map[string]any{"name": "Alice"})

	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	res := decode[ExecutionResult](t, resp.Body.Bytes())
	assert.Equal(t, StatusRunning, res.Status)
	assert.Equal(t, "wf-1", res.WorkflowID)
}

func TestStart_AlreadyStarted(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		start: func(context.Context, string, shared.GreetInput) (Execution, error) {
			return Execution{}, serviceerror.NewWorkflowExecutionAlreadyStarted("exists", "req", "run")
		},
	})

	resp := api.Post("/greetings", map[string]any{"id": "wf-1", "name": "Alice"})

	require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
	apiErr := decode[APIError](t, resp.Body.Bytes())
	assert.Equal(t, "ALREADY_STARTED", apiErr.Failure.Type)
}

func TestStart_ValidationByHuma(t *testing.T) {
	api := newTestAPI(t, &fakeService{})

	resp := api.Post("/greetings", map[string]any{"name": ""})

	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code)
}

// ---------- GET /greetings/{id} ----------

func TestGet(t *testing.T) {
	tests := []struct {
		name       string
		svc        *fakeService
		wantCode   int
		wantStatus string
		check      func(t *testing.T, res ExecutionResult)
	}{
		{
			name:     "en cours",
			svc:      &fakeService{isRunning: func(context.Context, string) (bool, error) { return true, nil }},
			wantCode: http.StatusOK, wantStatus: StatusRunning,
		},
		{
			name: "terminé avec succès",
			svc: &fakeService{
				isRunning: func(context.Context, string) (bool, error) { return false, nil },
				wait: func(context.Context, string, string) (shared.GreetOutput, error) {
					return shared.GreetOutput{Message: "Bonjour Alice !"}, nil
				},
			},
			wantCode: http.StatusOK, wantStatus: StatusCompleted,
			check: func(t *testing.T, res ExecutionResult) {
				require.NotNil(t, res.Result)
				assert.Equal(t, "Bonjour Alice !", res.Result.Message)
			},
		},
		{
			name: "terminé en erreur",
			svc: &fakeService{
				isRunning: func(context.Context, string) (bool, error) { return false, nil },
				wait: func(context.Context, string, string) (shared.GreetOutput, error) {
					return shared.GreetOutput{}, businessErr
				},
			},
			wantCode: http.StatusOK, wantStatus: StatusFailed,
			check: func(t *testing.T, res ExecutionResult) {
				require.NotNil(t, res.Error)
				assert.Equal(t, shared.ErrTypeUnsupportedLang, res.Error.Type)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := newTestAPI(t, tt.svc)

			resp := api.Get("/greetings/wf-1")

			require.Equal(t, tt.wantCode, resp.Code, resp.Body.String())
			res := decode[ExecutionResult](t, resp.Body.Bytes())
			assert.Equal(t, "wf-1", res.WorkflowID)
			assert.Equal(t, tt.wantStatus, res.Status)
			if tt.check != nil {
				tt.check(t, res)
			}
		})
	}
}

func TestGet_NotFound(t *testing.T) {
	api := newTestAPI(t, &fakeService{
		isRunning: func(context.Context, string) (bool, error) {
			return false, serviceerror.NewNotFound("workflow not found")
		},
	})

	resp := api.Get("/greetings/unknown")

	require.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	apiErr := decode[APIError](t, resp.Body.Bytes())
	assert.Equal(t, "NOT_FOUND", apiErr.Failure.Type)
}
