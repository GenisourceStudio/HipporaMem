package keyring

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileStoreSetGetDelete(t *testing.T) {
	ctx := context.Background()
	fs := &FileStore{Path: filepath.Join(t.TempDir(), "b.json")}
	if _, err := fs.Get(ctx, "svc", "acct"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty get: %v", err)
	}
	if err := fs.Set(ctx, "svc", "acct", []byte("secret-token")); err != nil {
		t.Fatal(err)
	}
	got, err := fs.Get(ctx, "svc", "acct")
	if err != nil || string(got) != "secret-token" {
		t.Fatalf("get = %q err=%v", got, err)
	}
	if err := fs.Delete(ctx, "svc", "acct"); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Get(ctx, "svc", "acct"); !errors.Is(err, ErrNotFound) {
		t.Fatal("delete did not remove entry")
	}
	info, _ := os.Stat(fs.Path)
	if info != nil && info.Mode().Perm() != 0o600 {
		t.Fatalf("file perms = %v", info.Mode())
	}
}

func TestMacOSKeychainUsesSecurityCLI(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	script := filepath.Join(dir, "fake-security")
	body := `#!/bin/sh
echo "$@" >> ` + log + `
if [ "$1" = "find-generic-password" ]; then printf 'the-secret\n'; exit 0; fi
exit 0
`
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	k := &MacOSKeychain{Service: "HipporaMem", SecurityPath: script}
	got, err := k.Get(context.Background(), "", "acct-1")
	if err != nil || string(got) != "the-secret" {
		t.Fatalf("get = %q err=%v", got, err)
	}
	if err := k.Set(context.Background(), "", "acct-1", []byte("new-secret")); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	if len(calls) == 0 {
		t.Fatal("security CLI not invoked")
	}
}
