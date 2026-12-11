# Core MCP Lifecycle — Stage 6.3.7

## 支持的协议版本

Core MCP 当前实现 MCP `2024-11-05` 旧版生命周期，不宣称支持后续无状态协议版本。客户端请求其他版本时，服务端协商并返回实际支持的 `2024-11-05`。

## 初始化状态

- `initialize` 必须是首个非 ping 请求，并且必须包含非空协议版本、capabilities 对象和客户端实现信息。
- 初始化参数无效时返回 JSON-RPC `-32602`。
- 同一 stdio 连接重复发送 `initialize` 时返回 `-32600`。
- 只有成功响应 initialize 后，服务端才接受 `notifications/initialized`；通知不产生 JSON-RPC 响应。
- 初始化前仍允许 `ping`。
- 收到 initialized 通知前，`tools/list` 和 `tools/call` 返回 `-32600`。

## 关闭与传输

stdio 通过 EOF 关闭。不额外发明协议级 `shutdown` 或 `exit` 方法；未知方法仍返回 `-32601`。这遵循旧版生命周期规范由底层传输负责关闭的约定。

## 测试边界

测试覆盖版本回退、无效初始化、初始化前 ping、操作请求门控、initialized 通知、重复初始化和正常 EOF。测试使用 fake Core API，不代表真实 Agent 互操作测试完成。
