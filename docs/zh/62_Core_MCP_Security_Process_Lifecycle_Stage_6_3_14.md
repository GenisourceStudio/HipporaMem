# Core MCP 安全与进程生命周期验收 — Stage 6.3.14

## 验收目标

验证独立 Core MCP stdio 进程在正常退出、传输异常和凭证失败时的行为，并确认 Agent Token 不进入协议输出或诊断日志。

## 凭证与配置边界

- Agent Token 通过进程环境变量 `HIPPORA_AGENT_TOKEN` 注入，不应放入命令行参数。
- Credential Registry 应位于仅当前用户可访问的私有目录；签发凭证时使用受限文件权限。
- Core MCP 启动时先验证配置、Token 和 Credential Registry，再打开 Core SQLite Runtime。
- 认证失败向 MCP Client 返回通用的 `authentication failed`，不返回原始 Token 或内部凭证细节。
- 不要将 Token、Registry 内容或完整环境变量写入日志、工单或版本库。

## stdio 与进程生命周期

- stdout 专用于 MCP JSON-RPC 消息；启动日志及进程错误写入 stderr。
- 收到干净 EOF 时正常退出，不额外输出协议数据。
- 截断消息、超限消息和 stdout 写入失败作为传输错误返回。
- Runtime 在 `run` 生命周期结束时通过 defer 关闭；即使 Serve 返回错误，也执行关闭逻辑。
- 启动阶段验证失败时，不应创建或打开 Core 数据库。

## 自动化覆盖

`cmd/hippora-core-mcp` 测试覆盖：

1. 子进程 stdout/stderr 隔离及 JSON-RPC 响应格式。
2. Token 缺失时非零退出，且 stdout 为空。
3. 无法读取 Credential Registry 时在打开 Runtime 前失败。
4. 认证失败时 Token 不出现在 stdout 或 stderr，Client 只收到通用错误。
5. 干净 EOF 正常退出；截断 stdio 输入返回错误，Runtime 关闭路径仍被执行。

这些测试不声称验证操作系统信号驱动的优雅取消。当前 stdio 读取是阻塞读取，单靠 Context 取消不能中断一个正在阻塞的 Reader；信号/取消传播需要单独的 transport 生命周期设计。

## 本阶段不覆盖

本阶段不声称实现进程守护、自动重启、跨平台服务管理、密钥管理器集成或真实 Pi/LLM 推理验证。生产部署仍应使用用户级权限、私有目录和受控环境变量注入。
