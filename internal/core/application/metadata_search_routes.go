package application

import (
	"context"
	"errors"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type metadataSearchRoute struct {
	name string
	search func(context.Context, domain.MemorySearchRequest) ([]domain.Memory, error)
}

func (r metadataSearchRoute) Name() string { return r.name }
func (r metadataSearchRoute) Search(ctx context.Context, request domain.MemorySearchRequest) ([]domain.Memory, error) {
	return r.search(ctx, request)
}

// NewMetadataSearchRoutes creates the built-in Entity, Tag, and Recency routes.
// Entity and Tag match query text against stored metadata values; Recency
// contributes recent visible Memories independently of lexical query matches.
func NewMetadataSearchRoutes(search ports.MemoryFacetSearch) ([]ports.MemorySearchRoute, error) {
	if search == nil { return nil, errors.New("Memory facet search is not configured") }
	return []ports.MemorySearchRoute{
		metadataSearchRoute{name:"entity", search:search.SearchMemoriesByEntity},
		metadataSearchRoute{name:"tag", search:search.SearchMemoriesByTag},
		metadataSearchRoute{name:"recency", search:search.SearchRecentMemories},
	}, nil
}
