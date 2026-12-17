package sqlitecore

import (
	"context"
	"testing"

	"hippora/internal/core/domain"
)

func TestRebuildFTSRepairsDriftAndDoesNotResurrectDeleted(t *testing.T) {
	ctx := context.Background()
	s := openIntegrityStore(t)
	mk := func(id, content string, st domain.MemoryStatus) {
		if err := s.CreateMemory(ctx, domain.Memory{ID: domain.MemoryID(id), Type: "fact", Content: content, Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: st}); err != nil {
			t.Fatal(err)
		}
	}
	mk("fts-a", "fts rebuild alpha", domain.MemoryActive)
	mk("fts-b", "fts rebuild beta", domain.MemoryActive)
	mk("fts-del", "fts rebuild deleted", domain.MemoryDeleted)
	// simulate drift: remove the FTS row for fts-a and inject a bogus row
	if _, err := s.db.ExecContext(ctx, "DELETE FROM memory_fts WHERE memory_id='fts-a'"); err != nil {
		t.Fatal(err)
	}

	rep, err := AuditIntegrity(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK {
		t.Fatal("expected drift before rebuild")
	}

	result, err := RebuildFTS(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if result.After != 2 {
		t.Fatalf("after rebuild FTS rows = %d, want 2 (deleted excluded): %+v", result.After, result)
	}

	rep, err = AuditIntegrity(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.Findings {
		switch f.Check {
		case "missing_fts_for_live_memory", "orphan_fts_row", "fts_row_for_deleted_memory":
			t.Fatalf("FTS finding remains after rebuild: %+v", f)
		}
	}

	// idempotent
	again, err := RebuildFTS(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if again.After != 2 {
		t.Fatalf("second rebuild after=%d", again.After)
	}
}
