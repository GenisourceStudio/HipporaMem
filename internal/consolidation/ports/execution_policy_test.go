package ports

import (
	"context"
	"errors"
	"testing"
	"time"

	core "hippora/internal/core/domain"
	consolidation "hippora/internal/consolidation/domain"
)

func TestRequireHumanApprovalPolicy(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	plan := consolidation.Plan{
		ID: "plan-policy",
		Scope: core.Scope{Type: core.ScopePersonal},
		Candidate: core.MemoryCandidate{Type: "fact", Content: "A fact", Confidence: .9, Importance: .8},
		Decision: consolidation.Decision{Action: consolidation.ActionNoop, Confidence: .9},
		CreatedAt: now,
	}
	record, err := consolidation.NewPreparedPlanRecord(plan, now)
	if err != nil { t.Fatal(err) }
	policy := RequireHumanApproval{}
	if err := policy.AuthorizeExecution(context.Background(), record); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("error = %v, want ErrApprovalRequired", err)
	}
	approvedAt := now.Add(time.Second)
	record.ApprovedAt = &approvedAt
	record.ApprovedBy = "human-reviewer"
	record.UpdatedAt = approvedAt
	if err := record.Validate(); err != nil { t.Fatal(err) }
	if err := policy.AuthorizeExecution(context.Background(), record); err != nil {
		t.Fatalf("approved plan was denied: %v", err)
	}
}
