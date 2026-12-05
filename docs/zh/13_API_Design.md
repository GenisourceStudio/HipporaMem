# Hippora — API / SDK / MCP 接口规范

**文档版本：** v1.0  
**文档状态：** 接口设计草案  
**适用范围：** Desktop / SaaS  
**接口风格：** HTTP REST + JSON、MCP、SDK

---

## 1. 文档目标

本文定义 Hippora 对外提供的 Agent 接入接口。

核心目标：

1. 为不同 Agent 提供统一的记忆能力。
2. API 与 MCP 共享相同的业务逻辑。
3. 为后续 SDK 提供稳定接口。
4. 支持 Desktop 本地部署和 SaaS 云端部署。
5. 支持权限、Scope、幂等和版本管理。
6. 避免 Agent 与 Hippora 内部数据结构直接耦合。

## 2. 接口设计原则

### 2.1 Agent-agnostic

接口不绑定某一个 Agent 产品。

### 2.2 Stable Domain Contract

API 使用稳定的领域对象，不暴露数据库表结构。

### 2.3 API / MCP Shared Logic

HTTP API 和 MCP 必须调用相同的 Application Services。

### 2.4 Explicit Scope

所有记忆操作必须明确访问范围。

### 2.5 Safe by Default

删除、更新、导出等敏感操作必须执行授权检查。

### 2.6 Backward Compatibility

接口版本升级不能随意破坏已有 Agent 集成。

## 3. 接口分层

```text
Agent
  |
  +--> HTTP API
  |
  +--> MCP Server
  |
  +--> SDK
          |
          v
    Application Services
          |
          v
      Cognitive Core
```

SDK 是 API 的客户端封装，不应自行实现记忆逻辑。

MCP 是协议适配层，不应维护第二套业务逻辑。

## 4. API 基础规范

建议 API 前缀：

```text
/api/v1
```

统一使用 JSON。

统一时间格式：

ISO 8601，建议使用 UTC。

统一 ID：

使用不依赖数据库自增序号的全局唯一标识。

### 请求头

| Header | 说明 |
|---|---|
| Authorization | 身份认证 |
| Content-Type | application/json |
| X-Request-ID | 请求追踪 ID |
| Idempotency-Key | 幂等键 |
| X-Hippora-Version | 可选客户端版本 |

SaaS 通过认证上下文解析 Tenant。

不要允许客户端仅通过请求 Header 自行声明可信 Tenant ID。

## 5. Scope 规范

建议统一 Scope 对象：

```json
{
  "agent_id": "agent_001",
  "project_id": "project_001",
  "workspace_id": "workspace_001"
}
```

字段可以按部署形态和授权范围选填。

规则：

- Desktop 可以没有 Tenant。
- SaaS 的 Tenant 由服务端认证上下文确定。
- Project 和 Agent 必须经过授权。
- 请求 Scope 不是授权凭证。
- 所有检索和写入操作都必须执行 Scope 校验。

## 6. 核心领域对象

### Memory

```json
{
  "id": "mem_001",
  "cognitive_type": "semantic",
  "content_category": "project_fact",
  "content": "Hippora Desktop 初期使用 SQLite。",
  "confidence": 0.96,
  "importance": 0.88,
  "status": "active",
  "valid_from": null,
  "valid_until": null,
  "created_at": "2026-12-05T00:00:00Z",
  "updated_at": "2026-12-05T00:00:00Z"
}
```

### Source

```json
{
  "id": "src_001",
  "source_type": "conversation",
  "source_ref": "agent-session://session_001",
  "event_at": "2026-12-05T00:00:00Z",
  "evidence_pointer": "message_001"
}
```

### Retrieval Result

```json
{
  "memory_id": "mem_001",
  "content": "Hippora Desktop 初期使用 SQLite。",
  "relevance_score": 0.93,
  "confidence": 0.96,
  "provenance": [
    {
      "source_id": "src_001",
      "source_type": "conversation"
    }
  ]
}
```

这些对象是 API 合约示例，不代表内部数据库 Schema 必须与其字段完全一致。

## 7. API 清单

### 7.1 健康检查

`GET /api/v1/health`

用于检查服务状态。

返回：

```json
{
  "status": "healthy",
  "version": "1.0.0"
}
```

### 7.2 写入事件

`POST /api/v1/events`

用途：

向 Hippora 提交 Agent 交互事件，供后台记忆形成 Pipeline 处理。

请求：

```json
{
  "event_type": "conversation.completed",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "occurred_at": "2026-12-05T00:00:00Z",
  "source": {
    "source_type": "conversation",
    "source_ref": "session_001"
  },
  "content": {
    "text": "用户确认 Desktop 版本使用 SQLite。"
  }
}
```

返回：

```json
{
  "event_id": "evt_001",
  "status": "accepted",
  "processing_status": "pending"
}
```

事件被接受不代表记忆已经形成。

### 7.3 创建记忆

`POST /api/v1/memories`

用于显式创建记忆。

请求：

```json
{
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "cognitive_type": "semantic",
  "content_category": "project_fact",
  "content": "Desktop 使用 SQLite。",
  "confidence": 0.95,
  "importance": 0.8,
  "source_ids": ["src_001"]
}
```

### 7.4 获取记忆

`GET /api/v1/memories/{memory_id}`

获取单条记忆。

必须执行访问权限校验。

### 7.5 更新记忆

`PATCH /api/v1/memories/{memory_id}`

更新记忆内容或元数据。

重要事实更新应进入版本管理。

