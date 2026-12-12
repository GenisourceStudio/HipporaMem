// Command hippora-pi-audit validates a local Pi Session directory without
// starting Core, creating checkpoints, or contacting an LLM.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"syscall"

	piadapter "hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/contract"
)

type report struct {
	SessionsDiscovered int            `json:"sessions_discovered"`
	RecordsRead        int            `json:"records_read"`
	EventsNormalized   int            `json:"events_normalized"`
	EventTypes         map[string]int `json:"event_types"`
}

func audit(ctx context.Context, sessionDir string, maxRecords int) (report, error) {
	result := report{EventTypes: map[string]int{}}
	adapter, err := piadapter.New(piadapter.Options{SessionDir: sessionDir, MaxRecords: maxRecords})
	if err != nil {
		return result, err
	}
	sessions, err := adapter.Discover(ctx)
	if err != nil {
		return result, err
	}
	result.SessionsDiscovered = len(sessions)
	for _, session := range sessions {
		var cursor contract.Cursor
		for {
			batch, err := adapter.Read(ctx, session, cursor)
			if err != nil {
				return result, err
			}
			if len(batch.Records) == 0 {
				break
			}
			for _, record := range batch.Records {
				events, err := adapter.Normalize(ctx, session, record)
				if err != nil {
					return result, err
				}
				result.RecordsRead++
				for _, event := range events {
					result.EventsNormalized++
					result.EventTypes[event.EventType]++
				}
			}
			next := batch.Records[len(batch.Records)-1].CursorAfter
			if next.Value == "" || next.Value == cursor.Value {
				return result, errors.New("Pi Adapter returned a non-advancing cursor")
			}
			cursor = next
		}
	}
	return result, nil
}

func main() {
	sessionDir := flag.String("session-dir", "~/.pi/agent/sessions", "Pi Agent session directory (read-only)")
	batchSize := flag.Int("batch-size", 128, "maximum JSONL records per read batch")
	flag.Parse()
	if *batchSize <= 0 {
		fmt.Fprintln(os.Stderr, "batch-size must be positive")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := audit(ctx, *sessionDir, *batchSize)
	if err != nil {
		// Adapter errors may contain local paths; do not print their details.
		fmt.Fprintln(os.Stderr, "Pi Session audit failed; details suppressed to protect local paths and session data.")
		os.Exit(1)
	}
	fmt.Printf("Pi Session read-only audit passed\nSessions discovered: %d\nRecords read: %d\nEvents normalized: %d\n", result.SessionsDiscovered, result.RecordsRead, result.EventsNormalized)
	eventTypes := make([]string, 0, len(result.EventTypes))
	for eventType := range result.EventTypes {
		eventTypes = append(eventTypes, eventType)
	}
	sort.Strings(eventTypes)
	for _, eventType := range eventTypes {
		fmt.Printf("  %s: %d\n", eventType, result.EventTypes[eventType])
	}
}
