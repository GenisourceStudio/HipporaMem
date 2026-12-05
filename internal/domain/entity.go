package domain

import "time"

// Entity is a named entity in the knowledge graph (docs 06 §4.6). Entities are
// P1 capability: they connect memories to the people/projects/tools/tech they
// mention.
type Entity struct {
	ID             ID             `json:"id"`
	OwnerID        string         `json:"owner_id"`
	TenantID       string         `json:"tenant_id,omitempty"`
	EntityType     string         `json:"entity_type"`
	CanonicalName  string         `json:"canonical_name"`
	NormalizedName string         `json:"normalized_name"`
	Aliases        []string       `json:"aliases,omitempty"`
	Description    string         `json:"description,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// Relation connects two knowledge objects (docs 06 §4.7). It supports the
// relation types listed there (supports, contradicts, supersedes, refines,
// duplicates, derived_from, related_to, mentions).
type Relation struct {
	ID             ID             `json:"id"`
	OwnerID        string         `json:"owner_id"`
	TenantID       string         `json:"tenant_id,omitempty"`
	FromObjectID   ID             `json:"from_object_id"`
	FromObjectType string         `json:"from_object_type"` // "memory" | "entity"
	ToObjectID     ID             `json:"to_object_id"`
	ToObjectType   string         `json:"to_object_type"`
	RelationType   string         `json:"relation_type"`
	Confidence     float64        `json:"confidence"`
	SourceID       ID             `json:"source_id,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// MemoryEntity links a memory to an entity with a role (docs 06 §4.8).
type MemoryEntity struct {
	MemoryID  ID        `json:"memory_id"`
	EntityID  ID        `json:"entity_id"`
	Role      string    `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}
