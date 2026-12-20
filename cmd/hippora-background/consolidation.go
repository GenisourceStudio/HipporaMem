package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/sqlitecore"
	consolidationapp "hippora/internal/consolidation/application"
	"hippora/internal/consolidation/adapters/coreretrieval"
	"hippora/internal/consolidation/adapters/llmadjudicator"
	"hippora/internal/consolidation/adapters/sqliteplan"
	consolidationports "hippora/internal/consolidation/ports"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/ports"
)

// consolidationSettings configures the optional ConsolidationTask wiring.
type consolidationSettings struct {
	Enabled       bool
	LLMBaseURL    string
	LLMModel      string
	LLMToken      string
	MaxTokens     int
	MatchLimit    int
	MinConfidence float64
	RequireApproval bool
}

// openConsolidationService constructs the same consolidation Service stack as
// bootstrap.Open: Core Retrieval Matcher -> LLM adjudicator -> Core executor ->
// sqlite plan repository. The worker's ConsolidationTask calls Prepare (never
// executes) so high-risk actions still require approval.
func openConsolidationService(ctx context.Context, dbPath string, store *sqlitecore.Store, retrieval *coreapp.RetrievalService, vectorIndexer ports.MemoryVectorIndexer, s consolidationSettings) (*consolidationapp.Service, *sqliteplan.Repository, error) {
	if !s.Enabled {
		return nil, nil, nil
	}
	if strings.TrimSpace(s.LLMBaseURL) == "" || strings.TrimSpace(s.LLMModel) == "" {
		return nil, nil, errors.New("consolidation requires -llm-base-url and -llm-model")
	}
	client := llm.New(llm.Options{BaseURL: s.LLMBaseURL, Token: s.LLMToken, Model: s.LLMModel, Timeout: 60 * time.Second, MaxRetries: 1})
	matcher, err := coreretrieval.NewMatcher(retrieval)
	if err != nil {
		return nil, nil, fmt.Errorf("create Consolidation Matcher: %w", err)
	}
	provider, err := llmadjudicator.NewLLMProvider(client)
	if err != nil {
		return nil, nil, fmt.Errorf("create Consolidation LLM Provider: %w", err)
	}
	adjudicator, err := llmadjudicator.New(provider, s.MaxTokens)
	if err != nil {
		return nil, nil, fmt.Errorf("create Consolidation Adjudicator: %w", err)
	}
	plans, err := sqliteplan.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open Consolidation Plan Repository: %w", err)
	}
	executor := coreapp.NewConsolidationExecutor(store, nil, vectorIndexer)
	policy := consolidationports.ExecutionPolicy(consolidationports.AllowPreparedExecution{})
	if s.RequireApproval {
		policy = consolidationports.RequireHumanApproval{}
	}
	svc, err := consolidationapp.NewService(matcher, adjudicator, executor, consolidationapp.Options{
		MatchLimit: s.MatchLimit, MinConfidence: s.MinConfidence, PlanRepository: plans, ExecutionPolicy: policy,
	})
	if err != nil {
		_ = plans.Close()
		return nil, nil, fmt.Errorf("create Consolidation Application: %w", err)
	}
	return svc, plans, nil
}
