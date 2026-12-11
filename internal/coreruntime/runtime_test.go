package coreruntime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

func TestOpenProvidesStorageBackedCoreAPI(t *testing.T) {
	runtime, err := Open(context.Background(), filepath.Join(t.TempDir(), "core.db"))
	if err != nil { t.Fatalf("open Core runtime: %v", err) }
	defer runtime.Close()

	created, err := runtime.CreateMemory(context.Background(), coreapp.CreateMemoryInput{
		Type: "fact", Content: "Hippora Core runtime is independent from the legacy server.",
		Scope: domain.Scope{Type: domain.ScopePersonal}, Importance: 0.8, Confidence: 0.9,
		IdempotencyKey: "create-runtime-fact",
	})
	if err != nil { t.Fatalf("create memory: %v", err) }
	if created.Memory.ID == "" { t.Fatal("created memory has no ID") }

	got, err := runtime.GetMemory(context.Background(), created.Memory.ID)
	if err != nil { t.Fatalf("get memory: %v", err) }
	if got.Content != created.Memory.Content { t.Fatalf("content=%q", got.Content) }

	recalled, err := runtime.Recall(context.Background(), coreapp.RetrievalInput{
		Query: "independent legacy server",
		VisibleScopes: []domain.Scope{{Type: domain.ScopePersonal}},
	})
	if err != nil { t.Fatalf("recall: %v", err) }
	if len(recalled.Items) != 1 || recalled.Items[0].Memory.ID != created.Memory.ID {
		t.Fatalf("unexpected recall results: %+v", recalled.Items)
	}

	if _, err := runtime.Sync(context.Background()); err == nil {
		t.Fatal("HTTP-only Core runtime must not claim Agent session sync support")
	}
	if err := runtime.Close(); err != nil { t.Fatalf("close runtime: %v", err) }
	if _, err := runtime.GetMemory(context.Background(), created.Memory.ID); err == nil || !errors.Is(err, errors.Unwrap(err)) {
		// The API must reject use after Close; the concrete error is intentionally
		// not exported as part of the runtime contract.
		if err == nil { t.Fatal("GetMemory after Close should fail") }
	}
}
