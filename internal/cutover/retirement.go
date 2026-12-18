package cutover

import (
	"fmt"
	"strings"
)

// RetirementGate is the RUN-003 decision gate. Core capability parity is a
// necessary but NOT sufficient condition: legacy retirement also requires
// explicit client migration and an approved Breaking Change.
type RetirementGate struct {
	CapabilityParity       bool     `json:"capability_parity"`
	ClientMigration        bool     `json:"client_migration"`
	BreakingChangeApproved bool     `json:"breaking_change_approved"`
	LegacyEntrypoints      []string `json:"legacy_entrypoints"`
}

// Ready reports whether all RUN-003 preconditions are satisfied.
func (g RetirementGate) Ready() bool {
	return g.CapabilityParity && g.ClientMigration && g.BreakingChangeApproved
}

// Missing returns a human-readable list of unmet gates.
func (g RetirementGate) Missing() []string {
	var out []string
	if !g.CapabilityParity {
		out = append(out, "Core capability parity (RUN-001/002)")
	}
	if !g.ClientMigration {
		out = append(out, "client migration from v1 HTTP/MCP to v2 Core endpoints/tools")
	}
	if !g.BreakingChangeApproved {
		out = append(out, "explicit Breaking Change approval")
	}
	if len(out) == 0 && len(g.LegacyEntrypoints) > 0 {
		out = append(out, fmt.Sprintf("%d legacy entrypoint(s) still present: %s", len(g.LegacyEntrypoints), strings.Join(g.LegacyEntrypoints, ", ")))
	}
	return out
}

// Current computes the repository's present RUN-003 status from the static
// inventory plus the recorded human decisions (BreakingChanges) and the
// client migration helper (migration.go). Everything is derived from files
// that a reviewer can inspect; no runtime state is consulted.
func Current() RetirementGate {
	return RetirementGate{
		CapabilityParity:       len(Gaps()) == 0,
		ClientMigration:        len(HTTPMigration) > 0 && len(HTTPMigration) == len(HTTPRoutes),
		BreakingChangeApproved: len(BreakingChanges) > 0,
		LegacyEntrypoints:      []string{"cmd/hippora", "cmd/hippora-mcp"},
	}
}
