# Core HTTP Runtime Integration — Stage 6.2.5

## 目标与边界

本阶段增加独立的 hippora-core HTTP Runtime 入口，将 Core-backed HTTP API 接入真实运行进程，同时保持旧版 cmd/hippora、旧版 HTTP API 与其默认监听地址不变。

- 新入口：go run ./cmd/hippora-core --config /path/to/config.yaml
- Core 默认关闭；必须显式设置 core_server.enabled: true。
- Core 使用独立 SQLite 文件，默认路径为 ~/.hippora/core.db，不复用旧版数据库。
- Core 默认监听 127.0.0.1:8788。
- 不将 loopback 视为身份认证边界；所有 Core API 请求仍需 Bearer Token。
- 本阶段 HTTP-only Runtime 不启动 Pi Session Sync、LLM Extraction 或 Agent Worker；这些能力仍由完整 Agent Orchestrator 负责。

## 配置

在配置文件中显式启用 Core Runtime：

~~~yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
~~~

相对路径按配置文件所在目录解析；凭据 Registry 支持 ~ 展开。启用 Core 时，addr、db_path 和 credential_registry 都必须有效。credential_registry 不提供默认值，避免误以为服务已配置认证身份。

## 启动顺序与安全边界

1. 加载配置并检查显式启用开关。
2. 检查 Registry 路径配置。
3. 调用 LoadFileAuthorizer 校验 Registry；无效、缺失、权限不安全或空凭据 Registry 均终止启动。
4. 打开独立 Core SQLite WAL 数据库并初始化 Core schema。
5. 将非 nil Authorizer 注入 NewCore。
6. 启动独立 HTTP Listener。
7. 收到 SIGINT/SIGTERM 后先关闭 HTTP Listener，再关闭 Core Storage。

凭据加载发生在打开数据库和监听端口之前。任何认证配置错误都不会降级为匿名服务。

## 运行时架构

~~~text
cmd/hippora-core
  ├── Config (explicit opt-in)
  ├── FileAuthorizer (agents.json)
  ├── Core Runtime
  │    ├── SQLite Core Storage (WAL)
  │    ├── Memory Application
  │    └── Retrieval Application (FTS5)
  └── Core HTTP Server (/api/v2)
~~~

HTTP-only Core Runtime 实现 transport-neutral application.API，但不伪装提供 Agent Session Sync；调用 Sync 会明确返回不支持错误。未来完整 Agent Runtime 可继续通过同一 API 接入 HTTP/MCP。

## 旧版服务兼容

cmd/hippora 未增加 Core listener，也不会因配置中出现 core_server 而自动启动新服务。旧版 server.addr、旧版 API 路由及其行为保持不变。Core HTTP Runtime 必须通过独立命令显式启动。

## 验证范围

- Core Runtime 组合测试覆盖 Memory Create/Get、FTS5 Recall、关闭后拒绝请求，以及明确不支持 Agent Sync。
- HTTP 集成测试覆盖 Registry 先于数据库加载、缺失/错误 Bearer Token 拒绝、有效 Token 认证、个人 Scope 写入，以及不同 Agent 之间的 Scope 隔离（项目 Scope 凭据不能检索个人记忆）。
- Config 测试覆盖默认关闭、独立监听配置、相对路径解析和 Registry 的 home 路径展开。
- CI 负责最终编译、测试、vet 与 Race Detector 验收。
- 本阶段尚不声称完成真实 Pi Agent 端到端联调。
