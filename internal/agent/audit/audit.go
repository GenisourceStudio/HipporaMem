// Package audit implements a read-only audit over any Agent session adapter.
// It discovers sessions, replays records through the adapter's Normalize step,
// and reports deterministic counters — without starting Core, writing
// checkpoints, or contacting an LLM. Adapter errors may contain local paths,
// so callers should suppress their details when presenting results.
package audit

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"hippora/internal/agent/contract"
)

// Report is the deterministic outcome of one adapter audit.
type Report struct {
	Agent              string         `json:"agent"`
	SessionsDiscovered int            `json:"sessions_discovered"`
	RecordsRead        int            `json:"records_read"`
	EventsNormalized   int            `json:"events_normalized"`
	EventTypes         map[string]int `json:"event_types"`
}

// Audit runs a read-only audit over the supplied adapter.
func Audit(ctx context.Context, adapter contract.AgentAdapter) (Report, error) {
	result := Report{Agent: adapter.Name(), EventTypes: map[string]int{}}
	if adapter == nil {
		return result, errors.New("agent adapter is required")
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
				return result, fmt.Errorf("%s adapter returned a non-advancing cursor", adapter.Name())
			}
			cursor = next
		}
	}
	return result, nil
}

// SortedEventTypes returns event type names in stable order.
func (r Report) SortedEventTypes() []string {
	out := make([]string, 0, len(r.EventTypes))
	for name := range r.EventTypes {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
