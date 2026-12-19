# Core Redesign: Dual-Layer Storage (Raw Record + Structured Fact) + SaaS Multi-Tenancy

- Date: 2026-12-20
- Status: **Proposal / not implemented**
- Decision change: remove the early "Raw Session not stored in Core" constraint (originally a non-goal and acceptance invariant #3 in `15_Breaking_Refactor_Architecture.md`); store raw records in Core to prepare for SaaS multi-tenancy.
- Principle: **no regard for effort, no compromises — aim for the optimal Core design.**

## 1. Why the change

The early "Raw Session not stored" constraint assumed raw files live on the Agent's local `sessions` directory. Under SaaS this assumption breaks:
- no Agent-local files in the cloud;
- multi-tenancy requires isolation, migration, backup, and deletion propagation;
- inference-type questions (LoCoMo open_domain evidence recall 0.255) need the indirect clues present only in raw records.

**New goals**: Core must simultaneously provide
1. **lossless information** (raw records traceable, indirect clues usable in recall),
2. **precise facts** (structured facts, temporal semantics, auditability),
3. **multi-tenant safety** (tenant isolation, per-tenant backup/delete, compliance).

## 2. Target architecture: dual-layer storage

```
Layer 0: Tenant / Principal (new, SaaS foundation)
  tenants(id, plan, status, created_at)
  principals(id, tenant_id, kind, credentials_ref)
       │
Layer 1: Raw Record Store (new, lossless)
  raw_records(id, tenant_id, agent_id, session_id, source_uri, record_id,
              ordinal, occurred_at, payload, content_hash, fingerprint, ingested_at)
  UNIQUE(tenant_id, agent_id, session_id, record_id)
  — raw turn text stored, but not a first-class recall target
       │ source_ref association
Layer 2: Structured Fact (existing memories, extended with tenant_id)
  memories(id, tenant_id, ..., source_record_id FK)
       │
Layer 3: Derived (existing, extended with tenant_id)
  memory_vectors / memory_fts / memory_relations / memory_operations / extension schemas
```

**Core principles**:
- Raw Record is the **source of truth**; not deleted except via tenant/record deletion.
- Structured Fact is a **derived view**, rebuildable from Raw Records.
- All derived indexes (FTS/vector/relations) come from canonical Memories and are rebuildable (existing capability preserved).

## 3. Schema design

### 3.1 New tables `tenants` / `principals`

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
  agent_type TEXT,
  display_name TEXT,
  created_at TEXT NOT NULL,
  UNIQUE(tenant_id, kind, agent_type)
);
```

### 3.2 New table `raw_records`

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
  payload TEXT NOT NULL,
  payload_format TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  source_fingerprint TEXT NOT NULL,
  ingested_at TEXT NOT NULL,
  UNIQUE(tenant_id, agent_id, session_id, record_id)
);
CREATE INDEX idx_raw_scope ON raw_records(tenant_id, agent_id, session_id, ordinal);
CREATE INDEX idx_raw_hash ON raw_records(tenant_id, content_hash);
```

**Idempotency**: re-ingesting the same `(tenant, agent, session, record_id)` does not duplicate; a changed `content_hash` marks the source as rewritten (re-extract or stale).

### 3.3 Extend `memories`

```sql
ALTER TABLE memories ADD COLUMN tenant_id TEXT NOT NULL DEFAULT '';
ALTER TABLE memories ADD COLUMN source_record_id TEXT;  -- FK → raw_records.id
CREATE INDEX idx_memories_tenant ON memories(tenant_id, scope_type, scope_id, status);
```

`source_ref` remains a **stable URI** (`agent://<agent>/session/<sid>#<rid>`) for external references/backward compatibility; `source_record_id` is the internal precise link to the raw record.

### 3.4 Add `tenant_id` to all derived tables

`memory_relations`, `memory_vectors`, `memory_operations`, `memory_fts` (rebuild the FTS virtual table to include tenant_id filtering), extension schemas — all gain tenant isolation fields.

## 4. Write pipeline (changes)

```
Agent Adapter reads RawRecord (raw turn)
   │
① upsert into raw_records (tenant/principal/session/record_id)
   │
② Normalize to SessionEvent (reuse adapter.Normalize)
   │
③ Domain Policy + LLM extraction → MemoryCandidate (reuse)
   │
④ MemoryService.Create: write memories with tenant_id + source_record_id
   │
⑤ vector indexing (existing)
```

