# Core HTTP 凭据运行时刷新与撤销语义 — Stage 6.3.24
## 目标
让独立 Core HTTP Runtime 与 Core MCP 使用一致的 Credential Registry 热刷新语义。HTTP 服务无需重启即可接纳新 Token、拒绝已轮换或撤销的 Token，并在 Registry 暂时无效后自动恢复。
## 运行时行为
- 启动时使用 `NewReloadingFileAuthorizer` 严格加载并验证初始 Registry；验证失败时不打开 Core SQLite。
- 运行期间每 1 秒刷新不可变授权快照，并通过原子指针发布。
- Token 轮换后，旧 Token 在下一次刷新后被拒绝；新 Token 在刷新后即可使用，无需重启 HTTP 服务。
- Subject 撤销后，其请求在下一次刷新后被拒绝；其他 Subject 的授权保持有效。
- Registry 丢失、权限不安全、JSON 无效或结构校验失败时，快照立即清空，所有认证请求 fail closed。
- Registry 恢复有效后，下一次刷新自动恢复授权。重复刷新错误合并记录，恢复时记录一次。
- 已经通过授权检查的在途请求不会被中断；撤销边界是下一次授权检查。
## 生命周期
`OpenHTTP` 创建运行时 Context 并启动刷新循环。Close 会取消刷新循环、等待其退出，再关闭 Core SQLite；Close 可重复调用。
## 与 Core MCP 的区别
Core HTTP 每个请求携带 Bearer Token，Registry 刷新后新 Token 可直接使用。Core MCP 的 `HIPPORA_AGENT_TOKEN` 固定在子进程启动时，采用新 Token 仍需宿主更新环境并重启对应 MCP 子进程。
## 验证
启动时无效 Registry 不会创建 Core 数据库。HTTP Handler 集成测试覆盖运行中轮换、旧 Token 拒绝、新 Token 接入、Registry 损坏后的 fail-closed 和有效 Registry 恢复；保留 Bearer、Scope 授权及跨 Scope 隔离测试。CI 验证 `go test ./...`、`go test -race ./...` 与 `go vet ./...`。
## 边界
刷新周期为 1 秒；正常本地文件系统条件下，轮换 / 撤销延迟约不超过一个周期，不提供跨文件系统强一致性保证。不终止已通过授权的在途请求。本阶段不改变 HTTP API 契约、监听地址、数据库布局或 Legacy HTTP Runtime。
