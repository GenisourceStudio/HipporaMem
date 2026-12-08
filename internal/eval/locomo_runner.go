package eval

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"hippora/internal/app"
	"hippora/internal/domain"
	"hippora/internal/storage"
)

// LoCoMoRunner drives the LoCoMo QA evaluation (docs 18 §5.3–§5.4, §6). It
// takes a parsed conversation (already ingested into the store via
// LoCoMoIngestSeeds), retrieves context for each QA question across both
// speakers' scopes, generates an answer, judges it against the reference, and
// aggregates per-category accuracy.
//
// The Model dependency is injected so the runner can be exercised offline with
// a mock (see locomo_runner_test.go); a real run wires it to the Flowrig
// gateway via app.NewModel.
type LoCoMoRunner struct {
	retrieval *app.RetrievalService
	model     app.Model
	topK      int
	// recallK is the over-fetch width before re-ranking; 0 means "no re-rank"
	// (use topK directly). When set, topK items are kept by raw similarity.
	recallK int
	// concurrency bounds how many questions are evaluated in parallel. 0 or 1
	// means sequential. Each question costs one Answer + one Judge LLM call, so
	// this is the main lever on evaluation wall-clock time (docs 18 §10.7).
	concurrency int
	// multiQuery additionally retrieves derived subject/predicate variants to
	// widen coverage for aggregation questions (docs 18 §10.9).
	multiQuery bool
	// summaryDB, when set, enables summary-first retrieval: FTS over distilled
	// facts, with the summary text prepended to the retrieved context.
	summaryStore storage.SummaryRepository
	// twoRound enables the stage-1 Reader loop: after a first answer, ask the
	// model whether the evidence was sufficient; if not, retrieve once more
	// with a model-proposed follow-up query and re-answer (docs 19 §4).
	twoRound bool
}

// NewLoCoMoRunner builds a LoCoMoRunner.
func NewLoCoMoRunner(retrieval *app.RetrievalService, model app.Model, topK int) *LoCoMoRunner {
	if topK <= 0 {
		topK = 10
	}
	return &LoCoMoRunner{retrieval: retrieval, model: model, topK: topK, concurrency: 1}
}

// WithSummary enables retrieval over the distilled summary index. Summaries
// are dense facts; their text is added to the context before raw turns.
func (r *LoCoMoRunner) WithSummary(store storage.SummaryRepository) *LoCoMoRunner {
	r.summaryStore = store
	return r
}

// WithTwoRound enables a single follow-up retrieval round. The runner detects
// at run time whether the injected model implements app.CompletenessChecker;
// when it does not, this setting is a no-op and the single-round path is used.
func (r *LoCoMoRunner) WithTwoRound(on bool) *LoCoMoRunner {
	r.twoRound = on
	return r
}

// WithConcurrency evaluates up to n questions in parallel (n <= 1 keeps the
// sequential path). Results are still aggregated deterministically: every
// question writes only its own outcome, and the report is assembled after all
// workers finish.
// WithMultiQuery enables multi-query retrieval: every question is also searched
// with its derived subject/predicate variants, and the candidate pools are
// merged before re-ranking. This targets multi-hop aggregation questions whose
// evidence is spread across sessions (docs 18 §10.9).
func (r *LoCoMoRunner) WithMultiQuery(on bool) *LoCoMoRunner {
	r.multiQuery = on
	return r
}

func (r *LoCoMoRunner) WithConcurrency(n int) *LoCoMoRunner {
	if n < 1 {
		n = 1
	}
	r.concurrency = n
	return r
}

// WithRerank enables over-fetch + re-rank: retrieve recallK candidates per
// scope, then keep the topK with the highest raw similarity score. RRF scores
// are rank-based and tightly clustered, so re-ranking on the raw per-route
// similarity is what makes a larger recall window actually pay off (docs 18
// §10.4).
func (r *LoCoMoRunner) WithRerank(recallK int) *LoCoMoRunner {
	if recallK > r.topK {
		r.recallK = recallK
	}
	return r
}

