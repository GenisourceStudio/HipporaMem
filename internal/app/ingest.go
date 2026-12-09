package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"hippora/internal/domain"
	"hippora/internal/storage"
)

// IDGenerator produces unique domain IDs (implemented with a UUID provider).
type IDGenerator func() domain.ID

// IngestService orchestrates the memory formation pipeline for submitted
// events (docs 05). Round 2 implements: normalize → rules filter → LLM
// extraction → validation → dedup → persistence. The LLM extraction and
// embedding steps are intentionally synchronous here (no background worker
// yet); the worker lands in a later round.
type IngestService struct {
	store    storage.Store
	model    Model
	newID    IDGenerator
	logger   *slog.Logger
	indexer  *VectorIndexer
	resolver *Resolver
}

// NewIngestService builds an IngestService. The indexer and resolver are
// optional (nil disables vector indexing / semantic dedup respectively).
func NewIngestService(store storage.Store, model Model, newID IDGenerator, logger *slog.Logger, indexer *VectorIndexer) *IngestService {
	if logger == nil {
		logger = slog.Default()
	}
	resolver := NewResolver(store, model, logger)
	resolver.SetIndexer(indexer)
	return &IngestService{
		store:    store,
		model:    model,
		newID:    newID,
		logger:   logger,
		indexer:  indexer,
		resolver: resolver,
	}
}

// Ingest accepts an event, persists the event envelope, and enqueues a
// background formation job. It returns immediately (accepted/pending); the
// actual extraction + persistence happens in the Worker (docs 05 §2,
// docs 10 §9, docs 15 Task 0.8). Idempotent: a repeated idempotency key
// returns the existing event without re-enqueueing.
func (s *IngestService) Ingest(ctx context.Context, in IngestInput) (*IngestResult, error) {
	// Idempotency: if we've already seen this key, return the existing event.
	if in.IdempotencyKey != "" {
		if existing, err := s.store.Events().GetByIdempotencyKey(ctx, in.IdempotencyKey); err == nil {
			return &IngestResult{
				EventID:          existing.ID.String(),
				Status:           "accepted",
				ProcessingStatus: string(existing.ProcessingStatus),
			}, nil
		}
	}

	text := strings.TrimSpace(in.Content.Text)
	eventID := s.newID()

	// Normalize + persist the event envelope (docs 05 §2).
	scopeType, err := in.Scope.ResolveType()
	if err != nil {
		return nil, fmt.Errorf("resolve ingest scope: %w", err)
	}

	now := time.Now().UTC()
	evt := &domain.Event{
		ID:               eventID,
		ScopeType:        scopeType,
		AgentID:          in.Scope.AgentID,
		ProjectID:        in.Scope.ProjectID,
		EventType:        in.EventType,
		SourceRef:        in.Source.SourceRef,
		IdempotencyKey:   in.IdempotencyKey,
		PayloadHash:      hashText(text),
		OccurredAt:       now,
		ReceivedAt:       now,
		ProcessingStatus: "pending",
	}
	// Rule filtering is decided before persistence so filtered events do not
	// create a background job.
	if !worthProcessing(text) {
		evt.ProcessingStatus = "filtered"
		if err := s.store.Events().Create(ctx, evt); err != nil {
			return nil, fmt.Errorf("persist filtered event: %w", err)
		}
		return &IngestResult{
			EventID: eventID.String(), Status: "accepted", ProcessingStatus: "filtered",
		}, nil
	}

	job := &domain.Job{
		ID: s.newID(), JobType: JobTypeFormation, IdempotencyKey: in.IdempotencyKey,
		Status: domain.JobPending,
		Payload: map[string]any{"event_id": eventID.String(), "text": text},
		MaxAttempts: 3, AvailableAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.Transactions().InTx(ctx, func(tx storage.Tx) error {
		if err := tx.Events().Create(ctx, evt); err != nil {
			return fmt.Errorf("persist event: %w", err)
		}
		if err := tx.Jobs().Create(ctx, job); err != nil {
			return fmt.Errorf("enqueue formation job: %w", err)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("persist event and enqueue formation job: %w", err)
	}

	return &IngestResult{
		EventID:          eventID.String(),
		Status:           "accepted",
		ProcessingStatus: "pending",
	}, nil
}

// JobTypeFormation is the background job type for memory formation.
const JobTypeFormation = "formation"

// ProcessFormation runs the memory-formation pipeline for an event. It is
// invoked by the Worker for a claimed formation job: load the event, run LLM
// extraction, validate candidates, and persist them. Returns the number of
// candidates persisted.
func (s *IngestService) ProcessFormation(ctx context.Context, eventID domain.ID, text string) (int, error) {
	evt, err := s.store.Events().Get(ctx, eventID)
	if err != nil {
		return 0, fmt.Errorf("load event: %w", err)
	}

	extracted, usage, err := s.model.Extract(ctx, text)
	if err != nil {
		_ = s.store.Events().UpdateStatus(ctx, eventID, "failed")
		return 0, fmt.Errorf("extract: %w", err)
	}
	s.logger.Info("extraction complete",
		"event_id", eventID.String(),
		"candidates", len(extracted.Candidates),
		"model", usage.Model,
		"input_tokens", usage.InputTokens,
		"output_tokens", usage.OutputTokens,
	)

	persisted := 0
	for i, cand := range extracted.Candidates {
		if err := validateCandidate(&cand); err != nil {
			s.logger.Warn("candidate rejected by validation", "event_id", eventID.String(), "index", i, "err", err)
			continue
		}

		// Dedup + conflict resolution (docs 05 §8, docs 08 §8).
		scope := Scope{Type: evt.ScopeType, AgentID: evt.AgentID, ProjectID: evt.ProjectID}
		res, err := s.resolver.Resolve(ctx, &cand, scope)
		if err != nil {
			return persisted, fmt.Errorf("resolve candidate %d: %w", i, err)
		}
		if res.Kind != domain.ResolutionNew && res.Kind != domain.ResolutionUnrelated {
			s.logger.Info("candidate resolved", "event_id", eventID.String(), "index", i, "relation", string(res.Kind))
		}
		if err := s.resolver.ApplyResolution(ctx, evt, &cand, res); err != nil {
			return persisted, fmt.Errorf("apply resolution %d: %w", i, err)
		}
		persisted++
	}

	_ = s.store.Events().UpdateStatus(ctx, eventID, "processed")
	return persisted, nil
}

// worthProcessing applies deterministic rules to skip low-value content before
// any LLM call (docs 05 §5).
func worthProcessing(text string) bool {
	if text == "" {
		return false
	}
	if len(text) < 2 {
		return false
	}
	// Skip pure acknowledgment / filler.
	switch strings.ToLower(text) {
	case "ok", "yes", "no", "thanks", "thank you", "好的", "嗯", "收到", "谢谢":
		return false
	}
	return true
}

// validateCandidate enforces structured + semantic validation (docs 05 §7).
func validateCandidate(c *domain.Candidate) error {
	if strings.TrimSpace(c.Content) == "" {
		return fmt.Errorf("empty content")
	}
	if c.CognitiveType == "" || c.ContentCategory == "" {
		return fmt.Errorf("missing classification")
	}
	if c.Confidence < 0 || c.Confidence > 1 {
		return fmt.Errorf("confidence out of range: %f", c.Confidence)
	}
	if c.Importance < 0 || c.Importance > 1 {
		return fmt.Errorf("importance out of range: %f", c.Importance)
	}
	return nil
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func normalize(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
