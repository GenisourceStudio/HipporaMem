# Hippora — Technical Roadmap and Stage 0 Implementation Plan

**Document version:** v1.0  
**Document status:** Implementation planning draft  
**Development approach:** Vibe Coding  
**Primary development environment:** macOS  
**Core goal:** Validate key technologies first, then proceed to formal product development

---

## 1. Document Goals

This document defines Hippora's staged product roadmap, technical implementation order, Stage 0 technical validation tasks, acceptance criteria, and execution standards for AI Coding Agents.

Hippora should not build a complete Cognitive Engine from the very beginning.

The correct implementation strategy is:

1. Validate the most critical technical assumptions.
2. Determine the domain model and module boundaries.
3. Build a minimal runnable system.
4. Validate memory quality through evaluation.
5. Then progressively add advanced cognitive capabilities.

## 2. Overall Product Roadmap

< table />

| Stage | Name | Core goal |
|---|---|---|
| Stage 0 | Technical Validation | Validate the technical route and key architecture |
| Stage 1 | Memory Foundation | Build reliable foundational memory capability |
| Stage 2 | Memory Intelligence | Add conflict, update, and lifecycle intelligence |
| Stage 3 | Knowledge Consolidation | Cross-session knowledge consolidation and experience abstraction |
| Stage 4 | Cognitive Intelligence | Dynamic retrieval and advanced cognitive capabilities |
| Stage 5 | Personal Cognitive Experience | Improve local memory management and multi-agent integration |

## 3. Stage 0 — Technical Validation

### 3.1 Goals

Stage 0 is not a formal product development stage, but a technical validation stage.

It needs to answer:

- Is the currently selected runtime architecture suitable for Desktop?
- Can SQLite meet the initial storage needs?
- How should the Storage Abstraction be designed?
- How should FTS and vector retrieval be combined?
- What is the quality, latency, and cost of the LLM Pipeline?
- How to isolate background jobs from online retrieval?
- How do the API and MCP share core logic?
- How can multiple agents connected to one Hippora instance share Personal memories while respecting Project and Agent-private boundaries?

### 3.2 Stage 0 Deliverables

Must produce:

1. Technology selection validation report.
2. SQLite Schema PoC.
3. Minimal Storage Port interface.
4. FTS / Vector / Hybrid Retrieval comparison report.
5. LLM Extraction / Deduplication comparison report.
6. Background Worker PoC.
7. API / MCP PoC.
8. Shared domain model prototype.
9. Reproducible evaluation dataset.
10. ADR decision records.

### 3.3 Stage 0 Technical Validation Tasks

#### Task 0.1 — Development Environment and Engineering Skeleton

Goal:

Establish Hippora's minimal engineering skeleton.

Validate:

- Mac development environment.
- Backend service startup.
- Database connection.
- Configuration loading.
- Structured logging.
- Basic automated tests.

Acceptance:

- The service can be started locally with a single command.
- Tests can be run.
- SQLite can be connected.
- Configuration files and key management boundaries are clear.
- The project directory reflects module boundaries.

#### Task 0.2 — Unified Memory Model

Goal:

Establish a unified domain model.

Objects to validate:

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Job

Key points:

- Cognitive Type is separated from Content Category.
- The Scope model is clear.
- The semantics of time fields are clear.
- The Lifecycle state machine is clear.
- Provenance is traceable.

Acceptance:

- Core domain objects have clear structure.
- The domain model does not depend on the database type.
- Key objects have unit tests.
- There is a clear mapping between Schema and domain objects.

#### Task 0.3 — SQLite Storage Adapter

Goal:

Validate the feasibility of SQLite as the initial database for Desktop.

Validate:

- Transactions.
- Migration.
- Concurrent read/write.
- Indexes.
- Data backup.
- Data recovery.
- Database file growth.

Acceptance:

- Memory CRUD works correctly.
- Memory Version transaction consistency is maintained.
- Source associations work correctly.
- Data migration is reproducibly verifiable.
- Deletion state can be reliably propagated.

#### Task 0.4 — Storage Abstraction

Goal:

Determine the minimal Storage Port.

Key validations:

- Repository Interface.
- Transaction Manager.
- Migration Interface.
- Pagination.
- Filtering.
- Batch Operations.

Acceptance:

- The Cognitive Core does not directly reference the SQLite client.
- Repository interfaces are centered on domain operations.
- The SQLite Adapter is an independent implementation.
- Domain logic can be verified through test doubles.

Stage 0 is not required to implement a second database simultaneously.

#### Task 0.5 — Embedding and Retrieval Validation

Goal:

Compare different retrieval approaches.

Test plan:

1. Exact Lookup.
2. Keyword / FTS.
3. Vector Retrieval.
4. Hybrid Retrieval.

Evaluation dimensions:

- Precision@K.
- Recall@K.
- MRR.
- nDCG.
- P50/P95 Latency.
- Index build time.
- Storage footprint.
- Update and deletion cost.

Acceptance:

- There is a fixed test set.
- It can be run repeatedly.
- Different Embedding Models can be compared.
- The first-version retrieval baseline is determined.
- Chinese retrieval performance is validated in practice.

#### Task 0.6 — LLM Formation Pipeline

Goal:

Validate the basic formation flow from events to memory.

```text
Event
  |
  v
Rules Filtering
  |
  v
LLM Structured Extraction
  |
  v
Validation
  |
  v
Candidate Memory
  |
  v
Duplicate Detection
  |
  v
Persistence
```

Need to compare:

- Extraction quality across different models.
- Rule-based filtering versus direct LLM extraction.
- Single-stage versus multi-stage processing.
- Different Prompt versions.
- The stability of Structured Output.

Evaluation:

- Extraction Precision.
- Extraction Recall.
- Classification Accuracy.
- Duplicate Detection Accuracy.
- Cost per Event.
- P50/P95 Latency.

Acceptance:

- Structured output passes Schema validation.
- Erroneous output has a clear handling strategy.
- Retries do not create duplicate memories.
- Each candidate can be traced back to its source.
- LLM calls have cost and latency records.

#### Task 0.7 — Deduplication PoC

Goal:

Validate the judgment of relationships between new candidates and existing memories.

Relationships:

- Duplicate
- Reinforcement
- Refines
- Supersedes
- Contradicts
- Unrelated

Recommended flow:

1. Rule-based filtering.
2. Exact hash comparison.
3. Keyword candidate recall.
4. Vector candidate recall.
5. Semantic judgment over a limited set of candidates.
6. Produce a handling proposal.
7. Execute according to policy or await review.

Acceptance:

- Can distinguish duplicates from reinforcements.
- Does not easily merge facts from different times.
- Does not unconditionally overwrite old memories.
- Low-confidence results enter pending review.
- Can record the basis for judgment.

#### Task 0.8 — Background Worker

Goal:

Validate the asynchronous execution of time-consuming tasks.

Tasks:

- Extraction
- Embedding
- Indexing
- Deduplication

Acceptance:

- Tasks have idempotency keys.
- Failed tasks can be retried.
- Can recover after application restart.
- The Worker does not block online Retrieval.
- Tasks after deletion do not resurrect memory.

#### Task 0.9 — API / MCP PoC

Goal:

Validate Agent integration.

Implement:

- Health
- Event Ingestion
- Memory Search
- Memory Get
- Context Build

Acceptance:

- The HTTP API works correctly.
- MCP Tools can be invoked.
- API and MCP return semantically consistent results.
- Scope verification is effective.
- Error formats are unified.

#### Task 0.10 — Local Multi-Agent Memory Sharing

Goal:

Validate that multiple local agents can safely share one personal memory space.

Acceptance:

- Personal / Global memories can be retrieved across agents.
- Project memories are visible only in the active Project context.
- Agent-private memories are visible only to the designated agent.
- AgentID remains provenance and is not a default isolation condition.
- The Cognitive Core is decoupled from SQLite through the Storage Port.
- The Model Adapter can be independently replaced.

#### Task 0.11 — Evaluation Harness

Goal:

Establish a minimal reproducible evaluation system.

Includes:

