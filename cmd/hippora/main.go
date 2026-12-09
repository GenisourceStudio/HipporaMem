// Command hippora is the Hippora local service entry point. It loads
// configuration, opens the SQLite store, wires the Model adapter to the Flowrig
// gateway, and starts the HTTP API.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"hippora/internal/adapters/embedding"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/sqlite"
	"hippora/internal/app"
	"hippora/internal/config"
	"hippora/internal/httpapi"
	"hippora/internal/storage"
)

func main() {
	configPath := flag.String("config", "", "path to config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, usedPath, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config", "err", err)
		os.Exit(1)
	}
	if usedPath != "" {
		logger.Info("config loaded", "path", usedPath)
	} else {
		logger.Info("using default config")
	}

	ctx := context.Background()
	store, err := sqlite.Open(ctx, cfg.Storage.DBPath)
	if err != nil {
		logger.Error("open store", "err", err)
		os.Exit(1)
	}
	defer store.Close()
	logger.Info("storage ready", "db", cfg.Storage.DBPath)

	modelClient := llm.New(llm.Options{
		BaseURL:    cfg.Gateway.BaseURL,
		Token:      cfg.Gateway.Token,
		Model:      cfg.Gateway.Model,
		Timeout:    cfg.LLM.Timeout,
		MaxRetries: cfg.LLM.MaxRetries,
	})
	model := app.NewModel(modelClient)
	logger.Info("model adapter ready", "gateway", cfg.Gateway.BaseURL, "model", cfg.Gateway.Model)

	// Resolve the exact model identity before selecting the persistent vector
	// namespace. Ollama tags are mutable; the manifest digest keeps vectors
	// generated from different model weights in separate namespaces.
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
	summaries := app.NewSummaryService(model, store, app.UUID)

	// Background worker: processes formation and summary jobs asynchronously so
	// the online ingestion path stays fast (docs 10 §9).
	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	worker := app.NewWorker(store, ingest, logger, app.WorkerOptions{}).WithSummaryService(summaries)
	go worker.Run(workerCtx)

	api := httpapi.New(ingest, retrieval, memories, logger)
	if cfg.Summary.Enabled {
		// Only attach the trigger when summary distillation is enabled. Otherwise
		// the HTTP ingest handler must not accumulate unused summary_pending rows.
		trigger := app.NewSummaryTrigger(store, summaries, app.SummaryTriggerOptions{
			TokenThreshold: cfg.Summary.TokenThreshold,
			IdleAfter:      cfg.Summary.IdleAfter,
			CheckInterval:  cfg.Summary.CheckInterval,
		}, logger)
		go trigger.Run(workerCtx)
		api = api.WithSummaryTrigger(trigger)
	}

	srv := &http.Server{
		Addr:    cfg.Server.Addr,
		Handler: api,
	}

	go func() {
		logger.Info("http listening", "addr", cfg.Server.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server", "err", err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown on SIGINT/SIGTERM.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	logger.Info("shutting down")
	workerCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5e9)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