// LoCoMoQAOutcome is the per-question result of the QA evaluation.
type LoCoMoQAOutcome struct {
	SampleID  string `json:"sample_id"`
	Question  string `json:"question"`
	Reference string `json:"reference"`
	Predicted string `json:"predicted"`
	Category  int    `json:"category"`
	Correct   bool   `json:"correct"`
}

// LoCoMoReport aggregates QA outcomes by category and overall.
//
// Categories are keyed by their canonical name ("single_hop", ...) rather than
// by integer id: JSON object keys must be strings, so one map serves both
// in-process lookups and serialization — there is no second mirror struct to
// keep in sync.
type LoCoMoReport struct {
	Total   int                 `json:"total"`
	Correct int                 `json:"correct"`
	Score   float64             `json:"accuracy"`
	byCat   map[int]*CatTally   `json:"-"`
	ByCat   map[string]CatTally `json:"by_category"`
	Outcomes []LoCoMoQAOutcome  `json:"outcomes"`
}

// MinReliableSamples is the smallest per-category question count considered
// enough to report a percentage. LoCoMo's open_domain category has as few as 8
// questions in a conversation, where one answer flips the score by 12.5 points;
// such numbers invite over-interpretation, so callers should surface the sample
// size and flag low-confidence rows (docs 18 §10.7).
const MinReliableSamples = 20

// CatTally counts QA questions and correct answers for one category.
//
// Accuracy is emitted as null (not 0) when the category has no questions, so a
// conversation that simply does not cover a category is distinguishable from
// one that scored zero on it.
type CatTally struct {
	Total         int      `json:"total"`
	Correct       int      `json:"correct"`
	Accuracy      *float64 `json:"accuracy"`
	LowConfidence bool     `json:"low_confidence,omitempty"`
}

// setAccuracy recomputes the derived fields after a merge or a run.
func (t *CatTally) setAccuracy() {
	if t.Total == 0 {
		t.Accuracy = nil
		t.LowConfidence = false
		return
	}
	acc := float64(t.Correct) / float64(t.Total)
	t.Accuracy = &acc
	t.LowConfidence = t.Total < MinReliableSamples
}

// newLoCoMoReport builds an empty report with its internal map ready.
func newLoCoMoReport() LoCoMoReport {
	return LoCoMoReport{byCat: map[int]*CatTally{}}
}

// NewAggregateReport builds an empty report suitable for merging per-conversation
// results into one total (the CLI's aggregate output).
func NewAggregateReport() LoCoMoReport {
	return newLoCoMoReport()
}

// Tally returns the counter for a category, creating it on first use.
func (r *LoCoMoReport) Tally(cat int) *CatTally {
	t := r.byCat[cat]
	if t == nil {
		t = &CatTally{}
		r.byCat[cat] = t
	}
	return t
}

// Merge folds another report into this one (used to aggregate across
// conversations).
func (r *LoCoMoReport) Merge(o LoCoMoReport) {
	if r.byCat == nil {
		r.byCat = map[int]*CatTally{}
	}
	r.Total += o.Total
	r.Correct += o.Correct
	for cat, t := range o.byCat {
		dst := r.Tally(cat)
		dst.Total += t.Total
		dst.Correct += t.Correct
	}
	r.Outcomes = append(r.Outcomes, o.Outcomes...)
	r.finalize()
}

// finalize recomputes the score and projects the integer-keyed map onto the
// JSON-friendly one.
func (r *LoCoMoReport) finalize() {
	r.Score = r.accuracy()
	r.ByCat = make(map[string]CatTally, len(r.byCat))
	for cat, t := range r.byCat {
		t.setAccuracy()
		r.ByCat[LoCoMoCategoryName(cat)] = *t
	}
}

