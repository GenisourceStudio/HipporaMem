### Stage 2 — Core Memory Engine：第一条纵向能力链已实现

- **Memory Lifecycle**：Create / Get / Update / Archive / Restore / Soft Delete。
- **Memory Operation**：写入 Memory 与 Operation Ledger 保持同一事务；使用请求指纹检测幂等键被不同请求复用。
- **Privacy**：已删除记忆的幂等重放只返回不含正文的 Tombstone，防止删除后重放重新暴露内容。
- **Memory Graph**：Relation 创建、查询、幂等重放；关系与 Operation 原子提交；禁止连接不存在或已删除的 Memory。
- **Retrieval**：SQLite FTS5 关键词召回、明确 Scope 过滤、可配置且有上限的图扩展；所有图邻居再次进行 Scope 与生命周期检查。
- **Context Assembly**：增加可注入 Token Estimator 的 Context Bundle，按预算选择 Memory，并返回 EstimatedTokens / Truncated / MemoryIDs。
- **Architecture Tests**：禁止 Core 生产代码依赖旧 app、SQLite Adapter、Agent、HTTP、MCP、Domain Policy 或 Extension 实现。

目前 Retrieval 仍未完成 Vector Retrieval、RRF 多路融合、独立 Reranker、关系类型策略和 Memory Merge；Stage 2 仍未整体完成。

### Stage 3 — Agent Adapter：基础链路和首个格式 Adapter 已实现（端到端未完成）

- **Adapter Contract**：定义 SessionRef、Cursor、RawRecord、ReadBatch、SessionEvent、SourceLocator、AgentAdapter、CheckpointStore、EventProcessor。
- **Agent Runtime**：支持 Discovery 后逐 Session 同步、逐 RawRecord 处理；同一 RawRecord 的全部事件处理成功后才推进 Cursor。处理成功但 Checkpoint 保存失败时通过稳定 EventID 安全重放。
- **Source Integrity**：要求稳定 Source Fingerprint；检测源文件前缀被改写、截断、替换和非递增 Cursor。
- **SQLite Checkpoint Store**：使用独立的 `adapter_schema_migrations` 与 `adapter_checkpoints`；与 Core 共用 SQLite 文件，但不属于 Core Schema。Checkpoint 不包含 RawRecord Payload 或 SessionEvent 正文。
- **Pi Adapter 初版**：读取 Pi Agent JSONL Session；支持增量读取、完整行判断、偏移 + SHA-256 前缀 Cursor、Source Fingerprint、路径边界校验。Normalizer 首期支持 user/assistant 文本、tool result、compaction、branch summary、custom message；默认跳过 Thinking、图片数据和 Tool Call 参数。
- **测试**：覆盖合成 JSONL Discovery、增量追加、未完成尾行、前缀改写检测、超长记录限制、文本块过滤、Source Locator、只读不修改源文件及 Checkpoint 恢复。

边界说明：目前是 Adapter / Runtime / Checkpoint 的独立实现与合成 Fixture 验证。尚未把 Pi Runtime 接入 Core Memory Orchestrator，也没有使用用户本机真实 Session 文件完成端到端验收；不能宣称已完成完整 Pi Agent 生产集成。其他 Agent 仍需要各自 Adapter 和格式测试。

### 验证状态

- Commit `84a8cef` 对应 GitHub Actions：`go test ./...`、`go test -race ./...`、`go vet ./...` 全部通过，包含 Pi JSONL Fixture 测试。
- 随后追加 Pi JSONL 单行内存上限和双语架构文档更新；当前 HEAD 的 CI 正在验证，不能提前视为通过。
- 新 Core 尚未接入 HTTP/MCP Runtime；旧运行时仍待后续替换。

### 下一步

1. 验收最新 HEAD 的完整 CI。
2. 定义 Core EventProcessor / Memory Orchestrator，使 Adapter Event 能经 Domain Policy 和 Model Provider 形成 Memory。
3. 用脱敏或合成 Pi Session Fixture 完成 Adapter → Runtime → Orchestrator → Core SQLite → Retrieval 的 E2E 测试；再在本机完成真实 Session 只读验证。
4. 完成 Vector/RRF/Rerank 与关系策略等 Stage 2 未完成项。
5. 建立 Project Development 与 Emotional Companion 两个 Domain Policy，共用同一 Core。
6. 最后实现独立 Extensions 和 HTTP/MCP Runtime Cutover。
