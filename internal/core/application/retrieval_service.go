package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

type RetrievalService struct { store ports.CoreStorage }

type RetrievalInput struct {
	Query string
	VisibleScopes []domain.Scope
	IncludeArchived bool
	TopK int
	MaxGraphDepth int
	MaxNeighborsPerNode int
}

type RetrievalItem struct {
	Memory domain.Memory
	Score float64
	Depth int
	MatchedRoutes []string
	RelationIDs []domain.RelationID
}

type RetrievalResult struct { Items []RetrievalItem }

func NewRetrievalService(store ports.CoreStorage) *RetrievalService {
	return &RetrievalService{store: store}
}

func (s *RetrievalService) Search(ctx context.Context, input RetrievalInput) (RetrievalResult, error) {
	if s == nil || s.store == nil { return RetrievalResult{}, errors.New("Core storage is not configured") }
	if strings.TrimSpace(input.Query) == "" { return RetrievalResult{}, errors.New("retrieval query is required") }
	if len(input.VisibleScopes) == 0 { return RetrievalResult{}, errors.New("at least one visible scope is required") }
	for _, scope := range input.VisibleScopes {
		if err := scope.Validate(); err != nil { return RetrievalResult{}, fmt.Errorf("invalid visible scope: %w", err) }
	}

	topK := input.TopK
	if topK <= 0 { topK = 20 }
	if topK > 100 { topK = 100 }
	depth := input.MaxGraphDepth
	if depth <= 0 { depth = 1 }
	if depth > 2 { return RetrievalResult{}, errors.New("maximum graph depth is 2") }
	neighbors := input.MaxNeighborsPerNode
	if neighbors <= 0 { neighbors = 5 }
	if neighbors > 50 { neighbors = 50 }

	direct, err := s.store.Memories().SearchMemories(ctx, domain.MemorySearchRequest{
		Query: input.Query, VisibleScopes: input.VisibleScopes,
		IncludeArchived: input.IncludeArchived, Limit: topK,
	})
	if err != nil { return RetrievalResult{}, err }

	items := make(map[domain.MemoryID]RetrievalItem, topK*2)
	visited := make(map[domain.MemoryID]bool, topK*4)
	for rank, memory := range direct {
		items[memory.ID] = RetrievalItem{
			Memory: memory, Score: reciprocalRank(rank + 1, 60), Depth: 0,
			MatchedRoutes: []string{"fts5"},
		}
		visited[memory.ID] = true
	}

	frontier := direct
	graphRank := 0
	for currentDepth := 1; currentDepth <= depth && len(frontier) > 0; currentDepth++ {
		next := make([]domain.Memory, 0)
		for _, parent := range frontier {
			outgoing, err := s.store.Relations().ListRelationsFrom(ctx, parent.ID, neighbors)
			if err != nil { return RetrievalResult{}, err }
			incoming, err := s.store.Relations().ListRelationsTo(ctx, parent.ID, neighbors)
			if err != nil { return RetrievalResult{}, err }

			relations := make([]domain.MemoryRelation, 0, len(outgoing)+len(incoming))
			relations = append(relations, outgoing...)
			relations = append(relations, incoming...)
			for _, relation := range relations {
				if relation.Weight <= 0 { continue }
				neighborID := relation.To
				if relation.From == parent.ID { neighborID = relation.To } else { neighborID = relation.From }
				if visited[neighborID] { continue }

				memory, err := s.store.GetMemory(ctx, neighborID)
				if err != nil {
					if errors.Is(err, ports.ErrNotFound) { continue }
					return RetrievalResult{}, err
				}
				if memory.Status == domain.MemoryDeleted { continue }
				if !memoryVisible(memory, input.VisibleScopes) { continue }
				if input.IncludeArchived {
					if memory.Status != domain.MemoryActive && memory.Status != domain.MemoryArchived { continue }
				} else if memory.Status != domain.MemoryActive {
					continue
				}

				visited[neighborID] = true
				graphRank++
				items[neighborID] = RetrievalItem{
					Memory: memory,
					Score: reciprocalRank(graphRank, 60) * relation.Weight,
					Depth: currentDepth,
					MatchedRoutes: []string{"graph"},
					RelationIDs: []domain.RelationID{relation.ID},
				}
				if currentDepth < depth { next = append(next, memory) }
			}
		}
		frontier = next
	}

	result := make([]RetrievalItem, 0, len(items))
	for _, item := range items { result = append(result, item) }
	sort.Slice(result, func(i, j int) bool {
		if result[i].Score != result[j].Score { return result[i].Score > result[j].Score }
		if result[i].Memory.Importance != result[j].Memory.Importance {
			return result[i].Memory.Importance > result[j].Memory.Importance
		}
		return result[i].Memory.UpdatedAt.After(result[j].Memory.UpdatedAt)
	})
	if len(result) > topK { result = result[:topK] }
	return RetrievalResult{Items: result}, nil
}

func reciprocalRank(rank, constant int) float64 {
	return 1.0 / float64(constant+rank)
}

func memoryVisible(memory domain.Memory, scopes []domain.Scope) bool {
	for _, scope := range scopes {
		if memory.Scope.Type == scope.Type && memory.Scope.ID == scope.ID { return true }
	}
	return false
}
