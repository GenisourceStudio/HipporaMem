// Package retrievaldebug exposes the content-free RET-006 retrieval trace to
// the CLI. The RetrievalResult (which carries Memory bodies) is intentionally
// discarded: callers receive only the decision record.
package retrievaldebug

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"hippora/internal/adapters/sqlitecore"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/domain"
)

// Options selects one retrieval to explain. All fields map directly onto
// coreapp.RetrievalInput; unset numeric fields get bounded defaults.
type Options struct {
	Query                 string
	Scopes                []domain.Scope
	IncludeArchived       bool
	AsOf                  *time.Time
	DisableGraphExpansion bool
	TopK                  int
	CandidateLimit        int
	TokenBudget           int
}

// Trace runs the canonical Core retrieval once and returns only its content-free
// decision trace. It accepts a read-only Core store.
func Trace(ctx context.Context, store *sqlitecore.Store, opt Options) (coreapp.RetrievalTrace, error) {
	if store == nil {
		return coreapp.RetrievalTrace{}, fmt.Errorf("core store is required")
	}
	if strings.TrimSpace(opt.Query) == "" {
		return coreapp.RetrievalTrace{}, fmt.Errorf("retrieval query is required")
	}
	if len(opt.Scopes) == 0 {
		return coreapp.RetrievalTrace{}, fmt.Errorf("at least one visible scope is required")
	}
	for _, scope := range opt.Scopes {
		if err := scope.Validate(); err != nil {
			return coreapp.RetrievalTrace{}, fmt.Errorf("invalid visible scope: %w", err)
		}
	}
	if opt.TopK <= 0 {
		opt.TopK = 10
	}
	svc := coreapp.NewRetrievalService(store)
	result, trace, err := svc.SearchTraced(ctx, coreapp.RetrievalInput{
		Query: opt.Query, VisibleScopes: opt.Scopes, IncludeArchived: opt.IncludeArchived,
		AsOf: opt.AsOf, DisableGraphExpansion: opt.DisableGraphExpansion,
		TopK: opt.TopK, CandidateLimit: opt.CandidateLimit, TokenBudget: opt.TokenBudget,
	})
	_ = result // never serialize or log the result: it contains Memory content
	return trace, err
}

// EnsureContentFree is a defence-in-depth check for the serialized trace: no
// raw query or Memory body may appear in debugger output. Callers pass the
// query text and any known sensitive literals to be rejected.
func EnsureContentFree(payload []byte, secrets ...string) error {
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) < 4 {
			continue // short strings produce false positives in hashes/IDs
		}
		if bytes.Contains(payload, []byte(secret)) {
			return fmt.Errorf("retrieval trace would leak sensitive text")
		}
	}
	return nil
}
