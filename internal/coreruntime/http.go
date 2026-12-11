package coreruntime

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"hippora/internal/httpapi"
)

// OpenHTTP validates the credential registry before opening Core storage and
// returns the authenticated Core handler plus its storage cleanup function.
// The returned close function is safe to call more than once.
func OpenHTTP(ctx context.Context, databasePath, registryPath string, logger *slog.Logger) (http.Handler, func() error, error) {
	authorizer, err := httpapi.LoadFileAuthorizer(registryPath)
	if err != nil {
		return nil, nil, err
	}
	runtime, err := Open(ctx, databasePath)
	if err != nil {
		return nil, nil, err
	}
	handler := httpapi.NewCore(runtime, authorizer, logger)
	var closeOnce sync.Once
	var closeErr error
	closeRuntime := func() error {
		closeOnce.Do(func() { closeErr = runtime.Close() })
		return closeErr
	}
	return handler, closeRuntime, nil
}

// ValidateHTTPConfig provides a reusable fail-closed check for startup code.
func ValidateHTTPConfig(enabled bool, addr, databasePath, registryPath string) error {
	if !enabled {
		return errors.New("Core HTTP runtime is disabled")
	}
	if addr == "" || databasePath == "" || registryPath == "" {
		return errors.New("Core HTTP runtime requires addr, db_path, and credential_registry")
	}
	return nil
}
