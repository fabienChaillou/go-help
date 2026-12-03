// Package workflows contient le code exécuté par le worker.
package workflows

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/example/temporal-demo/shared"
)

var greetings = map[string]string{
	"fr": "Bonjour",
	"en": "Hello",
	"es": "Hola",
}

// Activities regroupe les activities (struct = facile d'injecter des dépendances).
type Activities struct{}

// Greet construit le message.
// Erreur métier => NonRetryableApplicationError : Temporal ne retente pas
// et l'erreur remonte telle quelle (Type + Message) jusqu'au client.
func (a *Activities) Greet(ctx context.Context, in shared.GreetInput) (shared.GreetOutput, error) {
	if strings.TrimSpace(in.Name) == "" {
		return shared.GreetOutput{}, temporal.NewNonRetryableApplicationError(
			"name is required", shared.ErrTypeInvalidInput, nil)
	}

	lang := in.Lang
	if lang == "" {
		lang = "fr"
	}
	word, ok := greetings[lang]
	if !ok {
		return shared.GreetOutput{}, temporal.NewNonRetryableApplicationError(
			fmt.Sprintf("unsupported language: %q", lang), shared.ErrTypeUnsupportedLang, nil)
	}

	return shared.GreetOutput{Message: fmt.Sprintf("%s %s !", word, in.Name)}, nil
}

// GreetWorkflow orchestre l'activity et renvoie son résultat (ou son erreur).
func GreetWorkflow(ctx workflow.Context, in shared.GreetInput) (shared.GreetOutput, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Second,
		// IMPORTANT : sans MaximumAttempts, une erreur "retryable" est retentée
		// à l'infini et le client n'obtient jamais de réponse.
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second,
			MaximumAttempts: 3,
		},
	})

	var a *Activities
	var out shared.GreetOutput
	if err := workflow.ExecuteActivity(ctx, a.Greet, in).Get(ctx, &out); err != nil {
		// On renvoie l'erreur telle quelle : la chaîne
		// WorkflowExecutionError -> ActivityError -> ApplicationError
		// est conservée et lisible côté server avec errors.As.
		return shared.GreetOutput{}, err
	}
	return out, nil
}
