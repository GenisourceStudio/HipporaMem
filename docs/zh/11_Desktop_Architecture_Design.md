# Hippora — Desktop 单机版架构设计

**文档版本：** v1.0  
**文档状态：** 架构设计草案  
**产品形态：** 开源单机版  
**目标平台：** macOS 优先，后续支持 Windows / Linux  
**核心数据库：** SQLite

---

## 1. 文档目标

本文定义 Hippora Desktop 单机版的运行架构、模块划分、数据存储、进程模型、配置管理和本地部署方式。

Desktop 是 Hippora 的首个落地形态，主要面向个人开发者和 AI Agent 使用者。

核心目标：

1. 在个人电脑上运行完整的 Memory Foundation。
2. 不依赖 Hippora 云端账号或托管服务。
3. 支持本地 Agent 接入。
4. 使用 SQLite 保存核心记忆数据。
5. 支持用户自行配置 LLM 和 Embedding Provider。
6. 尽可能降低安装、升级和维护成本。
7. 让同一台电脑上的多个 Agent 复用同一套核心记忆能力。

## 2. 产品定位

Hippora Desktop 是一个本地运行的 AI Cognitive Engine。

它不是聊天客户端，也不是新的 Agent Runtime。

它为现有 Agent 提供独立的记忆和认知能力。

典型使用方式：

```text
WorkBuddy / Claude Code / Other Agents
                  |
                  v
             Hippora API
                  |
                  v
             Cognitive Core
                  |
          +-------+-------+
          |               |
          v               v
      SQLite DB       Model Adapter
          |               |
          v               v
      Local Index    LLM / Embedding
```

Agent 继续负责任务规划、推理和工具执行。Hippora 负责记忆形成、管理、检索和上下文提供。

## 3. 设计原则

### 3.1 Local-first

核心记忆数据默认保存在本地。

### 3.2 Offline-capable

不需要 LLM 的基础查询、记忆浏览和管理功能，应尽可能在离线状态下工作。

需要远程模型的能力在网络不可用时允许降级或暂停。

### 3.3 SQLite as Initial Adapter

SQLite 是 Desktop 的初始存储实现。

Cognitive Core 不直接依赖 SQLite。

### 3.4 User-controlled Model

用户可以自行配置模型服务，包括：

- Provider
- Base URL
- API Key
- Model
- Embedding Model
- 超时和调用参数

### 3.5 Minimal Infrastructure

首版不引入 Redis、Kafka、Kubernetes 等基础设施。

## 4. 推荐运行架构

建议采用本地服务进程 + 桌面管理界面的架构。

```mermaid
flowchart TD
    A[Desktop UI] --> B[Local Application Service]
    C[External Agent] --> D[Local HTTP API / MCP]
    D --> B

    B --> E[Application Layer]
    E --> F[Cognitive Core]

    F --> G[Storage Port]
    F --> H[Model Port]
    F --> I[Search Port]

    G --> J[SQLite Adapter]
    H --> K[LLM Provider Adapter]
    I --> L[FTS / Vector Adapter]

    E --> M[Local Job Worker]
    M --> F

    J --> N[Local Data Directory]
    L --> N
```

Desktop UI 与核心服务应通过明确接口通信。

不要将所有业务逻辑写入前端。

## 5. 进程模型

首版建议采用两个逻辑进程：

### 5.1 Desktop Application

负责：

- 用户界面。
- 首次运行配置。
- Agent 接入管理。
- 模型配置。
- 记忆浏览与管理。
- 运行状态展示。
- 日志查看。

### 5.2 Hippora Local Service

负责：

- HTTP API。
- MCP Server。
- Application Services。
- Cognitive Core。
- SQLite 访问。
- 本地任务 Worker。
- 检索和上下文组装。

是否将 API 与 Worker 拆成独立操作系统进程，留待性能与稳定性验证后决定。

首版不必为了架构整洁强制拆分多个进程。

## 6. 技术栈选择原则

本项目当前以 Mac 为主要开发环境。

具体 UI 框架和桌面容器需要通过 Stage 0 验证。

建议优先考虑：

- 桌面容器：Wails 或其他成熟跨平台方案。
- 本地服务：Go 或其他适合长期维护的后端语言。
- 数据库：SQLite。
- API：HTTP / JSON。
- Agent 协议：MCP。
- 本地任务：数据库任务表 + Worker。
- 日志：结构化本地日志。

如果沿用 Wails，应明确 Wails 负责桌面外壳和前后端通信，不应让其绑定 Cognitive Core 的领域模型。

## 7. 本地数据目录

建议将数据和应用程序分离。

逻辑目录：

```text
Hippora/
├── config/
│   ├── app.yaml
│   ├── providers.yaml
│   └── integrations.yaml
│
├── data/
│   ├── hippora.db
│   ├── indexes/
│   ├── embeddings/
│   └── cache/
│
├── logs/
│   ├── app.log
│   └── worker.log
│
└── backups/
```

实际路径应遵循各操作系统的用户数据目录规范。

macOS 应优先使用 Application Support 等标准目录，不应把数据库放在应用安装目录中。

## 8. 数据存储策略

### 8.1 SQLite

保存：

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Job
- Retrieval Trace
- Evaluation Run

### 8.2 全文索引

评估 SQLite FTS5。

重点验证中文分词和检索效果。

### 8.3 向量索引

