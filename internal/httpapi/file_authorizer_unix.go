//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package httpapi

import (
	"fmt"
	"os"
	"syscall"
)

// openCredentialRegistryFile prevents following a symlink in the registry
// path's final component. Parent-directory permissions are checked by the
// caller before this function is used.
func openCredentialRegistryFile(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("wrap credential registry file descriptor")
	}
	return file, nil
}
