// Command core-raw-backfill backfills the raw_records table from the Pi
// session JSONL files for Memories that were created before dual-layer
// storage. It also sets memories.source_record_id for the matched Memories.
//
// For every distinct source_ref of the form
//
//	agent://pi/session/<sessionID>#<recordID>
//
// it finds the matching Pi session file, reads the raw record payload, and
// upserts it into raw_records. This is the only time Core reads the external
// session files for this purpose; afterwards Core self-hosts the raw records.
//
// It is idempotent and prints a summary (matched / missing).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"hippora/internal/adapters/sqlitecore"
	piadapter "hippora/internal/agent/adapters/pi"
	"hippora/internal/agent/contract"
	"hippora/internal/core/domain"
)

func main() {
	db := flag.String("db", "", "Core database path")
	sessionDir := flag.String("session-dir", "", "Pi session directory (default ~/.pi/agent/sessions)")
	dryRun := flag.Bool("dry-run", false, "report only, do not write")
	flag.Parse()
	if *db == "" {
		fmt.Fprintln(os.Stderr, "core-raw-backfill: -db is required")
		os.Exit(2)
	}
	if *sessionDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*sessionDir = home + "/.pi/agent/sessions"
	}
	ctx := context.Background()
	store, err := sqlitecore.Open(ctx, *db)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()

	adapter, err := piadapter.New(piadapter.Options{SessionDir: *sessionDir, MaxRecords: 100000, MaxRecordBytes: 8 << 20})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Build a record-id -> payload index from all Pi sessions.
	payloads := map[string][]byte{} // sessionID + "#" + recordID -> payload
	refs, err := adapter.Discover(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("discovered %d Pi sessions\n", len(refs))
	for _, ref := range refs {
		cursor := contract.Cursor{}
		for {
			batch, err := adapter.Read(ctx, ref, cursor)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if len(batch.Records) == 0 {
				break
			}
			for _, r := range batch.Records {
				payloads[ref.SessionID+"#"+r.RecordID] = r.Payload
				cursor = r.CursorAfter
			}
			if len(batch.Records) < 100000 {
				break
			} // MaxRecords reached: stop after first page
		}
	}
	fmt.Printf("indexed %d raw records from session files\n", len(payloads))

	// Page all memories and backfill source_record_id for those with a source_ref.
	matched, missing := 0, 0
	var after domain.MemoryID
	for {
		batch, err := store.ListMemoriesForVectorIndex(ctx, after, 500)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if len(batch) == 0 {
			break
		}
		for i := range batch {
			m := batch[i]
			after = m.ID
			ref := strings.TrimSpace(m.SourceRef)
			if ref == "" || !strings.HasPrefix(ref, "agent://pi/session/") {
				continue
			}
			parts := strings.SplitN(strings.TrimPrefix(ref, "agent://pi/session/"), "#", 2)
			if len(parts) != 2 {
				continue
			}
			key := parts[0] + "#" + parts[1]
			payload, ok := payloads[key]
			if !ok {
				missing++
				continue
			}
			matched++
			if *dryRun {
				continue
			}
			raw := domain.RawRecord{
				ID:      domain.RawRecordIDFor("pi", parts[0], parts[1]),
				AgentID: "pi", SessionID: parts[0], SourceURI: "agent://pi/session/" + parts[0],
				RecordID: parts[1], Payload: string(payload), PayloadFormat: "jsonl-entry",
				ContentHash: "sha256:" + sha256Hex(payload),
				IngestedAt:  timeNowUTC(),
			}
			if _, _, err := store.UpsertRawRecord(ctx, raw); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if m.SourceRecordID == "" {
				m.SourceRecordID = raw.ID
				if err := store.UpdateMemory(ctx, m); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
		}
		if len(batch) < 500 {
			break
		}
	}
	fmt.Printf("matched %d memories to raw records, missing %d\n", matched, missing)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func timeNowUTC() time.Time { return time.Now().UTC() }
