# Technical Design: Lightweight Intent Detection + Intent-Weighted Reranking (Proposal only, not implemented)

- Date: 2026-12-19
- Status: **Proposal / not implemented**
- Motivation: borrow Mnemon's Smart Recall idea (intent detection -> intent-weighted traversal/reranking) to improve our retrieval where all queries currently share one route weighting. Targets: multi_hop (evidence recall 0.319 @ TopK=10) and open_domain (0.255).

## 1. Current state (what we would change)

`RetrievalService.search` (`internal/core/application/retrieval_service.go`):

```
multi-route recall -> RRF fusion (all routes equal weight, k=60) ->
graph expansion (1-2 hops, uniform weight) -> optional recency decay ->
optional reranker -> topK -> Context
```

- Every query uses the same route weights: `item.Score += 1/(60+rank)` for all routes.
- Graph expansion uses `relation.Weight`, but does not consider query intent.
- `ports.MemoryReranker` is `Rerank(ctx, query string, candidates []domain.Memory) ([]domain.MemoryID, error)` — it cannot see fused scores / MatchedRoutes / Depth.

Reusable components:
- `internal/retrieval/hybrid`: `BigramOverlap`, `Config{Weights,Alpha}`, `Score`, `Rank`, `LexicalReranker`.
- `internal/adapters/crossencoder`: HTTP reranker client (bge-reranker-v2-m3).
- `RetrievalTrace`: per-stage observability (routes / candidates / fusion / graph / rerank).
- `internal/core/domain` relation types (Refines/Contradicts/DerivedFrom/...) for intent -> edge mapping.

## 2. Goals / non-goals

**Goals**
1. Add an "intent" dimension with minimal intrusion: WHY / WHEN / ENTITY / GENERAL (aligned with Mnemon).
2. Let intent affect two places: **route fusion weights** and **rerank signal weights**.
3. Default off or GENERAL-equivalent; no behavior change by default; configurable.

**Non-goals**
- No LLM query rewriting (cost/latency).
- No Beam Search graph traversal (our graph is a 1-2 hop aid; too costly to rework).
- No new storage or edge types.
- No change to RRF k or security filtering.

## 3. Design

### 3.1 Intent detection (new package `internal/retrieval/intent`)

Local lexical rules only, no LLM, no network:

```go
type Intent string
const (
    IntentWhy Intent = "why"
    IntentWhen Intent = "when"
    IntentEntity Intent = "entity"
    IntentGeneral Intent = "general"
)

// Detect: keyword table + Unicode word boundaries; conflicts fall back to GENERAL.
// Cues: why/reason/because/cause/为什么/原因/理由; when/time/before/after/什么时候/何时;
// what is/who is/是什么/谁是/关于.
func Detect(query string) Intent

// Explicit: caller-supplied intent (HTTP field or trace override).
```

- Bounded heuristic, documented as "not semantic understanding"; conflicting multilingual cues -> GENERAL.
- Support `-intent` / HTTP `intent` override; trace records `intent_source: auto|override`.
- Pure function + table-driven tests (zh/en, conflicts, empty query).

### 3.2 How intent enters the pipeline

Minimal-intrusion: **add one optional field to `RetrievalInput`**, keep `MemorySearchRoute` unchanged.

```go
type RetrievalInput struct {
    ...
    Intent string // ""=auto-detect; why/when/entity/general; unknown=general
}
```

At the start of `search()`:
```go
intent := intentpkg.Resolve(input.Intent, input.Query)
```

Default `Intent=""` resolves to GENERAL whose weights equal today's equal-weight RRF -> **behavior unchanged**.

### 3.3 Intent-weighted reranking (core)

Two options:

**Option A (recommended, zero-intrusion on ports)**: apply intent weighting inside `RetrievalService.search` as an optional hook in the fusion stage:
```go
if intent != general {
    score += routeWeight(intent, route.Name()) * reciprocalRank(rank, rrfConstant)
} else {
    score += reciprocalRank(rank, rrfConstant) // current logic
}
```
- Pros: has route info; no port interface change; reranker can still stack.
- Cons: adds intent logic to the core file.

**Option B (looser coupling)**: add an optional v2 interface:
```go
type MemoryRerankerV2 interface {
    RerankItems(context.Context, string, []RetrievalItem) ([]RetrievalItem, error)
}
```
- Pros: intent weighting lives in an adapter; core only adds a type assertion.
- Cons: new interface + compatibility layer; adapter must handle Score/MatchedRoutes.

