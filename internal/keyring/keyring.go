// Package keyring implements the INF-011 D3 credential keyring port.
//
// A Keyring stores opaque credential blobs (for example the opaque Bearer
// token registry) outside of the agent-visible filesystem, under a
// service/account name pair. The macOS implementation shells out to the
// built-in `security` CLI (login keychain). A FileStore with 0600 permissions
// remains the portable fallback for platforms without an OS keychain.
package keyring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNotFound is returned by Get when the entry does not exist.
var ErrNotFound = errors.New("keyring entry not found")

// Keyring stores opaque credential material by (service, account).
type Keyring interface {
	Get(ctx context.Context, service, account string) ([]byte, error)
	Set(ctx context.Context, service, account string, secret []byte) error
	Delete(ctx context.Context, service, account string) error
}

// ServiceName is the default keychain service for HipporaMem credentials.
const ServiceName = "HipporaMem"

// FileStore is a 0600 file-backed fallback (portable). It is not a substitute
// for an OS keychain, but it is the INF-011 baseline credential storage.
type FileStore struct{ Path string }

func (f *FileStore) load() (map[string]string, error) {
	out := map[string]string{}
	data, err := os.ReadFile(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, l := range lines {
		if l == "" {
			continue
		}
		parts := strings.SplitN(l, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		out[parts[0]] = parts[1]
	}
	return out, nil
}

func (f *FileStore) save(m map[string]string) error {
	var sb strings.Builder
	for k, v := range m {
		sb.WriteString(k + "\x00" + v + "\n")
	}
	if dir := filepath.Dir(f.Path); dir != "." && dir != "" {
		_ = os.MkdirAll(dir, 0o700)
	}
	return os.WriteFile(f.Path, []byte(sb.String()), 0o600)
}

func entryKey(service, account string) string { return service + "/" + account }

func (f *FileStore) Get(_ context.Context, service, account string) ([]byte, error) {
	m, err := f.load()
	if err != nil {
		return nil, err
	}
	if v, ok := m[entryKey(service, account)]; ok {
		return []byte(v), nil
	}
	return nil, ErrNotFound
}

func (f *FileStore) Set(_ context.Context, service, account string, secret []byte) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	m[entryKey(service, account)] = string(secret)
	return f.save(m)
}

func (f *FileStore) Delete(_ context.Context, service, account string) error {
	m, err := f.load()
	if err != nil {
		return err
	}
	delete(m, entryKey(service, account))
	return f.save(m)
}

// MacOSKeychain uses the macOS `security` CLI (login keychain).
type MacOSKeychain struct {
	Service      string
	SecurityPath string
}

func NewMacOSKeychain(service string) *MacOSKeychain {
	if service == "" {
		service = ServiceName
	}
	return &MacOSKeychain{Service: service, SecurityPath: ""}
}

func (k *MacOSKeychain) security() string {
	if k.SecurityPath != "" {
		return k.SecurityPath
	}
	return "/usr/bin/security"
}

// Available reports whether this keychain backend can run on this OS.
func (k *MacOSKeychain) Available() bool { return runtime.GOOS == "darwin" }

func (k *MacOSKeychain) Get(ctx context.Context, service, account string) ([]byte, error) {
	if service == "" {
		service = k.Service
	}
	cmd := exec.CommandContext(ctx, k.security(), "find-generic-password", "-s", service, "-a", account, "-w")
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrNotFound
	}
	return []byte(strings.TrimSuffix(string(out), "\n")), nil
}

func (k *MacOSKeychain) Set(ctx context.Context, service, account string, secret []byte) error {
	if service == "" {
		service = k.Service
	}
	cmd := exec.CommandContext(ctx, k.security(), "add-generic-password", "-U", "-s", service, "-a", account, "-w", string(secret))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain add: %w: %s", err, out)
	}
	return nil
}

func (k *MacOSKeychain) Delete(ctx context.Context, service, account string) error {
	if service == "" {
		service = k.Service
	}
	cmd := exec.CommandContext(ctx, k.security(), "delete-generic-password", "-s", service, "-a", account)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain delete: %w: %s", err, out)
	}
	return nil
}

// Open returns the best available keyring for the host: macOS keychain when
// available, otherwise the file fallback at fallbackPath (or a user-scoped
// path if fallbackPath is empty).
func Open(fallbackPath string) Keyring {
	if runtime.GOOS == "darwin" {
		return NewMacOSKeychain(ServiceName)
	}
	if fallbackPath == "" {
		home, _ := os.UserHomeDir()
		fallbackPath = filepath.Join(home, ".hippora", "keyring.dat")
	}
	return &FileStore{Path: fallbackPath}
}
