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

func TestConsolidationOperationAllowsTargetlessNoChangeResult(t *testing.T) {
	o := MemoryOperation{
		ID: "noop-op", Type: OperationConsolidated, PlanID: "noop-plan",
		ResultStatus: ConsolidationNoChange, ResultObjectID: "consolidation:none",
		IdempotencyKey: "noop/key", Fingerprint: "sha256:noop",
		Status: OperationApplied, Summary: "consolidation noop",
	}
	if err := o.Validate(); err != nil { t.Fatalf("valid targetless no-change operation rejected: %v", err) }
	o.ResultObjectID = ""
	if err := o.Validate(); err == nil { t.Fatal("non-applied consolidation operation must use the no-result sentinel") }
}

func TestAppliedConsolidationOperationRequiresResultMemory(t *testing.T) {
	o := MemoryOperation{
		ID: "applied-op", Type: OperationConsolidated, PlanID: "plan",
		ResultStatus: ConsolidationApplied, TargetMemoryID: "memory-1", ResultObjectID: "memory-1",
		IdempotencyKey: "applied/key", Fingerprint: "sha256:applied",
		Status: OperationApplied, Summary: "consolidation create",
	}
	if err := o.Validate(); err != nil { t.Fatalf("valid applied consolidation operation rejected: %v", err) }
	o.TargetMemoryID = ""
	if err := o.Validate(); err == nil { t.Fatal("applied consolidation operation without target must fail") }
}
