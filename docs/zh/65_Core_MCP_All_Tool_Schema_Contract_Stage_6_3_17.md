# Core MCP 全部 Tool Schema 契约验收 — Stage 6.3.17

## 目标

将七个 Core MCP Tools 的输入 JSON Schema 纳入统一回归验收，确保 MCP Client 发现的接口契约与服务器实际参数解析保持一致。

## 覆盖工具

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`
- `hippora_core_delete_memory`

## 验收规则

- 七个工具必须全部存在且名称唯一。
- 每个输入 Schema 顶层必须声明为 object，并设置 `additionalProperties: false`。
- 对每个工具精确验证 required 字段集合和属性名称/类型，防止意外增加、删除或放宽参数。
- Create Memory 的嵌套 Scope Schema 同样必须拒绝未知字段；Scope type 必须是受支持的枚举值，且该字段必填。

## 自动化覆盖

扩展 `internal/mcp/core_server_test.go` 的工具契约测试，使用服务器实际返回的 Tool 定义进行断言。本阶段只增加契约回归测试，不改变工具行为、JSON Schema 或授权策略。
