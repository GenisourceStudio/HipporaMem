# Hippora

[English](README_EN.md)

面向个人用户的本地 AI Agent 记忆基础设施（Personal Memory Infrastructure）。Hippora 在一台个人电脑上提供一份统一的长期记忆空间，让多个本地 AI Agent 能够共享个人记忆，同时保留项目与 Agent 专属边界。

> 产品名 Hippora 仍为暂定名称。产品与架构基线见 [中文文档](docs/zh/00_Product_Baseline.md) / [English docs](docs/en/00_Product_Baseline.md)。

## 产品模型

- **一个本地用户、一份个人记忆空间、一个本地 SQLite 数据库。**
- 多个 AI Agent 通过 HTTP API 或 MCP 接入同一个 Hippora 实例。
- Personal / Global 记忆默认跨 Agent 共享。
- Project 记忆只对相同 Project 上下文可见。
- Agent-private 记忆只对指定 Agent 可见。
- AgentID 用于来源追踪和 Agent-private 范围判断，不代表记忆所有权，也不是经过认证的身份凭据。
- 所有连接到同一数据库的进程共享记忆、来源数据、事件队列和持久化向量索引。

当前开源版本只面向单机、单用户场景，不包含账号中心、组织、租户、订阅计费或 SaaS 云端控制面。

## 功能状态

**Memory Foundation 技术验证已完成，当前进入单机开源版本打磨阶段。**

- [x] Go 模块化单体工程结构
- [x] 个人记忆领域模型和 SQLite Storage Adapter
- [x] 多 Agent Scope：Personal / Project / Agent-private
- [x] 跨 Agent 个人全局记忆共享
- [x] 事件接入、异步记忆形成、幂等重试和后台 Worker
- [x] FTS5 全文检索、中文短词回退、向量检索和混合检索
- [x] SQLite 持久向量索引，支持不同 HTTP / MCP 进程共享
- [x] 记忆去重、冲突处理、版本和生命周期管理
- [x] Entity / Relation 及实体检索
- [x] HTTP API 与 MCP Server
- [x] Memory Inspector CLI
- [x] SQLite 备份、校验与恢复
- [x] Go 单元测试、Race 检测和 go vet CI

## 前置条件

- Go 工具链：使用与仓库 `go.mod` 中声明版本兼容的 Go 工具链。
- SQLite：通过 Go SQLite 驱动提供，无需单独安装 SQLite 命令行工具。
- LLM 网关：事件自动抽取和摘要需要一个 Anthropic Messages 兼容接口；默认示例连接本机 Flowrig 网关。没有可用 LLM 网关时，显式记忆 CRUD 和关键词检索仍可使用，但后台抽取任务无法成功完成。
- 向量嵌入：默认使用内置 `lexvec`，无需外部服务。也可以配置本机 Ollama 和 `nomic-embed-text` 使用语义向量。
- 对话摘要归纳：通过 `summary.enabled: true` 可选启用，默认关闭。启用后 HTTP 与 MCP 接入会将对话轮次追加到同一 SQLite 摘要队列；由运行中的摘要触发器原子消费并创建摘要任务。

## 快速开始

在仓库根目录执行：

```bash
git clone https://github.com/GenisourceStudio/HipporaMem.git
cd HipporaMem

go version

mkdir -p ~/.hippora
cp config.example.yaml ~/.hippora/config.yaml
```

打开 `~/.hippora/config.yaml`，按实际环境修改：

- `gateway.base_url`：Flowrig 或其他兼容 Anthropic Messages API 的网关地址。
- `gateway.token`：该网关的访问令牌；也可通过 `HIPPORA_GATEWAY_TOKEN` 环境变量提供，环境变量优先级更高。
- `gateway.model`：网关可用的模型 ID。
- `storage.db_path`：默认 `./hippora.db`，相对于配置文件所在目录解析。使用同一配置文件的 HTTP / MCP 进程会打开同一份数据库。
- `embedding.provider`：代码默认 `lexvec`；示例配置（config.example.yaml）已设为 `ollama` + `bge-m3`（RET-005 混合检索准入模型，配 cross-encoder reranker 达 0.9633 Recall@10）。
- `core_server.vector_enabled` / `core_server.reranker.enabled`：示例配置已设为 `true`；启用前需先跑 `cmd/core-vector-rebuild -model bge-m3` 建向量，并启动 `python3 scripts/reranker_service.py --port 8765`。若不想用可改回 `false`。

默认数据库位置为 `~/.hippora/hippora.db`。Hippora 会自动创建数据库目录和文件。若使用自定义配置文件中的相对数据库路径，该路径始终以配置文件目录为基准，而不是以进程当前工作目录为基准。

## 构建

```bash
mkdir -p bin

go build -o bin/hippora ./cmd/hippora
go build -o bin/hippora-mcp ./cmd/hippora-mcp
go build -o bin/hippora-admin ./cmd/hippora-admin
go build -o bin/hippora-inspector ./cmd/hippora-inspector
```

## 运行 HTTP 服务

```bash
./bin/hippora --config ~/.hippora/config.yaml
```

默认只监听 `127.0.0.1:8787`。

多个本地 Agent 可以通过 HTTP API 访问同一服务。不要将监听地址改为 `0.0.0.0` 后直接暴露到局域网或公网；当前版本没有提供远程访问认证体系。

健康检查：

```bash
curl http://127.0.0.1:8787/health
```

## 接入 MCP Agent

MCP Server 使用 stdio。不同 Agent 的 MCP 配置文件格式可能不同，以下是常见的 `mcpServers` 配置结构；将二进制和配置文件路径替换为本机绝对路径：

