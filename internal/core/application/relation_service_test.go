package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/core/application"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
)

func TestRelationServiceCreatesAndReplaysRelation(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "relations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	var memoryIDs atomic.Uint64
	memoryService := application.NewMemoryService(store, func() (string, error) {
		return fmt.Sprintf("memory-%d", memoryIDs.Add(1)), nil
	})
	from, err := memoryService.Create(ctx, application.CreateMemoryInput{
		Type:"fact", Content:"project uses SQLite", Scope:domain.Scope{Type:domain.ScopeProject, ID:"project-1"},
		Importance:0.8, Confidence:0.9, IdempotencyKey:"create/from",
	})
	if err != nil { t.Fatal(err) }
	to, err := memoryService.Create(ctx, application.CreateMemoryInput{
		Type:"fact", Content:"SQLite uses WAL", Scope:domain.Scope{Type:domain.ScopeProject, ID:"project-1"},
		Importance:0.7, Confidence:0.9, IdempotencyKey:"create/to",
	})
	if err != nil { t.Fatal(err) }

	var relationIDs atomic.Uint64
	relationService := application.NewRelationService(store, func() (string, error) {
		return fmt.Sprintf("relation-id-%d", relationIDs.Add(1)), nil
	})
	input := application.CreateRelationInput{
		From:from.Memory.ID, To:to.Memory.ID, Type:domain.RelationSupports,
		Weight:0.9, Metadata:map[string]string{"source":"test"}, IdempotencyKey:"relation/event-1",
	}
	first, err := relationService.Create(ctx, input)
	if err != nil { t.Fatalf("create relation: %v", err) }
	if first.Duplicate { t.Fatal("first relation creation should not be duplicate") }
	if first.Relation.From != from.Memory.ID || first.Relation.To != to.Memory.ID {
		t.Fatalf("unexpected relation endpoints: %+v", first.Relation)
	}

	replay, err := relationService.Create(ctx, input)
	if err != nil { t.Fatalf("replay relation: %v", err) }
	if !replay.Duplicate || replay.Relation.ID != first.Relation.ID {
		t.Fatalf("unexpected idempotent replay: %+v", replay)
	}

	changed := input
	changed.Weight = 0.2
	if _, err := relationService.Create(ctx, changed); !errors.Is(err, ports.ErrIdempotencyConflict) {
		t.Fatalf("relation key reuse error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestRelationServiceRejectsMissingOrDeletedEndpoints(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "relation-endpoints.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()

	var next atomic.Uint64
	ids := func() (string, error) { return fmt.Sprintf("id-%d", next.Add(1)), nil }
	memoryService := application.NewMemoryService(store, ids)
	source, err := memoryService.Create(ctx, application.CreateMemoryInput{
		Type:"fact", Content:"source", Scope:domain.Scope{Type:domain.ScopePersonal},
		Importance:0.5, Confidence:0.8, IdempotencyKey:"create/source",
	})
	if err != nil { t.Fatal(err) }

	relationService := application.NewRelationService(store, ids)
	_, err = relationService.Create(ctx, application.CreateRelationInput{
		From:source.Memory.ID, To:"missing", Type:domain.RelationRelatedTo,
		Weight:0.5, IdempotencyKey:"relation/missing-endpoint",
	})
	if !errors.Is(err, ports.ErrNotFound) { t.Fatalf("missing endpoint error = %v, want ErrNotFound", err) }

	if _, err := memoryService.Delete(ctx, source.Memory.ID, "delete/source"); err != nil { t.Fatal(err) }
	_, err = relationService.Create(ctx, application.CreateRelationInput{
		From:source.Memory.ID, To:source.Memory.ID, Type:domain.RelationRelatedTo,
		Weight:0.5, IdempotencyKey:"relation/deleted-endpoint",
	})
	if !errors.Is(err, ports.ErrNotFound) { t.Fatalf("deleted endpoint error = %v, want ErrNotFound", err) }
}


func TestRelationServiceCanonicalizesSymmetricEndpointsBeforeIdempotency(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "symmetric-relations.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	for _, id := range []string{"a-memory", "z-memory"} {
		if err := store.CreateMemory(ctx, domain.Memory{
			ID: domain.MemoryID(id), Type: "fact", Content: id,
			Scope: domain.Scope{Type: domain.ScopePersonal},
			Importance: .5, Confidence: .8, Status: domain.MemoryActive,
		}); err != nil { t.Fatal(err) }
	}
	var next atomic.Uint64
	service := application.NewRelationService(store, func() (string, error) {
		return fmt.Sprintf("symmetric-%d", next.Add(1)), nil
	})
	first, err := service.Create(ctx, application.CreateRelationInput{
		From: "z-memory", To: "a-memory", Type: domain.RelationRelatedTo,
		Weight: .5, IdempotencyKey: "symmetric/relation",
	})
	if err != nil { t.Fatal(err) }
	if first.Relation.From != "a-memory" || first.Relation.To != "z-memory" {
		t.Fatalf("symmetric endpoints = %s -> %s", first.Relation.From, first.Relation.To)
	}
	replay, err := service.Create(ctx, application.CreateRelationInput{
		From: "a-memory", To: "z-memory", Type: domain.RelationRelatedTo,
		Weight: .5, IdempotencyKey: "symmetric/relation",
	})
	if err != nil { t.Fatal(err) }
	if !replay.Duplicate || replay.Relation.ID != first.Relation.ID {
		t.Fatalf("reversed symmetric request did not replay: %+v", replay)
	}
}

func TestRelationServiceRejectsUnknownRelationTypeBeforePersistence(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, filepath.Join(t.TempDir(), "unknown-relation.db"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	service := application.NewRelationService(store, nil)
	_, err = service.Create(ctx, application.CreateRelationInput{
		From: "one", To: "two", Type: "unregistered",
		Weight: .5, IdempotencyKey: "unknown/relation",
	})
	if err == nil { t.Fatal("unknown relation type must be rejected") }
	if _, lookupErr := store.FindOperationByIdempotencyKey(ctx, "unknown/relation"); !errors.Is(lookupErr, ports.ErrNotFound) {
		t.Fatalf("unknown relation was persisted: %v", lookupErr)
	}
}
