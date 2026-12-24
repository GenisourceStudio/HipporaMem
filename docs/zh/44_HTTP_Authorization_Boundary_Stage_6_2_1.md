# Stage 6.2.1：HTTP 调用者身份与 Scope 授权边界

## 目标

在 HTTP Handler 切换到统一 Application API 之前，先定义不可绕过的调用者身份与 Scope 授权契约。Core 的 GetMemory 按 ID 读取，不负责判断 HTTP 调用者是否有权访问；因此 Transport 必须先授权，再调用 Core API。

## 契约

- `Authorizer` 负责从可信的传输凭据/本机身份中认证请求，并解析 `Principal`。
- `Principal.Subject` 是已认证主体；`ReadableScopes` 与 `WritableScopes` 是明确授权的 Scope 集合。
- 可写 Scope 必须同时属于可读 Scope。
- Scope 必须通过 Core Domain 校验，重复 Scope 拒绝。
- 空授权集合代表没有权限，绝不代表 unrestricted access。
- Scope 精确匹配 `(type, id)`；不能由请求体或 Query 参数直接声明授权。
- 缺少 Authorizer 时 fail closed，返回未认证错误；不存在默认放行实现。

## HTTP Handler 使用规则

1. 每个受保护请求先调用 `ResolvePrincipal`。
2. Recall 只能把 Principal 的 `ReadableScopes` 传给 Application API，不能采用客户端提供的 VisibleScopes。
3. GetMemory 读取后，必须确认返回 Memory.Scope 属于 Principal.ReadableScopes；不匹配时对外返回统一的 not-found 响应。
4. CreateMemory 的目标 Scope 必须属于 WritableScopes。
5. Update / Archive / Restore / Delete 必须先读取目标 Memory、确认其 Scope 可写，再执行写操作；客户端不能通过传入 Scope 覆盖目标记忆的真实 Scope。
6. 授权失败不得调用 Application API。

## 当前阶段边界

本阶段只落地授权契约和单元测试，不切换现有 HTTP 路由，不改变旧 Runtime，也不提供 token、loopback 或 IPC 的具体认证实现。后续 Stage 6.2.2 将把该契约接入新 Core HTTP Handler；正式服务入口切换时必须显式配置真实 Authorizer，不能使用测试 Authorizer 或隐式信任请求头。

## 验证

覆盖缺少 Authorizer、空 Scope、非法 Scope、重复 Scope、写权限超出读权限、精确 Scope 匹配及认证错误传播。
