package hybrid

import (
	"context"
	"errors"
	"sort"
	"time"

	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

// LexicalReranker applies the bigram lexical bonus from the RET-005 hybrid
// strategy as a Core MemoryReranker. It reorders an already-authorized
// candidate set only: it never adds candidates or widens visibility.
//
// The incoming order is treated as the fused rank (score 1/(rank+1)); alpha
// controls how much lexical overlap may move a candidate. Alpha=0 preserves
// the incoming order exactly.
type LexicalReranker struct {
	Alpha   float64
	Timeout time.Duration
}

// NewLexicalReranker validates alpha and returns a reranker.
func NewLexicalReranker(alpha float64) (*LexicalReranker, error) {
	if alpha < 0 || alpha > 0.5 {
		return nil, errors.New("alpha must be within [0,0.5]")
	}
	return &LexicalReranker{Alpha: alpha}, nil
}

func (r *LexicalReranker) Rerank(ctx context.Context, query string, candidates []domain.Memory) ([]domain.MemoryID, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errors.New("lexical reranker is nil")
	}
	type row struct {
		id    domain.MemoryID
		score float64
		index int
	}
	rows := make([]row, 0, len(candidates))
	seen := map[domain.MemoryID]bool{}
	for i, m := range candidates {
		if m.ID == "" {
			return nil, errors.New("candidate memory id is required")
		}
		if seen[m.ID] {
			return nil, errors.New("candidate memory id is duplicated")
		}
		seen[m.ID] = true
		base := 1.0 / float64(i+1)
		rows = append(rows, row{m.ID, base + r.Alpha*BigramOverlap(query, m.Content), i})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].score != rows[j].score {
			return rows[i].score > rows[j].score
		}
		return rows[i].index < rows[j].index
	})
	out := make([]domain.MemoryID, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.id)
	}
	return out, nil
}

var _ ports.MemoryReranker = (*LexicalReranker)(nil)
