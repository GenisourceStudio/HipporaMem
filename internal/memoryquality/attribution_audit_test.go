package memoryquality

import (
	"testing"

	"hippora/internal/core/domain"
	"hippora/internal/memoryintel"
)

func TestAuditSourceAttributionAndCoverageScore(t *testing.T) {
	clean := []domain.Memory{
		{ID: "c1", SourceRef: "agent://pi/session/a"},
		{ID: "c2", SourceRef: "session/2"},
	}
	report := AuditSourceAttribution(clean)
	if report.Memories != 2 || report.WithSource != 2 || report.Coverage != 1 || report.InvalidRefs != 0 {
		t.Fatalf("clean report wrong: %+v", report)
	}
	if got := AttributionCoverageScore(report); got != 1 {
		t.Fatalf("clean score = %v, want 1", got)
	}

	mixed := memoryintel.AttributionReport{
		Memories: 2, WithSource: 1, ValidRefs: 1, InvalidRefs: 1, Coverage: 0.5,
	}
	got := AttributionCoverageScore(mixed)
	if got <= 0 || got >= mixed.Coverage {
		t.Fatalf("invalid refs must reduce coverage: got %v, base %v", got, mixed.Coverage)
	}
	if want := 0.5 * (1 - 0.15); got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("score = %v, want %v", got, want)
	}

	if got := AttributionCoverageScore(memoryintel.AttributionReport{}); got != 0 {
		t.Fatalf("empty report score = %v, want 0", got)
	}
	if got := AttributionCoverageScore(memoryintel.AttributionReport{Memories: 1, Coverage: 2}); got != 1 {
		t.Fatalf("score must clamp to 1, got %v", got)
	}
}
