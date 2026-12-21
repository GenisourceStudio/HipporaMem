# Core 重构方案 v2：双层存储 + 边构建（无租户维度）

- 日期：2026-12-20
- 状态：**Proposal / 未实现**
- 相对 v1 的变更：**移除 tenants / principals / tenant_id 维度**，先专注 Core 核心功能（双层存储 + 边构建 + 召回）；SaaS 多租户留到后续阶段。
- 原则：不考虑工作量、不折中、以最优 Core 设计为目标。

---

## 1. 真实数据现状（为什么必须改）

```
memories: 4334
relations: 0
无关系的 Memory: 4334（100%）
```

- 关系边**只由 Consolidation（merge/relate）产生**，而真实库没跑过 Consolidation → 边为 0。
- 图扩展（`recallAndFuse` 之后的 1-2 跳）在真实数据上**完全空转**。
- 这直接拖累 multi_hop（evidence recall 0.319 @ TopK=10）和 open_domain（0.255）。

## 2. 目标架构（去掉租户）

```
Layer 1: Raw Record Store（新增）
  raw_records(id, agent_id, session_id, source_uri, record_id, ordinal,
              occurred_at, payload(原文), content_hash, fingerprint, ingested_at)
  UNIQUE(agent_id, session_id, record_id)

Layer 2: Structured Fact（现有 memories，扩展 source_record_id）
  memories(id, ..., source_record_id FK → raw_records.id)

Layer 3: Relation Graph（新增自动构建）
  memory_relations(id, from, to, type, weight, metadata, created_at)
  — 语义类型（Consolidation）：supports/contradicts/supersedes/refines/duplicates/derived_from/related_to
  — Mnemon 风格维度类型（RelationBuilder 自动建）：temporal/entity/semantic/causal/narrative
  — 写入时自动建边 + 回填存量

Layer 4: Derived（现有）
  memory_vectors / memory_fts / memory_operations / extensions
```

**核心原则**：
- Raw Record 是事实来源（source of truth），存原始 turn 文本；
- Memory 是抽取后的结构化事实，通过 `source_record_id` 关联原文；
- Relation 是 Memory 之间的语义连接，**自动构建**，可重建；
- 所有派生索引（FTS/向量/关系）可从 canonical 数据重建。

## 3. 边构建：核心设计

### 3.1 现状的边类型（直接用，不新增）

| 类型 | 语义 | 来源（现状） | 自动构建后 |
|---|---|---|---|
| `derived_from` | 从同一来源抽取的多条事实 | 无 | **自动**：共享 source_record_id 或 source_ref 前缀 |
| `related_to` | 弱关联（legacy） | 无 | 历史遗留，新自动边不再写 |
| `temporal` | 时间相邻 | 无 | **自动**：时间相邻（24h 窗口） |
| `entity` | 实体共现 | 无 | **自动**：共享实体 |
| `semantic` | 语义相似 | 无 | **自动**：cosine ≥ 0.75 |
| `causal` | 因果（cause→effect） | 无 | **自动**：因果关键词 + token 重叠≥15% 候选（可选 LLM 裁决） |
| `narrative` | 叙事顺序（同 session 事件流） | 无 | **自动**：同 source_session_id 的上一事件（source_occurred_at 序） |
| `supports` | 支持 | Consolidation | 保留 + 可扩展 |
| `contradicts` | 矛盾 | Consolidation | 保留 + 可扩展 |
| `supersedes` | 取代 | Consolidation | 保留 |
| `refines` | 细化 | Consolidation | 保留 |
| `duplicates` | 重复 | Consolidation | 保留 |

### 3.2 自动建边规则（写入时）

每条新 Memory 写入后，在一个事务内执行 `RelationBuilder`：

**规则 1：同源派生边（derived_from）**
- 条件：新 Memory 与已有 Memory 共享 `source_record_id`（同一原始 turn 抽出多条）
- 权重：0.9（policy 默认 0.95 可用）
- 数量：不限（通常很少）

**规则 2：实体共现边（entity）**
- 条件：新 Memory 的 `entities_json` 与已有 Memory 有交集
- 权重：`0.3 × (|交集| / |新Memory实体|)`
- 数量：每个共享实体最多连 5 条（借鉴 Mnemon 的预算）
- 方向：symmetric

**规则 3：语义相似边（semantic）**
- 条件：新 Memory 向量与已有 Memory  cosine ≥ 0.75（可配置阈值）
- 权重：`0.2 × cosine`
- 数量：最多 3 条（top-k by cosine）
- 注意：**不建 duplicates 边**——高相似不等于重复（MEM-003 误合并评估的教训）

**规则 4：时间相邻边（temporal）**
- 条件：同 scope 内 occurred_at 相邻（24h 窗口）
- 权重：`0.2 × 1/(1+hours_diff)`（借鉴 Mnemon）
- 数量：最多 10 条
- 用途：给 temporal 查询提供通路

