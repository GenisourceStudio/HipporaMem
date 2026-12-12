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
)

func main() {
	configPath := flag.String("config", "", "path to config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(logger)

	cfg, usedPath, err := config.Load(*configPath)
	if err != nil { logger.Error("load config", "err", err); os.Exit(1) }
	if err := coreruntime.ValidateHTTPConfig(cfg.CoreServer.Enabled, cfg.CoreServer.Addr, cfg.CoreServer.DBPath, cfg.CoreServer.CredentialRegistryPath); err != nil {
		logger.Error("invalid Core HTTP configuration", "err", err)
		os.Exit(1)
	}
	if err := config.ValidateCoreDatabaseIsolation(cfg.Storage.DBPath, cfg.CoreServer.DBPath); err != nil {
		logger.Error("Core HTTP storage isolation check failed", "err", err)
		os.Exit(1)
	}

	// OpenHTTP validates credentials before opening storage or binding a socket.
	handler, closeRuntime, err := coreruntime.OpenHTTP(context.Background(), cfg.CoreServer.DBPath, cfg.CoreServer.CredentialRegistryPath, logger)
	if err != nil {
		logger.Error("open authenticated Core HTTP runtime", "err", err)
		os.Exit(1)
	}
	defer func() { if err := closeRuntime(); err != nil { logger.Error("close Core runtime", "err", err) } }()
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
