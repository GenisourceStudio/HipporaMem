# Stage 6.2.2：Core-backed HTTP API

## 目标

新增独立的 Core HTTP surface，使用 Stage 6.1 的 `application.API`，并将 Stage 6.2.1 的 fail-closed 授权契约应用到每个受保护请求。此阶段不替换旧 HTTP Server 或生产入口。

## 路由

| 路由 | 方法 | 用途 |
|---|---|---|
| `/api/v2/memories` | POST | 创建 Memory |
| `/api/v2/memories/{id}` | GET | 按 ID 读取 Memory |
| `/api/v2/memories/{id}` | PATCH | 更新 Memory |
| `/api/v2/memories/{id}` | DELETE | Soft Delete |
| `/api/v2/memories/{id}?action=archive` | POST | Archive |
| `/api/v2/memories/{id}?action=restore` | POST | Restore |
| `/api/v2/recall` | POST | Scope-filtered Recall |

写操作使用 `Idempotency-Key` 请求头，并由 Core Operation Ledger 处理幂等性。

## 授权规则

- 每个 Memory / Recall 请求先解析 Authorizer Principal。
- Recall 的 VisibleScopes 只能从 Principal.ReadableScopes 派生；请求体不接受客户端授权范围。
- Create 必须具备目标 Scope 的写权限。
- GetMemory 按 ID 读取后，HTTP 层检查真实 Memory.Scope；越权 ID 返回统一 404。
- Update / Archive / Restore / Delete 在调用写 API 前先读取目标 Memory 并验证其真实 Scope 的写权限。
- Scope 不由更新请求修改；未知 JSON 字段拒绝，防止调用者伪造授权范围。
- 缺少 Authorizer、身份无效或 Scope grants 不完整时 fail closed。

## 兼容与切换边界

- 新 Handler 通过 `NewCore(application.API, Authorizer, logger)` 单独创建。
- 新 API 使用 `/api/v2`，避免与仍在运行的旧 `/api/v1` 契约冲突。
- 旧 `Server`、Event Ingestion、Worker、旧 Runtime 和 `cmd/hippora` 入口本阶段保持不变。
- 尚未提供生产 Authorizer，也没有把新 Core Handler 暴露到生产监听端口。不得将 nil Authorizer 或测试 Authorizer 用于生产。
- 后续阶段在选定本机可信身份机制后，再执行入口切换和旧 Runtime 清理。

## 测试覆盖

- nil Authorizer 时返回 401，且不调用 Core。
- 请求体不能注入 VisibleScopes。
- Recall 只接收 Principal 的 ReadableScopes。
- Create 缺少写权限时返回 403，且不调用 Core。
- Get / Update 对真实 Memory.Scope 做检查；越权读取与写入不暴露 Memory。
- 旧 HTTP API 测试继续保留，确保本阶段没有切断旧路径。
