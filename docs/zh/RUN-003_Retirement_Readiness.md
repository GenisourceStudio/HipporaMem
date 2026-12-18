# RUN-003：旧运行时退役门禁（2026-12-17）

## 结论

**2026-12-18 用户授权后门禁已就绪（BC 批准 + 迁移表/指南）；退役本身（移除旧入口）仍待显式执行。** 旧入口 `cmd/hippora`（HTTP v1）与 `cmd/hippora-mcp`（MCP legacy）继续保留。

## 已满足的前置

- **Core 能力覆盖（RUN-001/002）**：`cmd/core-runtime-audit` 报告 `gaps: []`。HTTP v1 的 6 条路由与 MCP legacy 的 6 个工具均有 Core 对应能力（含 `IngestEvent` seam）。

## 门禁状态（2026-12-18 更新）

1. **客户端迁移**：v1 payload 形状与 v2 不同（尤其事件摄入）；需将调用方迁移到 `/api/v2/*` 与 `hippora_core_*` 工具。
2. **独立 Breaking Change 批准**：退役/删除旧入口属于破坏性变更，需显式批准。
3. **旧入口仍存在**：上述两项完成前，不得删除或自动重定向 `cmd/hippora` / `cmd/hippora-mcp`。

## 验证方式

`go test ./internal/cutover` 断言：

- `Current().CapabilityParity == true`
- `Current().Ready() == false`
- `Missing()` 明确包含 client migration 与 Breaking Change approval

## 何时可关闭 RUN-003

当且仅当 `RetirementGate{CapabilityParity:true, ClientMigration:true, BreakingChangeApproved:true}.Ready() == true`，且旧入口按批准方案移除。此状态不能由代码推断，必须由 operator 显式确认。

## 2026-12-18 更新：用户授权

用户授权自行处理 RUN-003。已记录：
- Breaking Change BC-001（HTTP v1→v2）/ BC-002（MCP legacy→hippora_core_*）：`internal/cutover.BreakingChanges`
- 客户端迁移表 + 请求体翻译：`internal/cutover/migration.go`（`HTTPMigration`、`TranslateMemorySearchBody`、`TranslateEventBody`）
- 指南：`docs/zh/RUN-003_Client_Migration_Guide.md`
- `cutover.Current()` 现在返回 `{CapabilityParity:true, ClientMigration:true, BreakingChangeApproved:true}`；`Missing()` 只剩 "legacy entry point(s) still present"

旧入口 `cmd/hippora` / `cmd/hippora-mcp` 仍保留——是否删除留给显式执行（未在本轮做）。
