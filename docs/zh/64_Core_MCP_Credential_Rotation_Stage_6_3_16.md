# Core MCP 凭证轮换与撤销验收 — Stage 6.3.16

## 目标

验证 Core MCP 独立进程在凭证注册表更新并重启后，能够正确执行凭证轮换与撤销。

## 验收规则

- 轮换前，原凭证可正常调用 MCP 工具。
- 轮换会替换指定 Subject 的 Token 摘要，同时保留原 Scope 授权。
- 新 Core MCP 进程加载更新后的注册表后，旧 Token 必须失效，新 Token 必须有效。
- 撤销指定 Subject 后，新进程必须拒绝该 Subject 的 Token。
- 撤销一个 Subject 不影响其他 Subject 的凭证。
- 认证失败继续返回经过清理的通用错误，不泄露提交的 Token。

## 自动化覆盖

子进程测试启动真实 Core MCP 命令入口，使用临时 SQLite 数据库和私有 Credential Registry，通过 stdio MCP 工具调用验证原凭证、轮换后的凭证、已撤销凭证和未受影响的其他凭证。

## 运行时边界

File Authorizer 在 Core MCP 进程启动时加载凭证注册表快照。因此轮换和撤销对新启动的进程生效；更新注册表后必须重启 Core MCP 进程。本阶段不声称支持实时监视注册表或进程内动态刷新凭证。
