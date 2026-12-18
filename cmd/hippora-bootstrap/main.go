// Command hippora-bootstrap prepares a workspace-scoped local Core from Pi
// sessions. Audit and status are read-only; sync explicitly invokes the LLM
// extractor and writes canonical Memories plus Ollama vectors.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"hippora/internal/adapters/crossencoder"
	piadapter "hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/contract"
	"hippora/internal/bootstrap"
	"hippora/internal/core/domain"
	"hippora/internal/core/ports"
	"hippora/internal/domainpolicy/builtin/project"
	policycontract "hippora/internal/domainpolicy/contract"
	"hippora/internal/domainpolicy/registry"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("value cannot be empty")
	}
	*s = append(*s, value)
	return nil
}

type auditReport struct {
	SessionsDiscovered int
	RecordsRead        int
	EventsNormalized   int
	EventTypes         map[string]int
}

func defaultCoreDatabasePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".hippora", "core.db")
	}
	return filepath.Join(home, ".hippora", "core.db")
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("hippora-bootstrap", flag.ContinueOnError)
	flags.SetOutput(stderr)

	action := flags.String("action", "audit", "operation: audit (read-only), sync (LLM + Core writes), or status (read-only)")
	dbRaw := flags.String("db", defaultCoreDatabasePath(), "new Core SQLite database path")
	sessionRaw := flags.String("pi-session-dir", "~/.pi/agent/sessions", "Pi Agent session directory (read-only)")
	var rawWorkspaces stringList
	flags.Var(&rawWorkspaces, "workspace", "exact absolute Pi workspace path to include (repeatable; no other sessions are read)")
	projectID := flags.String("project-id", "", "Core Project Scope ID (required for sync)")
	batchSize := flags.Int("batch-size", 128, "maximum Pi JSONL records per session per sync round")
	maxRounds := flags.Int("max-rounds", 100, "maximum catch-up rounds before stopping")
	maxCandidates := flags.Int("max-candidates", 20, "maximum extraction candidates per event")
	extractionMaxTokens := flags.Int("extraction-max-tokens", 4096, "maximum output tokens for one extraction request")
	tokenEnv := flags.String("llm-token-env", "HIPPORA_GATEWAY_TOKEN", "environment variable containing the FlowRig/LLM gateway token")
	llmBaseURL := flags.String("llm-base-url", "http://127.0.0.1:3425", "Anthropic-compatible LLM gateway base URL")
	llmModel := flags.String("llm-model", "auto/hy4flash-free", "LLM extraction model identifier")
	llmTimeout := flags.Duration("llm-timeout", 60*time.Second, "LLM request timeout")
	embeddingBaseURL := flags.String("embedding-base-url", "http://127.0.0.1:11434", "Ollama base URL")
	embeddingModel := flags.String("embedding-model", "nomic-embed-text", "Ollama embedding model")
	embeddingTimeout := flags.Duration("embedding-timeout", 60*time.Second, "Ollama request timeout")
	rerankURL := flags.String("rerank-url", "", "optional cross-encoder reranker service base URL (e.g. http://127.0.0.1:8765); empty disables reranking")
	rerankTimeout := flags.Duration("rerank-timeout", 60*time.Second, "cross-encoder reranker request timeout")

	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *batchSize < 1 || *batchSize > 10000 {
		return errors.New("batch-size must be within [1,10000]")
	}
	if *maxRounds < 1 || *maxRounds > 10000 {
		return errors.New("max-rounds must be within [1,10000]")
	}
	if *maxCandidates < 1 || *maxCandidates > 1000 {
		return errors.New("max-candidates must be within [1,1000]")
	}
	if *extractionMaxTokens < 256 || *extractionMaxTokens > 32768 {
		return errors.New("extraction-max-tokens must be within [256,32768]")
	}
	if *llmTimeout <= 0 || *embeddingTimeout <= 0 {
		return errors.New("LLM and embedding timeouts must be positive")
	}

	switch strings.ToLower(strings.TrimSpace(*action)) {
	case "status":
		dbPath, err := expandPath(*dbRaw)
		if err != nil {
			return err
		}
		return inspectDatabase(ctx, dbPath, stdout)
	case "audit":
		workspaces, err := normalizeWorkspaces(rawWorkspaces)
		if err != nil {
			return err
		}
		sessionDir, err := expandPath(*sessionRaw)
		if err != nil {
			return err
		}
		report, err := auditSessions(ctx, sessionDir, workspaces, *batchSize)
		if err != nil {
			return err
		}
		writeAuditReport(stdout, report)
		return nil
	case "sync":
		workspaces, err := normalizeWorkspaces(rawWorkspaces)
		if err != nil {
			return err
		}
		scope := domain.Scope{Type: domain.ScopeProject, ID: strings.TrimSpace(*projectID)}
		if err := scope.Validate(); err != nil {
			return fmt.Errorf("invalid project-id: %w", err)
		}
		sessionDir, err := expandPath(*sessionRaw)
		if err != nil {
			return err
		}
		dbPath, err := expandPath(*dbRaw)
		if err != nil {
			return err
		}
		tokenName := strings.TrimSpace(*tokenEnv)
		if tokenName == "" {
			return errors.New("llm-token-env must not be empty")
		}
		token := os.Getenv(tokenName)
		if token == "" {
			return fmt.Errorf("LLM token environment variable %q is empty; provide the token through the environment, not a command-line flag", tokenName)
		}
		return runSync(ctx, stdout, syncOptions{
			databasePath: dbPath,
			sessionDir: sessionDir,
			workspaces: workspaces,
			projectID: scope.ID,
			llmBaseURL: strings.TrimSpace(*llmBaseURL),
			llmToken: token,
			llmModel: strings.TrimSpace(*llmModel),
			llmTimeout: *llmTimeout,
			embeddingBaseURL: strings.TrimSpace(*embeddingBaseURL),
			embeddingModel: strings.TrimSpace(*embeddingModel),
			embeddingTimeout: *embeddingTimeout,
			batchSize: *batchSize,
			maxRounds: *maxRounds,
			maxCandidates: *maxCandidates,
			extractionMaxTokens: *extractionMaxTokens,
			rerankURL: strings.TrimSpace(*rerankURL),
			rerankTimeout: *rerankTimeout,
		})
	default:
		return errors.New("unknown action; use -action audit, -action sync, or -action status")
	}
}