// accuracy computes overall accuracy (correct / total), 0 when empty.
func (r LoCoMoReport) accuracy() float64 {
	if r.Total == 0 {
		return 0
	}
	return float64(r.Correct) / float64(r.Total)
}

// Accuracy returns overall judge accuracy (correct / total), or 0 when empty.
func (r LoCoMoReport) Accuracy() float64 {
	return r.accuracy()
}

// CategoryAccuracy returns judge accuracy for one category, or 0 when empty.
func (r LoCoMoReport) CategoryAccuracy(cat int) float64 {
	t, ok := r.byCat[cat]
	if !ok || t.Total == 0 {
		return 0
	}
	return float64(t.Correct) / float64(t.Total)
}

// CategoryAccuracyKnown reports the category accuracy and whether it is backed
// by any questions at all. Callers printing results should use this instead of
// CategoryAccuracy so an uncovered category shows "-" rather than "0.00%".
func (r LoCoMoReport) CategoryAccuracyKnown(cat int) (float64, bool) {
	t, ok := r.byCat[cat]
	if !ok || t.Total == 0 {
		return 0, false
	}
	return float64(t.Correct) / float64(t.Total), true
}

// CategoryLowConfidence reports whether the category has fewer than
// MinReliableSamples questions (the percentage is noisy).
func (r LoCoMoReport) CategoryLowConfidence(cat int) bool {
	t, ok := r.byCat[cat]
	return ok && t.Total > 0 && t.Total < MinReliableSamples
}

// Run evaluates every QA question in the conversation and returns the report.
// Questions whose category is adversarial (5) are skipped by the caller
// (LoadLoCoMo already drops them by default).
func (r *LoCoMoRunner) Run(ctx context.Context, c LoCoMoConversation) (LoCoMoReport, error) {
	rep := newLoCoMoReport()

	scopeA := app.Scope{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerA), ProjectID: c.SampleID}
	scopeB := app.Scope{AgentID: LoCoMoAgentID(c.SampleID, c.SpeakerB), ProjectID: c.SampleID}

	// Date anchors let the judge resolve relative times ("last year") against
	// the conversation's own timeline (docs 18 §5.4).
	dateRange := c.DateRange()

	// Evaluate all questions, optionally in parallel. Each worker handles one
	// question end to end (retrieve → answer → judge) and returns its outcome;
	// aggregation happens on this goroutine so the report is deterministic.
	outcomes := make([]LoCoMoQAOutcome, len(c.QA))
	errs := make([]error, len(c.QA))

	workers := r.concurrency
	if workers < 1 {
		workers = 1
	}
	if workers > len(c.QA) {
		workers = len(c.QA)
	}

	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				outcomes[i], errs[i] = r.evaluateOne(ctx, &c, c.QA[i], dateRange, scopeA, scopeB)
			}
		}()
	}
	for i := range c.QA {
		idx <- i
	}
	close(idx)
	wg.Wait()

	for i := range c.QA {
		if errs[i] != nil {
			return rep, errs[i]
		}
		o := outcomes[i]
		tally := rep.Tally(o.Category)
		tally.Total++
		if o.Correct {
			tally.Correct++
			rep.Correct++
		}
		rep.Total++
		rep.Outcomes = append(rep.Outcomes, o)
	}
	rep.finalize()
	return rep, nil
}

