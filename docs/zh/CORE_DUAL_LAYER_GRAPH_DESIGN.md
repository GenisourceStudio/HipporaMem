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
  — 7 种语义类型：supports/contradicts/supersedes/refines/duplicates/derived_from/related_to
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
| `related_to` | 弱关联 | 无 | **自动**：实体共现 / 语义相似 / 时间相邻 |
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

**规则 2：实体共现边（related_to）**
- 条件：新 Memory 的 `entities_json` 与已有 Memory 有交集
- 权重：`0.3 × (|交集| / |新Memory实体|)`
- 数量：每个共享实体最多连 5 条（借鉴 Mnemon 的预算）
- 方向：symmetric

**规则 3：语义相似边（related_to）**
- 条件：新 Memory 向量与已有 Memory  cosine ≥ 0.75（可配置阈值）
- 权重：`0.2 × cosine`
- 数量：最多 3 条（top-k by cosine）
- 注意：**不建 duplicates 边**——高相似不等于重复（MEM-003 误合并评估的教训）

**规则 4：时间相邻边（related_to）**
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
6. 文档更新 + 全量评测

## 9. 结论

去掉租户后，Core 核心最优方案 = **双层存储（原始记录 + 结构化事实）+ 自动构建的语义关系图**。边从"靠 Consolidation 偶然产生"变成"写入时按规则自动建 + 存量回填"，让图扩展真正生效，直接提升 multi_hop / open_domain 召回。
