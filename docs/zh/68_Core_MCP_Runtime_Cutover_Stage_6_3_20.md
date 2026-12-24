# Core MCP Runtime 切换与旧版兼容策略 — Stage 6.3.20

## 目标

明确新旧 MCP Runtime 的职责、配置、工具契约与数据边界，为 Agent 客户端迁移提供可执行路径；在迁移验收完成前保留旧入口，避免破坏仍在使用旧工具的客户端。

本阶段完成的是 **MCP 侧的规范入口确认与弃用兼容策略**，不是删除旧 Runtime，也不是把旧工具静默代理到新 Core。

## Runtime 清单与最终定位

| 入口 | 当前职责 | 配置 / 存储 | 本阶段状态 |
|---|---|---|---|
| `cmd/hippora-core-mcp` | 新 Core Application API 的规范 MCP 入口；提供七个受 Scope 授权的 Memory Tools | `core_server.*`、`HIPPORA_AGENT_TOKEN`、独立 Core SQLite 和 Credential Registry | 规范入口，继续扩展和维护 |
| `cmd/hippora-mcp` | 旧 `internal/app` Runtime；包含事件摄取、LLM 抽取、Embedding / Vector、Worker、可选摘要触发及旧 Memory Tools | `storage.*`、`gateway.*`、`embedding.*`、`summary.*`；使用旧版 SQLite Schema | 已标记 deprecated，兼容窗口内保留，不自动重定向 |

旧入口启动时会向 **stderr** 输出弃用警告，明确新入口、数据库隔离、工具契约差异和无自动迁移。MCP JSON-RPC stdout 不写入警告，避免破坏 stdio 协议。

## 工具与能力兼容边界

新 Core MCP 暴露七个工具：

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`
- `hippora_core_delete_memory`

工具参数中的 Scope 必须落在 Agent Credential Registry 授予的读写范围内。新入口不从请求参数中信任任意 Agent 身份。

旧 MCP 工具以旧 `internal/app` 领域模型和事件摄取链路为基础。尤其旧 `hippora_ingest_event` 所依赖的 LLM Extraction、异步 Worker 和摘要队列，不等同于 Core Memory CRUD / Recall。因此：

1. 旧工具名称和参数不能仅通过重命名实现等价迁移。
2. 新 Core MCP 不提供旧事件摄取、LLM 抽取或旧 Worker 的隐式替代；需要这些能力的客户端必须保留旧链路或接入独立 Agent Runtime。
3. 新旧运行时不进行双写，也不在启动时互相代理。
4. 客户端切换时必须重新检查工具调用语义、Scope 权限与幂等键行为。

## 配置与数据隔离

旧 Runtime 使用 `storage.db_path`；新 Core MCP 使用 `core_server.db_path` 和 `core_server.credential_registry`，并要求 `HIPPORA_AGENT_TOKEN`。两者不能指向同一个 SQLite 文件。

推荐的新 Core MCP 配置：

~~~yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
~~~

`core_server.enabled` 必须显式设为 `true`。Credential Registry 在 Runtime 启动时加载；修改或轮换凭据后，按现有设计重启 MCP 进程以刷新 Authorizer 快照。Agent Token 应通过 Pi / 宿主进程的环境变量注入，不应放入命令行参数或提交到仓库。

## 迁移步骤

1. 备份旧版数据库；在确认不再需要旧内容前，不要覆盖或删除它。
2. 单独初始化 Core 数据库和 Credential Registry，为每个 Agent 配置最小必要的 Read / Write Scope。
3. 在本机配置中启用 `core_server`，设置独立的 `core_server.db_path` 与 Registry 路径。
4. 通过宿主进程环境向新 MCP 注入 `HIPPORA_AGENT_TOKEN`。
5. 将目标 Agent 的 MCP server command 从 `hippora-mcp` 切换为 `hippora-core-mcp`，并重新配置工具名称与参数。
6. 对真实调用进行验收，尤其检查旧事件摄取 / 抽取工作流是否已由其他组件承接。

**不提供旧 SQLite Schema 到 Core Schema 的自动迁移，也不提供旧工具到新工具的自动映射。** 若仍需历史记忆，应在保留备份的前提下另行设计经过校验的导出 / 导入流程；不能把旧数据库路径直接填入 `core_server.db_path`。

## 旧 Runtime 删除门槛

旧 `cmd/hippora-mcp` 在本阶段继续保留。后续删除必须作为独立 Breaking Change 阶段完成，至少满足：

- 新工具契约与客户端迁移指南稳定，并通过真实客户端验收。
- 旧事件摄取、LLM 抽取、Worker、摘要等仍被需要的能力已有明确承接方案。
- 已盘点仓库配置、脚本和文档中的旧入口引用。
- 旧数据库备份与不迁移边界已向使用者明确说明。
- 删除提交通过完整 CI，且不隐式修改 HTTP Runtime 或旧数据库内容。

本阶段不宣称用户本机 Pi 配置已经迁移；Stage 6.3.19 的 CI 验收也不替代实际用户环境手动验收。

## 自动化验证

- 旧 Runtime 的弃用警告通过专门测试验证，且日志目标为 stderr logger。
- 旧命令仍参与 Go 构建，运行路径和旧依赖未被删除。
- Core MCP 的 Pi CLI / SDK 七工具集成、凭据轮换与撤销继续由 Stage 6.3.19 脚本验收。
- 最终 Go CI、Race Detector、Vet 与 Core MCP Interoperability 结果以本阶段提交 SHA 对应的 GitHub Actions 为准。
