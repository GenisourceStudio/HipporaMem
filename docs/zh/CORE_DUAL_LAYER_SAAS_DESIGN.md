# Core 重构方案：双层存储（Raw Record + Structured Fact）+ SaaS 多租户

- 日期：2026-12-20
- 状态：**Proposal / 未实现**
- 决策变更：移除早期「Raw Session 不入库」约束（原 `15_Breaking_Refactor_Architecture.md` 非目标 + 验收不变量 #3），改为**原始记录入 Core**，为 SaaS 多租户做准备。
- 原则：**不考虑工作量、不折中、以最优 Core 设计为目标**。

---

## 1. 为什么改

早期约束「Raw Session 不入库」的合理性建立在「原始文件在 Agent 本地 sessions 目录」这一前提。SaaS 化后该前提不成立：
- 云端没有 Agent 本地文件；
- 多租户要求数据隔离、可迁移、可备份、可删除传播；
- 推断型问题（LoCoMo open_domain recall 0.255）需要原始记录里的间接线索。

**新目标**：让 Core 同时具备
1. **信息无损**（原始记录可回溯、间接线索参与召回）
2. **事实精确**（结构化事实、时间语义、可审计）
3. **多租户安全**（租户隔离、按租户备份/删除、合规）

## 2. 目标架构：双层存储

```
┌──────────────────────────────────────────────────────────┐
│  Layer 0: Tenant / Principal（新增，SaaS 基础）           │
│  tenants(id, plan, status, created_at)                    │
│  principals(id, tenant_id, kind, credentials_ref)         │
└──────────────────────────────────────────────────────────┘
                          │
┌──────────────────────────────────────────────────────────┐
│  Layer 1: Raw Record Store（新增，信息无损）               │
│  raw_records:                                             │
│    id, tenant_id, agent_id, session_id, source_uri,       │
│    record_id, ordinal, occurred_at, payload (原文),        │
│    content_hash, fingerprint, ingested_at                 │
│  唯一约束(tenant_id, agent_id, session_id, record_id)       │
│  — 原始 turn 文本入库，但不作为召回第一公民                │
└──────────────────────────────────────────────────────────┘
                          │ source_ref 关联
┌──────────────────────────────────────────────────────────┐
│  Layer 2: Structured Fact（现有 memories，扩展 tenant_id） │
│  memories(id, tenant_id, ..., source_record_id FK)        │
│  — 抽取后的事实，参与精确召回                              │
└──────────────────────────────────────────────────────────┘
                          │
┌──────────────────────────────────────────────────────────┐
│  Layer 3: Derived（现有，扩展 tenant_id）                  │
│  memory_vectors / memory_fts / memory_relations /          │
│  memory_operations / extension schemas                     │
└──────────────────────────────────────────────────────────┘
```

**核心原则**：
- Raw Record 是**事实来源（source of truth）**，不参与安全过滤之外的删除；
- Structured Fact 是**派生视图**，可从 Raw Record 重建；
- 所有派生索引（FTS/向量/关系）都从 canonical Memory 派生，可重建（现有能力保留）。

## 3. Schema 具体设计

### 3.1 新表 `tenants` / `principals`

```sql
CREATE TABLE tenants (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('active','suspended','deleted')),
  plan TEXT NOT NULL DEFAULT 'default',
  created_at TEXT NOT NULL
);
CREATE TABLE principals (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  kind TEXT NOT NULL CHECK(kind IN ('agent','user','service')),
  agent_type TEXT,          -- pi / claude_code / codex / cursor
  display_name TEXT,
  created_at TEXT NOT NULL,
  UNIQUE(tenant_id, kind, agent_type)
);
```

### 3.2 新表 `raw_records`

```sql
CREATE TABLE raw_records (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  principal_id TEXT NOT NULL REFERENCES principals(id),
  agent_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  source_uri TEXT NOT NULL,
  record_id TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  occurred_at TEXT,
  payload TEXT NOT NULL,             -- 原始 turn 文本（JSON 或纯文本）
  payload_format TEXT NOT NULL,      -- 'jsonl-entry' | 'text'
  content_hash TEXT NOT NULL,        -- 幂等/去重
  source_fingerprint TEXT NOT NULL,  -- 来自 adapter 的 session 指纹
  ingested_at TEXT NOT NULL,
  UNIQUE(tenant_id, agent_id, session_id, record_id)
);
CREATE INDEX idx_raw_scope ON raw_records(tenant_id, agent_id, session_id, ordinal);
CREATE INDEX idx_raw_hash ON raw_records(tenant_id, content_hash);
```

**幂等**：同 `(tenant, agent, session, record_id)` 重复 ingest 不重复创建；`content_hash` 变化表示源文件被改写（触发 re-extract 或标记 stale）。

### 3.3 扩展 `memories`

```sql
ALTER TABLE memories ADD COLUMN tenant_id TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN source_record_id TEXT;  -- FK → raw_records.id
CREATE INDEX idx_memories_tenant ON memories(tenant_id, scope_type, scope_id, status);
```

`source_ref` 保留为**稳定 URI**（`agent://<agent>/session/<sid>#<rid>`），用于外部引用与向后兼容；`source_record_id` 用于 Core 内部精确关联原始记录。

### 3.4 所有派生表加 `tenant_id`

`memory_relations`、`memory_vectors`、`memory_operations`、`memory_fts`（FTS 虚拟表需重建以保持 `tenant_id` 可过滤）、各 Extension 独立 schema 均加 tenant_id 或等价隔离字段。