```json
{
  "mcpServers": {
    "hippora": {
      "command": "/absolute/path/to/HipporaMem/bin/hippora-mcp",
      "args": [
        "--config",
        "/absolute/path/to/.hippora/config.yaml"
      ]
    }
  }
}
```

每个 Agent 的 MCP 客户端可以启动自己的 Hippora MCP 进程。只要它们使用同一个配置文件，就会访问同一份 SQLite 记忆、事件队列和持久化向量索引。MCP 进程会启动后台 Worker，负责消费事件接入产生的记忆形成任务。

## HTTP API 示例

提交事件（需要可用的 LLM 网关完成后台抽取）：

```bash
curl -X POST http://127.0.0.1:8787/api/v1/events \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: event-001" \
  -d '{
    "event_type": "conversation.completed",
    "scope": {"agent_id": "agent-a", "project_id": "project-1"},
    "source": {"source_type": "conversation", "source_ref": "session/001"},
    "content": {"text": "用户确认 Hippora 的单机版使用 SQLite，并由多个 Agent 共享个人记忆。"}
  }'
```

创建、读取、更新和删除记忆：

```bash
# Create
curl -X POST http://127.0.0.1:8787/api/v1/memories \
  -H "Content-Type: application/json" \
  -d '{"scope":{"agent_id":"agent-a","project_id":"project-1"},"content":"项目使用 Go。","cognitive_type":"semantic","content_category":"project_fact"}'

# Get：Project / Agent-private 记忆需要提供请求上下文
curl "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=agent-a&project_id=project-1"

# Update：请求体必须包含 scope
curl -X PATCH http://127.0.0.1:8787/api/v1/memories/{id} \
  -H "Content-Type: application/json" \
  -d '{"scope":{"agent_id":"agent-a","project_id":"project-1"},"content":"项目使用 Go 1.27。"}'

# Delete：通过 query 参数传入请求上下文
curl -X DELETE "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=agent-a&project_id=project-1"
```

检索：

```bash
curl -X POST http://127.0.0.1:8787/api/v1/memories/search \
  -H "Content-Type: application/json" \
  -d '{"query":"项目使用什么语言？","scope":{"agent_id":"agent-b","project_id":"project-1"}}'
```

Agent B 在相同 Project 上下文中可以检索 Agent A 写入的 Personal / Global 和同项目记忆；Agent-private 记忆仍受 AgentID 限制。

## 数据管理

```bash
# 备份（默认写入 ./backups）
./bin/hippora-admin --config ~/.hippora/config.yaml backup

# 校验备份
./bin/hippora-admin --config ~/.hippora/config.yaml verify <backup.db>

# 恢复（必须先停止所有 Hippora HTTP / MCP 进程）
./bin/hippora-admin --config ~/.hippora/config.yaml restore <backup.db>

# 浏览 / 查看 / 编辑 / 删除记忆
./bin/hippora-inspector --config ~/.hippora/config.yaml list
./bin/hippora-inspector --config ~/.hippora/config.yaml show <memory-id>
```

当前版本不提供早期原型数据库的数据迁移。若从不兼容的原型版本升级，请先备份需要保留的数据，并按当前版本说明重新初始化数据库；不要直接让新版本打开旧数据库。

## 安全边界

- HTTP 服务默认仅监听回环地址。
- 当前没有账号体系或远程 API 身份认证。
- AgentID 是本地请求上下文，不是密码或可信身份凭据；同一台电脑上的进程可以伪造 AgentID。
- Scope 规则用于正常 Agent 接入流程中的逻辑可见性控制，不是抵御恶意本地进程的安全沙箱。
- 不要把包含个人记忆的 SQLite 数据库或备份文件提交到 Git。

## 测试

```bash
go test ./...
go test -race ./...
go vet ./...
```

## 文档

## 重构架构（Breaking Refactor）

本仓库正在进行 Breaking Refactor。新的目标架构和执行计划以以下文档为准：

- [重构总体架构（中文）](docs/zh/15_Breaking_Refactor_Architecture.md)
- [重构执行计划（中文）](docs/zh/16_Breaking_Refactor_Execution_Plan.md)
- [Memory Consolidation Stage 5.1（中文）](docs/zh/16_Memory_Consolidation_Stage_5_1.md)
- [仓库审计与模块处置（中文）](docs/zh/20_Repository_Audit_And_Module_Disposition.md)
- [Refactor Architecture (English)](docs/en/15_Breaking_Refactor_Architecture.md)
- [Refactor Execution Plan (English)](docs/en/16_Breaking_Refactor_Execution_Plan.md)
- [Memory Consolidation Stage 5.1 (English)](docs/en/16_Memory_Consolidation_Stage_5_1.md)
- [Repository Audit & Module Disposition (English)](docs/en/20_Repository_Audit_And_Module_Disposition.md)

当前提交建立架构与执行基线，不代表生产代码重构已完成。

- [产品基线（中文）](docs/zh/00_Product_Baseline.md)
- [产品基线（English）](docs/en/00_Product_Baseline.md)
- [PRD（中文）](docs/zh/02_PRD.md)
- [系统架构（中文）](docs/zh/10_System_Architecture.md)
- [API 设计（中文）](docs/zh/13_API_Design.md)
- [安全与隐私（中文）](docs/zh/14_Security_And_Privacy.md)

## 许可证

本项目采用 [Apache License 2.0](LICENSE)（SPDX 标识符：`Apache-2.0`）。使用、修改和分发本项目时，请遵守许可证中的条款与条件。
