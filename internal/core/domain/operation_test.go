package domain

import "testing"

func validOperation() MemoryOperation {
	return MemoryOperation{
		ID:"op1", Type:OperationMemoryCreated, TargetMemoryID:"memory-1", ResultObjectID:"memory-1",
		IdempotencyKey:"adapter/session/event-1", Fingerprint:"sha256:abc123",
		Status:OperationApplied, Summary:"created memory",
	}
}

func TestMemoryOperationRequiresCompleteIdempotencyIdentity(t *testing.T) {
	o := validOperation()
	o.IdempotencyKey = ""
	if err := o.Validate(); err == nil { t.Fatal("operation without idempotency key should fail") }
	o = validOperation()
	o.Fingerprint = ""
	if err := o.Validate(); err == nil { t.Fatal("operation without fingerprint should fail") }
	o = validOperation()
	o.ResultObjectID = ""
	if err := o.Validate(); err == nil { t.Fatal("operation without result object ID should fail") }
	o = validOperation()
	o.TargetMemoryID = ""
	if err := o.Validate(); err == nil { t.Fatal("operation without target memory ID should fail") }
	if err := validOperation().Validate(); err != nil { t.Fatalf("valid operation rejected: %v", err) }
}

func TestMemoryOperationRejectsUnknownType(t *testing.T) {
	o := validOperation()
	o.Type = "arbitrary"
	if err := o.Validate(); err == nil { t.Fatal("unknown operation type should fail") }
}
