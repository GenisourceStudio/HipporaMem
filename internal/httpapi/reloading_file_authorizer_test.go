package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hippora/internal/core/domain"
)

func reloadingCredentialFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	scope := []domain.Scope{{Type: domain.ScopePersonal}}
	token, err := ProvisionCredential(path, "agent-one", scope, scope)
	if err != nil {
		t.Fatal(err)
	}
	return path, token
}

func authorizeReloadingToken(t *testing.T, authorizer Authorizer, token string) error {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	_, err := authorizer.Authorize(context.Background(), request)
	return err
}

func TestReloadingFileAuthorizerAppliesRotationAndRevocation(t *testing.T) {
	path, oldToken := reloadingCredentialFixture(t)
	authorizer, err := NewReloadingFileAuthorizer(path)
	if err != nil {
		t.Fatalf("create reloading authorizer: %v", err)
	}
	if err := authorizeReloadingToken(t, authorizer, oldToken); err != nil {
		t.Fatalf("original token rejected before rotation: %v", err)
	}

	scope := []domain.Scope{{Type: domain.ScopePersonal}}
	otherToken, err := ProvisionCredential(path, "agent-two", scope, nil)
	if err != nil {
		t.Fatalf("provision other Agent: %v", err)
	}
	newToken, err := RotateCredential(path, "agent-one")
	if err != nil {
		t.Fatalf("rotate Agent: %v", err)
	}
	if err := authorizer.Refresh(); err != nil {
		t.Fatalf("refresh after rotation: %v", err)
	}
	if err := authorizeReloadingToken(t, authorizer, oldToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("rotated-away token error = %v, want unauthenticated", err)
	}
	if err := authorizeReloadingToken(t, authorizer, newToken); err != nil {
		t.Fatalf("rotated token rejected after refresh: %v", err)
	}
	if err := authorizeReloadingToken(t, authorizer, otherToken); err != nil {
		t.Fatalf("unaffected Agent token rejected after rotation: %v", err)
	}

	if err := RevokeCredential(path, "agent-one"); err != nil {
		t.Fatalf("revoke Agent: %v", err)
	}
	if err := authorizer.Refresh(); err != nil {
		t.Fatalf("refresh after revocation: %v", err)
	}
	if err := authorizeReloadingToken(t, authorizer, newToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked token error = %v, want unauthenticated", err)
	}
	if err := authorizeReloadingToken(t, authorizer, otherToken); err != nil {
		t.Fatalf("unrevoked Agent token rejected: %v", err)
	}
}

func TestReloadingFileAuthorizerFailsClosedAndRecovers(t *testing.T) {
	path, token := reloadingCredentialFixture(t)
	authorizer, err := NewReloadingFileAuthorizer(path)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("{invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := authorizer.Refresh(); err == nil {
		t.Fatal("expected invalid registry refresh error")
	}
	if err := authorizeReloadingToken(t, authorizer, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("token remained accepted after invalid registry: %v", err)
	}

	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := authorizer.Refresh(); err != nil {
		t.Fatalf("refresh after registry recovery: %v", err)
	}
	if err := authorizeReloadingToken(t, authorizer, token); err != nil {
		t.Fatalf("valid token rejected after registry recovery: %v", err)
	}
}

func TestReloadingFileAuthorizerRunRefreshesUntilContextCancellation(t *testing.T) {
	path, token := reloadingCredentialFixture(t)
	authorizer, err := NewReloadingFileAuthorizer(path)
	if err != nil {
		t.Fatal(err)
	}

	scope := []domain.Scope{{Type: domain.ScopePersonal}}
	otherToken, err := ProvisionCredential(path, "agent-two", scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	states := make(chan error, 2)
	runDone := make(chan error, 1)
	go func() {
		runDone <- authorizer.Run(ctx, 10*time.Millisecond, func(err error) {
			states <- err
		})
	}()

	if err := RevokeCredential(path, "agent-one"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := authorizeReloadingToken(t, authorizer, token)
		if errors.Is(err, ErrUnauthenticated) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("periodic refresh did not revoke the old token")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := authorizeReloadingToken(t, authorizer, otherToken); err != nil {
		t.Fatalf("other Agent token rejected after periodic refresh: %v", err)
	}

	cancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("Run returned error after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after context cancellation")
	}
}

func TestReloadingFileAuthorizerCoalescesErrorsAndReportsRecovery(t *testing.T) {
	path, _ := reloadingCredentialFixture(t)
	authorizer, err := NewReloadingFileAuthorizer(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	states := make(chan error, 4)
	done := make(chan error, 1)
	go func() {
		done <- authorizer.Run(ctx, 10*time.Millisecond, func(err error) {
			states <- err
		})
	}()

	select {
	case err := <-states:
		if err == nil {
			t.Fatal("first state transition should report a registry error")
		}
	case <-time.After(time.Second):
		t.Fatal("refresh failure was not reported")
	}

	// Repeated failures are coalesced; the callback must not be invoked every tick.
	select {
	case err := <-states:
		t.Fatalf("unexpected repeated refresh callback: %v", err)
	case <-time.After(60 * time.Millisecond):
	}

	scope := []domain.Scope{{Type: domain.ScopePersonal}}
	if _, err := ProvisionCredential(filepath.Join(filepath.Dir(path), "recovered.json"), "recovery-agent", scope, nil); err != nil {
		t.Fatal(err)
	}
	// Restore the original registry by adding a valid credential via a private
	// replacement file and atomic rename.
	recoveredPath := filepath.Join(filepath.Dir(path), "recovered.json")
	recovered, err := os.ReadFile(recoveredPath)
	if err != nil {
		t.Fatal(err)
	}
	// Publish the recovered registry atomically. Writing directly to path
	// truncates the file before writing and lets the refresh ticker observe a
	// transient empty file (EOF), which is not a valid recovery operation.
	replacementFile, err := os.CreateTemp(filepath.Dir(path), ".agents-recovery-*")
	if err != nil {
		t.Fatal(err)
	}
	replacementName := replacementFile.Name()
	defer os.Remove(replacementName)
	if _, err := replacementFile.Write(recovered); err != nil {
		replacementFile.Close()
		t.Fatal(err)
	}
	if err := replacementFile.Chmod(0600); err != nil {
		replacementFile.Close()
		t.Fatal(err)
	}
	if err := replacementFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacementName, path); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-states:
		if err != nil {
			t.Fatalf("recovery callback returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("registry recovery was not reported")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestReloadingFileAuthorizerRejectsInvalidRefreshInterval(t *testing.T) {
	path, _ := reloadingCredentialFixture(t)
	authorizer, err := NewReloadingFileAuthorizer(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.Run(context.Background(), 0, nil); err == nil || !strings.Contains(err.Error(), "positive") {
		t.Fatalf("Run error = %v, want positive interval validation", err)
	}
}
