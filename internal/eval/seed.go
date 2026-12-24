package eval

// SeedMemory is a minimal seed descriptor shared by the LoCoMo ingest helpers
// and the Core adapter. It intentionally uses plain strings/maps so evaluating
// LoCoMo does not depend on the retired legacy engine types.
type SeedMemory struct {
	ID              string
	Content         string
	CognitiveType   string
	ContentCategory string
	AgentID         string
	ProjectID       string
	Metadata        map[string]any
}
