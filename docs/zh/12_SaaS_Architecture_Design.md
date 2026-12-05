# Hippora — SaaS 版本架构设计

**文档版本：** v1.0  
**文档状态：** 架构设计草案  
**产品形态：** 独立运营的商业化 SaaS  
**数据库方案：** 待 Stage 0 验证，PostgreSQL 为候选

---

## 1. 文档目标

本文定义 Hippora SaaS 的系统架构、租户模型、数据隔离、服务部署、任务处理、身份权限和商业化基础设施。

SaaS 不是简单地把 Desktop 版本部署到云端。

它需要面向多用户、多 Agent、多项目和团队协作场景，建立独立的服务端架构。

## 2. 产品定位

Hippora SaaS 是面向开发者、AI Agent 产品团队和企业的 Cognitive Infrastructure 服务。

核心价值：

- 为多个 Agent 提供统一记忆能力。
- 在授权范围内共享和管理知识。
- 支持长期记忆和知识演化。
- 提供统一 API、SDK 和 MCP 接入。
- 提供可观测、可管理、可计量的认知基础设施。

## 3. SaaS 架构原则

1. 与 Desktop 共享领域模型和核心认知逻辑。
2. 独立建设 SaaS 身份、租户、权限和运营系统。
3. 所有数据访问必须具备租户边界。
4. 在线检索与后台处理隔离。
5. 任务执行具备幂等、重试和失败恢复能力。
6. 按实际规模演进，不提前微服务化。
7. 支持未来不同租户的存储和模型策略。
8. 商业计量不应侵入 Cognitive Core 的领域逻辑。

## 4. 总体架构

```mermaid
flowchart TD
    A[Agent / Customer Application] --> B[API Gateway]
    B --> C[Authentication]
    C --> D[Tenant and Permission Resolver]
    D --> E[Application Services]

    E --> F[Cognitive Core]

    F --> G[Memory Retrieval]
    F --> H[Memory Formation]
    F --> I[Memory Lifecycle]
    F --> J[Context Assembly]
    F --> K[Consolidation]

    F --> L[Storage Port]
    F --> M[Model Port]
    F --> N[Search Port]

    L --> O[Server Database]
    M --> P[Model Providers]
    N --> Q[Search / Vector Infrastructure]

    E --> R[Job Queue]
    R --> S[Background Workers]

    E --> T[Usage Metering]
    T --> U[Quota and Billing]

    V[Admin Console] --> W[Management APIs]
    W --> E
```

## 5. 部署架构

初期建议采用模块化单体 + 独立 Worker。

逻辑组件：

- API Service
- Application Service
- Cognitive Core
- Background Worker
- Database
- Search Infrastructure
- Model Gateway
- Admin Console
- Billing / Metering

不要求每个逻辑模块都部署为独立微服务。

当吞吐量、团队边界或独立扩缩容需求足够明确时，再考虑拆分。

## 6. 多租户模型

建议采用以下层级：

```text
Platform
  |
  +-- Tenant
        |
        +-- Workspace
              |
              +-- Project
                    |
                    +-- Agent
                          |
                          +-- Memory
```

### Platform

Hippora SaaS 平台。

### Tenant

付费客户或独立组织。

### Workspace

组织内部的协作空间。

### Project

具体项目或业务上下文。

### Agent

接入 Hippora 的 AI Agent。

### Memory

具体记忆记录。

这些层级是逻辑模型，不要求所有层级在首版都向用户开放。

## 7. 数据隔离

首版可以评估共享数据库、共享 Schema、Tenant ID 隔离方案。

如果采用 PostgreSQL，应考虑：

- tenant_id 强制过滤。
- 数据库访问层统一注入租户条件。
- Row-Level Security（RLS）作为纵深防御手段。
- 唯一约束包含租户维度。
- 索引考虑 tenant_id。
- 后台任务必须携带 Tenant Context。

不能只依赖前端传入 tenant_id。

租户身份必须从经过验证的认证上下文中取得。

### 隔离测试

必须测试：

- 用户 A 不能访问租户 B。
- Agent A 不能访问未授权 Project。
- 向量检索不能跨租户。
- 全文检索不能跨租户。
- 缓存不能跨租户。
- 后台任务不能跨租户。
- 导出接口不能跨租户。

## 8. 数据库策略

PostgreSQL 是当前候选方案。

需要验证：

- 多租户数据组织。
- 并发读写。
- 事务能力。
- JSON 数据支持。
- 索引能力。
- 全文检索。
- 向量检索扩展。
- 备份恢复。
- 迁移能力。
- 运维成本。

是否采用 pgvector 或独立向量检索服务，需要结合 Stage 0 的数据规模和检索实验确定。

不要因为 PostgreSQL 支持某个扩展就默认必须使用它。

## 9. 存储架构

SaaS 使用独立的 Storage Adapter。

Cognitive Core 仍然通过 Repository Port 访问数据。

建议保留以下抽象：

- MemoryRepository
- SourceRepository
- EntityRepository
- RelationRepository
- MemoryVersionRepository
- JobRepository
- EmbeddingRepository
- TransactionManager

租户隔离逻辑应在服务端数据访问层和授权层共同实现。

## 10. 身份与权限

建议分为：

### Authentication

负责确认调用方身份。

支持方向：

- API Key。
- OAuth 2.0。
- OIDC。
- 用户登录。
- 服务账号。

