## 14. 当前执行状态

### 已完成

**Stage 0 — Repository Audit & Blueprint**
- 已完成当前分支代码树、主要调用链、SQLite Schema、Storage Port、HTTP/MCP 入口和代表性测试的静态审计。
- 已新增 [仓库审计与模块处置报告](20_Repository_Audit_And_Module_Disposition.md)。
- PR #29 作为唯一重构 PR，所有阶段持续提交到 `refactor/breaking-cognitive-core`。

**Stage 1 — Foundation Reconstruction（第一批基础设施）**
- 已新增独立的 `internal/core/domain`：Memory、Scope、MemoryRelation、MemoryOperation。
- 已新增 `internal/core/ports`：Repository、UnitOfWork、Transaction、MigrationRunner 和 CoreStorage 契约。
- 已新增 `internal/adapters/sqlitecore`：全新 SQLite Core Adapter，不复用旧版 Store。
- 新 Schema 仅包含 Core 所有的 `memories`、`memory_relations`、`memory_operations`、`memory_fts` 和 Migration Metadata。
- FTS5 由 SQLite Trigger 与 Memory 写入/更新/删除保持事务一致。
- SQLite 启用 WAL、Foreign Keys、Busy Timeout；普通本地数据库文件权限限制为 `0600`。
- 对识别出的旧原型数据库明确拒绝打开，不提供旧 Schema 兼容或数据迁移。
- 已覆盖事务回滚、Operation 幂等、关系外键、FTS 一致性、Migration 重复执行、旧库拒绝、并发写入和数据库文件权限测试。

### 验证状态

- Commit `2ed9f66` 的 GitHub Actions：`go test ./...`、`go test -race ./...`、`go vet ./...` 全部通过。
- 安全权限和并发压力测试属于随后追加的提交，须以当前 HEAD 对应的最新 CI 结果作为最终验收。
- 新 Core Adapter 尚未接入旧 HTTP/MCP Runtime；旧实现保留为待替换代码，不代表新旧运行时已完成切换。

### 下一步

1. 完成本批新增安全与并发测试的最新 CI 验证。
2. 补齐 Core Storage 的边界/架构测试与错误语义。
3. 开始 Stage 2：Memory Lifecycle、Graph、Operation Service 和基础 Retrieval。
4. 再通过 Agent Adapter Runtime 引入真实 Session，不恢复持久化 Unified Event Store。
