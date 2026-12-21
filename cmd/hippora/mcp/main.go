// Command hippora-mcp runs the legacy Hippora MCP server over stdio.
// It is retained during the Core MCP compatibility window; new Core memory
// integrations should use cmd/hippora-core-mcp instead.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"hippora/internal/adapters/embedding"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
	"hippora/internal/mcp"
	"hippora/internal/storage"
)

const legacyRuntimeDeprecationNotice = "cmd/hippora-mcp is deprecated and retained for legacy clients only; new Core memory integrations should use cmd/hippora-core-mcp. The two runtimes use separate databases, tool contracts, and authorization; no automatic data migration or tool remapping is performed."

func warnLegacyRuntime(logger *slog.Logger) {
	if logger == nil {
		return
	}
	logger.Warn(legacyRuntimeDeprecationNotice)
}

func main() {
	configPath := flag.String("config", "", "path to config file")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, _, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config", "err", err)
		os.Exit(1)
	}

	// Keep the compatibility boundary visible without writing to MCP stdout.
	warnLegacyRuntime(logger)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	store, err := sqlite.Open(ctx, cfg.Storage.DBPath)
	if err != nil {
		logger.Error("open store", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	modelClient := llm.New(llm.Options{
		BaseURL:    cfg.Gateway.BaseURL,
		Token:      cfg.Gateway.Token,
		Model:      cfg.Gateway.Model,
		Timeout:    cfg.LLM.Timeout,
		MaxRetries: cfg.LLM.MaxRetries,
	})
	model := app.NewModel(modelClient)

	embedder, err := embedding.New(cfg.Embedding, cfg.LLM.Timeout)
	if err != nil {
		logger.Error("configure embedding provider", "err", err)
		os.Exit(1)
	}
	if initializer, ok := embedder.(interface{ Initialize(context.Context) error }); ok {
		if err := initializer.Initialize(ctx); err != nil {
			logger.Warn("embedding identity unavailable; vector retrieval disabled and keyword retrieval remains available", "err", err)
			embedder = nil
		}
	}

	var vectorIndex storage.VectorIndex
	var indexer *app.VectorIndexer
	if embedder != nil {
		vectorIndex, err = sqlite.NewVectorIndex(store.DB(), embedder)
		if err != nil {
			logger.Error("configure persistent vector index", "err", err)
			os.Exit(1)
		}
		indexer = app.NewVectorIndexer(embedder, vectorIndex)
		if count, err := indexer.Rebuild(ctx, store); err != nil {
			logger.Warn("vector index rebuild failed; disabling vector retrieval and keeping keyword retrieval", "err", err)
			// A failed rebuild may leave only part of a model namespace refreshed.
			// Do not serve from an incomplete index in this process.
			embedder = nil
			vectorIndex = nil
			indexer = nil
		} else {
			logger.Info("vector index ready", "provider", cfg.Embedding.Provider, "model_id", embedder.ID(), "indexed_memories", count)
		}
	}

	ingest := app.NewIngestService(store, model, app.UUID, logger, indexer)
	retrieval := app.NewRetrievalService(store, embedder, vectorIndex)
	memories := app.NewMemoryService(store, app.UUID, indexer)

	// MCP ingestion is asynchronous like HTTP ingestion. The MCP process must
	// run a worker too; otherwise events remain pending when no HTTP server is
	// running. Share the same SQLite job queue so multiple local Agent clients
	// can safely claim work through the lease mechanism.
	summaries := app.NewSummaryService(model, store, app.UUID)
	worker := app.NewWorker(store, ingest, logger, app.WorkerOptions{}).WithSummaryService(summaries)
	go worker.Run(ctx)

	server := mcp.New(ingest, retrieval, memories, os.Stdin, os.Stdout)
	if cfg.Summary.Enabled {
		trigger := app.NewSummaryTrigger(store, summaries, app.SummaryTriggerOptions{
			TokenThreshold: cfg.Summary.TokenThreshold,
			IdleAfter:      cfg.Summary.IdleAfter,
			CheckInterval:  cfg.Summary.CheckInterval,
		}, logger)
		go trigger.Run(ctx)
		server = server.WithSummaryTrigger(trigger)
	}
	if err := server.Serve(ctx); err != nil {
		logger.Error("mcp serve", "err", err)
		os.Exit(1)
	}
}