// evaluateOne runs a single QA question: retrieve context, answer, judge.
func (r *LoCoMoRunner) evaluateOne(ctx context.Context, c *LoCoMoConversation, q LoCoMoQA, dateRange string, scopes ...app.Scope) (LoCoMoQAOutcome, error) {
	out := LoCoMoQAOutcome{
		SampleID:  c.SampleID,
		Question:  q.Question,
		Reference: q.Answer,
		Category:  q.Category,
	}

	items, err := r.retrieve(ctx, c, q.Question, scopes...)
	if err != nil {
		return out, fmt.Errorf("retrieve %q: %w", q.Question, err)
	}

	// Annotate each chunk with its session date so the answerer can resolve
	// relative time expressions ("last week") against real dates (docs 18 §10.6).
	contexts := make([]string, 0, len(items))
	for _, it := range items {
		if it.date != "" {
			contexts = append(contexts, fmt.Sprintf("[%s] %s", it.date, it.content))
		} else {
			contexts = append(contexts, it.content)
		}
	}

	// Both the answerer and the judge get the conversation timeline: the
	// answerer needs it to convert relative times, the judge needs it to accept
	// an equivalent expression.
	question := q.Question
	if dateRange != "" {
		question = fmt.Sprintf("%s\n(Conversation timeline: %s)", q.Question, dateRange)
	}

	predicted, _, err := r.model.Answer(ctx, question, contexts)
	if err != nil {
		return out, fmt.Errorf("answer %q: %w", q.Question, err)
	}
	out.Predicted = predicted

	// Stage-1 Reader loop: when the model says the evidence was insufficient,
	// do ONE more retrieval with its proposed (topic-focused) query and re-answer.
	// Models without CompletenessChecker silently skip this (docs 19 §4).
	if r.twoRound {
		if checker, ok := r.model.(app.CompletenessChecker); ok {
			sufficient, followUp, err := checker.CheckCompleteness(ctx, question, contexts)
			if err != nil {
				return out, fmt.Errorf("completeness check %q: %w", q.Question, err)
			}
			if !sufficient && strings.TrimSpace(followUp) != "" {
				extra, err := r.retrieve(ctx, c, followUp, scopes...)
				if err != nil {
					return out, fmt.Errorf("follow-up retrieve %q: %w", followUp, err)
				}
				seen := map[string]bool{}
				merged := make([]string, 0, len(contexts)+len(extra))
				add := func(ctxs []string) {
					for _, x := range ctxs {
						if seen[x] {
							continue
						}
						seen[x] = true
						merged = append(merged, x)
					}
				}
				add(contexts)
				add(func() []string {
					s := make([]string, 0, len(extra))
					for _, it := range extra {
						if it.date != "" {
							s = append(s, fmt.Sprintf("[%s] %s", it.date, it.content))
						} else {
							s = append(s, it.content)
						}
					}
					return s
				}())
				// Cap the merged context so a second round cannot flood the prompt.
				if len(merged) > r.topK {
					merged = merged[:r.topK]
				}
				if second, _, err := r.model.Answer(ctx, question, merged); err == nil {
					predicted = second
					out.Predicted = second
				}
			}
		}
	}

	correct, _, err := r.model.Judge(ctx, question, q.Answer, predicted)
	if err != nil {
		return out, fmt.Errorf("judge %q: %w", q.Question, err)
	}
	out.Correct = correct
	return out, nil
}

// ctxItem is one retrieved context chunk, optionally annotated with the date of
// the session it came from so relative time expressions can be resolved.
type ctxItem struct {
	content string
	date    string
}

// retrieve searches all scopes and returns at most topK deduped context chunks,
// annotated with their session dates (docs 18 §5.3, §10.6).
//
// RetrievalService caps results by the context token budget rather than by
// TopK (correct for agent context assembly), so the runner applies the TopK cap
// itself.

