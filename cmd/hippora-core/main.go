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
	"syscall"
	"time"

	"hippora/internal/config"
	"hippora/internal/coreruntime"
	"hippora/internal/httpapi"
)

func main() {
	configPath := flag.String("config", "", "path to config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, usedPath, err := config.Load(*configPath)
	if err != nil { logger.Error("load config", "err", err); os.Exit(1) }
	if !cfg.CoreServer.Enabled {
		logger.Error("Core HTTP runtime is disabled; set core_server.enabled: true explicitly")
		os.Exit(1)
	}
	if cfg.CoreServer.Addr == "" || cfg.CoreServer.DBPath == "" {
		logger.Error("Core HTTP runtime requires core_server.addr and core_server.db_path")
		os.Exit(1)
	}
	if cfg.CoreServer.CredentialRegistryPath == "" {
		logger.Error("Core HTTP runtime requires core_server.credential_registry")
		os.Exit(1)
	}

	// Validate credentials before opening storage or binding a network socket.
	authorizer, err := httpapi.LoadFileAuthorizer(cfg.CoreServer.CredentialRegistryPath)
	if err != nil { logger.Error("load Core credential registry", "err", err); os.Exit(1) }

	ctx := context.Background()
	runtime, err := coreruntime.Open(ctx, cfg.CoreServer.DBPath)
	if err != nil { logger.Error("open Core runtime", "err", err); os.Exit(1) }
	defer func() { if err := runtime.Close(); err != nil { logger.Error("close Core runtime", "err", err) } }()

	handler := httpapi.NewCore(runtime, authorizer, logger)
	server := &http.Server{
		Addr: cfg.CoreServer.Addr,
		Handler: handler,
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
