package eval

import (
	"context"
	"os"
	"strings"
	"testing"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/domain"
)

// TestLoCoMoIngestRetrieveE2E exercises the offline LoCoMo path end to end on a
// single conversation: load conv-26, ingest its turns as scoped seed memories,
// then run each QA question through the retrieval service. It verifies the
// wiring (scope mapping, globally-unique IDs) rather than a hard recall number
// — pure-text FTS over long dialogue is a known-weak baseline.
func TestLoCoMoIngestRetrieveE2E(t *testing.T) {
	const rel = "../../data/locomo/locomo10.json"
	if _, err := os.Stat(rel); err != nil {
		t.Skipf("dataset not present: %v", err)
	}

	convs, err := LoadLoCoMo(rel, false)
	if err != nil {
		t.Fatal(err)
	}
	c := convs[0] // conv-26

	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	seeds := LoCoMoIngestSeeds(c)
	if len(seeds) == 0 {
		t.Fatal("no seeds produced")
	}

	// Seed each turn directly (mirrors Runner.Run's seed path).
	for _, sm := range seeds {
		m := &domain.Memory{
			ID:                sm.ID,
			AgentID:           sm.AgentID,
			ProjectID:         sm.ProjectID,
			CognitiveType:     sm.CognitiveType,
			ContentCategory:   sm.ContentCategory,
			Content:           sm.Content,
			NormalizedContent: sm.Content,
			Confidence:        0.9,
			Importance:        0.8,
			Status:            domain.StatusActive,
			CurrentVersion:    1,
			Metadata:          sm.Metadata,
		}
		if err := store.Memories().Create(ctx, m); err != nil {
			t.Fatalf("seed %s: %v", sm.ID, err)
		}
	}

	embedder := lexvec.NewEmbedder()
	vectorIndex := lexvec.NewIndex()
	retrieval := app.NewRetrievalService(store, embedder, vectorIndex)
	_ = app.NewVectorIndexer(embedder, vectorIndex)

	// Search under speaker A's scope for a sample of QA questions.
	scopeA := app.Scope{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerA), ProjectID: c.SampleID}
	prefix := c.SampleID + ":"

	checked := 0
	anyHit := false
	for _, q := range c.QA {
		if checked >= 30 {
			break
		}
		out, err := retrieval.Search(ctx, app.SearchInput{Query: q.Question, Scope: scopeA, TopK: 10})
		if err != nil {
			t.Fatalf("search %q: %v", q.Question, err)
		}
		for _, item := range out.Bundle.Items {
			// Every returned memory must belong to this conversation (scope
			// isolation — no cross-conversation leak).
			if !strings.HasPrefix(item.MemoryID, prefix) {
				t.Errorf("cross-scope leak: %q not under %q", item.MemoryID, prefix)
			}
			anyHit = true
		}
		checked++
	}
	t.Logf("checked %d QA queries against %d seeded turns (conv %s); anyHit=%v",
		checked, len(seeds), c.SampleID, anyHit)
}
