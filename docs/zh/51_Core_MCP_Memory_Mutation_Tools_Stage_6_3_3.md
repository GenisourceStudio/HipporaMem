# Core MCP Memory Mutation Tools — Stage 6.3.3

## 范围

本阶段扩展独立 Core MCP stdio runtime，新增三个工具：

- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`

现有 Create、Recall、Get、Delete 工具保持原有语义。

## 授权规则

所有变更操作均先通过 Core API 读取目标 Memory，随后同时验证 principal 对其 Scope 具有 read 与 write grant。任何授权失败都不会调用对应的变更 API。MCP 参数不能自行声明或扩大授权 Scope。

Update 仅接受显式提供的可更新字段，并要求 `memory_id` 与 `idempotency_key`。Archive / Restore 同样要求这两个字段。业务状态转换、幂等键冲突、Memory 校验及向量索引同步仍由 Core application service 负责。

## 测试覆盖

- 有 write grant 的 Agent 可以 Update、Archive、Restore。
- 只有 read grant 的 Agent 不能执行上述操作。
- 目标 Memory 不在授权 Scope 内时拒绝变更。
- tools/list 正确公布新增工具。
- 原有 stdio 生命周期与 malformed params 测试继续覆盖。

## 边界与未完成事项

- 不改变旧 `cmd/hippora-mcp`。
- 不切换现有 Agent 默认连接入口。
- 本阶段不声称完成真实 Pi Agent 或 MCP Inspector 联调。
- PR #29 保持开放，不在本阶段合并。
