package domain

import "testing"

func TestMemoryOperationRequiresIdempotencyKey(t *testing.T) {
	o := MemoryOperation{ID:"op1", Type:OperationMemoryCreated, TargetMemoryID:"m1", Status:OperationApplied, Summary:"created memory"}
	if err := o.Validate(); err == nil { t.Fatal("operation without idempotency key should fail") }
	o.IdempotencyKey = "adapter/session/event-1"
	if err := o.Validate(); err == nil { t.Fatal("operation without fingerprint should fail") }
	o.Fingerprint = "sha256:abc123"
	if err := o.Validate(); err != nil { t.Fatalf("valid operation rejected: %v", err) }
}
