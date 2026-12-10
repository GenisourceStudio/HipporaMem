## 14. 当前执行状态

### Stage 0 — Repository Audit & Blueprint：已完成

- 已基于重构分支当前 HEAD 审计主要目录、调用链、SQLite Schema、Storage Ports、HTTP/MCP 入口和代表性测试。
- 已新增 [仓库审计与模块处置报告](20_Repository_Audit_And_Module_Disposition.md)（中英文）。
- PR #29 是唯一重构 PR，所有阶段均持续提交到 `refactor/breaking-cognitive-core`。

### Stage 1 — Foundation Reconstruction：核心基础设施已实现

- 新建独立 `internal/core/domain`：Memory、Scope、MemoryRelation、MemoryOperation。
- 新建 `internal/core/ports`：Repository、UnitOfWork、Transaction、MigrationRunner、CoreStorage。
- 新建独立 `internal/adapters/sqlitecore`，不复用旧版 SQLite Store。
- Core Schema：`memories`、`memory_relations`、`memory_operations`、`memory_fts`、Migration Metadata。
- SQLite WAL、Foreign Keys、Busy Timeout；本地数据库文件限制为 `0600`。
- 写事务使用 `BEGIN IMMEDIATE`，避免并发写事务发生 Deferred Transaction 锁升级失败。
- FTS5 通过事务内 SQLite Trigger 与 Memory 写入/更新/删除保持一致。
- 旧原型数据库明确拒绝打开，不兼容旧 Schema、不迁移旧数据；Core Schema 自身使用版本化 Migration。
- 已覆盖事务回滚、幂等操作、旧库拒绝、v1→v2 Migration、并发写入、文件权限、FTS 和 Schema 所有权边界测试。

### Stage 2 — Core Memory Engine：第一条纵向能力链已实现

- **Memory Lifecycle**：Create / Get / Update / Archive / Restore / Soft Delete。
- **Memory Operation**：写入 Memory 与 Operation Ledger 保持同一事务；使用请求指纹检测幂等键被不同请求复用。
- **Privacy**：已删除记忆的幂等重放只返回不含正文的 Tombstone，防止删除后重放重新暴露内容。
- **Memory Graph**：Relation 创建、查询、幂等重放；关系与 Operation 原子提交；禁止连接不存在或已删除的 Memory。
- **Retrieval**：SQLite FTS5 关键词召回、明确 Scope 过滤、可配置且有上限的图扩展；所有图邻居再次进行 Scope 与生命周期检查。
- **Architecture Tests**：禁止 Core 生产代码依赖旧 app、SQLite Adapter、Agent、HTTP、MCP、Domain Policy 或 Extension 实现。

目前 Retrieval 是首期可验证实现：尚未完成 Vector Retrieval、RRF 多路融合、独立 Reranker、Graph 关联类型策略和 Token-Budget Context Assembly；Stage 2 仍未整体完成。

### 验证状态

- Commit `62d4267` 对应 GitHub Actions：`go test ./...`、`go test -race ./...`、`go vet ./...` 全部通过。
- 随后新增 v1→v2 Migration、Operation 完整性、删除重放隐私和 Architecture/Schema Boundary 测试；当前 HEAD 的 CI 正在验证，不能提前视为通过。
- 新 Core 尚未接入 HTTP/MCP Runtime；旧运行时仍待后续替换。
- Agent Adapter 尚未实现真实 Session 文件 Discovery / Reader / Parser / Normalizer / Checkpoint。

### 下一步

1. 以最新 HEAD CI 结果验收 Migration、Operation 和 Architecture Boundary 测试。
2. 补齐 Memory Merge / Lifecycle 边界、检索评分与 Context Assembly。
3. 冻结 Agent Adapter Contract，随后实现首个真实 Agent Session Adapter。
4. 建立 Project Development 与 Emotional Companion 两个 Domain Policy，共用同一 Core。
5. 最后再实现独立 Extensions 和 HTTP/MCP Runtime Cutover。
