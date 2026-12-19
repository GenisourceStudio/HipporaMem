package domain

type MemorySearchRequest struct {
	Query string
	VisibleScopes []Scope
	IncludeArchived bool
	Limit int
}
