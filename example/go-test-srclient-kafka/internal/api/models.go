package api

// ---- Entrées ----

type CreateSchemaBody struct {
	Topic             string `json:"topic" minLength:"1" pattern:"^[a-zA-Z0-9._-]+$" doc:"Nom du topic Kafka"`
	SchemaType        string `json:"schemaType,omitempty" enum:"AVRO,JSON,PROTOBUF" default:"AVRO"`
	Schema            string `json:"schema" minLength:"1" doc:"Définition du schéma"`
	Partitions        int32  `json:"partitions,omitempty" minimum:"1" default:"1"`
	ReplicationFactor int16  `json:"replicationFactor,omitempty" minimum:"1" default:"1"`
}

type CreateSchemaInput struct {
	Body CreateSchemaBody
}

type TopicPathInput struct {
	Topic string `path:"topic" minLength:"1"`
}

type DeleteSchemaInput struct {
	Topic       string `path:"topic" minLength:"1"`
	Permanent   bool   `query:"permanent" doc:"Hard delete dans le Schema Registry"`
	DeleteTopic bool   `query:"deleteTopic" doc:"Supprime aussi le topic Kafka"`
}

// ---- Sorties ----

type SchemaBody struct {
	ID         int    `json:"id"`
	Version    int    `json:"version"`
	Topic      string `json:"topic"`
	Subject    string `json:"subject"`
	SchemaType string `json:"schemaType"`
	Schema     string `json:"schema"`
}

type SchemaOutput struct {
	Body SchemaBody
}

type ListSchemasBody struct {
	Topics []string `json:"topics"`
}

type ListSchemasOutput struct {
	Body ListSchemasBody
}