## 4. 写入管线（改造）

```
Agent Adapter 读到 RawRecord（原始 turn）
        │
        ▼
① 写入 raw_records（幂等 upsert，按 tenant/principal/session/record_id）
        │
        ▼
② Normalize 为 SessionEvent（复用现有 adapter.Normalize）
        │
        ▼
③ Domain Policy + LLM 抽取 → MemoryCandidate（复用现有）
        │
        ▼
④ MemoryService.Create：写 memories，带 tenant_id + source_record_id
        │
        ▼
⑤ 向量索引（现有）
```

**关键改造点**：
- `contract.RawRecord` 的注释「must never be copied into Core Storage」需删除；
- `SessionEvent` 增加 `TenantID` / `SourceRecordID`；
- Checkpoint 记录 ingest 到哪条 record（现已有游标），改为引用 raw_records.id；
- **重放**：同一 raw_record 重放不重复抽取（按 source_record_id + 幂等键）。

## 5. 召回管线（改造）

```
query + tenant_id + visible_scopes
        │
① 结构化事实路（现有）：
   FTS5 + vector + entity/tag/recency → RRF → 图扩展 → rerank → topK_fact
        │
② 原始记录路（新增）：
   对 topK_fact 的每条 Memory，按 source_record_id 取原始 payload，
   做轻量关键词/字符 bigram 匹配，选出与 query 最相关的原文片段
   （或用向量：raw_records 也建向量索引）
        │
③ 融合：fact 与 raw evidence 一起排序
   —— 原始片段带 provenance（来自哪个 Memory 的 source）
        │
④ topK → Context（ContextBundle 增加 Evidence 段）
```

**为什么这样设计**：
- 原始记录作为**证据补充**而不是主召回源——避免全库原文检索的开销/噪声；
- 以结构化事实为锚点，只取相关原文 → **参数可界定**；
- 对 open_domain 这类推断题，原文里的间接线索（"被保守派气到"）直接进入上下文。

**可选进阶**：raw_records 也建向量索引，做独立的一路召回（不做锚点限制），但成本高，作为配置开关。

## 6. 多租户隔离（SaaS 基础）

- **数据隔离**：所有表带 tenant_id；所有查询强制带 tenant_id（Repository 层统一注入，不靠调用方记得传）
- **Principal 隔离**：HTTP/MCP 的 credential registry 绑定 tenant_id + principal_id（扩展现有 `httpapi.Principal`）
- **Scope 语义不变**：personal / project / agent_private 是租户内的可见性；tenant 是更外层的硬边界
- **删除传播**：删 tenant → 级联删除 raw_records + memories + 派生 + extension schema（需事务/后台任务）
- **备份/导出**：`INF-001`/`INF-010` 扩展为按 tenant 备份/导出

## 7. 需要修改的文档（约束变更）

| 文档 | 改动 |
|---|---|
| `15_Breaking_Refactor_Architecture.md` | 非目标删除「不保存完整 Raw Session」；验收不变量 #3 改为「Raw Record 入库且租户隔离」；补充双层存储说明 |
| `16_ADR.md` / `ADR-010` | 从「Raw Session 不入库」改为「Raw Record 入库 + 删除传播 + 租户隔离」 |
| `06_Memory_Storage_Schema.md` | 增加 raw_records / tenants / principals 表定义 |
| `00_Product_Baseline.md` / `04_Unified_Memory_Model.md` | 补充双层模型与 SaaS 定位 |
| `17_Master_Implementation_Backlog.md` | 新增任务组（CORE-RAW / CORE-TENANT / RET-RAW）|

## 8. 迁移策略（现有 4334 条数据）

1. 建立默认 tenant（`default`）与 principals（按现有 agent_id）
2. 回填 `raw_records`：从 `agent://pi/session/<sid>#<rid>` 解引用现有 Pi 原始 JSONL 文件，写 payload（**这是最后一次从外部文件读取；之后 Core 自持**）
3. 回填 `memories.tenant_id` / `source_record_id`
4. 重建所有派生索引（FTS/vector）—— 现有 Rebuild 能力可直接用
5. 校验：每条 Memory 的 source_record_id 非空、payload 可回溯

## 9. 风险与边界

- **存储成本**：原始文本入库，体积增大（按 4334 条估算可接受）；SaaS 需按租户计量
- **隐私**：raw payload 含完整对话 → 必须加密（复用 INF-011 D2 加密方案）+ 日志脱敏（INF-009）+ 删除传播
- **一致性**：raw 与 fact 双写需事务；重放需幂等
- **性能**：原文参与召回要走"事实锚定"，不做全库扫描

## 10. 落地顺序

1. 新 Schema（tenants/principals/raw_records）+ tenant_id 扩散到所有表（Migration 6）
2. 写入管线改造：RawRecord 入库 + source_record_id 关联
3. 回填现有 4334 条 + 索引重建 + 一致性校验
4. 召回双层化：事实锚定 + 原文证据补充（开关控制）
5. SaaS 隔离：principal 绑定 tenant + 所有 Repository 强制 tenant_id
6. 文档更新（约束变更）+ 全量评测回归（25 条 + LoCoMo）

## 11. 结论

移除「Raw Session 不入库」后，最优 Core 设计是**双层存储**：原始记录保真 + 结构化事实精确，两者通过 source_record_id 关联，所有派生可重建，租户作为最外层硬边界。这是同时满足「信息无损、召回最强、事实精确、SaaS 安全」的方案，不做折中。
