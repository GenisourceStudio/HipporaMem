# Stage 6.3.2 — Core MCP stdio Protocol Conformance

## 目标

为 Stage 6.3.1 的认证 Core MCP 入口增加完整的 stdio 协议级回归测试，并使工具执行失败遵循 MCP Tool Result 语义。

## 协议行为

- `initialize` 返回协议版本、能力与服务端信息。
- `notifications/initialized` 等无 ID 通知不产生响应。
- `ping` 返回空结果。
- `tools/list` 暴露当前四个受授权保护的 Core 工具。
- `tools/call` 的工具执行成功时返回 `content`。
- 工具执行失败（包括认证失败、scope 拒绝、参数业务校验失败和未知工具）返回 MCP Tool Result，包含 `isError: true` 和文本错误内容；不再伪装成 JSON-RPC 协议错误。
- 无效的 `tools/call` RPC 参数仍返回 JSON-RPC `-32602 Invalid params`。
- 未知 JSON-RPC 方法仍返回 `-32601 Method not found`。

## 测试覆盖

通过真实 `CoreServer.Serve` stdio 入口读写换行分隔 JSON-RPC 消息，覆盖：

- initialize → initialized notification → ping → tools/list → tools/call 的完整消息序列。
- 通知无响应，且后续请求继续正常处理。
- 工具执行失败以 `isError` 结果返回。
- 工具执行成功返回标准 content。
- 无效 RPC 参数返回 `-32602`。
- 输出每行均可独立解析为 JSON。

测试使用临时 Credential Registry 和 fake Core API，不依赖外部服务。

## 范围边界

- 不替换或删除旧 `cmd/hippora-mcp`。
- 不改变 Core API、SQLite schema 或 Credential Registry 格式。
- 不声称完成 Pi Agent / MCP Inspector 真实客户端联调。
- PR #29 继续保持 Open；本阶段不合并 PR。