**边预算（防止图爆炸）**：
- 每条新 Memory 自动边总数上限：20（可配置）
- 按权重降序保留
- 已有边不重复创建（UNIQUE 约束 + 幂等键）

### 3.3 边构建的组件

```
internal/core/application/relation_builder.go
  type RelationBuilder struct {
      store ports.CoreStorage
      embedder ports.VectorEmbedder (可选)
      config RelationBuilderConfig
  }
  func (b *RelationBuilder) BuildFor(ctx, newMemory) ([]domain.MemoryRelation, error)

internal/core/application/memory_service.go
  Create() 事务内：写 Memory → 调 RelationBuilder → 写 Relations
```

### 3.4 存量回填工具

```
cmd/core-graph-rebuild
  -db <path>
  -model <embedding-model>   # 用于语义边
  -batch-size 100
  -rules derived,entity,semantic,temporal
```

- 对 4334 条 Memory 全量扫描，按规则建边
- 幂等：重复运行不重复建边
- 可单独跑某几条规则（如只跑 entity/temporal，不跑 semantic 以省 embedding）

## 4. 双层存储（写入与召回）

### 4.1 写入管线

```
Agent Adapter 读 RawRecord（原始 turn）
  → 写 raw_records（幂等）
  → Normalize → SessionEvent
  → Domain Policy + LLM 抽取 → MemoryCandidate
  → MemoryService.Create（写 memories + source_record_id + RelationBuilder）
  → 向量索引
```

### 4.2 召回管线（双层）

```
query
  → 事实路（现有 RRF：FTS5 + vector + entity/tag/recency）
  → 图扩展（现在有边了，真正生效）
  → 原始证据补充（按 source_record_id 取原文片段）
  → rerank → topK → Context
```

## 5. Schema 变更（Migration 6）

```sql
CREATE TABLE raw_records (
  id TEXT PRIMARY KEY,
  agent_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  source_uri TEXT NOT NULL,
  record_id TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  occurred_at TEXT,
  payload TEXT NOT NULL,
  payload_format TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  source_fingerprint TEXT NOT NULL,
  ingested_at TEXT NOT NULL,
  UNIQUE(agent_id, session_id, record_id)
);
ALTER TABLE memories ADD COLUMN source_record_id TEXT;
CREATE INDEX idx_memories_source_record ON memories(source_record_id);
```

## 6. 文档变更

| 文档 | 改动 |
|---|---|
| `15_Breaking_Refactor_Architecture.md` | 删除「Raw Session 不入库」非目标与验收不变量 #3 |
| `16_ADR.md` / ADR-010 | 改为「Raw Record 入库 + 删除传播」 |
| `06_Memory_Storage_Schema.md` | 增加 raw_records 表 |
| `17_Master_Implementation_Backlog.md` | 新任务组 CORE-RAW / CORE-GRAPH / RET-RAW |

## 6.5 异步 Consolidation Worker（补上设计缺口）

### 背景：设计意图与实现的差距

早期设计（08 生命周期、03 认知架构、EXT-008 Dreaming）把 Consolidation 定位为**异步/后台**能力；但 Stage 5.4 明确把「自动触发」列为非目标：

```
- 不自动触发 Consolidation。
- 不引入跨进程任务队列或分布式锁。
- Bootstrap 只提供显式 PrepareConsolidation / ExecuteConsolidationPlan / Consolidate 入口。
- Pi Session ingestion 不会自动触发 Consolidation。
```

结果：应用层 Consolidation 能力齐备，但**触发层从未实现**——Dreaming Extension 只有建议数据结构（Proposal/Store），没有 worker 定期运行。这就是真实库 4334 条 Memory 边为 0 的设计层根因。

### 定位：与 RelationBuilder 互补，不重复

| | RelationBuilder（第 3 节） | 异步 Consolidation Worker（本节） |
|---|---|---|
| 产出 | 大量弱边（related_to/derived_from），保证连通性 | 少量强边（supports/contradicts/supersedes/derived_from），语义精确 |
| 触发 | 写入时同步（每条 Memory） | 后台定期（如每分钟/每 N 条新 Memory） |
| 决策 | 纯规则，无 LLM | LLM Adjudicator + 人工审批（可选） |
| 成本 | 低 | 高（LLM 调用） |
| 职责 | 图的基础连通 | 事实级整理（合并/冲突/取代/细化） |

### 设计

