//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package httpapi

import (
	"fmt"
	"os"
)

// openCredentialRegistryFile uses descriptor metadata plus a second path
// identity check on platforms without a portable O_NOFOLLOW flag.
func openCredentialRegistryFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, fmt.Errorf("credential registry must be a regular non-symlink file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, statErr := file.Stat()
	after, pathErr := os.Lstat(path)
	if statErr != nil || pathErr != nil || after.Mode()&os.ModeSymlink != 0 ||
		!os.SameFile(before, opened) || !os.SameFile(opened, after) {
		_ = file.Close()
		if statErr != nil {
			return nil, statErr
		}
		if pathErr != nil {
			return nil, pathErr
		}
		return nil, fmt.Errorf("credential registry path changed while opening")
	}
	return file, nil
}