- Test datasets.
- Ground Truth.
- Model configuration.
- Prompt versions.
- Retrieval configuration.
- Metric computation.
- Result recording.
- Experiment comparison.

Acceptance:

- The same configuration can be run repeatedly.
- Different models can be compared.
- Different retrieval strategies can be compared.
- Can output cost, quality, and latency reports.

## 4. Stage 0 Execution Order

It is recommended to divide into four Sprints.

### Sprint 0A — Foundational Engineering Validation

- Task 0.1
- Task 0.2
- Task 0.3
- Task 0.4

Output: minimal engineering skeleton, domain model, SQLite Adapter, Storage Port.

### Sprint 0B — Retrieval Technology Validation

- Task 0.5
- Evaluation Harness foundational parts

Output: retrieval experiment data and a first-version approach recommendation.

### Sprint 0C — Memory Formation Validation

- Task 0.6
- Task 0.7
- Task 0.8

Output: Formation Pipeline and asynchronous task prototype.

### Sprint 0D — Agent Integration Validation

- Task 0.9
- Task 0.10
- Task 0.11

Output: API / MCP PoC, cross-agent Scope validation, and evaluation report.

Sprints are a suggested way of organizing work, not a fixed schedule.

## 5. Stage 0 Technology Selection Decision Checklist

| Item | Current direction | Final confirmation method |
|---|---|---|
| Desktop database | SQLite | PoC |
| Desktop container | Wails or equivalent | Prototype comparison |
| Backend | To be validated by engineering | Development efficiency and maintenance cost |
| FTS | SQLite FTS5 candidate | Chinese retrieval test |
| Vector | To be validated | Performance and quality comparison |
| LLM Provider | User-configurable | Adapter validation |
| Embedding | User-configurable | Quality and cost test |
| Job Queue | Local job table + Worker | Recovery and idempotency test |
| Agent Protocol | HTTP + MCP | PoC |

## 6. Stage 1 — Memory Foundation

The goal of Stage 1 is to produce the first usable product version.

### Feature scope

- Unified Memory Model.
- Event Ingestion.
- Memory Extraction.
- Basic Classification.
- Basic Deduplication.
- SQLite Adapter.
- Keyword Retrieval.
- Vector Retrieval.
- Hybrid Retrieval.
- Context Assembly.
- HTTP API.
- MCP Server.
- Model Adapter.
- Memory Inspector.
- Basic Evaluation.

### Not included for now

- Complex multi-hop relational reasoning.
- Advanced adaptive memory strategies.
- Complete knowledge graph.
- Hosted cloud services and multi-user organization collaboration.
- Account centers, subscriptions, and billing systems.

## 7. Stage 2 — Memory Intelligence

Goal: enable memory not only to be stored and retrieved, but also to update and evolve correctly.

Key capabilities:

- Conflict Detection.
- Conflict Resolution.
- Entity Recognition.
- Relation Management.
- Memory Versioning.
- Reinforcement.
- Decay.
- Expiration.
- Forgetting.
- Update Proposal.

## 8. Stage 3 — Knowledge Consolidation

Goal: form stable knowledge structures from a large number of scattered memories.

Key capabilities:

- Cross-session Consolidation.
- Experience Extraction.
- Project Summary.
- Decision History.
- Knowledge Abstraction.
- Memory Network Optimization.

## 9. Stage 4 — Cognitive Intelligence

Goal: increase the intelligence with which Agents use memory.

Key capabilities:

- Multi-hop Retrieval.
- Dynamic Context Assembly.
- Task Relevance Evaluation.
- Adaptive Memory Policy.
- Temporal Reasoning.
- Advanced Cognitive Evaluation.

## 10. Stage 5 — Personal Cognitive Experience

Goal: improve the management experience for a local personal memory space after core memory capabilities are stable.

Key capabilities:

- Multi-agent connection management.
- Scope inspection for Personal / Project / Agent-private memories.
- A more complete Memory Inspector.
- Local backup and restore experience.
- Memory correction and batch maintenance tools.

This stage retains the single-machine, local, single-user boundary and does not introduce account centers, organizations, tenants, or billing.

