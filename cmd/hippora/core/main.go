// Command hippora-core runs the authenticated, standalone Core HTTP API.
// It is opt-in and intentionally separate from the legacy cmd/hippora server.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"hippora/internal/adapters/crossencoder"
	"hippora/internal/adapters/llm"
	"hippora/internal/adapters/llmcore"
	"hippora/internal/adapters/ollama"
	"hippora/internal/config"
	bworker "hippora/internal/consolidation/worker"
	"hippora/internal/core/ports"
	"hippora/internal/coreruntime"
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
	if err := coreruntime.ValidateHTTPConfig(cfg.CoreServer.Enabled, cfg.CoreServer.Addr, cfg.CoreServer.DBPath, cfg.CoreServer.CredentialRegistryPath); err != nil {
		logger.Error("invalid Core HTTP configuration", "err", err)
		os.Exit(1)
	}
	if err := config.ValidateCoreDatabaseIsolation(cfg.Storage.DBPath, cfg.CoreServer.DBPath); err != nil {
		logger.Error("Core HTTP storage isolation check failed", "err", err)
		os.Exit(1)
	}

	// Optionally attach a cross-encoder reranker (RET-005, opt-in via config).
	var runtimeOptions coreruntime.Options
	if cfg.CoreServer.Reranker.Enabled {
		if cfg.CoreServer.Reranker.Jev {
			// Jev-style System 1: LLM proposition judge (typed yes/no -> P(yes)).
			jc := llmcore.DefaultPropositionJudgeConfig()
			if cfg.CoreServer.Reranker.JevWorkers > 0 {
				jc.Workers = cfg.CoreServer.Reranker.JevWorkers
			}
			var completer llmcore.Completer
			if strings.EqualFold(strings.TrimSpace(cfg.CoreServer.Reranker.JevProvider), "ollama") {
				oc, err := ollama.NewJudgeClient(cfg.CoreServer.Reranker.JevOllamaURL, cfg.CoreServer.Reranker.JevOllamaModel, cfg.LLM.Timeout)
				if err != nil {
					logger.Error("invalid Ollama judge config", "err", err)
					os.Exit(1)
				}
				oc.BoolMode = true
				jc.BoolMode = true
				completer = oc
				logger.Info("Jev proposition judge enabled", "provider", "ollama", "model", cfg.CoreServer.Reranker.JevOllamaModel, "workers", jc.Workers)
			} else {
				client := llm.New(llm.Options{
					BaseURL: cfg.Gateway.BaseURL, Token: cfg.Gateway.Token, Model: cfg.Gateway.Model,
					Timeout: cfg.LLM.Timeout, MaxRetries: cfg.LLM.MaxRetries,
				})
				completer = llmcore.GatewayCompleter{Client: client}
				logger.Info("Jev proposition judge enabled", "provider", "gateway", "model", cfg.Gateway.Model, "workers", jc.Workers)
			}
			judge, err := llmcore.NewPropositionJudge(completer, jc)
			if err != nil {
				logger.Error("invalid Jev proposition judge config", "err", err)
				os.Exit(1)
			}
			runtimeOptions.Reranker = ports.MemoryReranker(judge)
		} else {
			reranker, err := crossencoder.New(crossencoder.Options{
				BaseURL: cfg.CoreServer.Reranker.BaseURL,
				Timeout: time.Duration(cfg.CoreServer.Reranker.TimeoutSeconds) * time.Second,
			})
			if err != nil {
				logger.Error("invalid reranker config", "err", err)
				os.Exit(1)
			}
			runtimeOptions.Reranker = ports.MemoryReranker(reranker)
			logger.Info("cross-encoder reranker enabled", "base_url", cfg.CoreServer.Reranker.BaseURL)
		}
	}
	if cfg.CoreServer.VectorEnabled {
		runtimeOptions.Vector = coreruntime.VectorOptions{
			Provider: cfg.Embedding.Provider,
			BaseURL:  cfg.Embedding.BaseURL,
			Model:    cfg.Embedding.Model,
			Timeout:  60 * time.Second,
		}
		logger.Info("vector retrieval route enabled", "provider", cfg.Embedding.Provider, "model", cfg.Embedding.Model)
	}
	if cfg.CoreServer.IntentWeighting {
		runtimeOptions.IntentWeighting = true
		logger.Info("intent-weighted RRF enabled")
	}
	if cfg.BackgroundWorker.Enabled {
		bw := cfg.BackgroundWorker
		runtimeOptions.BackgroundWorker = coreruntime.BackgroundWorkerOptions{
			Enabled: true, Interval: bw.Interval, BatchSize: bw.BatchSize,
			Tasks: bworker.TaskConfig{
				Dedup: bw.Tasks.Dedup, Conflict: bw.Tasks.Conflict, Consolidation: bw.Tasks.Consolidation,
				Lifecycle: bw.Tasks.Lifecycle, Index: bw.Tasks.Index, Expire: bw.Tasks.Expire, Decay: bw.Tasks.Decay,
			},
			DecayHalfLifeDays: bw.Decay.HalfLifeDays, DecayFloor: bw.Decay.Floor, DecayGraceDays: bw.Decay.GraceDays,
		}
		if bw.Tasks.Consolidation {
			runtimeOptions.BackgroundWorker.Consolidation = &coreruntime.ConsolidationWorkerConfig{
				LLMBaseURL: cfg.Gateway.BaseURL, LLMModel: cfg.Gateway.Model, LLMToken: cfg.Gateway.Token,
				MaxTokens: 512, MatchLimit: bw.Consolidation.MatchLimit,
				MinConfidence: bw.Consolidation.MinConfidence, RequireApproval: bw.Consolidation.RequireApproval,
			}
			logger.Info("consolidation task enabled", "model", cfg.Gateway.Model)
		}
		logger.Info("background worker enabled", "interval", bw.Interval.String())
	}
	// OpenHTTP validates credentials before opening storage or binding a socket.
	handler, closeRuntime, err := coreruntime.OpenHTTPWithOptions(context.Background(), cfg.CoreServer.DBPath, cfg.CoreServer.CredentialRegistryPath, logger, runtimeOptions)
	if err != nil {
		logger.Error("open authenticated Core HTTP runtime", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := closeRuntime(); err != nil {
			logger.Error("close Core runtime", "err", err)
		}
	}()
	server := &http.Server{
		Addr:              cfg.CoreServer.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("Core HTTP listening", "addr", cfg.CoreServer.Addr, "config", usedPath)
		errCh <- server.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-stop:
		logger.Info("shutting down Core HTTP runtime", "signal", sig.String())
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("Core HTTP server", "err", err)
			os.Exit(1)
		}
		return
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown Core HTTP server", "err", err)
		_ = server.Close()
	}
}
