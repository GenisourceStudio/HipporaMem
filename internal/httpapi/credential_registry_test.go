package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"hippora/internal/core/domain"
)

func TestProvisionRotateAndRevokeCredential(t *testing.T) {
	// Use a dedicated private directory: the registry writer correctly rejects
	// parent directories that grant group/other access, regardless of the
	// permissions of the temporary test root.
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	read := []domain.Scope{{Type: domain.ScopePersonal}}
	write := []domain.Scope{{Type: domain.ScopePersonal}}

	first, err := ProvisionCredential(path, "agent-one", read, write)
	if err != nil { t.Fatalf("provision: %v", err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0o600 { t.Fatalf("registry mode=%o, want 600", info.Mode().Perm()) }
	authorizer, err := LoadFileAuthorizer(path)
	if err != nil { t.Fatalf("load provisioned registry: %v", err) }
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Authorization", "Bearer "+first)
	if _, err := authorizer.Authorize(request.Context(), request); err != nil { t.Fatalf("first token rejected: %v", err) }

	if _, err := ProvisionCredential(path, "agent-one", read, nil); err == nil { t.Fatal("duplicate subject must be rejected") }
	secondAgentToken, err := ProvisionCredential(path, "agent-two", read, nil)
	if err != nil { t.Fatalf("provision second agent: %v", err) }
	second, err := RotateCredential(path, "agent-one")
	if err != nil { t.Fatalf("rotate: %v", err) }
	authorizer, err = LoadFileAuthorizer(path)
	if err != nil { t.Fatalf("load rotated registry: %v", err) }
	request.Header.Set("Authorization", "Bearer "+first)
	if _, err := authorizer.Authorize(request.Context(), request); err == nil { t.Fatal("old token remained valid after rotation") }
	request.Header.Set("Authorization", "Bearer "+second)
	if _, err := authorizer.Authorize(request.Context(), request); err != nil { t.Fatalf("rotated token rejected: %v", err) }

	if err := RevokeCredential(path, "missing"); err == nil { t.Fatal("revoking unknown subject should fail") }
	if err := RevokeCredential(path, "agent-one"); err != nil { t.Fatalf("revoke first agent: %v", err) }
	authorizer, err = LoadFileAuthorizer(path)
	if err != nil { t.Fatalf("load registry after revoke: %v", err) }
	request.Header.Set("Authorization", "Bearer "+secondAgentToken)
	if _, err := authorizer.Authorize(request.Context(), request); err != nil { t.Fatalf("unrevoked Agent token rejected: %v", err) }
	request.Header.Set("Authorization", "Bearer "+second)
	if _, err := authorizer.Authorize(request.Context(), request); err == nil { t.Fatal("revoked token remained valid") }
}

func TestProvisionCredentialRejectsInsecureDirectoryAndSymlink(t *testing.T) {
	root := t.TempDir()
	insecure := filepath.Join(root, "insecure")
	if err := os.Mkdir(insecure, 0o755); err != nil { t.Fatal(err) }
	if _, err := ProvisionCredential(filepath.Join(insecure, "agents.json"), "agent", []domain.Scope{{Type: domain.ScopePersonal}}, nil); err == nil {
		t.Fatal("expected insecure parent directory to be rejected")
	}

	dir := filepath.Join(root, "secure")
	if err := os.Mkdir(dir, 0o700); err != nil { t.Fatal(err) }
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil { t.Fatal(err) }
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(target, link); err != nil { t.Fatal(err) }
	if _, err := ProvisionCredential(link, "agent", []domain.Scope{{Type: domain.ScopePersonal}}, nil); err == nil {
		t.Fatal("expected symlink registry path to be rejected")
	}
}


func TestCredentialRegistryRewriteKeepsPrivateMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	scope := []domain.Scope{{Type: domain.ScopePersonal}}
	first, err := ProvisionCredential(path, "agent-one", scope, scope)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RotateCredential(path, "agent-one")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("registry mode after rotation = %o, want 600", info.Mode().Perm())
	}
	if first == second {
		t.Fatal("rotation must issue a different opaque token")
	}
	if _, err := LoadFileAuthorizer(path); err != nil {
		t.Fatalf("rotated registry is not loadable: %v", err)
	}
}
