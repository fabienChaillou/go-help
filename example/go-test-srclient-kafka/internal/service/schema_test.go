package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/IBM/sarama"
	"github.com/riferrei/srclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/example/schema-api/internal/service"
)

const userSchema = `{"type":"record","name":"User","fields":[{"name":"id","type":"string"}]}`

// fakeAdmin remplace sarama.ClusterAdmin dans les tests unitaires.
type fakeAdmin struct {
	created   map[string]*sarama.TopicDetail
	deleted   []string
	createErr error
	deleteErr error
}

func newFakeAdmin() *fakeAdmin { return &fakeAdmin{created: map[string]*sarama.TopicDetail{}} }

func (f *fakeAdmin) CreateTopic(topic string, d *sarama.TopicDetail, _ bool) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.created[topic] = d
	return nil
}

func (f *fakeAdmin) DeleteTopic(topic string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, topic)
	return nil
}

// newService utilise le mock officiel fourni par srclient.
func newService() (*service.Service, *srclient.MockSchemaRegistryClient, *fakeAdmin) {
	reg := srclient.CreateMockSchemaRegistryClient("http://mock")
	admin := newFakeAdmin()
	return service.New(reg, admin), reg, admin
}

func TestCreate_CreatesTopicAndRegistersSchema(t *testing.T) {
	svc, _, admin := newService()

	got, err := svc.Create(context.Background(), service.CreateParams{
		Topic: "users", Type: "AVRO", Definition: userSchema, Partitions: 3, ReplicationFactor: 1,
	})

	require.NoError(t, err)
	assert.Equal(t, "users-value", got.Subject)
	assert.Equal(t, 1, got.Version)
	assert.Equal(t, "AVRO", got.Type)
	require.Contains(t, admin.created, "users")
	assert.EqualValues(t, 3, admin.created["users"].NumPartitions)
}

func TestCreate_TopicAlreadyExistsIsIgnored(t *testing.T) {
	svc, _, admin := newService()
	admin.createErr = &sarama.TopicError{Err: sarama.ErrTopicAlreadyExists}

	_, err := svc.Create(context.Background(), service.CreateParams{Topic: "users", Definition: userSchema})

	require.NoError(t, err)
}

func TestCreate_TopicErrorIsReturned(t *testing.T) {
	svc, _, admin := newService()
	admin.createErr = errors.New("broker down")

	_, err := svc.Create(context.Background(), service.CreateParams{Topic: "users", Definition: userSchema})

	require.ErrorContains(t, err, "broker down")
}

func TestCreate_InvalidType(t *testing.T) {
	svc, _, _ := newService()

	_, err := svc.Create(context.Background(), service.CreateParams{Topic: "users", Type: "XML", Definition: userSchema})

	require.ErrorIs(t, err, service.ErrInvalidInput)
}

func TestGet_NotFound(t *testing.T) {
	svc, _, _ := newService()

	_, err := svc.Get(context.Background(), "unknown")

	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestList_ReturnsTopics(t *testing.T) {
	svc, reg, _ := newService()
	_, _ = reg.CreateSchema("orders-value", userSchema, srclient.Avro)
	_, _ = reg.CreateSchema("orders-key", `"string"`, srclient.Avro) // ignoré

	topics, err := svc.List(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []string{"orders"}, topics)
}

func TestDelete_RemovesSubjectAndTopic(t *testing.T) {
	svc, reg, admin := newService()
	_, _ = reg.CreateSchema("users-value", userSchema, srclient.Avro)

	err := svc.Delete(context.Background(), "users", true, true)

	require.NoError(t, err)
	_, err = svc.Get(context.Background(), "users")
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, []string{"users"}, admin.deleted)
}

func TestDelete_NotFound(t *testing.T) {
	svc, _, _ := newService()

	err := svc.Delete(context.Background(), "unknown", false, false)

	require.ErrorIs(t, err, service.ErrNotFound)
}