当前单机版将向量序列化后保存在 SQLite 的 memory_vectors 表中，多个 HTTP / MCP 进程共享同一份向量索引。

要求：

- 使用 Embedding Model ID 区分不同模型版本。
- 写入和删除随 Memory 生命周期同步更新。
- 启动时检查并补建缺失向量。
- 向量候选必须在规范 Memory 表上重新执行 Scope / 生命周期过滤。
- 不同 Embedding Model 的向量不能混合比较。

当前采用 SQLite 本地精确相似度扫描，不依赖外部向量服务或 SQLite 向量扩展。未来是否需要 ANN，依据实际本地数据规模和性能测试决定。

## 9. 模型配置

建议支持多个 Provider Profile。

配置项：

| 字段 | 说明 |
|---|---|
| provider_id | Provider 标识 |
| provider_type | Provider 类型 |
| base_url | 服务地址 |
| api_key_ref | 密钥引用 |
| chat_model | 对话模型 |
| embedding_model | Embedding 模型 |
| timeout | 超时时间 |
| enabled | 是否启用 |

API Key 不应以明文写入普通配置文件或日志。

优先使用操作系统密钥存储能力。

## 10. 本地 API

建议默认只监听本机回环地址。

例如：

- 127.0.0.1
- ::1

不应默认监听所有网卡。

如果用户需要局域网访问，应提供显式配置和访问认证。

本地 API 仍然需要身份验证或访问令牌，不能认为本机调用天然可信。

## 11. MCP 接入

Desktop 应支持本地 MCP Server。

MCP 工具应映射到统一 Application Services。

建议首批能力：

- ingest_event
- create_memory
- search_memories
- get_memory
- update_memory
- delete_memory
- build_context

具体 MCP Tool Schema 由 API / SDK / MCP 规范文档定义。

## 12. 本地后台任务

首版采用 SQLite Job Table + Worker。

后台任务包括：

- Extraction
- Classification
- Deduplication
- Embedding
- Index Update
- Conflict Analysis
- Expiration
- Consolidation

任务要求：

- 幂等。
- 可重试。
- 支持超时。
- 支持失败状态。
- 支持应用重启后恢复。
- 删除任务必须重新检查目标记忆状态。

## 13. 启动与关闭

启动流程：

1. 加载配置。
2. 检查数据目录。
3. 检查数据库版本。
4. 执行必要迁移。
5. 初始化 Storage Adapter。
6. 初始化 Model Adapter。
7. 初始化 Index Adapter。
8. 恢复未完成任务。
9. 启动本地 API。
10. 启动 Worker。
11. 加载 Desktop UI。

关闭流程：

1. 停止接受新任务。
2. 等待短时间内可完成的事务。
3. 保存任务状态。
4. 释放数据库连接。
5. 停止服务进程。

不能在应用关闭时将未完成任务错误标记为成功。

## 14. 备份与恢复

首版至少支持：

- 数据库备份。
- 配置备份。
- 数据恢复。
- 备份完整性检查。

需要注意：

- 数据库备份应使用安全的一致性备份方式。
- 向量索引位于 SQLite 的 memory_vectors 表中并随数据库备份；它仍是派生数据，缺失时可以从规范 Memory 数据重建。
- API Key 不应默认进入普通备份。
- 恢复后需要检查 Schema 和索引版本。

## 15. 升级机制

升级过程：

1. 检查当前版本。
2. 备份数据库。
3. 执行 Migration。
4. 检查关键表和索引。
5. 启动新版本。
6. 失败时提示恢复方案。

Migration 必须有版本号，不应通过启动时自动修改未知结构。

## 16. 可观测性

Desktop Inspector 至少展示：

- 服务运行状态。
- 数据库状态。
- 记忆数量。
- 后台任务数量。
- 失败任务数量。
- 模型配置状态。
- 最近模型调用耗时。
- 最近检索耗时。
- Token 使用量。
- 本地存储占用。

## 17. Desktop 首版范围

包含：

- 本地服务。
- SQLite Adapter。
- 基础 Memory CRUD。
- Memory Formation。
- Hybrid Retrieval 的首版实现。
- 基础 Context Assembly。
- 本地 Worker。
- HTTP API。
- MCP Server。
- 模型配置。
- Memory Inspector。
- 数据备份与恢复。

暂不包含：

- 团队共享记忆。
- 云端托管和多用户组织管理。
- 订阅与计费。
- 分布式任务队列。
- 企业级管理控制台。
- 完整多数据库支持。

## 18. Stage 0 验收条件

Desktop 架构进入正式开发前，应验证：

1. Mac 本地服务可以稳定启动。
2. SQLite 数据库可以正确创建和迁移。
3. Storage Port 不依赖 SQLite 类型。
4. 本地 API 可以被测试 Agent 调用。
5. MCP 可以正常调用核心工具。
6. Worker 可以处理任务并在重启后恢复。
7. 模型 Provider 可以切换。
8. FTS 和向量检索方案可以比较。
9. 数据可以备份和恢复。
10. 本地数据和密钥具有基本保护。

## 19. 架构结论

Hippora Desktop 应采用 Local-first 的模块化单体架构。

SQLite 是首个存储适配器，本地 Worker 负责异步记忆处理，HTTP API 和 MCP 是 Agent 接入入口。

首版应优先确保数据可靠性、检索质量和本地运行稳定性，而不是追求复杂的桌面基础设施。