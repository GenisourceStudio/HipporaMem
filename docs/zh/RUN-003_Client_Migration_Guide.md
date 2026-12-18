# RUN-003 客户端迁移指南（HTTP v1 → Core v2 / MCP legacy → hippora_core_*）

> 决策记录（2026-12-18，用户授权）：Breaking Change BC-001（HTTP v1 → v2）、
> BC-002（MCP legacy → hippora_core_*）已批准。迁移表在 `internal/cutover/migration.go`，
> 代码可核对（`cutover.HTTPMigration` / `cutover.BreakingChanges`）。

## HTTP 路由映射

| v1 | Core v2 |
|---|---|
| `GET /health` | `GET /health` |
| `POST /api/v1/memories` | `POST /api/v2/memories` |
| `GET /api/v1/memories/{id}` | `GET /api/v2/memories/{id}` |
| `POST /api/v1/memories/search` | `POST /api/v2/recall` |
| `POST /api/v1/context/build` | `POST /api/v2/recall`（结果含 `context` 字段） |
| `POST /api/v1/events` | `POST /api/v2/events/ingest` |

## 请求体差异

- **搜索**：`limit` → `top_k`；`include_archived` 同名；辅助函数
  `cutover.TranslateMemorySearchBody`。
- **事件**：v1 的 raw session payload 结构在 Core v2 不存在。Core v2 只接受
  normalized event 字段：`event_id, agent_id, session_id, event_type, actor,
  content, occurred_at, source_uri, source_record_id, scope, metadata`。
  未映射字段会被 `cutover.TranslateEventBody` 报错（不静默丢数据）——
  `raw_transcript` 之类原始字段必须先生成 normalized 事件。
- **授权**：v2 每请求带 `Authorization: Bearer <token>`，token 的 scope 授权来自
  credential registry（`LoadFileAuthorizer` 或 `LoadKeyringAuthorizer`）。
- **错误体**：v2 返回 `{"error":{"code":...,"message":...}}`（见 `core_server.go` writeError）。

## MCP 工具映射

| legacy | Core |
|---|---|
| `hippora_create_memory` | `hippora_core_create_memory` |
| `hippora_get_memory` | `hippora_core_get_memory` |
| `hippora_delete_memory` | `hippora_core_delete_memory` |
| `hippora_search_memories` | `hippora_core_recall` |
| `hippora_build_context` | `hippora_core_recall`（含 Context） |
| `hippora_ingest_event` | `hippora_core_ingest_event` |

新增（无 legacy 等价）：`hippora_core_update_memory`、`hippora_core_archive_memory`、
`hippora_core_restore_memory`。

## 切换方式

1. 用 `cutover.HTTPMigration` 表把调用点改到 v2（或在客户端层做映射）。
2. 事件入口需先生成 normalized event（不复用 raw payload）。
3. 迁移完成并经客户端验证后，`cutover.RetirementGate{CapabilityParity:true,
   ClientMigration:true, BreakingChangeApproved:true}.Ready()==true`；
   此时仍必须显式移除 `cmd/hippora` / `cmd/hippora-mcp`（旧入口默认保留）。
