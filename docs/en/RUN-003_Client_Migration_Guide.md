# RUN-003 Client Migration Guide (HTTP v1 -> Core v2 / MCP legacy -> hippora_core_*)

> Decision record (2026-12-18, user-authorized): Breaking Changes BC-001
> (HTTP v1 -> v2) and BC-002 (MCP legacy -> hippora_core_*) are approved.
> The mapping lives in `internal/cutover/migration.go` (inspectable:
> `cutover.HTTPMigration` / `cutover.BreakingChanges`).

## HTTP route mapping

| v1 | Core v2 |
|---|---|
| `GET /health` | `GET /health` |
| `POST /api/v1/memories` | `POST /api/v2/memories` |
| `GET /api/v1/memories/{id}` | `GET /api/v2/memories/{id}` |
| `POST /api/v1/memories/search` | `POST /api/v2/recall` |
| `POST /api/v1/context/build` | `POST /api/v2/recall` (result has `context`) |
| `POST /api/v1/events` | `POST /api/v2/events/ingest` |

## Body differences

- **Search**: `limit` -> `top_k`; `include_archived` unchanged; helper
  `cutover.TranslateMemorySearchBody`.
- **Events**: the v1 raw session payload shape has no Core v2 equivalent. Core
  v2 accepts only normalized event fields: `event_id, agent_id, session_id,
  event_type, actor, content, occurred_at, source_uri, source_record_id,
  scope, metadata`. Unmapped fields are reported by
  `cutover.TranslateEventBody` (no silent data loss) — raw transcript fields
  must be turned into normalized events first.
- **Auth**: v2 needs `Authorization: Bearer <token>`; scope grants come from the
  credential registry (`LoadFileAuthorizer` or `LoadKeyringAuthorizer`).
- **Error body**: v2 returns `{"error":{"code":...,"message":...}}`.

## MCP tool mapping

| legacy | Core |
|---|---|
| `hippora_create_memory` | `hippora_core_create_memory` |
| `hippora_get_memory` | `hippora_core_get_memory` |
| `hippora_delete_memory` | `hippora_core_delete_memory` |
| `hippora_search_memories` | `hippora_core_recall` |
| `hippora_build_context` | `hippora_core_recall` (with Context) |
| `hippora_ingest_event` | `hippora_core_ingest_event` |

New (no legacy equivalent): `hippora_core_update_memory`,
`hippora_core_archive_memory`, `hippora_core_restore_memory`.

## How to switch

1. Move call sites to v2 using `cutover.HTTPMigration` (or map at the client).
2. The event endpoint needs normalized events (not raw payloads).
3. After client verification `cutover.RetirementGate{CapabilityParity:true,
   ClientMigration:true, BreakingChangeApproved:true}.Ready()==true`; the
   legacy entry points `cmd/hippora` / `cmd/hippora-mcp` must still be removed
   explicitly (they stay by default).
