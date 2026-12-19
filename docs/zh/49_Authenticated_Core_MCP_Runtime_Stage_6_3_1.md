# Stage 6.3.1 — Authenticated Core MCP Runtime

## 目标

新增独立的 Core MCP stdio 入口，使 MCP 与 Stage 6.2.5 的 Core HTTP 使用同一套 Core Application API、SQLite Core 数据库和 Agent Credential Registry。旧版 `cmd/hippora-mcp` 保持不变，避免在 MCP Cutover 尚未验收前破坏旧 Agent 集成。

## 入口与配置

启动命令：

```bash
HIPPORA_AGENT_TOKEN="<provisioned-agent-token>" go run ./cmd/hippora-core-mcp --config ~/.hippora/config.yaml
```

配置复用 `core_server`：

```yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
```

MCP 使用 stdio，不会监听 HTTP 端口；`addr` 仅为复用配置完整性校验。Token 只能通过 `HIPPORA_AGENT_TOKEN` 环境变量传入，不允许放在命令行参数中。Credential Registry 仍由 `hippora-credentials` 管理。

## 安全模型

- MCP 通过与 HTTP 相同的 `FileAuthorizer` 和 SHA-256 Token Registry 验证 Agent。
- MCP 工具参数不能声明或扩大可读 Scope；Recall 的可见 Scope 完全来自 Credential grants。
- Create 必须命中明确的 writable Scope。
- Get/Delete 先读取目标 Memory，再校验其 Scope；越权访问不返回 Memory 内容。
- 未配置 Authorizer 或 Token 时，Server 启动失败；不提供匿名回退。
- MCP stdio 是本地进程边界；Token 不写入日志或 CLI 参数。

## 首批工具

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_delete_memory`

本阶段暂不暴露 Update、Archive、Restore、Agent Session Sync、Ingestion、Dreaming 或 Consolidation。后续阶段逐项补齐并验证操作语义。

## 测试与验收

- 使用真实 Credential Registry 验证 MCP Principal 解析。
- Recall 只能使用 Credential grants 中的 Scope。
- 无写权限时 Create 在调用 Core API 前被拒绝。
- 越权 Get 不返回目标 Memory。
- 严格拒绝未知工具参数字段。
- Push CI 与 PR CI 必须在最新 HEAD 上通过，包括 Race Detector 和 go vet。

## 非目标

- 不替换或删除旧版 `cmd/hippora-mcp`。
- 不改变 HTTP Runtime 或旧版 SQLite Schema。
- 不在本阶段宣称完成 MCP Inspector / Pi Agent 真实客户端联调。
