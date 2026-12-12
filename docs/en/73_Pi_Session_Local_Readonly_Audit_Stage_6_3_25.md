# Local Read-only Pi Session Audit (Stage 6.3.25)

This tool validates discovery, incremental reading, and event normalization against the user's real Pi Session files on their own Mac. It calls only the Pi Adapter. It does not start Core, SQLite, Checkpoint Store, or an LLM; makes no network requests; and does not print Session IDs, file paths, or conversation content.

## Run

From the HipporaMem repository root:

```bash
go run ./cmd/hippora-pi-audit
```

The default directory is `~/.pi/agent/sessions`. To specify it explicitly:

```bash
go run ./cmd/hippora-pi-audit --session-dir "$HOME/.pi/agent/sessions" --batch-size 128
```

## What it validates

- Recursively discovers JSONL Session files and parses their headers.
- Reads complete JSONL lines in batches using the byte cursor.
- Runs the Pi Adapter normalizer for supported message events.
- Reports aggregate counts for Sessions, RawRecords, normalized events, and event types.
- Suppresses underlying error details to avoid exposing local paths or session data.

The tool creates no database or checkpoint, does not modify source files, and does not output raw messages, Session IDs, workspace paths, or absolute paths. Avoid running it while another process is rewriting session files.

## Validation boundary

A passing audit confirms only real local Pi file discovery, reading, and normalization. It does not validate LLM extraction, Domain Policy, Core writes, or Retrieval against real data. Full-pipeline validation requires separately configured local LLM access and explicit Policy routing. Synthetic-fixture CI remains in place; real session content must never be uploaded to GitHub.
