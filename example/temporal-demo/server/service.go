package server

import (
	"context"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"

	"github.com/example/temporal-demo/shared"
)

type Execution struct {
	WorkflowID string
	RunID      string
}

// Service est l'abstraction utilisée par les handlers HTTP.
// Elle permet de tester l'API sans serveur Temporal (fake dans les tests).
type Service interface {
	// Start envoie le workflow à Temporal et rend la main immédiatement.
	Start(ctx context.Context, workflowID string, in shared.GreetInput) (Execution, error)
	// Wait bloque jusqu'à la fin du workflow (ou l'expiration de ctx)
	// et renvoie son résultat ou son erreur.
	Wait(ctx context.Context, workflowID, runID string) (shared.GreetOutput, error)
	// IsRunning indique si le workflow tourne encore (non bloquant).
	IsRunning(ctx context.Context, workflowID string) (bool, error)
	// Describe renvoie l'état complet (statut, activities en cours, résultat/erreur).
	// runID vide = dernier run.
	Describe(ctx context.Context, workflowID, runID string) (WorkflowState, error)
}

// TemporalService est l'implémentation réelle basée sur client.Client.
type TemporalService struct {
	c client.Client
}

func NewTemporalService(c client.Client) *TemporalService {
	return &TemporalService{c: c}
}

func (s *TemporalService) Start(ctx context.Context, workflowID string, in shared.GreetInput) (Execution, error) {
	run, err := s.c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        workflowID, // vide => Temporal génère un UUID
		TaskQueue: shared.TaskQueue,
		// Borne la durée totale : le client finit toujours par avoir une réponse.
		WorkflowExecutionTimeout: time.Minute,
		// Par défaut le SDK renvoie silencieusement le run existant
		// si l'ID est déjà utilisé : on préfère une vraie erreur (=> 409).
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}, shared.GreetWorkflowName, in) // nom du workflow : pas d'import du code worker
	if err != nil {
		return Execution{}, err
	}
	return Execution{WorkflowID: run.GetID(), RunID: run.GetRunID()}, nil
}

func (s *TemporalService) Wait(ctx context.Context, workflowID, runID string) (shared.GreetOutput, error) {
	var out shared.GreetOutput
	// Get() bloque jusqu'à la fin du workflow : c'est ICI que l'on récupère
	// le résultat ou l'erreur (WorkflowExecutionError -> ActivityError -> ApplicationError).
	err := s.c.GetWorkflow(ctx, workflowID, runID).Get(ctx, &out)
	return out, err
}

func (s *TemporalService) IsRunning(ctx context.Context, workflowID string) (bool, error) {
	resp, err := s.c.DescribeWorkflowExecution(ctx, workflowID, "")
	if err != nil {
		return false, err
	}
	return resp.GetWorkflowExecutionInfo().GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, nil
}