**Recommendation**: Option A first (small change, fast validation); introduce B only if LLM-assisted reranking is needed later.

### 3.4 Weight table (initial values from Mnemon; must be calibrated locally)

| Intent | fts5 | vector | entity | tag | recency | graph |
|---|---|---|---|---|---|---|
| WHY | 0.1 | 0.3 | 0.1 | 0.05 | 0.05 | **0.4** |
| WHEN | 0.1 | 0.2 | 0.05 | 0.05 | **0.4** | 0.2 |
| ENTITY | 0.15 | 0.25 | **0.4** | 0.1 | 0.05 | 0.05 |
| GENERAL | 0.25 | 0.25 | 0.25 | 0.25 | 0.25 | 0.25 (equal = current) |

Graph edge weights also adjusted by intent (WHY favors derived_from/contradicts; WHEN favors temporal adjacency).

**Caution**: these are only a starting point; calibrate on LoCoMo 1540 questions (or at least evidence recall), use the 25-case set only for regression.

### 3.5 Config & switches

```yaml
core_server:
  intent_recall:
    enabled: false
    detect: auto          # auto | explicit
    weights_profile: default
```

- Add to `bootstrap.Config` / `coreruntime.Options` (same pattern as `RetrievalReranker` / `Vector`).
- HTTP `/api/v2/recall` optional `intent` field (strict decode, unknown -> general + trace).

### 3.6 Observability

`RetrievalTrace` gains:
```go
Intent       string `json:"intent"`
IntentSource string `json:"intent_source"` // auto | override
RouteWeights map[string]float64 `json:"route_weights,omitempty"`
```
Content-free, consistent with existing trace privacy constraints.

## 4. Files likely touched

| File | Change |
|---|---|
| `internal/retrieval/intent/detect.go` + test | new package: intent detection |
| `internal/retrieval/intent/weights.go` + test | new package: intent -> weights |
| `internal/core/application/retrieval_service.go` | `RetrievalInput.Intent`; fusion weighting hook; trace |
| `internal/core/application/retrieval_trace.go` | trace fields |
| `internal/config/config.go` | `IntentRecallConfig` |
| `internal/bootstrap/orchestrator.go` / `internal/coreruntime/*` | wiring (optional) |
| `internal/httpapi/core_server.go` | recall request `intent` field |
| `docs/zh|en/17_Master_Implementation_Backlog.md` | new task entry |

## 5. Validation plan

1. Unit tests: detection (zh/en/conflict/override), weight table, GENERAL equivalence.
2. Regression: `go test ./...`; compare 25-case Recall@10 and LoCoMo evidence recall (TopK=10/20) before/after.
3. Evaluation: `eval-locomo-core -intent` (new flag) full 10 conversations, per-category; focus on multi_hop / open_domain.
4. Security: intent must not bypass scope/lifecycle filtering (weights affect scores only; filters still re-applied).

## 6. Risks & tradeoffs

- **Overfitting**: 25-case set is small; tune weights mainly on LoCoMo 1540 questions.
- **Rule misclassification**: phrases like "怎么覆盖"/"上限是多少" may fall to GENERAL; provide override + trace.
- **Complexity**: one more dimension in core retrieval; mitigated by GENERAL default + switch.
- **Uncertain gain**: Mnemon's 91.7% comes from a full architecture (raw records + LLM search planning + decision model); copying only intent weighting may not reproduce it. This is a small, measurable experiment; roll back if evidence recall does not improve.

## 7. Recommended landing order

1. Intent detection package + tests (no behavior change).
2. `RetrievalInput.Intent` + trace (GENERAL equivalent, regression test).
3. Route weighting hook (Option A), default off.
4. Calibrate weights with evaluation; if multi_hop/open_domain improve stably -> wire config + HTTP field.
5. If no measurable improvement -> keep detection + trace for observability, disable weighting.

## 8. Conclusion

A low-risk, reversible, evaluation-driven design: borrow Mnemon's intent classification + intent weighting without adding an LLM, changing storage, or weakening security boundaries. Worst case: an extra observable intent label with no retrieval-quality change. Follow section 7 step by step, validating each with LoCoMo evidence recall and the 25-case regression.