```
internal/consolidation/worker.go（新）
  type Worker struct {
      service *consolidationapp.Service       // 现有 Prepare/ExecutePlan/Consolidate
      store ports.CoreStorage                 // 查新 Memory（按 updated_at 游标）
      dreaming *dreaming.Store                // 可选：产出可审查 Proposal
      config WorkerConfig
  }
  type WorkerConfig struct {
      Interval time.Duration        // 扫描周期
      BatchSize int                 // 每次扫描条数
      AutoExecute bool              // false=只产出 Proposal 待审批（默认）
      MinConfidence float64         // 低于阈值不提交
      CursorKey string              // 持久化扫描游标（复用 Checkpoint 机制）
  }
  func (w *Worker) Run(ctx) error   // 单次扫描；由调度器周期调用
  func (w *Worker) Start(ctx)       // ticker 循环
```

**流程**：
1. 按持久化游标扫描「上次之后新增/更新的 Memory」（按 scope 分组）
2. 对每条候选 Memory：用现有 `Matcher.FindSimilar` 找有限匹配集
3. 用现有 `Adjudicator` 产出 Decision（merge/relate/conflict/supersedes/refines/noop）
4. `Prepare` 生成不可变 Plan（带 fingerprint、幂等键）
5. 分流：
   - `AutoExecute=false`（默认）：写入 Dreaming Store 作为 Proposal，人工/API 审批后 `ExecutePlan`
   - `AutoExecute=true`：低风险动作（relate/refines/derived_from）自动执行，高风险（merge/conflict/supersedes）仍走审批
6. 更新游标（只在 Plan 成功持久化后推进，崩溃重扫幂等）

### 与现有组件的复用

- `consolidationapp.Service.Prepare / ExecutePlan / ExecutePersistedPlan` —— 不改
- `coreretrieval.Matcher` / `llmadjudicator` —— 不改
- `dreaming.Store` —— 不改（只作为 Proposal 持久化）
- `PlanRepository` —— 必须配置（崩溃恢复依赖持久化 Plan）
- 游标持久化 —— 复用 Checkpoint 机制（或新建 `consolidation_cursor` 表）

### 安全边界

- Worker 不绕过 Scope：`Matcher` 已校验 scope，Executor 再校验
- 低置信度 Decision 在进入 Core 前拒绝（现有行为）
- 高风险动作默认不自动执行（人工审批）
- 游标只在 Plan 持久化后推进，避免漏处理

### 涉及文件（新增）

| 文件 | 职责 |
|---|---|
| `internal/consolidation/worker/worker.go` + test | Worker 扫描/调度/游标 |
| `internal/consolidation/worker/config.go` | 配置 |
| `cmd/hippora-consolidation-worker/main.go` | 独立进程入口（可被 daemon/cron 调度）|
| `internal/config/config.go` | `ConsolidationWorkerConfig` |
| `internal/bootstrap/orchestrator.go` | 可选：注入 Worker 依赖 |

### 验证

1. 单测：扫描游标、幂等重扫、Proposal 生成、审批后执行、低置信度拒绝
2. 集成：新 Memory → Worker 扫描 → Proposal → 审批 → 边写入
3. 真实数据：用 4334 条跑一轮，观察产出多少强边（预期少量但高质量）
4. 回归：25 条标注 + LoCoMo evidence recall

### 落地顺序（与 v2 主流程的关系）

1. RelationBuilder + 回填（先解决 0 边，见效快）
2. Worker 单次扫描模式（无调度，手动触发验证）
3. Worker ticker + 游标持久化
4. 审批流程接线（Dreaming Store ↔ ExecutePlan）
5. 可选 AutoExecute（仅在评测证明安全后开启）

## 7. 验证计划

1. **单测**：边构建四条规则、预算、幂等、不建 duplicates
2. **回填**：4334 条 → 目标至少 80% 的 Memory 有 ≥1 条边
3. **评测**：回填前后对比 LoCoMo evidence recall（TopK=10/20），重点 multi_hop / open_domain
4. **回归**：25 条人工标注 Recall@10 不下降

## 8. 落地顺序

1. Migration 6：raw_records + source_record_id
2. 写入管线：RawRecord 入库 + source_record_id 关联
3. RelationBuilder（四条规则 + 预算）
4. cmd/core-graph-rebuild 回填存量
5. 双层召回：事实路 + 图扩展（现在有效）+ 原始证据补充
6. 异步 Consolidation Worker（第 6.5 节）：单次扫描 → ticker + 游标 → 审批接线 → 可选 AutoExecute
7. 文档更新 + 全量评测

## 9. 结论

去掉租户后，Core 核心最优方案 = **双层存储（原始记录 + 结构化事实）+ 自动构建的语义关系图 + 异步 Consolidation Worker**。边从"靠 Consolidation 偶然产生"变成"写入时按规则自动建弱边 + 存量回填 + 后台 Worker 定期产出强边"，补齐了早期设计里"异步 Consolidation"从未落地的缺口，让图扩展真正生效，直接提升 multi_hop / open_domain 召回。
