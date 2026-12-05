package domain

import "testing"

func TestLifecycleStatusValid(t *testing.T) {
	valid := []LifecycleStatus{StatusCandidate, StatusPendingReview, StatusActive, StatusSuperseded, StatusArchived, StatusExpired, StatusRejected, StatusDeleted}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	if LifecycleStatus("bogus").Valid() {
		t.Error("bogus status should be invalid")
	}
	if LifecycleStatus("").Valid() {
		t.Error("empty status should be invalid")
	}
}

func TestTransitionAllowed(t *testing.T) {
	// deleted is terminal.
	if StatusDeleted.TransitionAllowed(StatusActive) {
		t.Error("deleted -> active should be forbidden")
	}
	if StatusDeleted.TransitionAllowed(StatusArchived) {
		t.Error("deleted -> archived should be forbidden")
	}

	// rejected only moves to deleted.
	if !StatusRejected.TransitionAllowed(StatusDeleted) {
		t.Error("rejected -> deleted should be allowed")
	}
	if StatusRejected.TransitionAllowed(StatusActive) {
		t.Error("rejected -> active should be forbidden")
	}

	// superseded -> archived.
	if !StatusSuperseded.TransitionAllowed(StatusArchived) {
		t.Error("superseded -> archived should be allowed")
	}

	// active -> deleted is allowed.
	if !StatusActive.TransitionAllowed(StatusDeleted) {
		t.Error("active -> deleted should be allowed")
	}

	// invalid target always forbidden.
	if StatusActive.TransitionAllowed(LifecycleStatus("bogus")) {
		t.Error("transition to bogus status should be forbidden")
	}
}
