package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hippora/internal/core/domain"
)

const credentialRegistryVersion = 1

// ProvisionCredential adds a credential to the registry. The returned token
// is shown to the caller once; only its SHA-256 digest is persisted.
func ProvisionCredential(path, subject string, readable, writable []domain.Scope) (string, error) {
	principal := Principal{Subject: subject, ReadableScopes: readable, WritableScopes: writable}
	if err := principal.Validate(); err != nil { return "", fmt.Errorf("invalid principal: %w", err) }
	registry := fileCredentialRegistry{Version: credentialRegistryVersion}
	replace := false
	if _, err := os.Lstat(path); err == nil {
		var readErr error
		registry, readErr = readCredentialRegistry(path)
		if readErr != nil { return "", readErr }
		replace = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect credential registry: %w", err)
	}
	for _, existing := range registry.Credentials {
		if existing.Subject == subject { return "", fmt.Errorf("credential subject %q already exists; use rotate", subject) }
	}
	token, credential, err := newFileCredential(subject, readable, writable)
	if err != nil { return "", err }
	registry.Credentials = append(registry.Credentials, credential)
	if err := writeCredentialRegistryFile(path, registry, replace); err != nil { return "", err }
	return token, nil
}

// RotateCredential replaces the credential for subject, invalidating its old
// token. Other subjects' credentials and grants are preserved.
func RotateCredential(path, subject string) (string, error) {
	registry, err := readCredentialRegistry(path)
	if err != nil { return "", err }
	found := -1
	for i, credential := range registry.Credentials {
		if credential.Subject == subject {
			if found >= 0 { return "", fmt.Errorf("multiple credentials found for subject %q", subject) }
			found = i
		}
	}
	if found < 0 { return "", fmt.Errorf("credential subject %q not found", subject) }
	old := registry.Credentials[found]
	token, credential, err := newFileCredential(subject, old.ReadableScopes, old.WritableScopes)
	if err != nil { return "", err }
	registry.Credentials[found] = credential
	if err := writeCredentialRegistryFile(path, registry, true); err != nil { return "", err }
	return token, nil
}

// RevokeCredential removes every credential belonging to subject. An empty
// registry is rejected because the runtime authorizer intentionally fails
// closed when no usable credentials exist.
func RevokeCredential(path, subject string) error {
	registry, err := readCredentialRegistry(path)
	if err != nil { return err }
	remaining := make([]fileCredential, 0, len(registry.Credentials))
	for _, credential := range registry.Credentials {
		if credential.Subject != subject { remaining = append(remaining, credential) }
	}
	if len(remaining) == len(registry.Credentials) { return fmt.Errorf("credential subject %q not found", subject) }
	if len(remaining) == 0 { return errors.New("cannot revoke the final credential; provision a replacement first") }
	registry.Credentials = remaining
	return writeCredentialRegistryFile(path, registry, true)
}

func newFileCredential(subject string, readable, writable []domain.Scope) (string, fileCredential, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil { return "", fileCredential{}, fmt.Errorf("generate credential: %w", err) }
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	return token, fileCredential{
		TokenSHA256: hex.EncodeToString(digest[:]), Subject: subject,
		ReadableScopes: append([]domain.Scope(nil), readable...),
		WritableScopes: append([]domain.Scope(nil), writable...),
	}, nil
}

func readCredentialRegistry(path string) (fileCredentialRegistry, error) {
	if _, err := LoadFileAuthorizer(path); err != nil { return fileCredentialRegistry{}, err }
	data, err := os.ReadFile(path)
	if err != nil { return fileCredentialRegistry{}, fmt.Errorf("read credential registry: %w", err) }
	var registry fileCredentialRegistry
	if err := json.Unmarshal(data, &registry); err != nil { return fileCredentialRegistry{}, fmt.Errorf("decode credential registry: %w", err) }
	return registry, nil
}

func writeCredentialRegistryFile(path string, registry fileCredentialRegistry, replace bool) error {
	if strings.TrimSpace(path) == "" { return errors.New("credential registry path is required") }
	absolute, err := filepath.Abs(path)
	if err != nil { return fmt.Errorf("resolve credential registry path: %w", err) }
	dir := filepath.Dir(absolute)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil { return fmt.Errorf("create credential directory: %w", err) }
		info, err = os.Lstat(dir)
	}
	if err != nil { return fmt.Errorf("inspect credential directory: %w", err) }
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() { return errors.New("credential directory must be a real directory, not a symlink") }
	if info.Mode().Perm()&0o077 != 0 { return errors.New("credential directory must not grant group or other access (expected 0700)") }
	if current, statErr := os.Lstat(absolute); statErr == nil {
		if !replace { return errors.New("credential registry already exists") }
		if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() { return errors.New("credential registry must be a regular non-symlink file") }
		if current.Mode().Perm()&0o077 != 0 { return errors.New("credential registry permissions must not grant group or other access") }
	} else if !errors.Is(statErr, os.ErrNotExist) { return fmt.Errorf("inspect credential registry: %w", statErr) } else if replace {
		return errors.New("credential registry disappeared before update")
	}
	data, err := json.MarshalIndent(registry, "", "  ")
	if err != nil { return fmt.Errorf("encode credential registry: %w", err) }
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".agents-*.tmp")
	if err != nil { return fmt.Errorf("create credential registry temp file: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil { tmp.Close(); return fmt.Errorf("secure credential registry temp file: %w", err) }
	if _, err := tmp.Write(data); err != nil { tmp.Close(); return fmt.Errorf("write credential registry: %w", err) }
	if err := tmp.Sync(); err != nil { tmp.Close(); return fmt.Errorf("sync credential registry: %w", err) }
	if err := tmp.Close(); err != nil { return fmt.Errorf("close credential registry: %w", err) }
	if replace {
		if err := os.Rename(tmpName, absolute); err != nil { return fmt.Errorf("replace credential registry: %w", err) }
	} else {
		if err := os.Link(tmpName, absolute); err != nil { return fmt.Errorf("install credential registry without overwrite: %w", err) }
	}
	return nil
}