func expandPath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("path must not be empty")
	}
	if value == "~" || strings.HasPrefix(value, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		value = filepath.Join(home, strings.TrimPrefix(value, "~/"))
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	return filepath.Clean(absolute), nil
}

func normalizeWorkspaces(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, errors.New("at least one -workspace absolute path is required; only explicitly selected workspaces are processed")
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		path, err := expandPath(value)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect workspace path: %w", err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("workspace path is not a directory: %s", path)
		}
		if seen[path] {
			return nil, fmt.Errorf("duplicate workspace path: %s", path)
		}
		seen[path] = true
		result = append(result, path)
	}
	sort.Strings(result)
	return result, nil
}

// auditSessions reads and normalizes only the selected workspaces. It never
// opens Core SQLite, contacts an LLM, writes checkpoints, or changes Pi files.
func auditSessions(ctx context.Context, sessionDir string, workspaces []string, batchSize int) (auditReport, error) {
	report := auditReport{EventTypes: make(map[string]int)}
	adapter, err := piadapter.New(piadapter.Options{
		SessionDir: sessionDir,
		WorkspacePaths: workspaces,
		MaxRecords: batchSize,
	})
	if err != nil {
		return report, errors.New("Pi workspace audit could not initialize; check the session directory and workspace paths")
	}
	sessions, err := adapter.Discover(ctx)
	if err != nil {
		return report, errors.New("Pi workspace discovery failed; details suppressed to protect local paths")
	}
	report.SessionsDiscovered = len(sessions)
	for _, session := range sessions {
		var cursor contract.Cursor
		for {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			batch, err := adapter.Read(ctx, session, cursor)
			if err != nil {
				return report, errors.New("Pi session read failed; details suppressed to protect local session data")
			}
			report.RecordsRead += len(batch.Records)
			for _, record := range batch.Records {
				events, err := adapter.Normalize(ctx, session, record)
				if err != nil {
					return report, errors.New("Pi event normalization failed; details suppressed to protect local session data")
				}
				report.EventsNormalized += len(events)
				for _, event := range events {
					report.EventTypes[event.EventType]++
				}
				cursor = record.CursorAfter
			}
			if len(batch.Records) == 0 {
				break
			}
		}
	}
	return report, nil
}

func writeAuditReport(w io.Writer, report auditReport) {
	fmt.Fprintln(w, "Pi workspace audit passed (read-only; no Core DB, LLM, or network access)")
	fmt.Fprintf(w, "Sessions discovered: %d\nRecords read: %d\nEvents normalized: %d\n",
		report.SessionsDiscovered, report.RecordsRead, report.EventsNormalized)
	eventTypes := make([]string, 0, len(report.EventTypes))
	for eventType := range report.EventTypes {
		eventTypes = append(eventTypes, eventType)
	}
	sort.Strings(eventTypes)
	for _, eventType := range eventTypes {
		fmt.Fprintf(w, "  %s: %d\n", eventType, report.EventTypes[eventType])
	}
}

