// Package service contient la logique métier : création du topic Kafka (sarama)
// et gestion du schéma associé dans le Schema Registry (srclient).
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/IBM/sarama"
	"github.com/riferrei/srclient"
)

// Erreurs métier exposées aux handlers (aucune dépendance HTTP ici).
var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidInput = errors.New("invalid input")
)

// subjectSuffix : TopicNameStrategy de Confluent -> subject = "<topic>-value".
const subjectSuffix = "-value"

// TopicAdmin est le sous-ensemble de sarama.ClusterAdmin dont on a besoin.
// sarama.ClusterAdmin l'implémente déjà, et on peut le mocker facilement.
type TopicAdmin interface {
	CreateTopic(topic string, detail *sarama.TopicDetail, validateOnly bool) error
	DeleteTopic(topic string) error
}

// Schema est le modèle métier retourné par le service.
type Schema struct {
	ID         int
	Version    int
	Topic      string
	Subject    string
	Type       string
	Definition string
}

// CreateParams regroupe les paramètres de création.
type CreateParams struct {
	Topic             string
	Type              string // AVRO | JSON | PROTOBUF
	Definition        string
	Partitions        int32
	ReplicationFactor int16
}

// Service orchestre sarama + srclient.
type Service struct {
	registry srclient.ISchemaRegistryClient
	admin    TopicAdmin
}

func New(registry srclient.ISchemaRegistryClient, admin TopicAdmin) *Service {
	return &Service{registry: registry, admin: admin}
}

// SubjectFor retourne le subject associé à un topic.
func SubjectFor(topic string) string { return topic + subjectSuffix }

// Create crée le topic (s'il n'existe pas) puis enregistre le schéma.
func (s *Service) Create(ctx context.Context, p CreateParams) (*Schema, error) {
	typ, err := parseType(p.Type)
	if err != nil {
		return nil, err
	}
	if p.Partitions <= 0 {
		p.Partitions = 1
	}
	if p.ReplicationFactor <= 0 {
		p.ReplicationFactor = 1
	}

	detail := &sarama.TopicDetail{NumPartitions: p.Partitions, ReplicationFactor: p.ReplicationFactor}
	if err := s.admin.CreateTopic(p.Topic, detail, false); err != nil && !errors.Is(err, sarama.ErrTopicAlreadyExists) {
		return nil, fmt.Errorf("create topic %q: %w", p.Topic, err)
	}

	subject := SubjectFor(p.Topic)
	if _, err := s.registry.CreateSchema(subject, p.Definition, typ); err != nil {
		return nil, fmt.Errorf("register schema %q: %w", subject, err)
	}

	// CreateSchema ne renvoie pas la version : on relit la dernière version.
	return s.Get(ctx, p.Topic)
}

// Get retourne la dernière version du schéma d'un topic.
func (s *Service) Get(_ context.Context, topic string) (*Schema, error) {
	subject := SubjectFor(topic)
	sch, err := s.registry.GetLatestSchema(subject)
	if err != nil {
		if isNotFound(err) {
			return nil, fmt.Errorf("%w: subject %q", ErrNotFound, subject)
		}
		return nil, fmt.Errorf("get schema %q: %w", subject, err)
	}
	return toSchema(topic, subject, sch), nil
}

// List retourne les topics qui ont un schéma "-value".
func (s *Service) List(_ context.Context) ([]string, error) {
	subjects, err := s.registry.GetSubjects()
	if err != nil {
		return nil, fmt.Errorf("list subjects: %w", err)
	}
	topics := make([]string, 0, len(subjects))
	for _, sub := range subjects {
		if t, ok := strings.CutSuffix(sub, subjectSuffix); ok {
			topics = append(topics, t)
		}
	}
	return topics, nil
}

// Delete supprime le subject (soft ou hard) et, optionnellement, le topic Kafka.
func (s *Service) Delete(ctx context.Context, topic string, permanent, deleteTopic bool) error {
	// Vérifie l'existence pour renvoyer un 404 propre.
	if _, err := s.Get(ctx, topic); err != nil {
		return err
	}

	subject := SubjectFor(topic)
	// Le Schema Registry impose un soft delete avant un hard delete.
	if err := s.registry.DeleteSubject(subject, false); err != nil {
		return fmt.Errorf("soft delete %q: %w", subject, err)
	}
	if permanent {
		if err := s.registry.DeleteSubject(subject, true); err != nil {
			return fmt.Errorf("hard delete %q: %w", subject, err)
		}
	}

	if deleteTopic {
		if err := s.admin.DeleteTopic(topic); err != nil && !errors.Is(err, sarama.ErrUnknownTopicOrPartition) {
			return fmt.Errorf("delete topic %q: %w", topic, err)
		}
	}
	return nil
}

func parseType(t string) (srclient.SchemaType, error) {
	switch strings.ToUpper(t) {
	case "", string(srclient.Avro):
		return srclient.Avro, nil
	case string(srclient.Json):
		return srclient.Json, nil
	case string(srclient.Protobuf):
		return srclient.Protobuf, nil
	default:
		return "", fmt.Errorf("%w: unknown schema type %q", ErrInvalidInput, t)
	}
}

// isNotFound reconnaît les 404 du vrai registry (codes 404xx) et du mock srclient.
func isNotFound(err error) bool {
	var srErr srclient.Error
	if errors.As(err, &srErr) {
		return srErr.Code/100 == 404
	}
	return strings.Contains(err.Error(), "not found")
}

func toSchema(topic, subject string, s *srclient.Schema) *Schema {
	typ := string(srclient.Avro)
	if t := s.SchemaType(); t != nil && *t != "" {
		typ = string(*t)
	}
	return &Schema{
		ID:         s.ID(),
		Version:    s.Version(),
		Topic:      topic,
		Subject:    subject,
		Type:       typ,
		Definition: s.Schema(),
	}
}
