package main

import (
	"context"
	"testing"
)

func TestNoDBFails(t *testing.T) {
	// run() is not factored; just ensure package builds. Actual deletion tests
	// live in sqlitevector.
	_ = context.Background()
}
