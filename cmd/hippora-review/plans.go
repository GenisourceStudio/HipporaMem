package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/consolidation/adapters/sqliteplan"
	consolidationapp "hippora/internal/consolidation/application"
	consolidation "hippora/internal/consolidation/domain"
	consolidationports "hippora/internal/consolidation/ports"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// reviewMatcher/reviewAdjudicator are stubs: executing an already-prepared
// plan does not call matching or adjudication (the plan is immutable and
// fingerprinted); they only satisfy the consolidation Service constructor.
type reviewMatcher struct{}

func (reviewMatcher) FindSimilar(context.Context, consolidationports.MatchRequest) ([]domain.Memory, error) {
	return nil, errors.New("matching is not available in hippora-review")
}

type reviewAdjudicator struct{}

func (reviewAdjudicator) Adjudicate(context.Context, consolidationports.AdjudicationRequest) (consolidation.Decision, error) {
	return consolidation.Decision{}, errors.New("adjudication is not available in hippora-review")
}

func openPlanService(ctx context.Context, core *sqlitecore.Store, plans *sqliteplan.Repository) (*consolidationapp.Service, error) {
	executor := coreapp.NewConsolidationExecutor(core, nil)
	return consolidationapp.NewService(reviewMatcher{}, reviewAdjudicator{}, executor, consolidationapp.Options{
		PlanRepository: plans, ExecutionPolicy: consolidationports.RequireHumanApproval{},
	})
}

func listPlans(ctx context.Context, plans *sqliteplan.Repository) error {
	records, err := plans.List(ctx, consolidation.PlanListFilter{})
	if err != nil {
		return err
	}
	for _, r := range records {
		fmt.Printf("%s  status=%s  action=%s  confidence=%.2f  targets=%d\n", r.Plan.ID, r.Status, r.Plan.Decision.Action, r.Plan.Decision.Confidence, len(r.Plan.Decision.Targets))
	}
	fmt.Printf("%d consolidation plans\n", len(records))
	return nil
}

func timeNow() time.Time { return time.Now().UTC() }

func approvePlan(ctx context.Context, plans *sqliteplan.Repository, id string) error {
	_, err := plans.Approve(ctx, id, "hippora-review", timeNow())
	if err != nil {
		return err
	}
	fmt.Println("approved plan", id)
	return nil
}

func executePlan(ctx context.Context, core *sqlitecore.Store, plans *sqliteplan.Repository, id string) error {
	svc, err := openPlanService(ctx, core, plans)
	if err != nil {
		return err
	}
	res, err := svc.ExecutePersistedPlan(ctx, id)
	if err != nil {
		return err
	}
	fmt.Printf("executed plan %s: status=%s result=%s\n", id, res.Execution.Status, res.Execution.ResultMemoryID)
	return nil
}
