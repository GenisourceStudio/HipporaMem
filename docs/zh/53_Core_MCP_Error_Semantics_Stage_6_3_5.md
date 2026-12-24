# Core MCP Error Semantics and Security Boundaries — Stage 6.3.5

## 协议错误语义

Core MCP stdio runtime 对输入请求进行基础 JSON-RPC 校验：

- 无法解析的 JSON 行返回 JSON-RPC `-32700`（parse error），响应 ID 为 null。
- JSON-RPC 版本不是 `2.0`，或缺少 method，返回 `-32600`（invalid request）。
- `tools/call` 的 params 结构不合法，返回 `-32602`（invalid params）。
- 工具执行失败仍返回 MCP tool result，并设置 `isError: true`。
- 不带 ID 的 notification 不产生响应。

## 安全边界

- 认证失败只返回通用 `authentication failed`，不回显 token 或底层凭据解析细节。
- Memory 越权访问不返回 Memory 内容，Get 对无权 Scope 使用通用 not-found 语义。
- 工具参数错误与 JSON-RPC transport/protocol error 分层处理。
- 授权仍由 credential registry 中的 principal grants 决定。

## 测试覆盖

新增 stdio 协议测试覆盖 malformed JSON、错误 JSON-RPC version、缺少 method、notification 静默处理和无效 token。既有工具 Schema、mutation Serve 路径与 read/write Scope 测试继续覆盖。

## 边界

测试使用本地 credential registry 和 fake Core API，不代表真实 Agent 客户端联调完成。旧 MCP 命令不变，PR #29 保持开放，不自动合并。
