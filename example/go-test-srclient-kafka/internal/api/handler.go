// Package api expose le CRUD HTTP via Huma. Les handlers ne connaissent
// qu'une interface SchemaService : facile à mocker dans les tests.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/example/schema-api/internal/service"
)

// SchemaService est le contrat attendu par les handlers (implémenté par *service.Service).
type SchemaService interface {
	Create(ctx context.Context, p service.CreateParams) (*service.Schema, error)
	Get(ctx context.Context, topic string) (*service.Schema, error)
	List(ctx context.Context) ([]string, error)
	Delete(ctx context.Context, topic string, permanent, deleteTopic bool) error
}

type Handler struct {
	svc SchemaService
}

func NewHandler(svc SchemaService) *Handler { return &Handler{svc: svc} }

// Register déclare les routes sur n'importe quelle huma.API (humagin, humatest...).
func (h *Handler) Register(api huma.API) {
	tags := []string{"schemas"}

	huma.Register(api, huma.Operation{
		OperationID: "create-schema", Method: http.MethodPost, Path: "/schemas",
		Summary: "Crée le topic et enregistre son schéma", Tags: tags,
		DefaultStatus: http.StatusCreated,
	}, h.Create)

	huma.Register(api, huma.Operation{
		OperationID: "list-schemas", Method: http.MethodGet, Path: "/schemas",
		Summary: "Liste les topics ayant un schéma", Tags: tags,
	}, h.List)

	huma.Register(api, huma.Operation{
		OperationID: "get-schema", Method: http.MethodGet, Path: "/schemas/{topic}",
		Summary: "Récupère la dernière version du schéma", Tags: tags,
	}, h.Get)

	huma.Register(api, huma.Operation{
		OperationID: "delete-schema", Method: http.MethodDelete, Path: "/schemas/{topic}",
		Summary: "Supprime le schéma (et optionnellement le topic)", Tags: tags,
		DefaultStatus: http.StatusNoContent,
	}, h.Delete)
}

func (h *Handler) Create(ctx context.Context, in *CreateSchemaInput) (*SchemaOutput, error) {
	s, err := h.svc.Create(ctx, service.CreateParams{
		Topic:             in.Body.Topic,
		Type:              in.Body.SchemaType,
		Definition:        in.Body.Schema,
		Partitions:        in.Body.Partitions,
		ReplicationFactor: in.Body.ReplicationFactor,
	})
	if err != nil {
		return nil, toHTTPError(err)
	}
	return &SchemaOutput{Body: toBody(s)}, nil
}

func (h *Handler) Get(ctx context.Context, in *TopicPathInput) (*SchemaOutput, error) {
	s, err := h.svc.Get(ctx, in.Topic)
	if err != nil {
		return nil, toHTTPError(err)
	}
	return &SchemaOutput{Body: toBody(s)}, nil
}

func (h *Handler) List(ctx context.Context, _ *struct{}) (*ListSchemasOutput, error) {
	topics, err := h.svc.List(ctx)
	if err != nil {
		return nil, toHTTPError(err)
	}
	return &ListSchemasOutput{Body: ListSchemasBody{Topics: topics}}, nil
}

func (h *Handler) Delete(ctx context.Context, in *DeleteSchemaInput) (*struct{}, error) {
	if err := h.svc.Delete(ctx, in.Topic, in.Permanent, in.DeleteTopic); err != nil {
		return nil, toHTTPError(err)
	}
	return nil, nil
}

// toHTTPError traduit les erreurs métier en erreurs HTTP Huma.
func toHTTPError(err error) error {
	switch {
	case errors.Is(err, service.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, service.ErrInvalidInput):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		return huma.Error500InternalServerError("internal error", err)
	}
}

func toBody(s *service.Schema) SchemaBody {
	return SchemaBody{
		ID: s.ID, Version: s.Version, Topic: s.Topic,
		Subject: s.Subject, SchemaType: s.Type, Schema: s.Definition,
	}
}
