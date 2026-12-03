// Package shared contient le "contrat" entre le server et le worker :
// nom de la task queue, nom du workflow, types d'entrée/sortie et types d'erreurs.
// Le server n'importe PAS le code du worker : il ne connaît que ce contrat.
package shared

const (
	TaskQueue         = "greeting-task-queue"
	GreetWorkflowName = "GreetWorkflow"
)

// Types d'erreurs métier (ApplicationError.Type()) renvoyés par le worker.
const (
	ErrTypeInvalidInput    = "INVALID_INPUT"
	ErrTypeUnsupportedLang = "UNSUPPORTED_LANG"
)

type GreetInput struct {
	Name string `json:"name"`
	Lang string `json:"lang"`
}

type GreetOutput struct {
	Message string `json:"message"`
}
