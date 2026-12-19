> **任务状态权威来源：** 请以 [Master Implementation Backlog](17_Master_Implementation_Backlog.md) 为准。本执行计划仅维护近期阶段顺序和实施边界。

### Stage 2 — Core Memory Engine：基础能力和可选 Vector 路径已实现（高级排序仍未完成）

- **Memory Lifecycle**：Create / Get / Update / Archive / Restore / Soft Delete；Memory 规范数据与 Operation Ledger 原子提交，幂等键使用请求指纹。
- **Memory Graph**：Relation 创建、查询、幂等重放；不存在或已删除的 Memory 不能成为新 Relation 端点。
- **FTS5 Retrieval**：Core SQLite Trigger 保持 Memory FTS 索引同步；基于明确 Visible Scope 检索。
- **Multi-route + RRF**：默认 FTS5；可选 Route 统一通过 Core Port 接入，RRF 以排名融合，不比较不同 Route 的原始分数；每路候选融合前再次过滤 Scope / lifecycle。
- **Graph Expansion**：融合后进行有界深度和扇出扩展；每个邻居再次校验 Scope / lifecycle。
- **Context Bundle**：支持可注入 Token Estimator、Token Budget、Truncated 状态和入选 Memory IDs。
- **Vector Ports / Adapters**：Core 只依赖 VectorEmbedder / VectorIndex / MemoryVectorIndexer Ports；已有 LexVec 和 Ollama 通过 Bridge 接入。
- **SQLite Vector Index**：可选独立 Schema / Migration；与 Core 共用文件但拥有独立表生命周期。条件写入校验 Memory UpdatedAt；查询回连规范 Memory 检查 revision、Scope 和 lifecycle。
- **在线同步与重建**：Memory 事务提交后更新派生向量索引；失败不会回滚规范 Memory，可通过相同幂等请求重试。`RebuildVectorIndex` 使用稳定 ID 游标回填历史 active/archived Memories，版本匹配向量跳过，旧版本不能覆盖新版本。
- **Composition Root**：默认 FTS5-only；显式配置 `EmbeddingProvider=lexvec` 或 `EmbeddingProvider=ollama` 才启用 Vector Route，并由 RRF 融合。Ollama 在启动阶段解析模型 Manifest Digest。

仍未完成 Vector ANN / 独立向量数据库。Stage 6.3.27 已完成 Entity/Tag/Recency Route；Stage 6.3.28 已完成 Source-aware Memory Merge；Stage 6.3.29 已完成 Relation Type Policy。Stage 6.3.26 已建立可选 Reranker Port 与排序集成；具体模型 Adapter 和线上质量评估仍待后续阶段。当前没有完成真实 Ollama 服务联调或大规模召回质量/性能基准；Vector Route 的自动化验证以 fake Embedder、SQLite 和 CI 为主。

### Stage 3 — Agent Adapter：基础链路和 Core 首次接入已实现（Pi Session 只读审计已通过，完整生产链路仍未完成）

