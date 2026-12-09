# Hippora — Product Requirements Document

**Version:** 1.0  
**Status:** Baseline Draft  
**Product Category:** Cognitive Engine

## 1. Product Overview

Hippora is a cognitive infrastructure layer for AI agents.

It provides persistent memory formation, management, retrieval, and evolution capabilities through a unified interface.

The first release focuses on Memory Foundation.

## 2. Product Goals

The initial product must:

1. Provide a unified local memory interface for different AI agents.
2. Allow multiple agents connected to one Hippora instance to share personal global memories.
3. Transform selected agent experiences into structured memory.
4. Avoid indiscriminate raw conversation storage.
5. Preserve provenance and source references.
6. Support memory classification and lifecycle management.
7. Support keyword and semantic retrieval.
8. Assemble relevant memories into a Context Bundle.
9. Provide a local service on the user's personal computer.
10. Provide agent-facing API and MCP integration.
11. Include an evaluation mechanism.

## 3. Non-Goals

The first release does not aim to:

- Replace Agent Runtime.
- Implement general-purpose planning or reasoning.
- Execute external tools or business operations.
- Train or host foundation models.
- Store all raw conversations.
- Provide a complete enterprise knowledge management platform.
- Provide hosted cloud services, multi-user accounts, or team collaboration.
- Support every possible memory algorithm.

## 4. User Personas

### Persona A — Agent Developer

Needs to integrate persistent memory into an existing agent.

Expected capabilities:

- Create and retrieve memories
- Submit agent events
- Inspect memory records
- Update and delete memories
- Control retrieval scope

### Persona B — Local AI User

Needs local persistence across different AI tools.

Expected capabilities:

- Local memory storage
- Local model configuration
- Data inspection
- Memory correction
- Memory deletion

### Persona C — Multi-Agent Local User

Uses multiple AI agents on one personal computer and wants them to share personal knowledge while preserving project and agent-private boundaries.

Expected capabilities:

- One unified personal memory space
- Cross-agent sharing of personal global memories
- Project-level memory boundaries
- Agent-private memories
- Local data inspection and deletion

## 5. Core Functional Modules

### 5.1 Memory Intake

Purpose: Receive events and memory-related inputs from agents.

Requirements:

- Accept structured events.
- Accept conversation-derived input.
- Accept explicit memory instructions.
- Normalize timestamps and source metadata.
- Record the requesting agent as provenance and validate the ScopeType, ProjectID, and AgentID combination.
- Support idempotency keys.
- Reject malformed requests and invalid scope combinations.

### 5.2 Memory Formation

Purpose: Convert selected inputs into structured memory candidates.

Requirements:

- Filter low-value inputs.
- Extract candidate memories.
- Assign Cognitive Type.
- Assign Content Category.
- Extract entities and relationships when supported.
- Generate confidence estimates.
- Preserve source references.
- Validate structured output.
- Support asynchronous processing.

### 5.3 Memory Management

Purpose: Manage canonical memory records.

Requirements:

- Create memories.
- Read memories.
- Update memories.
- Track versions.
- Change lifecycle states.
- Manage validity windows.
- Support logical deletion.
- Preserve provenance.

### 5.4 Memory Association

Purpose: Connect memories with related entities and knowledge.

Requirements:

- Associate memories with entities.
- Create typed relations.
- Track relation provenance.
- Support basic relation queries.
- Avoid uncontrolled graph expansion.

Advanced multi-hop reasoning is not required in the first release.

### 5.5 Memory Retrieval

Purpose: Retrieve useful memories for an agent request.

Requirements:

- Exact lookup.
- Keyword/full-text search.
- Vector search.
- Hybrid candidate fusion.
- Personal / Global, Project, and Agent-private visibility types.
- Cross-agent sharing of personal global memories.
- Project and agent-private scope filtering.
- Lifecycle filtering.
- Temporal filtering.
- Optional reranking.
- Provenance preservation.

### 5.6 Context Assembly

Purpose: Prepare retrieved memories for agent consumption.

Requirements:

- Accept token budget.
- Rank candidate memories.
- Remove duplicates.
- Preserve important qualifiers.
- Include provenance.
- Return structured Context Bundle.
- Report omitted results and budget usage.

### 5.7 Memory Lifecycle

Requirements:

- Candidate management.
- Activation.
- Reinforcement.
- Refinement.
- Supersession.
- Conflict handling.
- Expiration.
- Archiving.
- Forgetting.
- Deletion.

### 5.8 Memory Inspector

Purpose: Allow developers to understand and manage stored memories.

Initial capabilities:

- Browse memory records.
- View memory type and category.
- View source references.
- View confidence and importance.
- View lifecycle state.
- View related memories.
- Edit or delete authorized memories.

### 5.9 Evaluation

Purpose: Measure the quality of memory operations.

Requirements:

- Run a fixed evaluation dataset.
- Measure extraction quality.
- Measure retrieval quality.
- Measure update correctness.
- Measure deletion correctness.
- Measure latency and cost.
- Compare different model and retrieval configurations.

## 6. Core User Journeys

### Journey 1 — Agent Stores Experience

