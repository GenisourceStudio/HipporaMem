# Core MCP JSON-RPC Envelope Validation — Stage 6.3.9

## 请求与通知边界

- 只有 `jsonrpc == "2.0"` 且 method 非空的消息才进入请求/通知分类。
- 缺少 JSON-RPC 版本或 method 的消息，即使没有 ID，也返回 JSON-RPC `-32600`，不会被静默当作通知丢弃。
- 合法通知必须没有 ID；合法通知不产生响应。
- 未知但格式合法的通知被忽略，不产生响应，也不改变生命周期状态。
- `notifications/initialized` 只有在成功处理 initialize 之后才会改变初始化状态。

## Request ID 校验

- 接受 JSON-RPC 2.0 允许的 string、number、null ID。
- array、object、boolean 等 ID 类型视为无效请求，返回 `-32600`，响应 ID 使用 null。
- 对于有效 ID 但请求 envelope 无效的消息，错误响应保留原 ID。

## 测试边界

覆盖无 ID 的错误 envelope、非法 ID 类型、合法未知通知、initialized 通知状态门控以及初始化后的 tools/list。测试仍使用内存流与 fake Core API，不代表真实 Agent 互操作测试完成。
