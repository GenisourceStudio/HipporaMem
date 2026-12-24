// Command hippora audit runs a read-only audit over one or all Agent session
// sources (pi, claude_code, codex, cursor). It discovers sessions and replays
// records through each adapter's Normalize step — no Core, no checkpoints, no
// LLM. Local paths/session data are never printed in errors.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"hippora/internal/agent/adapters/claudecode"
	"hippora/internal/agent/adapters/codex"
	"hippora/internal/agent/adapters/cursor"
	"hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/adapters/registry"
	"hippora/internal/agent/audit"
	"hippora/internal/agent/contract"
)

type options struct {
	agent      string
	sessionDir string
	workspace  stringList
	batchSize  int
	jsonOutput bool
}

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// buildAdapter constructs the read-only adapter for one canonical agent type.
func buildAdapter(agentType registry.AgentType, sessionDir string, maxRecords int, workspaces []string) (contract.AgentAdapter, error) {
	switch agentType {
	case registry.TypePi:
		return pi.New(pi.Options{SessionDir: sessionDir, MaxRecords: maxRecords, WorkspacePaths: workspaces})
	case registry.TypeClaudeCode:
		return claudecode.New(claudecode.Options{SessionDir: sessionDir, MaxRecords: maxRecords, WorkspacePaths: workspaces})
	case registry.TypeCodex:
		return codex.New(codex.Options{SessionDir: sessionDir, MaxRecords: maxRecords, WorkspacePaths: workspaces})
	case registry.TypeCursor:
		return cursor.New(cursor.Options{SessionDir: sessionDir, MaxRecords: maxRecords, WorkspacePaths: workspaces})
	default:
		return nil, fmt.Errorf("unsupported agent type %q", agentType)
	}
}

var allAgents = []registry.AgentType{registry.TypePi, registry.TypeClaudeCode, registry.TypeCodex, registry.TypeCursor}

func main() {
	var opts options
	flag.StringVar(&opts.agent, "agent", "all", "agent type: pi | claude_code | codex | cursor | all (default all)")
	flag.StringVar(&opts.sessionDir, "session-dir", "", "override session directory (single agent only; empty uses the adapter default)")
	flag.Var(&opts.workspace, "workspace", "exact workspace allowlist (repeatable; applies to all agents)")
	flag.IntVar(&opts.batchSize, "batch-size", 128, "maximum records per read batch")
	flag.BoolVar(&opts.jsonOutput, "json", false, "emit machine-readable JSON report")
	flag.Parse()

	agentArg := strings.TrimSpace(opts.agent)
	var selected []registry.AgentType
	if agentArg == "all" {
		if strings.TrimSpace(opts.sessionDir) != "" {
			fmt.Fprintln(os.Stderr, "audit: -session-dir is only valid with a single -agent")
			os.Exit(2)
		}
		selected = allAgents
	} else {
		t := registry.AgentType(agentArg)
		for _, known := range allAgents {
			if t == known {
				selected = []registry.AgentType{t}
				break
			}
		}
		if len(selected) == 0 {
			fmt.Fprintf(os.Stderr, "audit: unknown agent %q (want pi|claude_code|codex|cursor|all)\n", agentArg)
			os.Exit(2)
		}
	}
	if opts.batchSize <= 0 {
		fmt.Fprintln(os.Stderr, "audit: batch-size must be positive")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	reports := make([]audit.Report, 0, len(selected))
	failed := 0
	for _, agentType := range selected {
		adapter, err := buildAdapter(agentType, opts.sessionDir, opts.batchSize, opts.workspace)
		if err != nil {
			failed++
			reports = append(reports, audit.Report{Agent: string(agentType), EventTypes: map[string]int{}})
			fmt.Fprintf(os.Stderr, "audit: %s adapter unavailable\n", agentType)
			continue
		}
		report, err := audit.Audit(ctx, adapter)
		if err != nil {
			failed++
			// Suppress details: adapter errors may contain local paths/session data.
			reports = append(reports, audit.Report{Agent: string(agentType), EventTypes: map[string]int{}})
			fmt.Fprintf(os.Stderr, "audit: %s session audit failed (details suppressed)\n", agentType)
			continue
		}
		reports = append(reports, report)
	}

	if opts.jsonOutput {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(reports); err != nil {
			fmt.Fprintln(os.Stderr, "audit: encode report:", err)
			os.Exit(1)
		}
	} else {
		for _, r := range reports {
			fmt.Printf("[%s] sessions=%d records=%d events=%d\n", r.Agent, r.SessionsDiscovered, r.RecordsRead, r.EventsNormalized)
			for _, name := range r.SortedEventTypes() {
				fmt.Printf("  %s: %d\n", name, r.EventTypes[name])
			}
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}
