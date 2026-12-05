package app

import (
	"crypto/rand"
	"fmt"

	"hippora/internal/domain"
)

// UUID generates a random RFC 4122 version-4 UUID string as a domain.ID. It
// avoids external dependencies and matches the "globally unique, not
// DB-autoincrement" ID requirement (docs 13 §4).
func UUID() domain.ID {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failure is effectively unreachable; fall back to a
		// timestamped value so callers never get an empty ID.
		return domain.ID(fmt.Sprintf("id-%d", timeNowNano()))
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return domain.ID(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
}
