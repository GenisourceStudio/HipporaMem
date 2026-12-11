# Core MCP Protocol Boundary Acceptance — Stage 6.3.12

## 验收目标

对 Core MCP 的 JSON-RPC stdio 边界进行协议级验收，重点确认语法错误与结构错误的分类符合 JSON-RPC 2.0 语义。

## 请求解析与错误分类

- 非法 UTF-8 或无法解析的 JSON 文本返回 JSON-RPC Parse Error（-32700）。
- 语法有效但不是 JSON 对象的 JSON 值（数组、字符串、数字、null）返回 Invalid Request（-32600）。
- JSON 对象中协议字段类型错误、缺少 jsonrpc / method 或协议版本错误，返回 Invalid Request（-32600）。
- 对结构错误请求，如果 id 本身是合法的 JSON-RPC ID，错误响应保留该 ID；无效或缺失 ID 使用 null。
- 通知不产生响应；普通请求仍按请求 ID 返回响应。

## 回归覆盖

自动化测试覆盖畸形 JSON、错误协议版本、缺失 method、数组/字符串/数字等非对象 JSON，以及类型错误但携带有效 ID 的请求。既有 initialize、initialized、ping、工具调用、权限和子进程标准流测试继续作为回归门禁。

## 验收边界

本阶段验证 Core MCP 当前支持的 JSON-RPC stdio 消息边界，不扩展协议版本、不增加 Resources / Prompts 能力，也不声称完成真实 Agent 客户端联调。真实 Pi 集成留在 Stage 6.3.13。
