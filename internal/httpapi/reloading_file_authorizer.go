package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"
)

// ReloadingFileAuthorizer atomically swaps validated Credential Registry
// snapshots. A failed refresh clears the active snapshot so authentication
// fails closed until a later refresh succeeds.
type ReloadingFileAuthorizer struct {
	path    string
	current atomic.Pointer[FileAuthorizer]
}

// NewReloadingFileAuthorizer validates and installs the initial registry
// snapshot. The caller should start Run with the runtime's lifecycle context.
func NewReloadingFileAuthorizer(path string) (*ReloadingFileAuthorizer, error) {
	authorizer := &ReloadingFileAuthorizer{path: path}
	if err := authorizer.Refresh(); err != nil {
		return nil, err
	}
	return authorizer, nil
}

// Refresh synchronously loads and atomically publishes the latest registry.
// Any load or validation error removes the previous snapshot immediately.
func (a *ReloadingFileAuthorizer) Refresh() error {
	if a == nil {
		return errors.New("reloading credential authorizer is nil")
	}
	next, err := LoadFileAuthorizer(a.path)
	if err != nil {
		a.current.Store(nil)
		return err
	}
	a.current.Store(next)
	return nil
}

// Run periodically refreshes the registry until ctx is cancelled. onState is
// called when refresh health changes: with an error on transition to failed
// state, and with nil when a valid registry is loaded again. Repeated identical
// errors are coalesced to avoid log flooding.
func (a *ReloadingFileAuthorizer) Run(ctx context.Context, interval time.Duration, onState func(error)) error {
	if a == nil {
		return errors.New("reloading credential authorizer is nil")
	}
	if interval <= 0 {
		return errors.New("credential registry refresh interval must be positive")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	lastError := ""
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			err := a.Refresh()
			if err != nil {
				message := err.Error()
				if message != lastError && onState != nil {
					onState(err)
				}
				lastError = message
				continue
			}
			if lastError != "" && onState != nil {
				onState(nil)
			}
			lastError = ""
		}
	}
}

// Authorize reads one immutable snapshot. When no valid snapshot is active,
// authentication is rejected rather than falling back to stale credentials.
func (a *ReloadingFileAuthorizer) Authorize(ctx context.Context, request *http.Request) (Principal, error) {
	if a == nil {
		return Principal{}, ErrUnauthenticated
	}
	current := a.current.Load()
	if current == nil {
		return Principal{}, ErrUnauthenticated
	}
	return current.Authorize(ctx, request)
}

var _ Authorizer = (*ReloadingFileAuthorizer)(nil)