type syncOptions struct {
	databasePath string
	sessionDir string
	workspaces []string
	projectID string
	llmBaseURL string
	llmToken string
	llmModel string
	llmTimeout time.Duration
	embeddingBaseURL string
	embeddingModel string
	embeddingTimeout time.Duration
	batchSize int
	maxRounds int
	maxCandidates int
	extractionMaxTokens int
	rerankURL string
	rerankTimeout time.Duration
}

func runSync(ctx context.Context, stdout io.Writer, opts syncOptions) (runErr error) {
	if opts.llmBaseURL == "" || opts.llmModel == "" || opts.embeddingBaseURL == "" || opts.embeddingModel == "" {
		return errors.New("LLM and Ollama endpoint/model settings must not be empty")
	}
	preflight, err := auditSessions(ctx, opts.sessionDir, opts.workspaces, opts.batchSize)
	if err != nil {
		return err
	}
	if preflight.SessionsDiscovered == 0 {
		return errors.New("no Pi sessions matched the selected workspace paths; no database was created")
	}
	fmt.Fprintf(stdout, "Read-only preflight passed: sessions=%d records=%d normalized_events=%d\n",
		preflight.SessionsDiscovered, preflight.RecordsRead, preflight.EventsNormalized)

	workspaceProjects := make(map[string]string, len(opts.workspaces))
	routes := make([]registry.Route, 0, len(opts.workspaces))
	for _, workspace := range opts.workspaces {
		workspaceProjects[workspace] = opts.projectID
		routes = append(routes, registry.Route{
			PolicyName: "project_development",
			AgentID: piadapter.AgentID,
			WorkspacePath: workspace,
		})
	}
	policy, err := project.NewWorkspaceMapped(workspaceProjects)
	if err != nil {
		return fmt.Errorf("configure Project Development policy: %w", err)
	}
	var reranker ports.MemoryReranker
	if opts.rerankURL != "" {
		rr, err := crossencoder.New(crossencoder.Options{BaseURL: opts.rerankURL, Timeout: opts.rerankTimeout})
		if err != nil { return fmt.Errorf("configure cross-encoder reranker: %w", err) }
		reranker = rr
	}

	orchestrator, err := bootstrap.Open(ctx, bootstrap.Config{
		DatabasePath: opts.databasePath,
		PiSessionDir: opts.sessionDir,
		PiWorkspacePaths: opts.workspaces,
		PiBatchSize: opts.batchSize,
		LLMBaseURL: opts.llmBaseURL,
		LLMToken: opts.llmToken,
		LLMModel: opts.llmModel,
		LLMTimeoutSeconds: int(opts.llmTimeout / time.Second),
		LLMMaxRetries: 3,
		ExtractionMaxTokens: opts.extractionMaxTokens,
		ExtractionMaxCandidates: opts.maxCandidates,
		EmbeddingProvider: "ollama",
		EmbeddingBaseURL: opts.embeddingBaseURL,
		EmbeddingModel: opts.embeddingModel,
		EmbeddingTimeoutSeconds: int(opts.embeddingTimeout / time.Second),
		Policies: []policycontract.Policy{policy},
		Routes: routes,
		RetrievalReranker: reranker,
	})
	if err != nil {
		return fmt.Errorf("open Core bootstrap: %w", err)
	}
	defer func() {
		if closeErr := orchestrator.Close(); closeErr != nil && runErr == nil {
			runErr = fmt.Errorf("close Core bootstrap: %w", closeErr)
		}
	}()

	var rounds, sessions, records, events int
	caughtUp := false
	for round := 1; round <= opts.maxRounds; round++ {
		results, err := orchestrator.Sync(ctx)
		if err != nil {
			return fmt.Errorf("Pi-to-Core sync failed in round %d; per-record checkpoints allow a safe retry: %w", round, err)
		}
		if round == 1 {
			sessions = len(results)
		}
		roundRecords := 0
		for _, result := range results {
			roundRecords += result.Result.RecordsRead
			events += result.Result.EventsProcessed
		}
		records += roundRecords
		rounds = round
		if roundRecords == 0 {
			caughtUp = true
			break
		}
	}
	if !caughtUp {
		return fmt.Errorf("sync reached max-rounds=%d before all selected sessions were caught up; rerun -action sync to continue from checkpoints", opts.maxRounds)
	}

	rebuild, err := orchestrator.RebuildVectorIndex(ctx, opts.batchSize)
	if err != nil {
		return fmt.Errorf("Ollama vector rebuild failed: %w", err)
	}
	fmt.Fprintf(stdout, "Core sync completed: sessions=%d rounds=%d records=%d events=%d\n",
		sessions, rounds, records, events)
	fmt.Fprintf(stdout, "Ollama vectors: scanned=%d indexed=%d already_current_or_skipped=%d\n",
		rebuild.Scanned, rebuild.Indexed, rebuild.SkippedCurrentOrStale)
	fmt.Fprintf(stdout, "Core database: %s\n", opts.databasePath)
	fmt.Fprintln(stdout, "Next: run -action status to inspect Core Memory and persisted vector counts.")
	return nil
}

