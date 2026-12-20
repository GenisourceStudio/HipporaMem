// Command hippora-background runs the unified Background Worker: one process,
// one cursor, pluggable tasks (dedup, conflict, consolidation, lifecycle,
// index maintenance, reinforcement).
//
// Usage:
//
//	hippora-background -db <path> -once     # one tick (tests / cron)
//	hippora-background -db <path>           # ticker loop
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"hippora/internal/config"

	"hippora/internal/adapters/lexvec"
	"hippora/internal/adapters/ollama"
	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/adapters/sqlitedreaming"
	"hippora/internal/adapters/sqlitevector"
	"hippora/internal/adapters/vectorbridge"
	"hippora/internal/adapters/vectorroute"
	"hippora/internal/consolidation/adapters/sqliteplan"
	consolidationapp "hippora/internal/consolidation/application"
	"hippora/internal/consolidation/worker"
	coreapp "hippora/internal/core/application"
	"hippora/internal/core/ports"
)

func main() {
	configPath := flag.String("config", "", "optional config file path (background_worker section supplies defaults)")
	db := flag.String("db", "", "Core database path")
	once := flag.Bool("once", false, "run one tick and exit")
	interval := flag.Duration("interval", time.Minute, "tick interval")
	batch := flag.Int("batch-size", 100, "memories per scan page")
	tasksFlag := flag.String("tasks", "", "comma list (dedup,conflict,consolidation,lifecycle,index,expire,decay); default lifecycle,index,expire,decay")
	embeddingProvider := flag.String("embedding-provider", "", "optional vector indexer provider: lexvec | ollama (keeps vector index in sync after lifecycle changes)")
	embeddingModel := flag.String("embedding-model", "bge-m3", "Ollama embedding model tag")
	ollamaURL := flag.String("ollama-url", "http://127.0.0.1:11434", "Ollama base URL")
	// Optional ConsolidationTask wiring (LLM adjudicator + plan repository).
	llmBaseURL := flag.String("llm-base-url", "", "LLM gateway base URL for consolidation adjudication (enables consolidation task)")
	llmModel := flag.String("llm-model", "", "LLM model identifier for consolidation adjudication")
	llmTokenEnv := flag.String("llm-token-env", "HIPPORA_GATEWAY_TOKEN", "env var holding the LLM gateway token")
	consolidationMinConfidence := flag.Float64("consolidation-min-confidence", 0.7, "minimum adjudication confidence")
	consolidationMatchLimit := flag.Int("consolidation-match-limit", 10, "consolidation candidate match limit")
	consolidationRequireApproval := flag.Bool("consolidation-require-approval", true, "require human approval before executing consolidation plans")
	// Lifecycle (expire / decay) settings.
	expireEnabledDefault := flag.Bool("expire", true, "run ExpireTask (valid_until elapsed -> expired) by default")
	decayHalfLifeDays := flag.Float64("decay-half-life-days", 30, "importance decay half-life in days (<=0 disables decay)")
	decayFloor := flag.Float64("decay-floor", 0.05, "minimum importance after decay")
	decayGraceDays := flag.Float64("decay-grace-days", 7, "no decay for memories younger than this many days")
	flag.Parse()
	// Optional config file: background_worker section provides the defaults;
	// explicit CLI flags override.
	if strings.TrimSpace(*configPath) != "" {
		cfg, _, err := config.Load(*configPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		bw := cfg.BackgroundWorker
		if *db == "" {
			*db = cfg.CoreServer.DBPath
		}
		if bw.Interval > 0 && *interval == time.Minute {
			*interval = bw.Interval
		}
		if bw.BatchSize > 0 && *batch == 100 {
			*batch = bw.BatchSize
		}
		if bw.Decay.HalfLifeDays > 0 {
			*decayHalfLifeDays = bw.Decay.HalfLifeDays
		}
		if bw.Decay.Floor > 0 {
			*decayFloor = bw.Decay.Floor
		}
		if bw.Decay.GraceDays > 0 {
			*decayGraceDays = bw.Decay.GraceDays
		}
		if bw.Consolidation.MinConfidence > 0 {
			*consolidationMinConfidence = bw.Consolidation.MinConfidence
		}
		if bw.Consolidation.MatchLimit > 0 {
			*consolidationMatchLimit = bw.Consolidation.MatchLimit
		}
		*consolidationRequireApproval = bw.Consolidation.RequireApproval
		if *llmBaseURL == "" {
			*llmBaseURL = cfg.Gateway.BaseURL
		}
		if *llmModel == "" {
			*llmModel = cfg.Gateway.Model
		}
		if os.Getenv(*llmTokenEnv) == "" && cfg.Gateway.Token != "" {
			_ = os.Setenv(*llmTokenEnv, cfg.Gateway.Token)
		}
		if *embeddingProvider == "" && strings.TrimSpace(cfg.Embedding.Provider) != "" {
			*embeddingProvider = cfg.Embedding.Provider
		}
		if cfg.Embedding.Model != "" {
			*embeddingModel = cfg.Embedding.Model
		}
		if cfg.Embedding.BaseURL != "" {
			*ollamaURL = cfg.Embedding.BaseURL
		}
		if *tasksFlag == "" {
			*tasksFlag = configTasksFlag(bw.Tasks)
		}
	}
	if *db == "" {
		fmt.Fprintln(os.Stderr, "hippora-background: -db is required")
		os.Exit(2)
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	var vectorIndexer ports.MemoryVectorIndexer
	var closeIndex func()
	if strings.TrimSpace(*embeddingProvider) != "" {
		idx, ad, err := openBackgroundVectorIndexer(ctx, *db, strings.TrimSpace(*embeddingProvider), *embeddingModel, *ollamaURL, store)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		vectorIndexer = ad
		closeIndex = func() { _ = idx.Close() }
	}
	if closeIndex != nil {
		defer closeIndex()
	}

	var memories *coreapp.MemoryService
	if vectorIndexer != nil {
		memories = coreapp.NewMemoryService(store, nil, vectorIndexer)
	} else {
		memories = coreapp.NewMemoryService(store, nil)
	}

	enabled := worker.TaskConfig{Lifecycle: true, Index: true, Expire: *expireEnabledDefault, Decay: *decayHalfLifeDays > 0}
	if *tasksFlag != "" {
		enabled = parseTasks(*tasksFlag)
	}

	var consolidationService *consolidationapp.Service
	var planRepo *sqliteplan.Repository
	var closePlanRepo func()
	if enabled.Consolidation {
		llmToken := os.Getenv(*llmTokenEnv)
		retrieval := coreapp.NewRetrievalService(store)
		if vectorIndexer != nil {
			if route, ok := vectorIndexer.(ports.MemorySearchRoute); ok {
				r, err := coreapp.NewRetrievalServiceWithRoutes(store, []ports.MemorySearchRoute{route})
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				retrieval = r
			}
		}
		svc, plans, err := openConsolidationService(ctx, *db, store, retrieval, vectorIndexer, consolidationSettings{
			Enabled: true, LLMBaseURL: *llmBaseURL, LLMModel: *llmModel, LLMToken: llmToken, MaxTokens: 1024,
			MatchLimit: *consolidationMatchLimit, MinConfidence: *consolidationMinConfidence,
			RequireApproval: *consolidationRequireApproval,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		consolidationService = svc
		planRepo = plans
		closePlanRepo = func() { _ = plans.Close() }
	}

	env := worker.Env{
		Store: store, Cursor: store, Memories: memories,
		Dreaming:      sqlitedreaming.Open(store.SQLHandle()),
		IndexRunner:   sqlitecore.NewIndexRunner(store),
		Evidence:      worker.SourceRefEvidence{},
		Consolidation: consolidationService,
		PlanRepo:      planRepo,
		Logger:        slog.New(slog.NewTextHandler(os.Stderr, nil)),
	}
	defer func() {
		if closePlanRepo != nil {
			closePlanRepo()
		}
	}()
	tasks := make([]worker.Task, 0)
	if enabled.Dedup {
		tasks = append(tasks, &worker.DedupTask{})
	}
	if enabled.Conflict {
		tasks = append(tasks, &worker.ConflictTask{})
	}
	if enabled.Consolidation {
		tasks = append(tasks, &worker.ConsolidationTask{})
	}
	if enabled.Lifecycle {
		tasks = append(tasks, &worker.LifecycleTask{})
	}
	globals := make([]worker.GlobalTask, 0)
	if enabled.Index {
		globals = append(globals, &worker.IndexTask{})
	}
	if enabled.Expire {
		globals = append(globals, &worker.ExpireTask{})
	}
	if enabled.Decay && *decayHalfLifeDays > 0 {
		globals = append(globals, &worker.DecayTask{HalfLifeDays: *decayHalfLifeDays, MinImportance: *decayFloor, GraceDays: *decayGraceDays})
	}
	w := worker.New(worker.Config{Interval: *interval, BatchSize: *batch}, env, tasks, globals)
	// NOTE: access_count-based reinforcement was rejected (no open-source
	// precedent; self-reinforcing). ReinforceTask exists but stays disabled
	// until an evidence-based (external signal) Reinforcer is supplied.
	_ = enabled.Reinforce

	if *once {
		outs, err := w.RunOnce(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("one tick: %d outcomes\n", len(outs))
		return
	}
	if err := w.Start(ctx); err != nil && err != context.Canceled {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseTasks(raw string) worker.TaskConfig {
	cfg := worker.TaskConfig{}
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		switch p {
		case "dedup":
			cfg.Dedup = true
		case "conflict":
			cfg.Conflict = true
		case "consolidation":
			cfg.Consolidation = true
		case "lifecycle":
			cfg.Lifecycle = true
		case "index":
			cfg.Index = true
		case "reinforce":
			cfg.Reinforce = true
		case "expire":
			cfg.Expire = true
		case "decay":
			cfg.Decay = true
		}
	}
	return cfg
}

func splitComma(s string) []string {
	out := []string{}
	cur := ""
	for _, r := range s {
		if r == ',' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		if r == ' ' || r == '\t' {
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// openBackgroundVectorIndexer builds the sqlitevector index + vectorroute
// adapter (implements ports.MemoryVectorIndexer) so that lifecycle status
// changes (Restore -> active) re-index the vector and do not leave drift.
func openBackgroundVectorIndexer(ctx context.Context, dbPath, providerName, model, ollamaURL string, store *sqlitecore.Store) (*sqlitevector.Index, *vectorroute.Adapter, error) {
	var bridge *vectorbridge.Bridge
	switch strings.ToLower(providerName) {
	case "lexvec":
		b, err := vectorbridge.New(lexvec.NewEmbedder())
		if err != nil {
			return nil, nil, err
		}
		bridge = b
	case "ollama":
		e := ollama.NewEmbedder(ollama.Options{BaseURL: ollamaURL, Model: model})
		if err := e.Initialize(ctx); err != nil {
			return nil, nil, err
		}
		b, err := vectorbridge.New(e)
		if err != nil {
			return nil, nil, err
		}
		bridge = b
	default:
		return nil, nil, fmt.Errorf("unsupported embedding provider %q", providerName)
	}
	idx, err := sqlitevector.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, err
	}
	ad, err := vectorroute.New(bridge, idx, store)
	if err != nil {
		_ = idx.Close()
		return nil, nil, err
	}
	return idx, ad, nil
}

// configTasksFlag converts the config's task switches into the CLI -tasks form.
func configTasksFlag(t config.WorkerTasksConfig) string {
	names := make([]string, 0)
	if t.Dedup {
		names = append(names, "dedup")
	}
	if t.Conflict {
		names = append(names, "conflict")
	}
	if t.Consolidation {
		names = append(names, "consolidation")
	}
	if t.Lifecycle {
		names = append(names, "lifecycle")
	}
	if t.Index {
		names = append(names, "index")
	}
	if t.Expire {
		names = append(names, "expire")
	}
	if t.Decay {
		names = append(names, "decay")
	}
	return strings.Join(names, ",")
}
