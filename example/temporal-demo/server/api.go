package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/example/temporal-demo/shared"
)

const (
	StatusRunning   = "RUNNING"
	StatusCompleted = "COMPLETED"
	StatusFailed    = "FAILED"
)

type GreetRequest struct {
	ID   string `json:"id,omitempty" doc:"Workflow ID optionnel (idempotence)"`
	Name string `json:"name" minLength:"1" doc:"Nom à saluer"`
	Lang string `json:"lang,omitempty" doc:"fr, en ou es (validé par le worker)"`
}

type StartInput struct {
	Wait bool `query:"wait" doc:"true = attendre le résultat du workflow"`
	Body GreetRequest
}

type GetInput struct {
	ID string `path:"id" doc:"Workflow ID"`
}

type ExecutionResult struct {
	WorkflowID string              `json:"workflowId"`
	RunID      string              `json:"runId,omitempty"`
	Status     string              `json:"status" enum:"RUNNING,COMPLETED,FAILED"`
	Result     *shared.GreetOutput `json:"result,omitempty"`
	Error      *WorkflowError      `json:"error,omitempty"`
}

type ExecutionOutput struct {
	Status int // code HTTP dynamique (200 / 202)
	Body   ExecutionResult
}

type Handler struct {
	svc         Service
	waitTimeout time.Duration
}

func NewHandler(svc Service, waitTimeout time.Duration) *Handler {
	return &Handler{svc: svc, waitTimeout: waitTimeout}
}

func Register(api huma.API, h *Handler) {
	huma.Register(api, huma.Operation{
		OperationID: "start-greeting",
		Method:      http.MethodPost,
		Path:        "/greetings",
		Summary:     "Démarre un workflow (async, ou sync avec ?wait=true)",
	}, h.Start)

	huma.Register(api, huma.Operation{
		OperationID: "get-greeting",
		Method:      http.MethodGet,
		Path:        "/greetings/{id}",
		Summary:     "Statut, résultat ou erreur d'un workflow",
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "describe-workflow",
		Method:      http.MethodGet,
		Path:        "/workflows/{id}",
		Summary:     "État Temporal d'un workflow : statut, activities en cours, résultat ou erreur",
	}, h.Describe)
}

type DescribeInput struct {
	ID    string `path:"id" doc:"Workflow ID"`
	RunID string `query:"runId" doc:"Run ID optionnel (défaut : dernier run)"`
}

type DescribeOutput struct {
	Body WorkflowState
}

// Describe : 200 si le workflow existe (même FAILED : l'erreur est dans le body), 404 sinon.
func (h *Handler) Describe(ctx context.Context, in *DescribeInput) (*DescribeOutput, error) {
	state, err := h.svc.Describe(ctx, in.ID, in.RunID)
	if err != nil {
		return nil, newAPIError(err, in.ID)
	}
	return &DescribeOutput{Body: state}, nil
}

// Start :
//   - wait=false : 202 + workflowId (le client poll GET /greetings/{id})
//   - wait=true  : 200 + résultat, ou erreur HTTP mappée depuis Temporal.
//     Si le workflow dépasse waitTimeout => 202 RUNNING (le client peut poller).
func (h *Handler) Start(ctx context.Context, in *StartInput) (*ExecutionOutput, error) {
	exec, err := h.svc.Start(ctx, in.Body.ID, shared.GreetInput{Name: in.Body.Name, Lang: in.Body.Lang})
	if err != nil {
		return nil, newAPIError(err, in.Body.ID) // ex : 409 ALREADY_STARTED, 500 Temporal injoignable
	}

	running := &ExecutionOutput{
		Status: http.StatusAccepted,
		Body:   ExecutionResult{WorkflowID: exec.WorkflowID, RunID: exec.RunID, Status: StatusRunning},
	}
	if !in.Wait {
		return running, nil
	}

	waitCtx, cancel := context.WithTimeout(ctx, h.waitTimeout)
	defer cancel()

	out, err := h.svc.Wait(waitCtx, exec.WorkflowID, exec.RunID)
	if err != nil {
		// Notre délai d'attente a expiré mais le workflow continue côté Temporal.
		if errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return running, nil
		}
		return nil, newAPIError(err, exec.WorkflowID) // ex : 422 UNSUPPORTED_LANG
	}

	return &ExecutionOutput{
		Status: http.StatusOK,
		Body: ExecutionResult{
			WorkflowID: exec.WorkflowID, RunID: exec.RunID,
			Status: StatusCompleted, Result: &out,
		},
	}, nil
}

// Get renvoie toujours 200 si le workflow existe : l'échec du workflow
// est une donnée (status=FAILED + error), pas une erreur de la requête GET.
func (h *Handler) Get(ctx context.Context, in *GetInput) (*ExecutionOutput, error) {
	running, err := h.svc.IsRunning(ctx, in.ID)
	if err != nil {
		return nil, newAPIError(err, in.ID) // 404 si inconnu
	}

	res := ExecutionResult{WorkflowID: in.ID, Status: StatusRunning}
	if !running {
		// Le workflow est terminé : Get() répond immédiatement.
		out, err := h.svc.Wait(ctx, in.ID, "")
		if err != nil {
			we, _ := Classify(err)
			res.Status, res.Error = StatusFailed, &we
		} else {
			res.Status, res.Result = StatusCompleted, &out
		}
	}
	return &ExecutionOutput{Status: http.StatusOK, Body: res}, nil
}