func inspectDatabase(ctx context.Context, databasePath string, stdout io.Writer) error {
	info, err := os.Stat(databasePath)
	if err != nil {
		return fmt.Errorf("inspect Core database: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("Core database path is not a regular file")
	}
	u := url.URL{Scheme: "file", Path: databasePath}
	query := url.Values{}
	query.Set("mode", "ro")
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return fmt.Errorf("open Core database read-only: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("read Core database: %w", err)
	}
	hasCore, err := tableExists(ctx, db, "core_schema_migrations")
	if err != nil {
		return err
	}
	if !hasCore {
		return errors.New("database is not an initialized HipporaMem Core database")
	}
	var coreVersion, totalMemories, searchableMemories int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM core_schema_migrations").Scan(&coreVersion); err != nil {
		return fmt.Errorf("read Core schema version: %w", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memories").Scan(&totalMemories); err != nil {
		return fmt.Errorf("count Core Memories: %w", err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM memories WHERE status IN ('active','archived')").Scan(&searchableMemories); err != nil {
		return fmt.Errorf("count searchable Core Memories: %w", err)
	}
	fmt.Fprintf(stdout, "Core database: %s\nCore schema version: %d\nMemories: total=%d searchable_active_or_archived=%d\n",
		databasePath, coreVersion, totalMemories, searchableMemories)

	rows, err := db.QueryContext(ctx, "SELECT scope_type,scope_id,COUNT(*) FROM memories WHERE status IN ('active','archived') GROUP BY scope_type,scope_id ORDER BY scope_type,scope_id")
	if err != nil {
		return fmt.Errorf("list Core Memory Scope counts: %w", err)
	}
	fmt.Fprintln(stdout, "Memory counts by Scope:")
	for rows.Next() {
		var scopeType, scopeID string
		var count int
		if err := rows.Scan(&scopeType, &scopeID, &count); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read Scope count: %w", err)
		}
		if scopeID == "" {
			fmt.Fprintf(stdout, "  %s: %d\n", scopeType, count)
		} else {
			fmt.Fprintf(stdout, "  %s:%s: %d\n", scopeType, scopeID, count)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate Scope counts: %w", err)
	}
	_ = rows.Close()

	hasVectorTable, err := tableExists(ctx, db, "memory_vectors")
	if err != nil {
		return err
	}
	if !hasVectorTable {
		fmt.Fprintln(stdout, "Vector index: not initialized")
		return nil
	}
	var vectorSchema int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM vector_index_schema_migrations").Scan(&vectorSchema); err != nil {
		return fmt.Errorf("read Vector Index schema: %w", err)
	}
	fmt.Fprintf(stdout, "Vector index schema version: %d\nCurrent persisted vectors by model:\n", vectorSchema)
	vectorRows, err := db.QueryContext(ctx, "SELECT v.embedding_model,COUNT(*) FROM memory_vectors v INNER JOIN memories m ON m.id=v.memory_id AND m.updated_at=v.memory_updated_at WHERE m.status IN ('active','archived') GROUP BY v.embedding_model ORDER BY v.embedding_model")
	if err != nil {
		return fmt.Errorf("list persisted vector counts: %w", err)
	}
	defer vectorRows.Close()
	for vectorRows.Next() {
		var modelID string
		var count int
		if err := vectorRows.Scan(&modelID, &count); err != nil {
			return fmt.Errorf("read persisted vector count: %w", err)
		}
		fmt.Fprintf(stdout, "  %s: %d\n", modelID, count)
	}
	if err := vectorRows.Err(); err != nil {
		return fmt.Errorf("iterate persisted vector counts: %w", err)
	}
	return nil
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil {
		return false, fmt.Errorf("inspect SQLite table %q: %w", name, err)
	}
	return count > 0, nil
}
