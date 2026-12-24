package experience

import (
	"context"
	"strings"
	"testing"

	core "hippora/internal/core/domain"
)

func obs(id, session, mem, ref string) Observation {
	return Observation{ID: id, SessionID: session, MemoryID: core.MemoryID(mem), SourceRef: ref, Content: "lesson detail " + id}
}

func TestExtractRequiresCrossSessionAndPreservesSources(t *testing.T) {
	ctx := context.Background()
	observations := []Observation{
		obs("o2", "s2", "m2", "agent://s2#2"),
		obs("o1", "s1", "m1", "agent://s1#1"),
		obs("o3", "s2", "m3", "agent://s2#3"),
	}
	e, err := Extract(ctx, "exp-1", "Measured WAL beats rollback journal under concurrent writes", observations)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.SessionIDs) != 2 || e.SessionIDs[0] != "s1" || e.SessionIDs[1] != "s2" {
		t.Fatalf("sessions = %v", e.SessionIDs)
	}
	if len(e.SourceRefs) != 3 || len(e.MemoryRefs) != 3 {
		t.Fatalf("evidence = %v / %v", e.SourceRefs, e.MemoryRefs)
	}
	if e.Confidence <= 0.5 || e.Confidence >= 1 {
		t.Fatalf("confidence = %v", e.Confidence)
	}
}

func TestExtractRejectsSingleSessionAndBadEvidence(t *testing.T) {
	ctx := context.Background()
	if _, err := Extract(ctx, "e", "stmt", []Observation{obs("o1", "s1", "m1", "r1")}); err == nil {
		t.Fatal("single session must fail")
	}
	dupMem := []Observation{obs("o1", "s1", "m1", "r1"), obs("o2", "s2", "m1", "r2")}
	if _, err := Extract(ctx, "e", "stmt", dupMem); err == nil {
		t.Fatal("repeated memory must fail")
	}
	dupID := []Observation{obs("o1", "s1", "m1", "r1"), obs("o1", "s2", "m2", "r2")}
	if _, err := Extract(ctx, "e", "stmt", dupID); err == nil {
		t.Fatal("duplicate observation must fail")
	}
	bad := []Observation{obs("o1", "s1", "m1", "r1"), obs("o2", "s2", "m2", "r2")}
	bad[1].Content = strings.Repeat("raw transcript ", 100)
	if _, err := Extract(ctx, "e", "stmt", bad); err == nil {
		t.Fatal("raw-like content must fail")
	}
	if _, err := Extract(ctx, "", "stmt", bad); err == nil {
		t.Fatal("empty id must fail")
	}
}
