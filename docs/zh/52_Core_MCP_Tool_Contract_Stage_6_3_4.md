# Core MCP Tool Contract and Protocol Tests — Stage 6.3.4

## 范围

本阶段在 Stage 6.3.3 的 Memory Update / Archive / Restore 工具之上，补充 MCP 协议层契约测试，不增加新的业务 API，也不改变 Core 的状态转换规则。

## 契约验证

- 检查三个 mutation tools 均出现在工具目录中。
- 验证输入 Schema 是严格 object，禁止未声明字段。
- 验证 memory_id 与 idempotency_key 同时作为必填字段。
- 验证 Update 可更新字段与工具 Schema 一致。
- 通过真实 stdio Serve 路径依次执行 Update、Archive、Restore。
- 通过 tools/call 验证未知字段和缺失幂等键返回 MCP tool error，而不是 JSON-RPC transport error。

## 安全边界

工具参数解析仍由 Core MCP adapter 执行，业务状态、幂等性与存储一致性由 Core application service 负责。授权仍以 credential registry 中的 read/write grants 为准；工具 Schema 不构成授权依据。

## 验收边界

本阶段测试使用 fake Core API 与本地 credential registry，不代表已完成真实 Pi Agent 或 MCP Inspector 联调。旧 MCP 命令入口不变，PR #29 保持开放且不自动合并。
