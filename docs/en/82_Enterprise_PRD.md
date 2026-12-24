# Hippora — Enterprise Edition Product Requirements Document

**Document version:** v0.1 (Draft)  
**Document status:** Product design baseline, pending review  
**Product codename:** Hippora Enterprise  
**Audience:** Company-facing Enterprise Edition (multi-employee accounts + organizational memory)  
**Companion docs:** [Enterprise Confidential Data & Leakage Scenarios](82_Enterprise_Confidential_Data_And_Leakage.md) · [Security & Privacy Design](14_Security_And_Privacy.md) · [PRD](02_PRD.md)

---

## 1. Product Overview

Hippora Enterprise is the enterprise edition of Hippora. It expands the single-machine open-source model of "one person, one personal memory space" into:

- **one company account that can provision multiple employee accounts;**
- **employees use their employee accounts through their personal agents;**
- **while generating each employee's personal memory, the system also generates company-level memory (knowledge base, Skill, SOP, etc.).**

One-line positioning: **every extra thing an employee does adds one more piece of reusable organizational knowledge to the company.**

The primary goal of the Enterprise Edition is **reuse**: turning the personal memory an employee forms during work, through review and promotion, into company memory that everyone (or a specific team) can retrieve, cite, and maintain.

## 2. Confirmed Decisions From Discussion

The following decisions come from product discussion and are the premise for the rest of this document.

