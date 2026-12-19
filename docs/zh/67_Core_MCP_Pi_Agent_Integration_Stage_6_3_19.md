# Core MCP 真实 Pi Agent 集成验收 — Stage 6.3.19

## 验收目标

在 CI 中使用正式发布的 Pi CLI 与 Pi SDK，而不是只使用通用 MCP Inspector，验证 Pi 自己的 MCP 配置加载、stdio 连接、工具发现、工具包装与真实 Core MCP 调用。

本阶段不调用真实 LLM 推理 API，因此证明的是 Pi MCP Client/SDK 与 Core MCP 的真实集成，不声称完成自主 Agent 推理，也不声称已在用户本机 Pi 安装上完成手动验收。

## 自动化验收

`scripts/test-core-mcp-pi.sh` 在隔离临时目录中执行：

1. 创建权限受限的 Credential Registry、个人 Scope 凭证与独立 Core SQLite 配置，并构建 `hippora-core-mcp`。
2. 将固定版本 `@earendil-works/pi-coding-agent@1.9.0` 安装到临时目录；通过 `PI_CODING_AGENT_DIR` 指向隔离的 Pi Agent 配置目录，不读取或修改用户的 Pi 配置。
3. 写入真实 Pi `mcp.json` stdio 配置，设置 `HIPPORA_AGENT_TOKEN` 环境变量占位符。
4. 执行 `pi mcp list --json`，校验 Pi CLI 报告服务器已连接，且发现的工具名称与 Core MCP 七个工具完全一致。
5. 创建 Pi SDK Session，加载内置 `createMcpExtension()`，验证 Pi SDK 注册的七个工具均为可调用工具，并直接执行 Pi MCP Extension 暴露的 ToolDefinition。测试捕获实际创建的 Pi `StdioTransport`，在每个 Session 结束时显式关闭 transport 子进程，再释放 Session。
6. 通过 Pi 自身的 MCP StdioTransport / McpClient / 参数 Schema 适配链路，实际执行 Create、Get、Recall、Update、Archive、Restore、Delete；验证个人凭证不能写入未授权 Project Scope。
7. 关闭旧 Pi Session 后轮换凭证，再启动全新 Pi Session，验证旧 Token 被拒绝、新 Token 被接受；撤销后再次验证被撤销 Token 被拒绝，其他 Agent 的凭证仍然有效。

所有 Core MCP 子进程、Pi 配置、数据库、Token 和日志均限于 CI 临时目录；测试结束后删除。脚本不输出原始 Agent Token。

## Pi 工具执行边界

SDK 测试直接执行 Pi MCP Extension 注册的 ToolDefinition，不通过模型生成 tool call，也不触发真实 LLM API。Pi SDK 的 `AgentSession.dispose()` 不等同于宿主交互模式发出的 `session_shutdown` 事件，因此测试显式关闭捕获到的 Pi stdio transports，确保不会遗留 MCP 子进程。这样可以验收 Pi 生产 MCP Extension 使用的 StdioTransport、McpClient、Schema 适配及 Core MCP 实际授权/业务调用，但不能替代完整模型推理链路的验证。

Core MCP 目前只有七个 Tools 能力；Resources 与 Prompts 不在本阶段的验收范围。

## 本机手动验收

在实际 Pi 环境中仍建议执行一次：

- 将本机 `hippora-core-mcp` 二进制、Core 配置和 Agent Token 写入 Pi 的 `mcp.json`。
- 启动 Pi，执行 `/mcp` 检查 `hippora-core` 连接状态与七个工具。
- 通过一次真实 Agent 会话触发 Recall 与 Create/Get/Update 等工具，确认模型调用链路、用户授权和 UI 展示符合预期。

CI 无法访问用户本机 Pi 配置、会话目录或实际模型服务，因此不把这一步标记为已完成。