- **Adapter Contract**：定义 SessionRef、Cursor、RawRecord、ReadBatch、SessionEvent、SourceLocator、AgentAdapter、CheckpointStore、EventProcessor。
- **Agent Runtime**：支持 Discovery、逐 Session / RawRecord 增量同步；单条 RawRecord 的所有事件成功后才推进 Cursor；Core 写入成功但 Checkpoint 保存失败时可通过稳定 EventID 安全重放。
- **Source Integrity**：要求稳定 Source Fingerprint；检测已读前缀改写、截断、替换、非递增 Cursor 和不匹配的 Source Locator。
- **SQLite Checkpoint Store**：独立的 `adapter_schema_migrations` 与 `adapter_checkpoints`，与 Core 共用 SQLite 文件但不属于 Core Schema；不保存 RawRecord Payload 或 SessionEvent 正文。
- **Pi Adapter**：只读读取 Pi JSONL Session，采用字节 Offset + SHA-256 前缀 Cursor，支持完整行、最大行大小、Source Fingerprint、路径边界和文件改写检测。首期 Normalizer 支持 user/assistant 文本、tool result、compaction、branch summary、custom message；默认排除 Thinking、图片 Base64 和 Tool Call 参数。
- **Memory Extractor**：新增窄化的 Core `MemoryExtractor` Port 和 Anthropic/Flowrig 协议 Adapter；通过 HTTP Stub 测试结构化输入、JSON 解析、Candidate 校验和无效响应处理，不调用真实模型服务。
- **Agent Event Processor**：将 Unified Session Event 交给 Memory Extractor 和 Domain Policy；候选通过策略校验后调用 Core Memory Service。候选确定性规范化，幂等键由 Event 身份与规范化候选指纹生成，不依赖候选列表序号。
- **Routed Processor**：同一个 Agent Runtime 可通过静态 Router 为不同 Session 选择不同 Domain Policy；支持 AgentID、SessionID、Workspace Path，采用最具体匹配，跨策略歧义和未匹配均 fail closed。
- **Composition Root**：新增 `internal/bootstrap`，组装 Core SQLite、Agent Checkpoint Store、Pi Adapter、LLM Extractor、静态 Policy Router 和 Agent Runtime，提供本地 Orchestrator 的 Open / Sync / Search / Close。
- **隐私边界**：workspace_path 只用于 Project Policy Scope 与路由匹配，不发送给 LLM、不写入 Memory Metadata；Pi SourceLocator 使用 agent://pi/session/... 不透明 URI，真实本机文件路径只用于 Adapter 只读读取，不写入 Memory SourceRef；Provider 自由格式 Metadata 默认不持久化；Raw Session 文本不写入 Core。
- **合成 E2E**：Pi JSONL → Runtime → Policy → Extractor → Core Memory Service → SQLite → FTS Retrieval；验证 Project / Companion 两种策略、Scope、幂等重放和源文件只读。Composition Root 另有 HTTP Stub 端到端测试。

边界说明：E2E 使用合成 Pi JSONL Fixture 和 Fake/Stub Extractor。用户已在 Mac 本机对真实 `~/.pi/agent/sessions` 完成只读审计（13 个 Session、2,771 条原始记录、2,147 个规范化事件）；该审计仅验证 Discovery / Read / Normalize，不代表真实 LLM 抽取、Core 写入和 Retrieval 全链路已验收。HTTP/MCP Runtime Cutover 仍未完成。

### Stage 4 — Domain Policy：最小策略、静态 Registry 和 Router 已实现

- **Policy Contract**：定义 Name、ShouldProcess、ResolveScope、ExtractionGuidance、ValidateCandidate。
- **Static Registry**：显式注册 Project Development 和 Emotional Companion；重复策略名、未知策略会报错；没有动态插件加载。
- **Static Router**：依据 AgentID、SessionID、Workspace Path 进行静态路由，最具体规则优先；跨 Policy 同级匹配报歧义，同一 Policy 的重叠规则允许；未匹配时失败关闭。
- **Project Development**：支持 project_fact、decision、constraint、task、progress、bug、lesson_learned；通过通用 workspace_path 映射 Project ID，未知路径拒绝静默归属。
- **Emotional Companion**：使用 Personal Scope；首期只处理用户直接消息，避免把 Assistant 输出或工具结果当成用户事实；支持 user_preference、personal_context、relationship_context、important_event、experience、goal。
- **共享验证**：两个策略共用同一 Core Memory Service、SQLite Schema、Operation Ledger 和 Retrieval Engine；通过合成 Pi E2E 和同一 Agent 多领域路由测试验证 Scope 隔离与 Memory Type 边界。

两套 Policy 是可运行的最小基线；复杂的多 Agent 路由、Policy 版本管理和高级类型演进仍未完成。


### Composition Root

`internal/bootstrap` 提供单机应用入口组装，不是新的 Domain 层。它将具体 Adapter、Core Application 和 Policy Router 装配为本地 Orchestrator。当前仅装配 Pi Adapter；增加其他 Agent 时，需要提供对应 Adapter 并在 Composition Root 注册。

### 验证状态

- Commit `00bc41f` 对应 GitHub Actions：`go test ./...`、`go test -race ./...`、`go vet ./...` 全部通过，包含 Pi JSONL、静态 Policy Registry、双领域 E2E 和隐私边界测试。
- 后续已增加静态多领域路由、候选指纹幂等、Composition Root 和 HTTP Stub 端到端测试；最新 HEAD 的 CI 正在验证，完成前不视为通过。
- PR #29 保持 Open，未合并；本轮未修改 master。
- 新 Core 尚未替换旧 HTTP/MCP Runtime；旧运行时和旧数据模型仍待后续切换/清理。

### Stage 6.3.20 — MCP Runtime Cutover 与旧版兼容边界