**Key changes**:
- Remove the comment in `contract.RawRecord` that says "must never be copied into Core Storage";
- `SessionEvent` gains `TenantID` / `SourceRecordID`;
- Checkpoints record which raw record was ingested (existing cursor) → reference raw_records.id;
- Replay: same raw_record does not re-extract (source_record_id + idempotency key).

## 5. Recall pipeline (changes)

```
query + tenant_id + visible_scopes
   │
① structured-fact path (existing):
   FTS5 + vector + entity/tag/recency → RRF → graph expansion → rerank → topK_fact
   │
② raw-record path (new):
   for each topK_fact Memory, fetch raw payload by source_record_id,
   rank raw snippets by lightweight keyword/bigram match,
   select relevant raw evidence
   │
③ fusion: fact and raw evidence ranked together with provenance
   │
④ topK → Context (ContextBundle gains an Evidence section)
```

**Rationale**: raw records are an **evidence supplement**, not the primary recall source — avoids full-corpus raw-text search cost/noise; anchoring on facts keeps parameters bounded; for inference questions the indirect clue ("upset by conservatives") enters context directly.

**Optional advanced**: also vector-index raw_records as an independent route (config switch, higher cost).

## 6. Multi-tenant isolation (SaaS foundation)

- **Data isolation**: every table has tenant_id; every query injects tenant_id at Repository layer (not left to callers).
- **Principal isolation**: HTTP/MCP credential registry binds tenant_id + principal_id (extend `httpapi.Principal`).
- **Scope semantics unchanged**: personal / project / agent_private are in-tenant visibility; tenant is the outer hard boundary.
- **Deletion propagation**: deleting a tenant cascades raw_records + memories + derived + extension schemas (transactional/background).
- **Backup/export**: INF-001/INF-010 extended to per-tenant backup/export.

## 7. Documents to update (constraint change)

| Document | Change |
|---|---|
| `15_Breaking_Refactor_Architecture.md` | remove non-goal "do not store full Raw Session"; invariant #3 → "Raw Record stored and tenant-isolated"; add dual-layer section |
| `16_ADR.md` / ADR-010 | from "Raw Session not stored" to "Raw Record stored + deletion propagation + tenant isolation" |
| `06_Memory_Storage_Schema.md` | add raw_records / tenants / principals definitions |
| `00_Product_Baseline.md` / `04_Unified_Memory_Model.md` | add dual-layer model and SaaS positioning |
| `17_Master_Implementation_Backlog.md` | new task group (CORE-RAW / CORE-TENANT / RET-RAW) |

## 8. Migration strategy (existing 4,334 memories)

1. Create default tenant and principals (by existing agent_id).
2. Backfill `raw_records`: dereference existing `agent://pi/session/<sid>#<rid>` to Pi JSONL files, write payload (last time reading external files; afterwards Core self-hosts).
3. Backfill `memories.tenant_id` / `source_record_id`.
4. Rebuild all derived indexes (FTS/vector) — existing Rebuild capability.
5. Verify: every Memory has a non-empty source_record_id with retrievable payload.

## 9. Risks & boundaries

- **Storage cost**: raw text stored; SaaS must meter per tenant.
- **Privacy**: raw payload contains full dialogue → encryption (INF-011 D2) + log redaction (INF-009) + deletion propagation mandatory.
- **Consistency**: raw + fact dual-write needs transactions; replay needs idempotency.
- **Performance**: raw evidence must be fact-anchored; no full-corpus scan.

## 10. Landing order

1. New schema (tenants/principals/raw_records) + tenant_id spread to all tables (Migration 6).
2. Write pipeline: RawRecord stored + source_record_id association.
3. Backfill 4,334 records + index rebuild + consistency verification.
4. Dual-layer recall: fact anchor + raw evidence supplement (switch-controlled).
5. SaaS isolation: principal↔tenant binding + Repository-level forced tenant_id.
6. Docs update (constraint change) + full evaluation regression (25-case + LoCoMo).

## 11. Conclusion

With the "Raw Session not stored" constraint removed, the optimal Core design is **dual-layer storage**: raw records for fidelity + structured facts for precision, linked by source_record_id, all derived indexes rebuildable, tenant as the outer hard boundary. This satisfies lossless information, strongest recall, precise facts, and SaaS safety without compromise.
