# Stage 6.1 — Unified Application API

## 决策

建立统一、与传输协议无关的 Application API，供 HTTP、MCP、CLI 和未来本地客户端共享。Transport 不得自行组装 Core Service、Repository、SQLite Adapter、Agent Runtime 或模型 Provider。

## 首期接口

统一接口覆盖 Memory 创建、读取、更新、归档、恢复、逻辑删除，多路 Recall，以及 Agent Session Sync。Consolidation 生命周期暂不直接暴露给 Transport，待请求、审批和执行语义统一后再纳入。

Composition Root 实现该接口并负责生命周期检查。Core Application Service 作为内部实现细节。

## 安全边界

当前 Core 的 GetMemory 和 Recall 尚未实现调用者授权。因此该接口仅是可信进程内部边界，不是已认证的公共 API。HTTP/MCP 切换时必须先解析调用者身份与可见 Scope；不得将缺省 Scope 解释为无限制访问。

## 验收范围

- 接口不依赖 HTTP、MCP 或具体 Adapter。
- Composition Root 通过编译期接口断言。
- Orchestrator.Close 后所有接口调用均拒绝执行。
- 本阶段不切换 HTTP/MCP，也不删除旧 Runtime 或 Schema。