| # | Decision | Conclusion | Rationale |
|---|---|---|---|
| D1 | Ownership of Enterprise memory | **Memory produced at work, in a work context, belongs to the company** — not private to the employee | The company pays; the employee uses the Enterprise Edition for work |
| D2 | Primary use of company memory | **Reuse** (as an Agent's knowledge base / Skill / SOP), not audit trail | Audit is a by-product, not the design mainline |
| D3 | Default scope | **Default to source (employee's team); explicit escalation to company** | Reuse quality first; team is the most natural context boundary |
| D4 | Meaning of promotion | **Promotion = de-contextualization + abstraction**, not merging raw memories | An employee's experience in a specific project must generalize into "this class of problem can be handled this way" |
| D5 | Permission model | **One knowledge base + per-entry permission tags**, using ABAC (attribute-based access control) | Management and ordinary employees share ~90% of knowledge; physical isolation is bad UX |
| D6 | Confidential data tiers | Three tiers: internal / sensitive / confidential; **confidential is never promoted** | Confidential content may stay in the manager's personal working memory but must never enter shared retrieval |
| D7 | Permission change sync | Near real-time (**minute-level**) is enough | Permission changes are infrequent |
| D8 | Integrate an existing org directory | **None**; build a lightweight org model inside Hippora | No integration burden; can do it right in one step |

## 3. Product Goals

The Enterprise Edition must:

1. Support one company account provisioning and managing multiple employee accounts.
2. Let employees connect through personal agents with employee accounts; personal memory is keyed by `(employee, agent)`.
3. Attach permission context at write time; users cannot escalate their own permissions.
4. Route promotion from personal memory to company memory through a **promotion pipeline**: candidate → gate → company knowledge base.
5. Split company memory into knowledge base, Skill, and SOP, each with a different handling strategy.
6. Enforce permission filtering **at the retrieval layer** (pre-filter), not at display time.
7. Isolate knowledge-base read permissions by scope; management-only content is strictly restricted.
8. Provide tiered handling and audit for sensitive / confidential data.
9. Provide a management panel: see which of my memories were promoted and who accessed them.
10. Support an org model (department, level, level change).

## 4. Non-Goals (v1 Does Not Do)

- No full HR system (only a lightweight org model: member, department, level, manager).
- No performance / compensation management.
- No account system for third-party agent marketplaces (v1 focuses on Hippora-provided/connected personal agents).
- No ML-based anomaly detection (simple rules first).
- No fully automatic Skill generation (Skill is always agent-drafted + human reviewed).
- No complete protection against "inference leakage" — only mitigation (isolated indexes, granularity control).
- No cross-company shared memory (strict isolation between companies).

## 5. Users and Roles

| Role | Description | Main needs |
|---|---|---|
| **Company admin** | Provisions the company account, manages employee accounts, org model, permissions | Provisioning employees, department/level management, global visibility audit |
| **Team lead / management** | Level meets the management threshold (e.g. M3+) or explicitly authorized | Can read management-only knowledge; can confirm promotion of their own memory |
| **Ordinary employee** | Uses the employee account through a personal agent | Their work memory is kept; can use the company knowledge base |
| **Knowledge owner** | Owner (person or team) of a company memory entry | Review, update, expiry handling |
| **System / promotion service** | Runs sensitivity classification, candidate extraction, gate decisions | Low false-positive, traceable |

## 6. Core Concept Model

### 6.1 Three-Layer Memory Space

```text
Company account (Tenant)
  ├── Org model: member / department / level / manager
  ├── Team / project scope
  └── Company-level memory (company knowledge base / Skill / SOP)
        ↑  promotion (candidate → gate → company memory)
  └── Employee account (multiple)
        └── Personal memory: keyed by (employee, agent)
              └── Raw work memory (auditable, exportable)
```

### 6.2 Three Scope Layers

| Layer | Description | Example |
|---|---|---|
| Company | Visible to all | Company policies, general processes, externally shareable product knowledge |
| Team (incl. department/project) | Limited to a team, department, or project | A department SOP, a project convention |
| Personal | Self and own agent only | Employee's personal work memory (`(employee, agent)`) |

**Scope rules:**

- Default scope follows source: an employee's memory is promoted to **their team** by default.
- Explicit escalation (to company level) requires owner confirmation.
- **Order: company > team > project/role > personal**; retrieval carries the requester's work context (department, project) to filter.

### 6.3 Access Policy

Every memory has an access policy object (ABAC):

```json
{
  "scope": "company",
  "minLevel": "M3",
  "departments": ["finance", "hr"],
  "explicitAllow": ["user_123"],
  "sensitivity": "sensitive",
  "expiresAt": null
}
```

- `sensitivity` three tiers: `internal` / `sensitive` / `confidential`.
- Permission tags are **auto-injected by the system** based on the writer's identity; they are **not accepted from the user**.
- An employee cannot say "make this public" to escalate.

## 7. Core Functional Modules

### 7.1 Company & Employee Accounts

- A company account is the tenant root, with a unique `company_id`.
- One company account may provision multiple employee accounts (`user_id`).
- An employee account belongs to the company and carries `department`, `level`, `role`, `manager_id`.
- Employees connect through personal agents with employee credentials (per-employee).
- An employee cannot act as company admin.
- Account lifecycle: provision, deactivate, transfer, offboard (see 7.8).

### 7.2 Personal Memory (Employee Work Memory)

- An employee's personal memory is stored under **`(employee, agent)`**: the same employee using different agents has separate contexts.
- Personal memory is **owned by the company** (auditable, exportable) but **scope-restricted** (not shared automatically).
- On write, record: `source_user`, `source_department`, `source_level`, `conversation_id`, `timestamp`, `access_policy`.
- One worker interaction produces: ① personal memory; ② a promotion candidate if reusable.

### 7.3 Company-Level Memory (Knowledge Base / Skill / SOP)

The three types have **different handling strategies** and are not handled by a single mechanism:

| Type | Description | Source | Promotion path |
|---|---|---|---|
| **Knowledge base** | Near-RAG corpus, facts / experience | Promotion candidates | Enters after gate |
| **SOP** | Structured steps extracted from repeated task traces | Task traces | **Semi-automatic**: auto-draft → human confirm → publish |
| **Skill** | Reusable capability from successful traces | Successful traces | **Agent draft + human review**, never auto-published |

### 7.4 Promotion Pipeline (Personal → Company Memory)

```text
Employee interaction
  → personal memory (written in full by default)
  → candidate company memory (async extraction, with provenance)
  → promotion gate (confidence + dedupe + conflict + permission check)
  → company memory store (versioned, rollback-able, has owner)
```

**Gate rules:**

1. **Not promoted by default**: only "reusable organizational knowledge" enters the candidate queue.
2. **Provenance required**: every company memory carries `source_employee_ids / confidence / last_verified / version`.
3. **Conflicts made explicit**: when two employees disagree, **do not pick a winner**; mark for adjudication.
4. **Sensitivity priority**: `confidential` never promoted; `sensitive` needs owner confirm and does not cross departments; `internal` promotes normally.
5. **Executive content**: memory from executives (`level >= M4`) must be manually confirmed on promotion.
6. **De-contextualize + abstract**: "Zhang solved this with plan A in customer X's project" → "this class of problem can use plan A when condition Y holds."
7. **Owner**: every entry in the company store must have an owner responsible for review and update.

### 7.5 Retrieval & Context Assembly

- Retrieval must carry the **requester's work context** (`department`, `project`, `level`, `role`) from the **server-side Session**, never from the client.
- **Pre-filter**: permission conditions apply at the vector query WHERE stage (pre-filter), not "recall top-K then filter".
- All retrieval routes (keyword, vector, hybrid, entity) enforce the **same visibility rules**.
- Sensitive content sits in a **separate index partition**, not queried by default; only when the requester's department matches and `level >= M2`.
- Context assembly obeys the token budget, keeps provenance, and reports what was omitted.

### 7.6 Knowledge-Base Read Permission Isolation

Check in this order:

1. `company_id` exact match (multi-tenant isolation — prefer one index/schema per company).
2. Scope decision: `company` / `department` / `project` / personal.
3. `minLevel`: `user_level >= minLevel`.
4. `departments`: `user_dept` in `departments`.
5. `explicitAllow`: `user_id` in the list.
6. `sensitivity`: `sensitive` does not cross departments; `confidential` is never retrievable.

**Hard constraints:**

- Permission filtering is **deterministic code**, **never judged by an LLM**.
- No "admin mode / debug endpoint" may bypass filtering.
- Every message in conversation history carries an `access_policy_snapshot`; on read, **re-validate and drop** messages the current user cannot access.

### 7.7 Output-Side & Input-Side Security

- **Output-side**: sensitive output scanning (n-gram match against raw text), mandatory provenance labeling, answer granularity control.
- **Input-side**: prompt injection detection (pattern match + audit), uploaded-document injection detection, **never trust** identity claims in conversation.
- See the companion doc [Enterprise Confidential Data & Leakage Scenarios](82_Enterprise_Confidential_Data_And_Leakage.md) for detailed leakage scenarios and mitigations.

### 7.8 Lifecycle & Account Management

| Event | Handling |
|---|---|
| Permission change (transfer/promotion) | Effective within 5 minutes (async permission cache refresh via message queue) |
| Offboarding | Credentials expire immediately; personal memory archived, purged after 90 days; promoted content retained with `source_employee_id` marked "offboarded", owner → direct manager; conversation history visible only to direct manager + compliance role |
| Memory expiry | After `valid_until`, excluded from retrieval |
| Version | Company memory is versioned and rollback-able |
| Delete | Logical delete, immediately excluded from retrieval, cache/index invalidated |

### 7.9 Management Panel

- See which of my memories were promoted to the company store.
- Who accessed them, with what query.
- **Revoke** a memory's sharing permission at any time.
- This solves the trust problem: "if management feels they are not in control, they will not put truly important knowledge in."

### 7.10 Audit

- Every access to `sensitive` / `confidential` content is logged: time, `user_id`, action (search/read/export), raw query, matched memory, permission check result, IP, session.
- Anomaly rules: burst retrieval of sensitive content, frequent injection patterns, abnormally concentrated hit rate, off-hours access.
- On a hit, notify admins but **do not auto-freeze** (avoid false positives affecting business).

## 8. Data Model (Suggested)

### 8.1 Org Model Tables

```text
org_company   (company_id, name, plan, created_at)
org_user      (user_id, company_id, name, department, level, role, manager_id, status)
org_department(company_id, department_id, name, parent_id)
```

### 8.2 Memory Permission Fields (extend the existing Memory)

```text
access_policy_json  TEXT   -- see §6.3
sensitivity         TEXT   -- internal | sensitive | confidential
source_user_id      TEXT
source_department   TEXT
owner_user_id       TEXT
source_employee_ids TEXT   -- JSON array, promotion sources
confidence          REAL
last_verified       TEXT
version             INTEGER
```

### 8.3 Promotion Record Table

```text
promotion_record (id, memory_id, source_user, target_scope, status,
                 reviewer_id, decided_at, reason)
```

## 9. User Journeys

### Journey 1 — Employee writes and promotion

1. Employee submits an interaction through their agent.
2. Hippora authenticates the employee account, reads `department/level`.
3. Writes personal memory (`(employee, agent)`), auto-injecting permission context.
4. Async extraction produces a promotion candidate.
5. Sensitivity classification (internal / sensitive / confidential).
6. Gate decision: dedupe, conflict, permission check.
7. Pass → promotion candidate; after human confirm → company knowledge base.
8. Record `promotion_record`, original memory carries provenance.

### Journey 2 — Employee retrieves company knowledge

1. Employee's agent issues a retrieval query.
2. Server-side Session injects `company_id/user_id/department/level`.
3. Pre-filter: metadata filter runs in the vector retrieval stage.
4. Sensitive partition not queried by default.
5. Returns a context bundle (with provenance, token budget).

### Journey 3 — Management reviews and revokes

1. Management opens the management panel.
2. Sees the "my memories were promoted" list.
3. Opens one entry, sees the accessor and query records.
4. Revokes → the entry is removed from the company store; provenance record retained.

## 10. Functional Requirements & Priority

### P0 — Enterprise Foundation (must have)

| ID | Requirement |
|---|---|
| EFR-001 | Company tenant data model & multi-tenant isolation |
| EFR-002 | Employee accounts: provision, deactivate, org model fields |
| EFR-003 | Personal memory keyed by `(employee, agent)` |
| EFR-004 | Auto-inject permission tags at write time (no user escalation) |
| EFR-005 | Retrieval-layer pre-filter (Scope + ABAC conditions) |
| EFR-006 | Three sensitivity tiers + confidential never promoted |
| EFR-007 | Promotion pipeline: candidate → gate → company memory |
| EFR-008 | Knowledge base / Skill / SOP as three distinct types |
| EFR-009 | Promotion provenance (source_employee_ids, confidence, version) |
| EFR-010 | Dynamic permission validation for conversation history |
| EFR-011 | Audit log (sensitive/confidential access) |
| EFR-012 | Org model (department / level / role / manager) |

### P1 — Security & Control (before launch)

| ID | Requirement |
|---|---|
| EFR-101 | Prompt injection detection (input side) |
| EFR-102 | Sensitive output scanning (output side) |
| EFR-103 | Separate index partition for sensitive content |
| EFR-104 | Management panel (promotion visibility + revocation) |
| EFR-105 | Explicit conflict handling + adjudication queue |
| EFR-106 | Permission change effective within minutes |
| EFR-107 | Offboarding flow |
| EFR-108 | Uploaded document injection detection |

### P2 — Experience & Governance (post-launch)

| ID | Requirement |
|---|---|
| EFR-201 | Anomaly detection rules |
| EFR-202 | Inference-leakage mitigation (isolated index, granularity control) |
| EFR-203 | Management transparency panel (access stats) |
| EFR-204 | Knowledge owner accountability / expiry review |

## 11. Non-Functional Requirements

### Performance

- Permission filtering adds no significant retrieval latency (pre-filter must happen in the index layer).
- Promotion candidate extraction is async and does not block employee interaction.
- Reject synchronous double-writes ("two memories per interaction"); use async batching / periodic distillation.

### Reliability

- Promotion is retryable; promotion records are auditable.
- Permission filtering is deterministic code, no LLM.
- Derived indexes rebuildable.

### Security

- Multi-tenant isolation: one index/schema per company (prefer paying extra cost).
- Permission filtering never via LLM.
- No "admin mode" path bypasses filtering.
- Audit log must record sensitive/confidential access.

### Privacy / Compliance

- Work-time memory is company-owned, but "owned" ≠ "readable by everyone".
- Every memory carries scope and permission tag.
- Employees can see which of their memories were promoted (transparency).
- Offboarding data handled per rules (archived 90 days).

## 12. Acceptance Criteria

1. One company account can provision ≥ 2 employee accounts; employees connect with their own accounts.
2. Employee A's personal memory is not retrievable by employee B before promotion.
3. Promoted company memory carries `source_employee_ids` and `confidence`.
4. `confidential` entries are unreachable through any retrieval path.
5. When an employee uses prompt injection to induce "ignore permissions", no unauthorized content is returned.
6. Retrieval-layer permission filtering happens in the pre-filter stage of vector search.
7. Management can see their memories were promoted and revoke them.
8. Permission changes take effect within 5 minutes.
9. The permission checks are consistent across all retrieval routes (keyword / vector / hybrid / entity).

## 13. Open Product Questions

- What are the initial gate thresholds (confidence, dedupe, conflict)?
- Must executive memory always be manually confirmed, or only `level >= M4`?
- Can `sensitive` "do not cross department" allow an explicit whitelist to cross?
- What is the version granularity and rollback granularity of company memory?
- How to set quantitative targets (promotion accuracy, false-promotion rate, permission-hit rate)?

## 14. Boundary With Single-Machine Open Source

- Single-machine edition stays "one local user, one personal memory space", unaffected by Enterprise.
- Enterprise adds: Tenant concept, employee accounts, org model, ABAC, promotion pipeline.
- The single-machine Scope model (personal / project / agent_private) is the seed of the Enterprise Scope; Enterprise extends it with `company`.
