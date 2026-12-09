# Hippora

面向 AI Agent 的认知基础设施（Cognitive Engine）。首版聚焦 **Memory Foundation**：让 AI Agent 能记忆、检索、演进知识，而不是存储原始对话。

> 产品名「Hippora」为暂定。详细设计见 `docs/`（`zh/` 中文、`en/` 英文）。

## 当前状态

**Stage 0 — 技术验证 · 完成 ✅**

- [x] Go 工程骨架（模块化单体分层）
- [x] 配置加载（yaml + 默认值，网关地址可配）
- [x] 领域模型核心对象 + Storage Port + SQLite Adapter
- [x] 记忆写入闭环：事件 → 规则过滤 → LLM 抽取（Flowrig 网关）→ 校验 → 持久化
- [x] 后台 Worker 异步化（jobs 表 + 租约认领 + 幂等重试 + 崩溃恢复）
- [x] 检索闭环：FTS5 trigram + 中文 bigram 回退 + Scope/生命周期过滤 + RRF + Context Bundle + Token 预算
- [x] 记忆 CRUD API（create/get/update/delete，逻辑删除 + 版本管理）
- [x] MCP Server（stdio JSON-RPC，6 个工具复用同一 app 服务）
- [x] Evaluation Harness（固定数据集 + Precision@K/Recall@K/MRR/nDCG + 作用域隔离）
- [x] 向量检索 + 混合检索（Vector Port + 本地词法向量 + RRF 融合）
- [x] 语义去重 + 冲突/生命周期（级联去重 + LLM 关系判定 + 状态机：supersede/conflict 等）
- [x] 实体与关系（Entity/Relation/memory_entities 表 + LLM 实体提取 + 实体检索）
- [x] 备份恢复 + 数据管理（VACUUM INTO 一致性备份 + integrity_check 验证 + 离线恢复）
- [x] 记忆检查器 CLI（hippora-inspector：list/show/edit/rm/entities/entity）
- [x] ADR 固化 Stage 0 实测结论（ADR-016~020）

## Stage 0 已验证结论（已固化为 ADR-018~020）

- **FTS5 中文检索**：默认 `unicode61` 不切中文；`trigram` 可切 ≥3 字中文但 2 字无效，故 <3 字中文查询走 bigram 回退。
- **向量检索**：Flowrig 网关当前无 embedding 模型，故用**本地词法向量**（bigram 哈希稀疏向量，纯 Go、无依赖）作基线，通过 `Vector Port` 可插拔接口预留——后续接真实 embedding 模型只需换 adapter，检索管线不变。
- **后台任务**：DB 任务表 + 租约认领，崩溃后可恢复（已实测）。

## 目录结构

```
cmd/hippora/          HTTP 服务入口
cmd/hippora-mcp/      MCP 服务入口（stdio）
cmd/eval/             评测 Harness 入口
cmd/hippora-admin/    数据管理（备份/验证/恢复/列表）
cmd/hippora-inspector/ 记忆检查器 CLI（浏览/查看/编辑/删除）
internal/
  config/             配置加载
  domain/             统一领域模型
  storage/            Storage Port
  adapters/sqlite/    SQLite 实现（含 FTS5 检索）
  adapters/llm/       Flowrig 网关客户端
  app/                Application Services（Ingest/Retrieval/Memory/Worker/Resolver）
  httpapi/            HTTP API
  mcp/                MCP Server
  eval/               评测框架
docs/zh  docs/en/     产品/架构文档
```

## 运行

```bash
go run ./cmd/hippora        # HTTP 服务（127.0.0.1:8787）
go run ./cmd/hippora-mcp    # MCP 服务（stdio）
go run ./cmd/eval -k 10     # 评测 Harness
go run ./cmd/hippora-admin backup [dir]   # 备份
go run ./cmd/hippora-admin verify <备份.db>  # 完整性检查
go run ./cmd/hippora-admin restore <备份.db> # 恢复（须先停服务）
go run ./cmd/hippora-inspector list       # 浏览记忆
go run ./cmd/hippora-inspector show <id>  # 查看记忆详情
```

配置文件示例见 [`config.example.yaml`](config.example.yaml)。未提供配置文件时使用内置默认值（Flowrig 网关 `http://127.0.0.1:3425`）。

> **存储格式变更提示：** 当前版本采用新的个人记忆 Scope 模型，不兼容早期原型版本创建的 SQLite 文件。升级时请删除旧数据库文件（默认 `./data/hippora.db`）后重新启动。本阶段不提供旧数据迁移。

```bash
# 健康检查
curl http://127.0.0.1:8787/health

# 提交事件
curl -X POST http://127.0.0.1:8787/api/v1/events \
  -H "Content-Type: application/json" -H "Idempotency-Key: d1" \
  -d '{"event_type":"conversation.completed","scope":{"agent_id":"a","project_id":"p"},"source":{"source_type":"conversation","source_ref":"s/1"},"content":{"text":"用户确认 Desktop 使用 SQLite。"}}'

# 创建/读取/更新/删除记忆
curl -X POST http://127.0.0.1:8787/api/v1/memories -H "Content-Type: application/json" -d '{"scope":{"agent_id":"a","project_id":"p"},"content":"...","cognitive_type":"semantic","content_category":"project_fact"}'
curl "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=a&project_id=p"
curl -X PATCH http://127.0.0.1:8787/api/v1/memories/{id} -H "Content-Type: application/json" -d '{"scope":{"agent_id":"a","project_id":"p"},"content":"..."}'
curl -X DELETE "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=a&project_id=p"

# 检索 / 构建上下文
curl -X POST http://127.0.0.1:8787/api/v1/memories/search -H "Content-Type: application/json" -d '{"query":"SQLite","scope":{"agent_id":"a","project_id":"p"}}'
curl -X POST http://127.0.0.1:8787/api/v1/context/build -H "Content-Type: application/json" -d '{"task":"...","scope":{"agent_id":"a","project_id":"p"},"token_budget":3000}'
```

## 测试

```bash
go test ./...
```

## 路线图

见 `docs/zh/15_Roadmap.md`。Stage 0 分 4 轮，现已全部完成：

1. **Round 1**（完成）工程骨架 + 领域模型 + SQLite
2. **Round 2**（完成）记忆写入闭环
3. **Round 3**（完成）检索闭环 + 上下文组装
4. **Round 4**（完成）API + MCP + 评测雏形

下一阶段为 **Stage 1 — Personal Memory Foundation**（个人记忆基础设施）。产品边界、跨 Agent 共享原则与本地存储约束见 [`docs/zh/00_Product_Baseline.md`](docs/zh/00_Product_Baseline.md) 和 [`docs/en/00_Product_Baseline.md`](docs/en/00_Product_Baseline.md)。
