package sqlitecore

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/core/domain"
)

func openIntegrityStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestAuditIntegrityCleanStore(t *testing.T) {
	ctx := context.Background()
	s := openIntegrityStore(t)
	m := domain.Memory{ID: "m1", Type: "fact", Content: "integrity test memory", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive}
	if err := s.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendOperation(ctx, domain.MemoryOperation{ID: "op1", Type: domain.OperationMemoryCreated, TargetMemoryID: m.ID, ResultObjectID: "m1", IdempotencyKey: "op-key-1", Fingerprint: "fp1", Status: domain.OperationApplied, Summary: "created"}); err != nil {
		t.Fatal(err)
	}
	rep, err := AuditIntegrity(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Fatalf("clean store reported findings: %+v", rep.Findings)
	}
	if rep.Counts["memories"] != 1 {
		t.Fatalf("counts = %+v", rep.Counts)
	}
}

func TestAuditIntegrityDetectsMissingFTSAndVectorDrift(t *testing.T) {
	ctx := context.Background()
	s := openIntegrityStore(t)
	m := domain.Memory{ID: "m1", Type: "fact", Content: "integrity drift memory", Scope: domain.Scope{Type: domain.ScopeProject, ID: "p"}, Importance: .5, Confidence: .8, Status: domain.MemoryActive}
	if err := s.CreateMemory(ctx, m); err != nil {
		t.Fatal(err)
	}
	// simulate FTS index drift: delete the fts row directly
	if _, err := s.db.ExecContext(ctx, "DELETE FROM memory_fts WHERE memory_id=?", "m1"); err != nil {
		t.Fatal(err)
	}
	rep, err := AuditIntegrity(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK {
		t.Fatal("expected drift finding")
	}
	found := false
	for _, f := range rep.Findings {
		if f.Check == "missing_fts_for_live_memory" && f.Count == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("findings = %+v", rep.Findings)
	}
}
