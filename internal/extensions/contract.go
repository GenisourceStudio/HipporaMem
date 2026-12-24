// Package extensions defines the minimal Extension Contract and a static
// registry (EXT-001/002). Extensions must be explicitly registered Go packages
// with a declared capability set, dependencies and lifecycle; dynamic Go
// plugin loading is intentionally out of scope.
package extensions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Capability is a stable string identifier for a Core or Extension capability
// an extension declares it requires.
type Capability string

const (
	CapabilityCoreMemoryRead  Capability = "core.memory.read"
	CapabilityCoreMemoryWrite Capability = "core.memory.write"
	CapabilityCoreRecall      Capability = "core.recall"
	CapabilityCoreTrace       Capability = "core.trace"
	CapabilityEvidence        Capability = "extension.evidence"
	CapabilityVersioning      Capability = "extension.versioning"
	CapabilityNotes           Capability = "extension.notes"
)

// Lifecycle is the explicit start/stop contract. Core calls Initialize once
// before Start; Stop is called on shutdown and must be idempotent.
type Lifecycle interface {
	Initialize(context.Context) error
	Start(context.Context) error
	Stop(context.Context) error
}

// Contract is the declaration an extension registers. It must be immutable by
// convention; the registry copies it at registration.
type Contract struct {
	ID           string       `json:"id"`
	Version      string       `json:"version"`
	Capabilities []Capability `json:"capabilities"`
	Requires     []string     `json:"requires,omitempty"` // extension IDs that must be enabled first
	Lifecycle    Lifecycle    `json:"-"`
}

func (c Contract) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("extension id is required")
	}
	if strings.TrimSpace(c.Version) == "" {
		return errors.New("extension version is required")
	}
	seen := map[Capability]bool{}
	for _, cap := range c.Capabilities {
		if strings.TrimSpace(string(cap)) == "" {
			return errors.New("blank capability")
		}
		if seen[cap] {
			return fmt.Errorf("duplicate capability %q", cap)
		}
		seen[cap] = true
	}
	seenDep := map[string]bool{}
	for _, dep := range c.Requires {
		if strings.TrimSpace(dep) == "" {
			return errors.New("blank dependency")
		}
		if seenDep[dep] {
			return fmt.Errorf("duplicate dependency %q", dep)
		}
		seenDep[dep] = true
	}
	if c.Lifecycle == nil {
		return errors.New("extension lifecycle is required")
	}
	return nil
}

// SortedCapabilities returns capabilities in stable order for reports.
func (c Contract) SortedCapabilities() []Capability {
	out := append([]Capability(nil), c.Capabilities...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