具体支持方式按照首版客户需求确定。

### Authorization

负责确认调用方可以执行什么操作。

建议权限对象：

- Tenant
- Workspace
- Project
- Agent
- Memory

权限动作：

- read
- write
- update
- delete
- manage
- export

### Service Account

为 Agent 和服务器间调用提供独立身份。

API Key 应支持：

- 创建。
- 查看基本元数据。
- 轮换。
- 撤销。
- 作用域限制。
- 使用记录。

密钥明文原则上只在创建时展示一次。

## 11. Model Gateway

SaaS 需要统一管理模型调用。

建议分为：

- Tenant Model Configuration
- Provider Adapter
- Model Router
- Usage Metering
- Cost Control
- Retry / Timeout
- Provider Health

模型配置策略可考虑：

1. 用户自带 API Key（BYOK）。
2. 平台提供模型资源。
3. 企业自建模型 Endpoint。

首版具体商业策略待产品决策。

必须将不同租户的密钥和模型配置隔离。

## 12. Background Processing

后台 Worker 负责：

- Memory Formation。
- Extraction。
- Deduplication。
- Conflict Analysis。
- Embedding。
- Indexing。
- Consolidation。
- Expiration。
- Cleanup。

要求：

- Tenant Context。
- 幂等键。
- 重试策略。
- 死信处理。
- 任务超时。
- 任务优先级。
- 任务监控。

当任务队列积压时，应保护在线 Retrieval 的资源。

## 13. API Gateway

API Gateway 负责：

- 身份验证。
- 请求限流。
- 租户解析。
- 请求大小限制。
- API 版本路由。
- 统一错误处理。
- Request ID。
- 审计信息。

不应将核心记忆判断逻辑放在 Gateway 中。

## 14. 用量计量与商业化

SaaS 需要为商业运营建立用量计量。

建议记录：

- API Request Count
- Memory Write Count
- Memory Read Count
- Embedding Usage
- LLM Token Usage
- Consolidation Jobs
- Storage Usage
- Active Agents
- Team Members

### 计量原则

- 业务操作与计费事件分离。
- 计量记录具备幂等性。
- 计量数据可追溯。
- 不允许通过客户端伪造计费结果。
- 计量失败不能静默丢失。
- 免费额度和套餐规则由独立 Billing 模块管理。

初期不建议将套餐复杂度引入 Cognitive Core。

## 15. SaaS 管理控制台

建议逐步提供：

### Tenant Management

- 组织信息。
- 用户管理。
- Workspace 管理。
- 权限管理。

### Agent Management

- Agent 注册。
- API Key。
- 接入状态。
- 用量统计。

### Memory Inspector

- 记忆查看。
- 来源追踪。
- 记忆状态。
- 版本历史。
- 删除管理。

### Usage & Billing

- API 用量。
- Token 用量。
- 存储用量。
- 配额。
- 账单。

### Operations

- 系统状态。
- Worker 状态。
- 错误日志。
- 检索延迟。
- 模型调用状态。

## 16. 可用性与容灾

需要建立：

- 数据库定期备份。
- 恢复演练。
- 服务健康检查。
- Worker 健康检查。
- 请求超时。
- 模型 Provider 故障降级。
- 队列积压监控。
- 关键数据审计。

具体 RPO、RTO 和 SLA 应在商业化阶段结合部署预算确定，不在本阶段虚构承诺。

## 17. Desktop 与 SaaS 共享边界

| 模块 | 是否共享 |
|---|---|
| Domain Model | 共享 |
| Cognitive Core | 共享 |
| Formation Logic | 共享 |
| Retrieval Logic | 共享 |
| Lifecycle Logic | 共享 |
| Context Assembly | 共享 |
| Evaluation Logic | 共享 |
| Storage Adapter | 独立实现 |
| Identity | 独立实现 |
| Tenant Management | SaaS 专属 |
| Billing | SaaS 专属 |
| Admin Console | 独立实现 |
| Deployment | 独立实现 |

## 18. SaaS 演进路线

### SaaS Stage A — 基础云服务

- 用户认证。
- Tenant 管理。
- API Key。
- 云端 Memory API。
- 基础检索。
- 基础用量统计。

### SaaS Stage B — 团队能力

- Workspace。
- Project。
- 多 Agent。
- 共享记忆。
- 细粒度权限。
- 管理控制台。

### SaaS Stage C — 商业化

- 套餐。
- 配额。
- 计费。
- 账单。
- BYOK。
- 平台模型资源。

### SaaS Stage D — 企业能力

- 企业 SSO。
- 审计。
- 私有部署选项评估。
- 数据保留策略。
- 企业管理 API。

## 19. Stage 0 待验证事项

1. PostgreSQL 是否满足目标数据模型。
2. 是否采用共享 Schema。
3. 是否需要 RLS。
4. 向量索引采用 PostgreSQL 扩展还是独立服务。
5. Desktop 与 SaaS 的领域代码如何共享。
6. Tenant Context 如何贯穿异步任务。
7. Model Gateway 的配置边界。
8. SaaS Worker 的最小部署架构。

## 20. 架构结论

Hippora SaaS 应成为独立商业化产品，而不是 Desktop 的简单云端版本。

它共享 Hippora 的核心认知能力，但需要独立建设租户、身份、权限、用量、计费和运营体系。

初期仍应采用模块化单体，待真实业务规模和隔离需求明确后再演进为分布式架构。