对于可能产生冲突的更新，可以返回待确认结果，而不是强制覆盖。

### 7.6 删除记忆

`DELETE /api/v1/memories/{memory_id}`

要求：

- 校验权限。
- 阻断检索。
- 失效缓存。
- 处理派生索引。
- 记录审计信息。

返回结果应区分：

- 删除请求已接受。
- 已完成逻辑删除。
- 物理清理仍在执行。

### 7.7 检索记忆

`POST /api/v1/memories/search`

请求：

```json
{
  "query": "Hippora Desktop 的数据库方案是什么？",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "filters": {
    "cognitive_types": ["semantic", "episodic"],
    "content_categories": ["project_fact", "decision"]
  },
  "top_k": 10,
  "token_budget": 2000
}
```

返回：

```json
{
  "request_id": "req_001",
  "results": [
    {
      "memory_id": "mem_001",
      "content": "Hippora Desktop 初期使用 SQLite。",
      "relevance_score": 0.93,
      "confidence": 0.96,
      "provenance": []
    }
  ]
}
```

### 7.8 构建上下文

`POST /api/v1/context/build`

用途：

将当前任务和记忆检索结果组合为 Agent 可以直接使用的上下文。

请求：

```json
{
  "task": "设计 Desktop 版本数据库迁移方案。",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "token_budget": 3000
}
```

返回：

```json
{
  "context_id": "ctx_001",
  "items": [],
  "meta": {
    "estimated_tokens": 0,
    "token_budget": 3000,
    "truncated": false
  }
}
```

## 8. API 错误规范

建议统一错误结构：

```json
{
  "error": {
    "code": "MEMORY_NOT_FOUND",
    "message": "Memory not found.",
    "request_id": "req_001",
    "details": {}
  }
}
```

建议错误码：

| 错误码 | 含义 |
|---|---|
| INVALID_ARGUMENT | 参数错误 |
| UNAUTHENTICATED | 未认证 |
| PERMISSION_DENIED | 无权限 |
| SCOPE_INVALID | Scope 不合法 |
| MEMORY_NOT_FOUND | 记忆不存在 |
| MEMORY_CONFLICT | 记忆冲突 |
| IDEMPOTENCY_CONFLICT | 幂等键冲突 |
| RATE_LIMITED | 请求限流 |
| MODEL_PROVIDER_ERROR | 模型服务错误 |
| STORAGE_ERROR | 存储错误 |
| INTERNAL_ERROR | 内部错误 |

不要向外部返回数据库连接串、密钥或内部堆栈。

## 9. 幂等设计

写入事件、创建任务和可能重复执行的操作需要支持幂等。

建议：

- 客户端提供 Idempotency-Key。
- 服务端保存幂等记录。
- 相同 Key 和相同请求返回已有结果。
- 相同 Key 但请求内容不同，返回冲突。
- 幂等记录保留时间由产品策略确定。

## 10. MCP Server

MCP 是 Agent 访问 Hippora 的重要入口。

建议首版提供以下 Tools：

| Tool | 用途 |
|---|---|
| hippora_ingest_event | 提交事件 |
| hippora_create_memory | 创建记忆 |
| hippora_search_memories | 搜索记忆 |
| hippora_get_memory | 获取记忆 |
| hippora_update_memory | 更新记忆 |
| hippora_delete_memory | 删除记忆 |
| hippora_build_context | 构建上下文 |

### MCP Tool 设计原则

- Tool 名称稳定。
- 参数结构清晰。
- 描述明确。
- 返回结构化结果。
- 错误信息可理解。
- 删除等高风险工具应明确说明影响。
- 权限检查不能依赖 Tool 描述。

MCP 的具体传输方式和协议版本应以实现时的官方规范为准。

## 11. SDK 设计

建议优先提供：

- TypeScript SDK
- Python SDK

后续根据用户需求考虑 Go SDK。

SDK 应提供：

- Client 初始化。
- 身份配置。
- Memory CRUD。
- Event Ingestion。
- Search。
- Context Build。
- 错误处理。
- 超时与重试。
- 类型定义。

SDK 不应内置一套独立记忆引擎。

## 12. API 版本管理

建议：

- 主版本写入 URL。
- 非破坏性新增字段不升级主版本。
- 删除字段、改变语义或改变必填要求需要版本迁移。
- SDK 应明确支持的 API 版本。
- 提供弃用通知和迁移窗口。

## 13. 接口安全

- HTTPS（SaaS）。
- 本地服务默认回环地址。
- API Key 安全存储。
- Scope 权限验证。
- 请求大小限制。
- 速率限制。
- 敏感字段脱敏。
- 审计日志。
- 防止越权访问。

## 14. 首版接口范围

Stage 1 优先实现：

1. Health。
2. Event Ingestion。
3. Memory Create / Get / Update / Delete。
4. Memory Search。
5. Context Build。
6. MCP 基础 Tools。

SDK 可以在 API 合约稳定后提供。

## 15. 接口验收标准

- HTTP API 与 MCP 结果语义一致。
- Scope 校验有效。
- 写入具备幂等性。
- 删除后无法检索。
- API 错误格式统一。
- 请求和响应具有稳定 Schema。
- SDK 不包含独立业务逻辑。
- API 版本可以演进。

## 16. 架构结论

Hippora 对外提供统一的认知能力接口。

HTTP API 是通用接口，MCP 是 Agent 工具协议适配，SDK 是开发者客户端封装。

三者共享 Application Services 和 Cognitive Core，避免业务逻辑重复实现。