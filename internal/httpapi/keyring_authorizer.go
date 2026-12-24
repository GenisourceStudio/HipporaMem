package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"hippora/internal/keyring"
)

// LoadKeyringAuthorizer loads the credential registry JSON from an OS keyring
// (INF-011 D3) instead of a permission-restricted file. It reuses the same
// registry schema and validation as LoadFileAuthorizer; the keyring supplies
// the payload only.
func LoadKeyringAuthorizer(ctx context.Context, kr keyring.Keyring, account string) (*FileAuthorizer, error) {
	if kr == nil {
		return nil, errors.New("credential keyring is required")
	}
	if account == "" {
		return nil, errors.New("credential keyring account is required")
	}
	data, err := kr.Get(ctx, keyring.ServiceName, account)
	if err != nil {
		return nil, fmt.Errorf("load credential registry from keyring: %w", err)
	}
	registry, err := decodeCredentialRegistryJSON(data)
	if err != nil {
		return nil, err
	}
	return &FileAuthorizer{credentials: append([]fileCredential(nil), registry.Credentials...)}, nil
}

func decodeCredentialRegistryJSON(data []byte) (fileCredentialRegistry, error) {
	var registry fileCredentialRegistry
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&registry); err != nil {
		return fileCredentialRegistry{}, fmt.Errorf("decode credential registry: %w", err)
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
	return registry, nil
}
