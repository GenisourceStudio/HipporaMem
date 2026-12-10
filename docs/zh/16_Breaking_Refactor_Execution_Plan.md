### Stage 2 — Core Memory Engine：第一条纵向能力链已实现

- **Memory Lifecycle**：Create / Get / Update / Archive / Restore / Soft Delete。
- **Memory Operation**：写入 Memory 与 Operation Ledger 保持同一事务；使用请求指纹检测幂等键被不同请求复用。
- **Privacy**：已删除记忆的幂等重放只返回不含正文的 Tombstone，防止删除后重放重新暴露内容。
- **Memory Graph**：Relation 创建、查询、幂等重放；关系与 Operation 原子提交；禁止连接不存在或已删除的 Memory。
- **Retrieval**：SQLite FTS5 关键词召回、明确 Scope 过滤、可配置且有上限的图扩展；所有图邻居再次进行 Scope 与生命周期检查。
- **Context Assembly**：增加可注入 Token Estimator 的 Context Bundle，按预算选择 Memory，并返回 EstimatedTokens / Truncated / MemoryIDs。
- **Architecture Tests**：禁止 Core 生产代码依赖旧 app、SQLite Adapter、Agent、HTTP、MCP、Domain Policy 或 Extension 实现。

目前 Retrieval 仍未完成 Vector Retrieval、RRF 多路融合、独立 Reranker、关系类型策略和 Memory Merge；Stage 2 仍未整体完成。

### Stage 3 — Agent Adapter：基础链路和 Core 首次接入已实现（真实本机联调未完成）

- **Adapter Contract**：定义 SessionRef、Cursor、RawRecord、ReadBatch、SessionEvent、SourceLocator、AgentAdapter、CheckpointStore、EventProcessor。
- **Agent Runtime**：支持 Discovery、逐 Session / RawRecord 增量同步；单条 RawRecord 所有事件成功后才推进 Cursor；Core 写入成功但 Checkpoint 保存失败时通过稳定 EventID 安全重放。
- **Source Integrity**：要求稳定 Source Fingerprint；检测已读前缀改写、截断、替换、非递增 Cursor 和不匹配的 Source Locator。
- **SQLite Checkpoint Store**：独立的 `adapter_schema_migrations` 与 `adapter_checkpoints`，与 Core 共用 SQLite 文件但不属于 Core Schema；不保存 RawRecord Payload 或 SessionEvent 正文。
- **Pi Adapter**：只读读取 Pi JSONL Session，采用字节 Offset + SHA-256 前缀 Cursor，支持完整行、最大行大小、Source Fingerprint、路径边界和文件改写检测。首期 Normalizer 支持 user/assistant 文本、tool result、compaction、branch summary、custom message；默认排除 Thinking、图片 Base64 和 Tool Call 参数。
- **Memory Extractor**：新增窄化的 Core `MemoryExtractor` Port 和 Anthropic/Flowrig 协议 Adapter；通过 HTTP Stub 测试结构化输入、JSON 解析、Candidate 校验和无效响应处理，不调用真实模型服务。
- **Agent Event Processor**：把 Unified Session Event 交给 Domain Policy 与 Memory Extractor，校验 Candidate 后调用 Core Memory Service；候选按确定性顺序规范化，使用 EventID + Candidate 序号构造幂等键。
- **隐私边界**：workspace_path 只用于 Project Policy Scope 匹配，不发送给 LLM、不写入 Memory Metadata；Provider 自由格式 Metadata 默认不持久化；Raw Session 文本不写入 Core。
- **合成 E2E**：Pi JSONL → Runtime → Policy → Extractor → Core Memory Service → SQLite → FTS Retrieval；同时验证 Project / Companion 两种策略、Scope、幂等重放和源文件只读。

边界说明：上述 E2E 使用合成 Pi JSONL Fixture 和 Fake Extractor。尚未在用户本机真实 Session 文件上做只读联调；也尚未完成 HTTP/MCP Runtime Cutover，因此不能宣称已完成完整生产集成。

### Stage 4 — Domain Policy：最小策略和静态 Registry 已实现

- **Policy Contract**：定义 Name、ShouldProcess、ResolveScope、ExtractionGuidance、ValidateCandidate。
- **Static Registry**：显式注册 Project Development 和 Emotional Companion；重复策略名、未知策略会报错；没有动态插件加载。
- **Project Development**：支持 project_fact、decision、constraint、task、progress、bug、lesson_learned；可通过通用 workspace_path 元数据映射 Project ID，未知路径拒绝静默归属。
- **Emotional Companion**：使用 Personal Scope；首期只处理用户直接消息，避免把 Assistant 输出或工具结果当成用户事实；支持 user_preference、personal_context、relationship_context、important_event、experience、goal。
- **共享验证**：两个策略使用同一个 Core Memory Service、SQLite Schema、Operation Ledger 和 Retrieval Engine；通过合成 Pi E2E 验证 Scope 隔离和 Memory Type 边界。

当前两套 Policy 是可运行的最小基线，尚未完成复杂的多 Agent Policy Routing、Policy 版本管理和高级类型演进。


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
