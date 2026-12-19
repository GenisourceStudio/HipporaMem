// Package conformance provides a reusable contract test suite for every
// contract.AgentAdapter implementation.
//
// An adapter author supplies a Fixture that knows how to seed a temporary
// session in the adapter's own on-disk format. Run then executes the same
// assertions for all adapters: discovery, incremental reads, source
// fingerprint stability, rewrite detection, normalization invariants, no raw
// payload leakage, unknown-record skipping and read-only behavior.
//
// The suite is a normal (non _test.go) package so other module packages can
// reuse it from their own tests.
package conformance

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"hippora/internal/agent/contract"
)

// Fixture describes one adapter plus a minimal session sample in its native
// format. Implementations live in the tests of each adapter package.
type Fixture interface {
	// Scenario is a short unique name used for subtest naming.
	Scenario() string
	// AgentID is the stable agent identity the adapter must report.
	AgentID() string
	// NewAdapter constructs the adapter rooted at root.
	NewAdapter(t *testing.T, root string) contract.AgentAdapter
	// Seed writes one complete session into root and returns the session ref
	// that Discover is expected to return. The seeded record's normalized
	// content must contain the literal "conformance-seed".
	Seed(t *testing.T, root string) contract.SessionRef
	// Append writes one more complete record whose normalized content contains
	// marker. It must not rewrite earlier bytes.
	Append(t *testing.T, ref contract.SessionRef, marker string)
	// RewritePrefix changes bytes before the first seeded cursor so a later
	// incremental read must fail with contract.ErrSourceChanged.
	RewritePrefix(t *testing.T, ref contract.SessionRef)
	// UnknownRecord returns a well-formed record with a matching RecordID that
	// the adapter must skip (zero events, nil error).
	UnknownRecord(recordID string) contract.RawRecord
}

// RootConfinedFixture is implemented by adapters that must refuse to read a
// SourceID outside their configured session root.
type RootConfinedFixture interface {
	ConfinesReadsToRoot() bool
}

