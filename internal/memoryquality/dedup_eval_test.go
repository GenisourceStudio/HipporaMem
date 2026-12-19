package memoryquality

import (
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/memoryintel"
)

func labelMem(id, typ, content string) domain.Memory {
	return domain.Memory{ID: domain.MemoryID(id), Type: typ, Content: content, Status: domain.MemoryActive}
}

func TestEvaluateDedupDatasetMeasuresFalseMerges(t *testing.T) {
	labels := []DedupLabel{
		{ID: "paraphrase", A: labelMem("a1", "project_fact", "The service uses SQLite WAL."), B: labelMem("a2", "project_fact", "The service uses SQLite in WAL mode."), Want: memoryintel.DedupDuplicate},
		{ID: "different-value", A: labelMem("b1", "user_preference", "Alice prefers tea."), B: labelMem("b2", "user_preference", "Alice prefers coffee."), Want: memoryintel.DedupDistinct},
		{ID: "different-port", A: labelMem("c1", "project_fact", "The service uses port 5432."), B: labelMem("c2", "project_fact", "The service uses port 3306."), Want: memoryintel.DedupDistinct},
		{ID: "second-source", A: labelMem("d1", "project_fact", "Deploy uses Go 1.27."), B: labelMem("d2", "project_fact", "The deploy uses Go 1.27."), Want: memoryintel.DedupDuplicate},
		{ID: "unlabeled-trap", A: labelMem("e1", "project_fact", "Alice prefers tea."), B: labelMem("e2", "project_fact", "Alice prefers coffee.")},
	}
	m := EvaluateDedupDataset(labels)
	if m.Cases != 5 || m.TrueDuplicates != 2 {
		t.Fatalf("counts wrong: %+v", m)
	}
	if m.CorrectDuplicates != 2 || m.Precision != 1 || m.Recall != 1 || m.F1 != 1 {
		t.Fatalf("duplicate accuracy wrong: %+v", m)
	}
	if m.FalseMerges != 0 || m.FalseMergeRate != 0 {
		t.Fatalf("false merge must be zero: %+v", m)
	}
	if m.NeedsReview < 0 {
		t.Fatalf("negative review count: %+v", m)
	}
}

func TestEvaluateDedupDatasetEmpty(t *testing.T) {
	m := EvaluateDedupDataset(nil)
	if m != (DedupMetrics{}) {
		t.Fatalf("empty dataset must yield zero metrics: %+v", m)
	}
}