1. Agent submits an event.
2. Hippora authenticates the caller.
3. Hippora validates scope.
4. Input is normalized.
5. Rules filter low-value content.
6. Extraction creates candidate memories.
7. Validation checks the candidate schema.
8. Duplicate and conflict detection runs.
9. Policy determines whether to activate, defer, or reject.
10. Canonical records and source references are persisted.
11. Embedding and indexing run asynchronously.

### Journey 2 — Agent Retrieves Context

1. Agent submits a retrieval query.
2. Hippora authenticates the request.
3. Scope is resolved and validated.
4. Retrieval routes search for candidates.
5. Candidate fusion combines results.
6. Scope and lifecycle are checked again.
7. Ranking and deduplication are performed.
8. Context Assembly applies the token budget.
9. Hippora returns a Context Bundle.

### Journey 3 — New Evidence Updates Memory

1. New evidence is submitted.
2. Hippora identifies potentially related memories.
3. Duplicate and conflict analysis runs.
4. Evidence is compared with existing records.
5. A safe update may be applied automatically under policy.
6. Ambiguous cases remain pending review.
7. Versions and provenance are retained.

### Journey 4 — User Deletes Memory

1. Authorized caller requests deletion.
2. Hippora marks the memory logically deleted.
3. Retrieval immediately excludes it.
4. Related caches and indexes are invalidated.
5. Background cleanup removes derived artifacts.
6. Deletion is recorded in the audit trail.

## 7. Functional Requirements and Priorities

### P0 — Memory Foundation

| ID | Requirement |
|---|---|
| FR-001 | Unified memory data model |
| FR-002 | Memory CRUD |
| FR-003 | Cognitive Type classification |
| FR-004 | Content Category classification |
| FR-005 | Source and provenance tracking |
| FR-006 | Confidence and importance fields |
| FR-007 | Lifecycle status |
| FR-008 | Scope isolation |
| FR-009 | Idempotent ingestion |
| FR-010 | Basic structured extraction |
| FR-011 | Duplicate detection baseline |
| FR-012 | Full-text retrieval |
| FR-013 | Semantic retrieval |
| FR-014 | Hybrid retrieval |
| FR-015 | Context Bundle |
| FR-016 | Token budget enforcement |
| FR-017 | Minimal API |
| FR-018 | Minimal MCP integration |
| FR-019 | Basic Memory Inspector |
| FR-020 | Evaluation harness |

### P1 — Memory Intelligence

| ID | Requirement |
|---|---|
| FR-101 | Conflict detection |
| FR-102 | Memory versioning |
| FR-103 | Update proposals |
| FR-104 | Expiry and archival |
| FR-105 | Reinforcement and decay |
| FR-106 | Entity extraction |
| FR-107 | Relation extraction |
| FR-108 | Advanced lifecycle policies |

### P2 — Cognitive Intelligence

| ID | Requirement |
|---|---|
| FR-201 | Cross-session consolidation |
| FR-202 | Experience summarization |
| FR-203 | Lesson extraction |
| FR-204 | Procedure abstraction |
| FR-205 | Multi-hop retrieval |
| FR-206 | Adaptive context assembly |
| FR-207 | Advanced cognitive evaluation |

## 8. Non-Functional Requirements

### Performance

- Retrieval must not wait for background consolidation.
- Expensive semantic processing should be asynchronous where possible.
- Stage 0 must establish measurable latency baselines.

### Reliability

- Jobs must be retryable.
- Ingestion must be idempotent.
- Derived indexes must be rebuildable.
- Failed indexing must not invalidate committed canonical records.

### Security

- The local service binds to the loopback interface by default and is not exposed as a public network service.
- All retrieval routes must enforce Scope visibility.
- AgentID is provenance, not an authentication credential.
- Sensitive data should not be logged by default.

### Privacy

- Raw conversation retention is disabled by default.
- Source references are preferred.
- Deletion must prevent future retrieval and resurrection.

### Extensibility

- Storage adapters are replaceable.
- Model providers are replaceable.
- Agent integrations are independent of Cognitive Core.

## 9. Acceptance Criteria

The first usable release is acceptable when:

1. A local instance can create, read, update, and delete memories.
2. A memory can be traced to its source.
3. Scope filtering works across all retrieval routes.
4. Keyword and semantic retrieval are available.
5. Hybrid retrieval can return ranked candidates.
6. Context Assembly respects token budgets.
7. Deleted memories cannot be retrieved.
8. Duplicate ingestion is controlled through idempotency.
9. A sample agent can integrate through API or MCP.
10. A repeatable evaluation report can be generated.

## 10. Release Constraints

The first release should not be delayed by:

- Hosted cloud services and multi-user deployments.
- Organization management, subscriptions, and billing.
- Advanced multi-hop reasoning.
- Large-scale distributed processing.
- A broad integration marketplace.
- Sophisticated adaptive cognitive policies.

## 11. Open Product Questions

- Which agent integrations should be prioritized?
- Which model providers should be included in initial examples?
- Should update proposals be enabled by default?
- What level of manual review should be exposed in the initial Inspector?
- What numerical quality and latency thresholds should define release readiness?

These questions should be resolved through Stage 0 experiments and product validation.