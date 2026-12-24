package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hippora/internal/core/domain"
)

func writeCredentialRegistry(t *testing.T, mode os.FileMode, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil { t.Fatal(err) }
	path := filepath.Join(dir, "agents.json")
	if err := os.WriteFile(path, []byte(content), mode); err != nil { t.Fatal(err) }
	if err := os.Chmod(path, mode); err != nil { t.Fatal(err) }
	return path
}

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func TestFileAuthorizerResolvesIdentityAndExactGrants(t *testing.T) {
	const token = "agent-secret-token"
	registry := `{"version":1,"credentials":[{"token_sha256":"`+tokenDigest(token)+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""},{"Type":"project","ID":"alpha"}],"writable_scopes":[{"Type":"project","ID":"alpha"}]}]}`
	authorizer, err := LoadFileAuthorizer(writeCredentialRegistry(t, 0600, registry))
	if err != nil { t.Fatalf("LoadFileAuthorizer: %v", err) }
	request := httptest.NewRequest(http.MethodGet, "/api/v2/recall", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	principal, err := authorizer.Authorize(context.Background(), request)
	if err != nil { t.Fatalf("Authorize: %v", err) }
	if principal.Subject != "agent:pi" { t.Fatalf("subject = %q", principal.Subject) }
	if !principal.CanRead(domain.Scope{Type: domain.ScopeProject, ID: "alpha"}) { t.Fatal("expected exact read grant") }
	if principal.CanRead(domain.Scope{Type: domain.ScopeProject, ID: "beta"}) { t.Fatal("unexpected inherited project grant") }
	if principal.CanWrite(domain.Scope{Type: domain.ScopePersonal}) { t.Fatal("unexpected personal write grant") }
}

func TestFileAuthorizerRejectsMissingUnknownAndMalformedBearer(t *testing.T) {
	const token = "agent-secret-token"
	registry := `{"version":1,"credentials":[{"token_sha256":"`+tokenDigest(token)+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`
	authorizer, err := LoadFileAuthorizer(writeCredentialRegistry(t, 0600, registry))
	if err != nil { t.Fatal(err) }
	for _, header := range []string{"", "Basic "+token, "Bearer", "Bearer unknown", "Bearer "+token+" extra"} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Authorization", header)
		if _, err := authorizer.Authorize(context.Background(), request); err != ErrUnauthenticated {
			t.Errorf("header %q: error = %v, want ErrUnauthenticated", header, err)
		}
	}
}

func TestLoadFileAuthorizerRequiresPrivateRegularFile(t *testing.T) {
	const token = "agent-secret-token"
	registry := `{"version":1,"credentials":[{"token_sha256":"`+tokenDigest(token)+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`
	path := writeCredentialRegistry(t, 0644, registry)
	if _, err := LoadFileAuthorizer(path); err == nil { t.Fatal("expected insecure permissions to be rejected") }
	link := filepath.Join(t.TempDir(), "link.json")
	if err := os.Symlink(path, link); err != nil { t.Fatal(err) }
	if _, err := LoadFileAuthorizer(link); err == nil { t.Fatal("expected symlink to be rejected") }
}

func TestLoadFileAuthorizerRejectsInvalidRegistry(t *testing.T) {
	cases := []string{
		`{"version":2,"credentials":[]}`,
		`{"version":1,"credentials":[]}`,
		`{"version":1,"credentials":[{"token_sha256":"bad","subject":"agent","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`,
		`{"version":1,"credentials":[{"token_sha256":"`+tokenDigest("same")+ `","subject":"agent","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]},{"token_sha256":"`+tokenDigest("same")+ `","subject":"agent2","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`,
		`{"version":1,"credentials":[{"token_sha256":"`+tokenDigest("bad-grant")+ `","subject":"agent","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[{"Type":"project","ID":"x"}]}]}`,
	}
	for i, content := range cases {
		if _, err := LoadFileAuthorizer(writeCredentialRegistry(t, 0600, content)); err == nil { t.Errorf("case %d: expected invalid registry rejection", i) }
	}
}


func TestLoadFileAuthorizerRejectsInsecureParentDirectory(t *testing.T) {
	const token = "agent-secret-token"
	registry := `{"version":1,"credentials":[{"token_sha256":"`+tokenDigest(token)+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`
	parent := filepath.Join(t.TempDir(), "public")
	if err := os.Mkdir(parent, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "agents.json")
	if err := os.WriteFile(path, []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFileAuthorizer(path); err == nil {
		t.Fatal("expected insecure parent directory to be rejected")
	}
}

func TestLoadFileAuthorizerRejectsSymlinkedParentDirectory(t *testing.T) {
	const token = "agent-secret-token"
	registry := `{"version":1,"credentials":[{"token_sha256":"`+tokenDigest(token)+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`
	root := t.TempDir()
	realDir := filepath.Join(root, "private")
	if err := os.Mkdir(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "agents.json"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(root, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	if _, err := LoadFileAuthorizer(filepath.Join(linkDir, "agents.json")); err == nil {
		t.Fatal("expected symlinked parent directory to be rejected")
	}
}

func TestLoadFileAuthorizerRejectsOversizedRegistry(t *testing.T) {
	path := writeCredentialRegistry(t, 0600, strings.Repeat(" ", maxCredentialRegistryBytes+1))
	if _, err := LoadFileAuthorizer(path); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want oversized registry rejection", err)
	}
}

func TestLoadFileAuthorizerRejectsDuplicateSubjects(t *testing.T) {
	const token = "agent-secret-token"
	digest := tokenDigest(token)
	registry := `{"version":1,"credentials":[
		{"token_sha256":"`+digest+`","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]},
		{"token_sha256":"`+tokenDigest("other-token")+ `","subject":"agent:pi","readable_scopes":[{"Type":"project","ID":"alpha"}],"writable_scopes":[]}
	]}`
	if _, err := LoadFileAuthorizer(writeCredentialRegistry(t, 0600, registry)); err == nil || !strings.Contains(err.Error(), "duplicates a subject") {
		t.Fatalf("error = %v, want duplicate subject rejection", err)
	}
}
