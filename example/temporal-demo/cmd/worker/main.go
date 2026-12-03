package main

import (
	"log"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/example/temporal-demo/shared"
	"github.com/example/temporal-demo/workflows"
)

func main() {
	addr := os.Getenv("TEMPORAL_ADDRESS")
	if addr == "" {
		addr = client.DefaultHostPort
	}

	c, err := client.Dial(client.Options{HostPort: addr})
	if err != nil {
		log.Fatalf("connexion Temporal impossible: %v", err)
	}
	defer c.Close()

	w := worker.New(c, shared.TaskQueue, worker.Options{})
	// Enregistré sous le nom partagé : le server le démarre par son nom.
	w.RegisterWorkflowWithOptions(workflows.GreetWorkflow, workflow.RegisterOptions{Name: shared.GreetWorkflowName})
	w.RegisterActivity(&workflows.Activities{})

	log.Printf("worker à l'écoute sur la task queue %q", shared.TaskQueue)
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Fatalf("worker arrêté: %v", err)
	}
}