- `cmd/hippora-core-mcp` 是新 Core MCP 规范入口；`cmd/hippora-mcp` 保留为旧版兼容入口并在启动时向 stderr 输出弃用警告。
- 明确旧版事件摄取 / LLM 抽取 / Worker 能力与新 Core Memory Tools 并非一对一替代；新旧数据库分离，无自动双写、代理、工具映射或数据迁移。
- 旧命令的移除必须由独立 Breaking Change 阶段处理，并满足真实客户端迁移、旧能力承接、引用盘点和 CI 门槛。
- 详见 `docs/zh/68_Core_MCP_Runtime_Cutover_Stage_6_3_20.md`。

### Stage 6.3.21 — Core / Legacy SQLite 存储隔离启动保护

- 新增 `config.ValidateCoreDatabaseIsolation`，Core HTTP / MCP 入口在打开 Core SQLite 前检查 `storage.db_path` 与 `core_server.db_path` 是否为同一个文件。
- 校验覆盖规范化路径、符号链接、硬链接、SQLite `file:` URI 别名；内存数据库不误报。
- 冲突时 fail closed，MCP stdout 不输出非协议内容，且不创建或迁移 Core 数据库。
- 详见 `docs/zh/69_Core_Legacy_SQLite_Storage_Isolation_Stage_6_3_21.md`。

### Stage 6.3.22 — Core MCP 配置与凭据加载加固

- Credential Registry 统一使用受限目录 / 文件、无符号链接跟随读取、大小上限和严格结构校验；重复 Subject 被拒绝。
- Core MCP 仅通过 `HIPPORA_AGENT_TOKEN` 环境注入 Token，拒绝空白 Token 和命令行 Token 参数。
- Credential Registry 在进程启动时加载快照；轮换 / 撤销后重启进程生效。
- 详见 `docs/zh/70_Core_MCP_Credential_Loading_Hardening_Stage_6_3_22.md`。

### Stage 6.3.23 — Core MCP 凭据运行时刷新与撤销语义

- Core MCP 进程启动时固定 `HIPPORA_AGENT_TOKEN`，运行期间每 1 秒原子刷新 Credential Registry 授权快照。
- Registry 轮换 / 撤销后，旧 Token 最迟在下一次刷新后失效；更新后的 Token 需要宿主更新环境并重启对应 Agent MCP 子进程。
- Registry 刷新失败立即清空授权快照并 fail closed；恢复有效 Registry 后自动恢复。已通过授权的在途调用不会中断。
- 详见 `docs/zh/71_Core_MCP_Credential_Runtime_Refresh_Stage_6_3_23.md`。

### Stage 6.3.24 — Core HTTP 凭据运行时刷新与撤销语义

- Core HTTP 启动时严格验证 Registry，之后每 1 秒原子刷新授权快照；启动验证失败时不会打开 Core SQLite。
- Token 轮换后旧 Token 在下一次刷新后失效，新 Token 刷新后可直接用于 HTTP 请求，无需重启 HTTP Runtime。
- Registry 无效时清空授权快照并 fail closed；恢复有效后自动恢复。Close 会取消并等待刷新循环退出，再关闭 SQLite。
- 详见 `docs/zh/72_Core_HTTP_Credential_Runtime_Refresh_Stage_6_3_24.md`。

### Stage 6.3.25 — Pi Session 本机只读审计入口

- 新增 `cmd/hippora-pi-audit`，默认读取 `~/.pi/agent/sessions`，支持显式指定 Session 目录和批次大小。
- 仅调用 Pi Adapter 的 Discovery / Read / Normalize；不启动 Core、SQLite、Checkpoint Store 或 LLM，不发起网络请求。
- 只输出聚合计数，不输出 Session ID、绝对路径、Workspace Path 或消息正文；底层错误详情被抑制以保护本机隐私。
- CI 使用临时合成 JSONL 验证跨批次读取、事件解析和源文件未被修改；用户已在 Mac 本机完成真实目录只读审计，结果为 13 个 Session、2,771 条记录、2,147 个规范化事件。该结果不代表 LLM 抽取或 Core 写入链路已验收。
- 详见 `docs/zh/73_Pi_Session_Local_Readonly_Audit_Stage_6_3_25.md`。

### Stage 6.3.26 — 可选 Reranker Port 与检索排序集成