func (r *LoCoMoRunner) retrieve(ctx context.Context, conv *LoCoMoConversation, question string, scopes ...app.Scope) ([]ctxItem, error) {
	fetchK := r.topK
	if r.recallK > fetchK {
		fetchK = r.recallK
	}

	// Aggregation questions ("what items does X collect?") rely on evidence
	// scattered over many sessions that a single embedding rarely covers. When
	// multi-query is enabled, retrieve each derived variant too and merge the
	// candidate pools before re-ranking (docs 18 §10.9).
	queries := []string{question}
	if r.multiQuery {
		queries = append(queries, multiHopQueryVariants(question)...)
	}

	// Scores from different queries are NOT comparable (a broad variant like
	// "John" matches half the corpus with high cosine similarity and would push
	// the precise results out). So each variant keeps its own quota instead of
	// letting one leaderboard merge them (docs 18 §10.9).
	pool := make(map[string]scoredCandidate)
	order := make([]string, 0, fetchK)

	// The quota is drawn from the final context size (topK), not from the
	// over-fetch width: budgeting from fetchK would hand the first query the
	// entire topK and leave the variants with nothing.
	perQuery := r.topK
	if len(queries) > 1 {
		// Reserve most of the slots for the primary query and spread the rest.
		perQuery = r.topK / 2
		if perQuery < 5 {
			perQuery = 5
		}
	}

	for _, q := range queries {
		// SearchMulti embeds the query once and fans out across scopes:
		// embedding is a network round trip, so per-scope Search() calls would
		// repeat it (docs 18 §10.5).
		out, err := r.retrieval.SearchMulti(ctx, q, scopes, fetchK)
		if err != nil {
			return nil, err
		}
		taken := 0
		// Only the derived variants are quota-limited. The primary query must
		// contribute every candidate it returned: SearchMulti concatenates the
		// per-scope lists, so cutting it off mid-list would drop an entire
		// speaker before the global sort ever runs.
		quota := len(out.Bundle.Items)
		if len(queries) > 1 {
			quota = perQuery
		}
		for _, item := range out.Bundle.Items {
			if _, seen := pool[item.MemoryID]; seen {
				continue
			}
			if taken >= quota {
				break
			}
			pool[item.MemoryID] = scoredCandidate{
				id:      item.MemoryID,
				content: item.Content,
				date:    sessionDateFor(conv, item),
				raw:     item.RawSimilarity,
			}
			order = append(order, item.MemoryID)
			taken++
		}
	}

	cands := make([]scoredCandidate, 0, len(order))
	for _, id := range order {
		cands = append(cands, pool[id])
	}

	// Re-rank by raw similarity before truncating. SearchMulti returns scopes
	// concatenated (NOT globally ranked), so without this sort the context is
	// whatever the first scope happened to return first — which measurably
	// destroyed accuracy when it was briefly removed.
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].raw > cands[j].raw })
	if len(cands) > r.topK {
		cands = cands[:r.topK]
	}

	items := make([]ctxItem, 0, len(cands)+r.topK)
	if r.summaryStore != nil {
		// Summaries are a NAVIGATION aid, not a replacement for raw evidence:
		// they are LLM-distilled (lossy, occasionally hallucinated). Give them at
		// most a quarter of the context budget and always keep raw turns for the
		// rest, mirroring SoMem's "topic first, then verify against Source".
		summaryBudget := r.topK / 4
		if summaryBudget < 1 {
			summaryBudget = 1
		}
		for _, sc := range scopes {
			if len(items) >= summaryBudget {
				break
			}
			hits, err := r.summaryStore.Search(ctx, question, sc.AgentID, sc.ProjectID, r.topK)
			if err != nil {
				return nil, fmt.Errorf("summary search: %w", err)
			}
			for _, h := range hits {
				items = append(items, ctxItem{content: "SUMMARY: " + h.Content})
				if len(items) >= summaryBudget {
					break
				}
			}
		}
	}
	for _, c := range cands {
		if len(items) >= r.topK {
			break
		}
		items = append(items, ctxItem{content: c.content, date: c.date})
	}
	return items, nil
}

// sessionDateFor resolves the session date for a retrieved item. The memory ID
// is "<sample_id>:<dia_id>" and dia_id encodes the session number (docs 18 §10.6).
func sessionDateFor(conv *LoCoMoConversation, item domain.ContextItem) string {
	if conv == nil {
		return ""
	}
	prefix := conv.SampleID + ":"
	if !strings.HasPrefix(item.MemoryID, prefix) {
		return ""
	}
	return conv.SessionDate(strings.TrimPrefix(item.MemoryID, prefix))
}
