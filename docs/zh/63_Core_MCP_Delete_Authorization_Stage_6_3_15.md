# Core MCP Delete Authorization Boundary — Stage 6.3.15

## 目标

补齐 MCP 删除工具的 Scope 授权验收，确保删除操作与 Create、Update、Archive、Restore 使用一致的读写授权边界。

## 验收规则

- 只有同时拥有目标 Memory 所属 Scope 的读取与写入授权的凭证，才允许删除。
- 仅有读取授权的凭证不得删除。
- 仅对其他 Scope 有读写授权的凭证不得删除。
- 未提供幂等键时，必须在调用 Core API 前拒绝请求。
- 未授权请求不得触达 Core API。

## 自动化覆盖

测试覆盖只读主体、其他 Scope 的写入主体、合法写入主体，以及缺少幂等键的请求。测试使用 MCP Core API fake 验证授权拒绝发生在应用 API 调用之前；不将其描述为真实数据库或真实 Agent 集成测试。

## 范围

本阶段仅补齐 Delete Memory 的授权回归测试，不改变授权策略、协议或存储 Schema。