- 新增 Core `ports.MemoryReranker`，输入 Query 和已通过 Scope / lifecycle 检查的候选 Memory，返回候选 Memory ID 排序。
- Reranker 在多路 RRF 与有界 Graph Expansion 后执行，并在最终 TopK 截断和 Context Bundle 组装前生效；启用时使用 CandidateLimit 作为直接召回池上限。
- 返回结果必须是候选 ID 的完整、无重复排列；未知 ID、重复 ID、遗漏 ID 和模型错误均显式失败，不静默回退或改变候选集合。
- 未配置 Reranker 时保持原有确定性分数排序；不引入具体模型或网络依赖。
- 测试覆盖重排顺序、TopK / Context 顺序、Route provenance 保留、非法排列和错误传播。

### Stage 6.3.27 — Entity / Tag / Recency 检索 Route

- 新增 Entity、Tag、Recency 三条检索 Route，复用 MemorySearchRoute 与 RRF 融合，不引入独立排序分数。
- SQLite Facet Search 使用 JSON1 对实体 / 标签值做不区分大小写的子串匹配；Recency 按 LastAccessedAt 排序，未访问记录回退到 UpdatedAt。
- Facet 查询在 SQL 层应用 Visible Scopes 与 Active / 可选 Archived 生命周期约束，并在 Core RRF 前再次执行 Scope / lifecycle 检查；Deleted Memory 始终排除。
- 本地 Orchestrator 默认启用三条 Metadata Route；Vector Route 仍按配置可选。Route provenance 保留在 RetrievalItem.MatchedRoutes。
- 测试覆盖 Entity / Tag 匹配、Recency 排序、Scope 隔离、Archived 开关、RRF 融合和 Route provenance。

### Stage 6.3.28 — Source-aware Memory Merge

- Memory 新增 SourceRefs，保留 SourceRef 作为主来源；SQLite Core schema v4 持久化完整来源集合，并将既有 source_ref 回填。
- Merge 以稳定 ID 顺序聚合来源并去重；合并后 survivor 保留原有主来源，归档 Memory 保留自身来源。
- 在写入前读取所有目标的入边 / 出边，预计算关系重连；端点统一改为 survivor，合并集合内部的自环被删除。
- 关系重连产生相同有向端点 / 类型时，权重必须一致且同名元数据键不能出现不同值；兼容边合并元数据并确定性保留最早记录。冲突则持久化 needs_review，不修改 Memory 或关系。
- Survivor 更新、重复项归档、关系替换、来源保留和 Operation Ledger 在同一事务提交；Applied / NeedsReview 均支持幂等重放。
- 语义事实冲突仍由上游 Planner 显式发出 Conflict 动作；Core 只检测 revision、Scope / lifecycle 与关系重连的确定性冲突。
- 详见 docs/zh/76_Memory_Merge_Stage_6_3_28.md。

### Stage 6.3.29 — Relation Type Policy

- 新增静态 Relation Type Policy Registry，集中定义七种关系类型的方向、图遍历模式、合法权重范围和建议默认权重。
- supports / contradicts / refines / derived_from / related_to 按策略双向查找邻居；supersedes 保留 From → To 的替代语义，但只允许从 To 反向发现 From；duplicates 不参与 Graph Expansion。
- 所有类型 Weight 合法范围为 [0,1]，0 表示仅保存、不参与图遍历。默认权重仅作建议，不覆盖显式值。
- 对称关系按 Memory ID 字典序规范化端点；有向关系保留 From / To。Relation Service 在幂等指纹计算前规范化对称端点。
- Relation Repository、Consolidation 校验、Merge 重连和 Graph Expansion 共用策略定义；未知关系类型 fail closed。
- 详见 docs/zh/77_Relation_Type_Policy_Stage_6_3_29.md。

### Stage 6.3.30 — Vector ANN 评测基线与准入标准

- 新增 SQLite Vector Route 精确检索 Go benchmark，覆盖 1k / 5k / 10k Memory，使用确定性 128 维 fixture，不访问真实模型服务。
- 建立 ANN 对精确 ground truth 的 Recall@K / MRR / NDCG 评测要求，并将 Scope / lifecycle 零泄漏、模型命名空间、revision 一致性、历史索引重建和故障恢复列为准入条件。
- 明确 sqlite-vec、SQLite Vec1、纯 Go HNSW、USearch 和 Qdrant 的候选边界；本阶段不引入 ANN 依赖、不宣称真实 Ollama 或生产性能验收。
- 暂定 100k 向量下 ANN Query p95 至少改善 2 倍，同时 Recall@10 达到 0.95 且无 Scope / lifecycle 泄漏。
- 详见 docs/zh/78_Vector_ANN_Evaluation_Stage_6_3_30.md。

