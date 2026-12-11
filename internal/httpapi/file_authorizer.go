package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"hippora/internal/core/domain"
)

// FileAuthorizer authenticates local Agents using opaque Bearer tokens whose
// SHA-256 digests are stored in a permission-restricted JSON registry.
// The raw token is never persisted by this implementation.
type FileAuthorizer struct {
	credentials []fileCredential
}

type fileCredential struct {
	TokenSHA256    string         `json:"token_sha256"`
	Subject        string         `json:"subject"`
	ReadableScopes []domain.Scope `json:"readable_scopes"`
	WritableScopes []domain.Scope `json:"writable_scopes"`
}

type fileCredentialRegistry struct {
	Version     int              `json:"version"`
	Credentials []fileCredential `json:"credentials"`
}

// LoadFileAuthorizer rejects symlinks, non-regular files, and registries that
// are readable or writable by group/other users. Provision the file with mode
// 0600 and keep the raw Agent tokens outside the registry.
func LoadFileAuthorizer(path string) (*FileAuthorizer, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("credential registry path is required")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("stat credential registry: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("credential registry must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("credential registry permissions must not grant group or other access (expected 0600)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read credential registry: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var registry fileCredentialRegistry
	if err := decoder.Decode(&registry); err != nil {
		return nil, fmt.Errorf("decode credential registry: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil { return nil, errors.New("credential registry contains trailing JSON") }
		return nil, fmt.Errorf("decode credential registry trailing data: %w", err)
	}
	if registry.Version != 1 {
		return nil, fmt.Errorf("unsupported credential registry version %d", registry.Version)
	}
	if len(registry.Credentials) == 0 {
		return nil, errors.New("credential registry must contain at least one credential")
	}
	seen := make(map[string]struct{}, len(registry.Credentials))
	for i, credential := range registry.Credentials {
		digest, err := hex.DecodeString(credential.TokenSHA256)
		if err != nil || len(digest) != sha256.Size || strings.ToLower(credential.TokenSHA256) != credential.TokenSHA256 {
			return nil, fmt.Errorf("credential %d has invalid token_sha256", i)
		}
		if _, exists := seen[credential.TokenSHA256]; exists {
			return nil, fmt.Errorf("credential %d duplicates a token digest", i)
		}
		seen[credential.TokenSHA256] = struct{}{}
		principal := Principal{Subject: credential.Subject, ReadableScopes: credential.ReadableScopes, WritableScopes: credential.WritableScopes}
		if err := principal.Validate(); err != nil {
			return nil, fmt.Errorf("credential %d has invalid grants: %w", i, err)
		}
	}
	return &FileAuthorizer{credentials: append([]fileCredential(nil), registry.Credentials...)}, nil
}

// Authorize accepts only a single non-empty Bearer token and derives all
// identity and scope grants exclusively from the protected registry.
func (a *FileAuthorizer) Authorize(_ context.Context, request *http.Request) (Principal, error) {
	if a == nil || request == nil { return Principal{}, ErrUnauthenticated }
	fields := strings.Fields(request.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || fields[1] == "" {
		return Principal{}, ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(fields[1]))
	matched := -1
	for i := range a.credentials {
		expected, err := hex.DecodeString(a.credentials[i].TokenSHA256)
		if err != nil { return Principal{}, ErrUnauthenticated }
		if subtle.ConstantTimeCompare(digest[:], expected) == 1 { matched = i }
	}
	if matched < 0 { return Principal{}, ErrUnauthenticated }
	credential := a.credentials[matched]
	return Principal{Subject: credential.Subject, ReadableScopes: append([]domain.Scope(nil), credential.ReadableScopes...), WritableScopes: append([]domain.Scope(nil), credential.WritableScopes...)}, nil
}
