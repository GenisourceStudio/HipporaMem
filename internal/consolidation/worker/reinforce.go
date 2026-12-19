package worker

import (
	"context"
	"fmt"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/memoryconfidence"
)

// AccessReinforcer implements Reinforcer: Memories whose access_count has
// grown since the last reinforcement get one distinct supporting evidence
// record ("access:<count>") and a memoryconfidence.Update is applied to
// their Confidence. The last applied count is recorded in Metadata.
type AccessReinforcer struct {
	Memories *coreapp.MemoryService
	Store    interface {
		ListMemoriesForVectorIndex(ctx context.Context, afterID domain.MemoryID, limit int) ([]domain.Memory, error)
	}
	MinAccessCount int64
}

func (r *AccessReinforcer) Reinforce(ctx context.Context) (int, error) {
	if r == nil || r.Memories == nil || r.Store == nil {
		return 0, nil
	}
	n := 0
	var after domain.MemoryID
	for {
		page, err := r.Store.ListMemoriesForVectorIndex(ctx, after, 200)
		if err != nil {
			return n, err
		}
		if len(page) == 0 {
			break
		}
		for i := range page {
			m := page[i]
			after = m.ID
			if m.AccessCount < r.MinAccessCount {
				continue
			}
			applied := m.Metadata["access_reinforced_at"]
			cur := fmt.Sprintf("%d", m.AccessCount)
			if applied == cur {
				continue
			}
			res, err := memoryconfidence.Update(m.Confidence, []memoryconfidence.Evidence{{ID: "access:" + cur, Supports: true, Strength: 0.2}})
			if err != nil {
				continue
			}
			if res.Confidence == m.Confidence {
				continue
			}
			conf := res.Confidence
			md := make(map[string]string, len(m.Metadata)+1)
			for k, v := range m.Metadata {
				md[k] = v
			}
			md["access_reinforced_at"] = cur
			_, err = r.Memories.Update(ctx, m.ID, coreapp.UpdateMemoryInput{Confidence: &conf, Metadata: &md, IdempotencyKey: "bg-reinforce-" + string(m.ID) + "-" + cur})
			if err != nil {
				return n, err
			}
			n++
		}
		if len(page) < 200 {
			break
		}
	}
	return n, nil
}