// Run executes the shared AgentAdapter contract assertions.
func Run(t *testing.T, fixture Fixture) {
	t.Helper()
	t.Run(fixture.Scenario()+"/name", func(t *testing.T) {
		root := t.TempDir()
		adapter := fixture.NewAdapter(t, root)
		if adapter.Name() == "" {
			t.Fatal("adapter.Name() must not be empty")
		}
		if adapter.Name() != fixture.AgentID() {
			t.Fatalf("adapter.Name() = %q, want %q", adapter.Name(), fixture.AgentID())
		}
	})

	t.Run(fixture.Scenario()+"/discover", func(t *testing.T) {
		root := t.TempDir()
		ref := fixture.Seed(t, root)
		if err := os.WriteFile(strings.TrimSuffix(ref.SourceID, ".jsonl")+".txt", []byte("not a session"), 0o600); err != nil {
			t.Fatal(err)
		}
		sessions, err := fixture.NewAdapter(t, root).Discover(context.Background())
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		matches := 0
		for _, session := range sessions {
			if session.SourceID == ref.SourceID {
				matches++
				if session.AgentID != fixture.AgentID() || session.SessionID == "" {
					t.Fatalf("invalid discovered session: %+v", session)
				}
			}
			if strings.HasSuffix(session.SourceID, ".txt") {
				t.Fatalf("non-session file was discovered: %+v", session)
			}
		}
		if matches != 1 {
			t.Fatalf("seeded session discovered %d times, want 1: %+v", matches, sessions)
		}
	})

	t.Run(fixture.Scenario()+"/read-normalize", func(t *testing.T) {
		root := t.TempDir()
		ref := fixture.Seed(t, root)
		adapter := fixture.NewAdapter(t, root)
		batch, err := adapter.Read(context.Background(), ref, contract.Cursor{})
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(batch.Records) == 0 {
			t.Fatal("initial Read returned no records")
		}
		if batch.SourceFingerprint == "" {
			t.Fatal("Read must return a stable SourceFingerprint")
		}
		foundSeed := false
		foundTimestamp := false
		for _, record := range batch.Records {
			if record.RecordID == "" || len(record.Payload) == 0 || record.CursorAfter.Value == "" {
				t.Fatalf("incomplete raw record: %+v", record)
			}
			events, err := adapter.Normalize(context.Background(), ref, record)
			if err != nil {
				t.Fatalf("Normalize record %q: %v", record.RecordID, err)
			}
			for _, event := range events {
				assertEvent(t, ref, record, event)
				if strings.Contains(event.Content, "conformance-seed") {
					foundSeed = true
				}
				if !event.OccurredAt.IsZero() {
					foundTimestamp = true
				}
			}
		}
		if !foundSeed {
			t.Fatal("no normalized event contains the seeded content marker")
		}
		if !foundTimestamp {
			t.Fatal("no normalized event carries a parsed OccurredAt")
		}
		unknown := fixture.UnknownRecord("conformance-unknown")
		if unknown.RecordID == "" || len(unknown.Payload) == 0 {
			t.Fatal("fixture returned an incomplete unknown record")
		}
		events, err := adapter.Normalize(context.Background(), ref, unknown)
		if err != nil {
			t.Fatalf("unknown record must be skipped without error: %v", err)
		}
		if len(events) != 0 {
			t.Fatalf("unknown record produced events: %+v", events)
		}
	})

	t.Run(fixture.Scenario()+"/incremental", func(t *testing.T) {
		root := t.TempDir()
		ref := fixture.Seed(t, root)
		adapter := fixture.NewAdapter(t, root)
		first, err := adapter.Read(context.Background(), ref, contract.Cursor{})
		if err != nil {
			t.Fatalf("initial Read: %v", err)
		}
		if len(first.Records) == 0 {
			t.Fatal("initial Read returned no records")
		}
		marker := "conformance-appended"
		fixture.Append(t, ref, marker)
		second, err := adapter.Read(context.Background(), ref, first.Records[len(first.Records)-1].CursorAfter)
		if err != nil {
			t.Fatalf("incremental Read: %v", err)
		}
		if len(second.Records) == 0 {
			t.Fatal("incremental Read returned no appended record")
		}
		if second.SourceFingerprint != first.SourceFingerprint {
			t.Fatalf("source fingerprint changed across append: %q -> %q", first.SourceFingerprint, second.SourceFingerprint)
		}
		found := false
		for _, record := range second.Records {
			events, err := adapter.Normalize(context.Background(), ref, record)
			if err != nil {
				t.Fatalf("Normalize appended record %q: %v", record.RecordID, err)
			}
			for _, event := range events {
				if strings.Contains(event.Content, marker) {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("appended record did not normalize to the expected marker")
		}
	})

	t.Run(fixture.Scenario()+"/rewrite-detection", func(t *testing.T) {
		root := t.TempDir()
		ref := fixture.Seed(t, root)
		adapter := fixture.NewAdapter(t, root)
		batch, err := adapter.Read(context.Background(), ref, contract.Cursor{})
		if err != nil {
			t.Fatalf("initial Read: %v", err)
		}
		if len(batch.Records) == 0 {
			t.Fatal("initial Read returned no records")
		}
		fixture.RewritePrefix(t, ref)
		_, err = adapter.Read(context.Background(), ref, batch.Records[len(batch.Records)-1].CursorAfter)
		if !errors.Is(err, contract.ErrSourceChanged) {
			t.Fatalf("rewritten source error = %v, want ErrSourceChanged", err)
		}
	})

	t.Run(fixture.Scenario()+"/read-only", func(t *testing.T) {
		root := t.TempDir()
		ref := fixture.Seed(t, root)
		before, err := os.ReadFile(ref.SourceID)
		if err != nil {
			t.Fatal(err)
		}
		adapter := fixture.NewAdapter(t, root)
		if _, err := adapter.Discover(context.Background()); err != nil {
			t.Fatal(err)
		}
		batch, err := adapter.Read(context.Background(), ref, contract.Cursor{})
		if err != nil {
			t.Fatal(err)
		}
		for _, record := range batch.Records {
			if _, err := adapter.Normalize(context.Background(), ref, record); err != nil {
				t.Fatal(err)
			}
		}
		after, err := os.ReadFile(ref.SourceID)
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Fatal("adapter modified the source session file")
		}
	})

	if confined, ok := fixture.(RootConfinedFixture); ok && confined.ConfinesReadsToRoot() {
		t.Run(fixture.Scenario()+"/root-confinement", func(t *testing.T) {
			root := t.TempDir()
			ref := fixture.Seed(t, root)
			outsideRoot := t.TempDir()
			outside := fixture.Seed(t, outsideRoot)
			_, err := fixture.NewAdapter(t, root).Read(context.Background(), outside, contract.Cursor{})
			if err == nil {
				t.Fatalf("Read accepted source %q outside configured root %q", outside.SourceID, root)
			}
			_ = ref
		})
	}
}

func assertEvent(t *testing.T, ref contract.SessionRef, record contract.RawRecord, event contract.SessionEvent) {
	t.Helper()
	if event.EventID == "" {
		t.Fatalf("normalized event from record %q has no EventID", record.RecordID)
	}
	if event.AgentID != ref.AgentID || event.SessionID != ref.SessionID {
		t.Fatalf("event identity mismatch: %+v vs ref %+v", event, ref)
	}
	if event.EventType == "" || event.Actor == "" || event.Content == "" {
		t.Fatalf("incomplete normalized event: %+v", event)
	}
	if event.Source.RecordID != record.RecordID {
		t.Fatalf("event Source.RecordID = %q, want %q", event.Source.RecordID, record.RecordID)
	}
	if event.Source.URI == "" {
		t.Fatal("event Source.URI must be an opaque locator, not raw content")
	}
	if strings.Contains(event.Content, string(record.Payload)) {
		t.Fatalf("raw payload leaked into normalized Content: %q", event.Content)
	}
	for _, marker := range []string{`"timestamp"`, `"content"`, `"role"`} {
		if strings.Contains(event.Content, marker) {
			t.Fatalf("raw JSON marker %q leaked into normalized Content", marker)
		}
	}
	parsed, err := url.Parse(event.Source.URI)
	if err != nil || parsed.Scheme != "agent" || parsed.Host == "" {
		t.Fatalf("event Source.URI %q is not an opaque agent:// locator", event.Source.URI)
	}
}
