package domain

import "testing"

func TestLifecycleStatusesValidAndTransition(t *testing.T) {
	// Validate accepts the extended lifecycle statuses.
	for _, st := range []MemoryStatus{MemoryStatusCandidate, MemoryStatusPendingReview, MemoryStatusSuperseded, MemoryStatusExpired} {
		m := Memory{ID: "m1", Type: "fact", Content: "c", Scope: Scope{Type: ScopePersonal}, Importance: .5, Confidence: .5, Status: st}
		if err := m.Validate(); err != nil {
			t.Fatalf("status %q rejected by Validate: %v", st, err)
		}
	}
	// candidate can be promoted / reviewed / deleted
	if !MemoryStatusCandidate.CanTransitionTo(MemoryActive) {
		t.Fatal("candidate -> active must be allowed")
	}
	if !MemoryStatusCandidate.CanTransitionTo(MemoryStatusPendingReview) {
		t.Fatal("candidate -> pending_review must be allowed")
	}
	if MemoryStatusCandidate.CanTransitionTo(MemoryArchived) {
		t.Fatal("candidate -> archived must not be allowed")
	}
	if !MemoryStatusPendingReview.CanTransitionTo(MemoryActive) {
		t.Fatal("pending_review -> active must be allowed")
	}
	// active can become superseded/expired
	if !MemoryActive.CanTransitionTo(MemoryStatusSuperseded) {
		t.Fatal("active -> superseded must be allowed")
	}
	if !MemoryActive.CanTransitionTo(MemoryStatusExpired) {
		t.Fatal("active -> expired must be allowed")
	}
	// expired can be restored/archived
	if !MemoryStatusExpired.CanTransitionTo(MemoryActive) {
		t.Fatal("expired -> active must be allowed")
	}
	// superseded is not terminal; deleted is
	if MemoryDeleted.CanTransitionTo(MemoryStatusCandidate) {
		t.Fatal("deleted must be terminal")
	}
	if MemoryStatusSuperseded.CanTransitionTo(MemoryStatusCandidate) {
		t.Fatal("superseded -> candidate must not be allowed")
	}
}