### Stage 6.3.31 — 纯 Go HNSW ANN 原型

- 新增可选纯 Go HNSW Adapter，SQLite Vector Index 继续保存可重建的持久化向量快照。
- HNSW 图按 Model ID、Scope、Active / Archived 分区；ANN 候选由 Core 再次校验 canonical revision / Scope / lifecycle。
- 启动只从 SQLite payload 重建，不重新调用 Embedding；读写锁保护图修改和搜索。
- 增加 Exact / HNSW 对照 benchmark 与合成 Recall@10 测试，不切换默认路径，不声称真实 Ollama / M2 Pro HNSW 已验收。
- 详见 docs/zh/79_Pure_Go_HNSW_Prototype_Stage_6_3_31.md。

### Stage 6.3.32 — 真实 Ollama + HNSW 检索评测

- Ollama Embedding Adapter 改用官方原生 `POST /api/embed`，继续验证模型 Manifest Digest，并拒绝响应模型名不符或单输入多向量响应。
- Vector Route 新增 `SearchWithVector`，允许 Exact / HNSW 共用同一 Query Embedding，分别计量 Embedding 和索引查询时延。
- SQLite Vector Index 新增只读打开与向量计数能力；新增 `cmd/eval-vector-ann`，从现有数据库恢复 HNSW 并对比 Exact / HNSW。
- 评测报告覆盖人工标注 MRR / Recall@K / NDCG、HNSW 对 Exact ground truth 的 Recall/MRR/NDCG、Query 延迟分布、HNSW rebuild 时间、Go Heap 与 MaxRSS。
- CLI 不回填或修改 Memory / Vector 数据；CI 使用原生 API Stub，不代表真实 Ollama 性能已验收。
- 详见 docs/zh/80_Live_Ollama_HNSW_Evaluation_Stage_6_3_32.md。

### Stage 6.3.33 — 本机 Pi Workspace Bootstrap 与 Ollama 向量初始化

- 新增 `cmd/hippora-bootstrap`：默认 `audit` 只读扫描；`sync` 显式执行 LLM Extraction、Core Memory 写入和 Ollama Vector 初始化；`status` 只读报告 Core / Scope / Vector 计数。
- Pi Adapter 支持可选的精确 Workspace allowlist；Bootstrap Orchestrator 将 Workspace allowlist、批次大小和单条记录上限透传给 Adapter，未配置时保持原有 Discovery 行为。
- CLI 仅处理显式选择的 Workspace，并使用 Project Development Policy 路由到指定 Project Scope；不会默认读取其他 Workspace，也不启用 Companion fallback。
- Sync 在打开数据库前先完成只读审计与 Token 校验，之后按批次和 Checkpoint 追赶全部选中 Session，最后执行历史 Vector rebuild。
- 默认 Core 路径为 `~/.hippora/core.db`，与旧版 Runtime DB 分离；不迁移、不复制、不修改旧版数据库。Raw Pi Session 正文不持久化，但选中的事件正文会发送到配置的 LLM Gateway 做抽取。
- CI 覆盖 Workspace 隔离、Audit 输出隐私以及缺少 Token 时不创建数据库；未声称完成真实 FlowRig / Ollama 联调或本机 ANN 评测。
- 详见 `docs/zh/81_Local_Pi_Workspace_Bootstrap_Stage_6_3_33.md`。

### 下一步

1. 在目标 Mac 从 HipporaMem 仓库运行 `hippora-bootstrap -action audit`，确认 Workspace / Session 范围；再显式执行 `-action sync`，用 `-action status` 验证 Memory 与 Ollama Vector 数量。
2. 用新 Core 数据库和真实 Ollama 运行 `cmd/eval-vector-ann`，覆盖单 / 多 Scope、Active-only / IncludeArchived 及 10k / 50k / 100k 规模；按 Stage 6.3.30 准入门槛决定默认路径是否切换。
3. 实现独立 Extension Contract / Registry 和首个可选扩展。
4. 单独完成 HTTP Runtime Cutover；MCP 旧入口仅可在兼容窗口结束、客户端和旧能力迁移验收通过、并经独立 Breaking Change 阶段批准后删除。
