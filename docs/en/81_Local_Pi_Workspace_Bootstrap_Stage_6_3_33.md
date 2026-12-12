# Stage 6.3.33 — Local Pi Workspace Bootstrap and Ollama Vector Initialization

## Goal

Provide a deliberate, auditable local path from Pi Sessions through Domain Policy and LLM extraction into Core Memories and persisted Ollama vectors. This fills the local setup gap required by the Stage 6.3.32 ANN evaluation, which expects an initialized Core database and existing vectors.

This stage adds `cmd/hippora-bootstrap`. Its default action is read-only `audit`; only an explicit `-action sync` invokes the LLM and writes Core data. It does not read the legacy Runtime database, migrate legacy data, or replace `cmd/hippora`.

## Actions

### 1. audit (default, read-only)

```bash
go run ./cmd/hippora-bootstrap \
  -action audit \
  -workspace "$(pwd -P)" \
  -pi-session-dir "$HOME/.pi/agent/sessions"
```

- Requires one or more explicit absolute Workspace paths. It discovers only Pi Sessions whose header `cwd` exactly matches the allowlist.
- Runs Discovery / Read / Normalize only. It does not open Core SQLite, create checkpoints, call an LLM / Ollama, make network requests, or modify Pi JSONL files.
- Prints aggregate Session / Record / Event-type counts only; it omits Session IDs, source paths, and message bodies.
- Matching uses cleaned absolute paths, not fuzzy prefix matching. If no sessions match, compare the argument with the actual `cwd` stored in Pi Session headers.

### 2. sync (explicit write operation)

```bash
export HIPPORA_GATEWAY_TOKEN="inject the FlowRig / LLM Gateway token securely in the local environment"

go run ./cmd/hippora-bootstrap \
  -action sync \
  -workspace "$(pwd -P)" \
  -project-id hipporamem \
  -db "$HOME/.hippora/core.db" \
  -pi-session-dir "$HOME/.pi/agent/sessions" \
  -llm-base-url http://127.0.0.1:3425 \
  -llm-model auto/hy4flash-free \
  -embedding-base-url http://127.0.0.1:11434 \
  -embedding-model nomic-embed-text
```

- Before opening the database, Sync performs the same read-only workspace audit. No matching sessions or an empty token environment variable causes the command to stop before creating the database.
- Core SQLite, Agent Checkpoints, Consolidation Plans, and the SQLite Vector Index share the selected Core DB file while keeping independent tables / migration namespaces.
- Only the Project Development Policy is registered. Each explicitly selected Workspace gets an exact route, and all selected workspaces map to the one supplied Project Scope. Other workspaces are not discovered; there is no Companion fallback.
- Sync repeats bounded per-session batches until no selected Session has unread Records. If `-max-rounds` is reached, it stops; rerunning safely resumes from per-record checkpoints.
- Raw Agent JSONL / RawRecord / SessionEvent bodies are not persisted in Core. However, extraction requests send eligible event content from the selected workspaces to the configured LLM Gateway. Verify the Workspace selection and Gateway before running.
- After Memory writes, the command runs `RebuildVectorIndex` and persists vectors under the selected Ollama Model Manifest ID. Ollama must be running and the model available.
- The default database is `~/.hippora/core.db`, separate from legacy `~/.hippora/hippora.db`. Do not use `data/hippora.db` as the Core database.

Explicit options:
- `-batch-size`: maximum Records per Session per round (default 128).
- `-max-rounds`: maximum catch-up rounds (default 100).
- `-llm-token-env`: token environment variable name (default `HIPPORA_GATEWAY_TOKEN`). The token value is never accepted as a CLI argument.
- `-llm-timeout` / `-embedding-timeout`: 60s by default.

### 3. status (read-only)

```bash
go run ./cmd/hippora-bootstrap \
  -action status \
  -db "$HOME/.hippora/core.db"
```

Reports Core Schema version, total / searchable Memory counts, counts by Scope, and current persisted vector counts by Ollama Model ID. It does not create a database, run migrations, or read Memory bodies.

## Local workflow

1. Run `audit` from the target project repository and check that the Session / Record counts are expected.
2. Confirm Ollama is running with the selected Embedding model; confirm the FlowRig / LLM Gateway and token environment variable are available.
3. Explicitly run `sync`. The first run creates the isolated `~/.hippora/core.db`; reruns resume from per-record checkpoints after interruption.
4. Run `status` and confirm the Project Scope contains Memories and the selected Ollama Model ID has current vectors.
5. Build a human-curated Retrieval JSONL using those real Memory IDs, then run Stage 6.3.32 `cmd/eval-vector-ann`.

Do not run ANN evaluation while the vector count is zero. Check Ollama availability, Manifest ID, Memory lifecycle, and Sync / Vector rebuild output first.

## Implementation and validation boundary

- Pi Adapter adds an optional exact Workspace allowlist; existing behavior is unchanged when no allowlist is configured.
- Bootstrap Config passes the Workspace allowlist, Pi batch size, and per-record size limit to the Pi Adapter.
- CLI tests cover workspace isolation, audit output privacy, and database non-creation when the LLM token is missing.
- CI does not contact a real FlowRig / LLM Gateway or Ollama. Live extraction quality, target-Mac embedding latency, and ANN metrics still require local measurement.
- This stage does not modify `data/hippora.db`, copy legacy Memories, or automatically start / stop the legacy Runtime.
