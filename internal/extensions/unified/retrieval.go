// Package unified implements EXT-007 Unified Knowledge Retrieval: one result
// type for Core Memories and Note passages, with common provenance (source,
// kind, score), so callers do not need to branch on storage owner.
package unified

import (
	"context"
	"errors"
	"sort"
	"strings"

	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/extensions/notes"
)

// Kind identifies the owner type of a unified result.
type Kind string

const (
	KindMemory Kind = "memory"
	KindNote   Kind = "note"
)

// KnowledgeItem is the unified return type. Exactly one of Memory / Note is
// populated based on Kind. Provenance is always present.
type KnowledgeItem struct {
	Kind   Kind           `json:"kind"`
	ID     string         `json:"id"`
	Title  string         `json:"title,omitempty"`
	Text   string         `json:"text"`
	Score  float64        `json:"score"`
	Source string         `json:"source"` // stable ref: memory SourceRef or "note://<id>"
	Routes []string       `json:"routes,omitempty"`
	Memory *domain.Memory `json:"memory,omitempty"`
	Note   *notes.Note    `json:"note,omitempty"`
}

func fromMemory(item application.RetrievalItem) KnowledgeItem {
	m := item.Memory
	source := m.SourceRef
	if source == "" && len(m.CanonicalSourceRefs()) > 0 {
		source = m.CanonicalSourceRefs()[0]
	}
	return KnowledgeItem{Kind: KindMemory, ID: string(m.ID), Text: m.Content, Score: item.Score,
		Source: source, Routes: append([]string(nil), item.MatchedRoutes...), Memory: &m}
}

func fromNote(n notes.Note, score float64, routes []string) KnowledgeItem {
	return KnowledgeItem{Kind: KindNote, ID: n.ID, Title: n.Title, Text: n.Markdown, Score: score,
		Source: "note://" + n.ID, Routes: append([]string(nil), routes...), Note: &n}
}

// Searcher is the Core recall boundary used by the unified retriever.
type Searcher interface {
	Search(context.Context, application.RetrievalInput) (application.RetrievalResult, error)
}

// Retriever merges Core recall results with Note passages that reference the
// returned Memories. It is read-only and adds no new recall algorithm.
type Retriever struct {
	searcher Searcher
	notes    *notes.Store
}

func New(searcher Searcher, noteStore *notes.Store) (*Retriever, error) {
	if searcher == nil {
		return nil, errors.New("Core searcher is required")
	}
	if noteStore == nil {
		return nil, errors.New("notes store is required")
	}
	return &Retriever{searcher: searcher, notes: noteStore}, nil
}

// Recall returns Memories and their linked Note passages in one list, sorted
// by score descending then kind/ID for determinism.
func (r *Retriever) Recall(ctx context.Context, input application.RetrievalInput) ([]KnowledgeItem, error) {
	if r == nil {
		return nil, errors.New("unified retriever is nil")
	}
	res, err := r.searcher.Search(ctx, input)
	if err != nil {
		return nil, err
	}
	items := make([]KnowledgeItem, 0, len(res.Items)*2)
	seenNotes := map[string]bool{}
	for _, m := range res.Items {
		items = append(items, fromMemory(m))
		noteList, err := r.notes.NotesReferencing(ctx, m.Memory.ID)
		if err != nil {
			return nil, err
		}
		for _, n := range noteList {
			if seenNotes[n.ID] {
				continue
			}
			seenNotes[n.ID] = true
			// Note passages inherit the linking Memory's rank score, scaled
			// slightly lower so raw evidence stays ahead of commentary.
			items = append(items, fromNote(n, m.Score*0.95, []string{"note_link"}))
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		if items[i].Kind != items[j].Kind {
			return items[i].Kind < items[j].Kind
		}
		return strings.Compare(items[i].ID, items[j].ID) < 0
	})
	return items, nil
}
