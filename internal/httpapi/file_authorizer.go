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
	"path/filepath"
	"strings"

	"hippora/internal/core/domain"
)

const (
	maxCredentialRegistryBytes   = 1 << 20
	maxCredentialRegistryEntries = 4096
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

// LoadFileAuthorizer loads one validated registry snapshot. It requires a
// private parent directory and a private regular file, opens the file without
// following a final-component symlink where the platform supports O_NOFOLLOW,
// and bounds input size before JSON decoding.
func LoadFileAuthorizer(path string) (*FileAuthorizer, error) {
	registry, err := readCredentialRegistrySnapshot(path)
	if err != nil {
		return nil, err
	}
	return &FileAuthorizer{credentials: append([]fileCredential(nil), registry.Credentials...)}, nil
}

func readCredentialRegistrySnapshot(path string) (fileCredentialRegistry, error) {
	if strings.TrimSpace(path) == "" {
		return fileCredentialRegistry{}, errors.New("credential registry path is required")
	}
	dir := filepath.Dir(path)
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("stat credential registry directory: %w", err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
		return fileCredentialRegistry{}, errors.New("credential registry directory must be a real directory, not a symlink")
	}
	if dirInfo.Mode().Perm()&0o077 != 0 {
		return fileCredentialRegistry{}, errors.New("credential registry directory permissions must not grant group or other access (expected 0700)")
	}

	file, err := openCredentialRegistryFile(path)
	if err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("open credential registry: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("stat opened credential registry: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fileCredentialRegistry{}, errors.New("credential registry must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fileCredentialRegistry{}, errors.New("credential registry permissions must not grant group or other access (expected 0600)")
	}

	data, err := io.ReadAll(io.LimitReader(file, maxCredentialRegistryBytes+1))
	if err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("read credential registry: %w", err)
	}
	if len(data) > maxCredentialRegistryBytes {
		return fileCredentialRegistry{}, fmt.Errorf("credential registry exceeds %d bytes", maxCredentialRegistryBytes)
	}

	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var registry fileCredentialRegistry
	if err := decoder.Decode(&registry); err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("decode credential registry: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return fileCredentialRegistry{}, errors.New("credential registry contains trailing JSON")
		}
		return fileCredentialRegistry{}, fmt.Errorf("decode credential registry trailing data: %w", err)
	}
	if registry.Version != credentialRegistryVersion {
		return fileCredentialRegistry{}, fmt.Errorf("unsupported credential registry version %d", registry.Version)
	}
	if len(registry.Credentials) == 0 {
		return fileCredentialRegistry{}, errors.New("credential registry must contain at least one credential")
	}
	if len(registry.Credentials) > maxCredentialRegistryEntries {
		return fileCredentialRegistry{}, fmt.Errorf("credential registry exceeds %d entries", maxCredentialRegistryEntries)
	}

	seenDigests := make(map[string]struct{}, len(registry.Credentials))
	seenSubjects := make(map[string]struct{}, len(registry.Credentials))
	for i, credential := range registry.Credentials {
		digest, err := hex.DecodeString(credential.TokenSHA256)
		if err != nil || len(digest) != sha256.Size || strings.ToLower(credential.TokenSHA256) != credential.TokenSHA256 {
			return fileCredentialRegistry{}, fmt.Errorf("credential %d has invalid token_sha256", i)
		}
		if _, exists := seenDigests[credential.TokenSHA256]; exists {
			return fileCredentialRegistry{}, fmt.Errorf("credential %d duplicates a token digest", i)
		}
		seenDigests[credential.TokenSHA256] = struct{}{}
		if _, exists := seenSubjects[credential.Subject]; exists {
			return fileCredentialRegistry{}, fmt.Errorf("credential %d duplicates a subject", i)
		}
		seenSubjects[credential.Subject] = struct{}{}

		principal := Principal{Subject: credential.Subject, ReadableScopes: credential.ReadableScopes, WritableScopes: credential.WritableScopes}
		if err := principal.Validate(); err != nil {
			return fileCredentialRegistry{}, fmt.Errorf("credential %d has invalid grants: %w", i, err)
		}
	}
	return registry, nil
}

// Authorize accepts only a single non-empty Bearer token and derives all
// identity and scope grants exclusively from the protected registry snapshot.
func (a *FileAuthorizer) Authorize(_ context.Context, request *http.Request) (Principal, error) {
	if a == nil || request == nil {
		return Principal{}, ErrUnauthenticated
	}
	fields := strings.Fields(request.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || fields[1] == "" {
		return Principal{}, ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(fields[1]))
	matched := -1
	for i := range a.credentials {
		expected, err := hex.DecodeString(a.credentials[i].TokenSHA256)
		if err != nil {
			return Principal{}, ErrUnauthenticated
		}
		if subtle.ConstantTimeCompare(digest[:], expected) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		return Principal{}, ErrUnauthenticated
	}
	credential := a.credentials[matched]
	return Principal{
		Subject:        credential.Subject,
		ReadableScopes: append([]domain.Scope(nil), credential.ReadableScopes...),
		WritableScopes: append([]domain.Scope(nil), credential.WritableScopes...),
	}, nil
}
