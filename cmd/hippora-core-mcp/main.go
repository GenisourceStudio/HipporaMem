// Command hippora-core-mcp exposes the canonical Core API over MCP stdio.
// It shares the Core database and credential registry with hippora-core.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"hippora/internal/config"
	"hippora/internal/coreruntime"
	"hippora/internal/httpapi"
	"hippora/internal/mcp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runContext(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run preserves the context-free entrypoint used by startup and transport tests.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return runContext(context.Background(), args, stdin, stdout, stderr)
}

// runContext owns the complete runtime lifecycle while allowing OS signals to
// cancel startup and stdio serving without terminating the process mid-cleanup.
func runContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) (runErr error) {
	const credentialRegistryRefreshInterval = time.Second

	runtimeCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	flags := flag.NewFlagSet("hippora-core-mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to config file (default: HIPPORA_CONFIG or ~/.hippora/config.yaml)")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("parse arguments: %w", err)
	}

	logger := slog.New(slog.NewTextHandler(stderr, nil))
	cfg, usedPath, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config", "error", err)
		return err
	}
	if err := coreruntime.ValidateHTTPConfig(cfg.CoreServer.Enabled, cfg.CoreServer.Addr, cfg.CoreServer.DBPath, cfg.CoreServer.CredentialRegistryPath); err != nil {
		err = fmt.Errorf("Core MCP requires an enabled and complete core_server configuration: %w", err)
		logger.Error("invalid Core MCP configuration", "error", err)
		return err
	}
	if err := config.ValidateCoreDatabaseIsolation(cfg.Storage.DBPath, cfg.CoreServer.DBPath); err != nil {
		err = fmt.Errorf("invalid Core MCP storage configuration: %w", err)
		logger.Error("Core MCP storage isolation check failed", "error", err)
		return err
	}
	token := os.Getenv("HIPPORA_AGENT_TOKEN")
	if token == "" {
		err := errors.New("HIPPORA_AGENT_TOKEN is required; pass credentials through the environment, never command-line arguments")
		logger.Error("missing Agent token", "error", err)
		return err
	}
	if strings.TrimSpace(token) != token || strings.ContainsAny(token, " \t\r\n") {
		err := errors.New("HIPPORA_AGENT_TOKEN must be an opaque token without whitespace")
		logger.Error("invalid Agent token format", "error", err)
		return err
	}
	authorizer, err := httpapi.NewReloadingFileAuthorizer(cfg.CoreServer.CredentialRegistryPath)
	if err != nil {
		err = fmt.Errorf("load Agent credential registry: %w", err)
		logger.Error("load Agent credential registry", "error", err)
		return err
	}
	runtime, err := coreruntime.Open(runtimeCtx, cfg.CoreServer.DBPath)
	if err != nil {
		err = fmt.Errorf("open Core runtime: %w", err)
		logger.Error("open Core runtime", "error", err)
		return err
	}
	defer func() {
		if closeErr := runtime.Close(); closeErr != nil {
			closeErr = fmt.Errorf("close Core runtime: %w", closeErr)
			if runErr == nil {
				runErr = closeErr
			} else {
				runErr = errors.Join(runErr, closeErr)
			}
		}
	}()

	go func() {
		err := authorizer.Run(runtimeCtx, credentialRegistryRefreshInterval, func(refreshErr error) {
			if refreshErr != nil {
				logger.Warn("credential registry refresh failed; MCP authentication is disabled until a valid registry is loaded", "error", refreshErr)
				return
			}
			logger.Info("credential registry refreshed; MCP authentication is available")
		})
		if err != nil {
			logger.Error("credential registry refresh loop stopped", "error", err)
		}
	}()

	logger.Info("Core MCP ready on stdio", "config", usedPath)
	server := mcp.NewCore(runtime, authorizer, token, stdin, stdout)
	if err := server.Serve(runtimeCtx); err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return nil
		}
		return fmt.Errorf("serve Core MCP: %w", err)
	}
	return nil
}
