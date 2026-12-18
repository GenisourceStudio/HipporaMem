package httpapi

import (
	"context"
	"path/filepath"
	"testing"

	"hippora/internal/keyring"
)

func TestLoadKeyringAuthorizer(t *testing.T) {
	ctx := context.Background()
	token := "keyring-token-123"
	registry := `{"version":1,"credentials":[{"token_sha256":"` + tokenDigest(token) + `","subject":"agent:pi","readable_scopes":[{"Type":"personal","ID":""}],"writable_scopes":[]}]}`
	fs := &keyring.FileStore{Path: filepath.Join(t.TempDir(), "kr.dat")}
	if err := fs.Set(ctx, keyring.ServiceName, "credential-registry", []byte(registry)); err != nil {
		t.Fatal(err)
	}
	az, err := LoadKeyringAuthorizer(ctx, fs, "credential-registry")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKeyringAuthorizer(ctx, fs, "missing-account"); err == nil {
		t.Fatal("missing account must fail")
	}
	if az == nil || len(az.credentials) != 1 || az.credentials[0].Subject != "agent:pi" {
		t.Fatalf("authorizer = %+v", az)
	}
}
