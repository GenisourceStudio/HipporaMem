# Core MCP 配置与凭据加载加固 — Stage 6.3.22

## 目标

强化新 Core HTTP / MCP Runtime 的 Credential Registry 读取边界、注册表结构完整性和 MCP Token 注入规则，确保密钥文件始终在受限目录与文件权限下被读取，凭据变更行为可预测。

## Credential Registry 安全读取

`LoadFileAuthorizer` 与凭据管理命令共用同一严格读取路径：

- 父目录必须是实际目录而非符号链接，且不能授予 group / other 权限（通常为 0700）。
- 注册表必须是权限为 0600 的普通文件。
- 在支持的 Unix 平台上使用 `O_NOFOLLOW` 打开最终文件路径分量，避免符号链接替换；其他平台使用文件描述符与路径的身份复核。
- 从已经校验的文件描述符读取同一份快照，避免此前 Authorizer 校验和管理命令二次读取之间的路径替换窗口。
- 注册表最大 1 MiB、最多 4096 个 Credential；超限在 JSON 解析前拒绝。
- 保持严格 JSON 字段校验、版本校验、Token Digest 格式和 Scope 校验，并拒绝重复 Token Digest 与重复 Subject。

原始 Token 只在创建或轮换成功时一次性返回给调用者；Registry 仅持久化 SHA-256 Digest。

## MCP Token 注入契约

- 新 Core MCP 只从进程环境变量 `HIPPORA_AGENT_TOKEN` 读取凭据。
- 不增加命令行 Token 参数；未知的 `--token` 参数会在启动阶段失败。
- 空白、首尾空白或包含空格 / Tab / 换行的 Token 在打开 Core SQLite 前拒绝。
- Token 不写入配置文件、启动日志或 MCP stdout；诊断错误不包含 Token 内容。

## 轮换与撤销生效语义

FileAuthorizer 在进程启动时载入经过校验的不可变凭据快照。创建、轮换、撤销更新 Registry 后，**必须重启对应 Core HTTP / MCP 进程**，新凭据才会进入进程内 Authorizer。当前不提供文件监视或进程内热刷新；Stage 6.3.16 的新进程轮换 / 撤销 E2E 继续作为回归门槛。

## 验证覆盖

- 文件权限：拒绝权限开放的 Registry 父目录、符号链接目录、宽权限注册表文件和 Registry 文件符号链接。
- 结构完整性：拒绝超大文件、未知 JSON 字段、无效版本、无效 Digest、重复 Digest、重复 Subject 及非法 Scope。
- Token 契约：拒绝缺少 Token、空白 Token、含空白 Token 和命令行 Token 参数。
- 生命周期：验证轮换后旧 Token 无效、新 Token 有效，撤销后已撤销 Token 无效，其他 Agent 不受影响。
- 日志 / 协议边界：Token 不进入日志；启动失败时 MCP stdout 保持为空。

## 运维建议

将 Registry 放在用户私有目录（例如 `~/.hippora/agents.json`），目录权限设为 0700，文件权限设为 0600。通过 Pi MCP Server 的 `env` 显式传递 `HIPPORA_AGENT_TOKEN`；不要把 Token 写进 `mcp.json` 明文、Shell 历史、命令行或版本控制。Agent Token 应分别签发、按最小 Scope 授权，并在疑似泄露后轮换。