## 11. Vibe Coding Execution Standards

Hippora adopts AI Coding Agents for assisted development.

Recommended flow:

```text
Product / Architecture Document
             |
             v
         Task Definition
             |
             v
       Cursor / AI Agent
             |
             v
         Implementation
             |
             v
          Automated Test
             |
             v
        Human Review
             |
             v
        ADR / Doc Update
```

### 11.1 AI Agents must not change the architecture baseline on their own

AI Coding Agents must not, without confirmation:

- Change the database.
- Change the core language.
- Introduce microservices.
- Remove the Storage Abstraction.
- Couple the Cognitive Core with the UI.
- Hard-code the model Provider.
- Change the Memory classification system.
- Change the semantics of Scope isolation.

When an architecture conflict is discovered, first propose a solution and an ADR; do not make modifications directly and without authorization.

### 11.2 Every task must include

- Background.
- Goal.
- Scope.
- Non-goals.
- Inputs and outputs.
- Constraints.
- Acceptance criteria.
- Testing requirements.
- Documentation update requirements.

### 11.3 Code completion does not equal task completion

Every task must pass:

- Compilation.
- Unit tests.
- Integration tests (where applicable).
- Key boundary tests.
- Documentation checks.

## 12. Cursor Execution Prompt Template

The following prompt can serve as the base template for every Stage 0 task.

```text
You are participating in the development of the Hippora project.

Hippora is a Cognitive Engine for AI Agents.
The current stage is Stage 0 — Technical Validation.

Before you start modifying code, please first read:
1. Product Strategy
2. PRD
3. Cognitive Architecture
4. Unified Memory Model
5. System Architecture
6. The technical documentation corresponding to the current task
7. ADR

Execution requirements:

1. Do not change already-confirmed architectural decisions on your own.
2. Do not let the Cognitive Core directly depend on the database or model SDK.
3. Use explicit interfaces and module boundaries.
4. Prefer the minimal verifiable implementation.
5. Do not prematurely introduce microservices or unnecessary infrastructure.
6. First analyze the existing project, then propose an implementation plan.
7. List the files to be modified before implementing.
8. Run the relevant tests after implementing.
9. Output the test results and unresolved issues.
10. Synchronously update the necessary technical documentation.

If you find documentation conflicts, technical infeasibility, or unclear architectural boundaries:
Stop the relevant implementation, first list the issues and a proposed solution, and do not make major architectural decisions on your own.

Current task:
[Fill in the specific task here]

Acceptance criteria:
[Fill in the acceptance conditions here]
```

## 13. Stage 0 Completion Criteria

Stage 0 can end only after the following conditions are met:

- [ ] The engineering skeleton is runnable.
- [ ] The domain model has passed initial validation.
- [ ] The SQLite Adapter is usable.
- [ ] The Storage Port boundary is clear.
- [ ] FTS and Vector approaches have been compared.
- [ ] Hybrid Retrieval has reproducible evaluation.
- [ ] The Extraction Pipeline has quality data.
- [ ] Deduplication has test data.
- [ ] The Background Worker has recovery capability.
- [ ] The API / MCP PoC is usable.
- [ ] Personal memories are shared across agents, and Project / Agent-private boundaries pass tests.
- [ ] The Evaluation Harness is runnable.
- [ ] Key ADRs have been recorded.
- [ ] Major technical risks have been identified with handling plans.

## 14. Project Management Principles

It is recommended to use three categories of tasks:

### Architecture Task

Architectural decisions and boundary definitions.

### Engineering Task

Actual code implementation and technical validation.

### Evaluation Task

Experiment data, performance testing, and quality validation.

Not all tasks should be categorized as ordinary development tasks.

## 15. Architectural Conclusion

Hippora should treat Stage 0 validation as the prerequisite stage for formal product development.

The development order should be:

**First validate the domain model and storage, then validate retrieval and memory formation, and finally validate Agent integration and the shared architecture.**

The output of Stage 0 is not a feature-complete product, but a validated, reproducible technical baseline that can safely proceed to Stage 1.
