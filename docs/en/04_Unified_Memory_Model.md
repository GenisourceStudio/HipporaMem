# Hippora — Unified Memory Model

**Version:** 1.0  
**Status:** Proposed Domain Model

## 1. Purpose

The Unified Memory Model defines the common domain representation used by all Hippora editions and integrations.

It provides a stable abstraction for multiple agents and integrations within one single-user local memory space:

- The local Hippora service and multiple agent clients
- SQLite and local index adapters
- Different LLM providers
- Different embedding providers
- Different AI Agent runtimes
- Different retrieval implementations

The model describes the meaning and lifecycle of memory, not the physical database implementation.

## 2. Domain Modeling Principles

### 2.1 Memory Is Not the Only Domain Object

Hippora should not represent every concept as a generic Memory object.

The domain model should distinguish:

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Embedding Reference
- Conflict
- Job
- Retrieval Trace
- Evaluation Run

### 2.2 Separate Domain Data from Derived Data

Canonical domain records are authoritative.

Derived data includes:

- Full-text indexes
- Vector indexes
- Cached retrieval results
- Consolidated summaries
- Search metadata

Derived data should be rebuildable where practical.

### 2.3 Explicit Scope

Every memory must have an explicit visibility range. The single-machine edition has one local user and one personal memory space; Scope distinguishes Personal, Project, and Agent-private memories.

AgentID is provenance and requester metadata, not a memory ownership field. Scope is a retrieval visibility constraint, not a security sandbox against malicious processes on the same computer.

## 3. Core Domain Objects

### 3.1 Memory

The central retained knowledge unit.

Suggested fields:

| Field | Description |
|---|---|
| id | Unique memory identifier |
| scope_type | personal / project / agent_private |
| agent_id | Source agent that created the memory |
| project_id | Associated project |
| cognitive_type | Cognitive function classification |
| content_category | Semantic content classification |
| content | Human-readable memory content |
| normalized_content | Normalized representation |
| confidence | Confidence in the memory |
| importance | Expected usefulness or significance |
| status | Lifecycle state |
| valid_from | Start of factual validity |
| valid_until | End of factual validity |
| created_at | Time recorded by Hippora |
| updated_at | Last update time |
| last_accessed_at | Last retrieval time |
| access_count | Retrieval count |
| supersedes_memory_id | Memory replaced by this memory |
| metadata | Extensible metadata |

### 3.2 MemoryVersion

Stores the history of a memory.

Suggested fields:

- id
- memory_id
- version_no
- content
- status
- change_reason
- created_at
- created_by
- metadata

Memory versions should make important changes inspectable.

### 3.3 Source

Represents the origin or evidence supporting a memory.

Suggested fields:

- id
- source_type
- source_ref
- event_at
- actor
- evidence_pointer
- trust_level
- raw_content_retained
- lineage
- created_at

Possible source types:

- conversation
- user_instruction
- tool_result
- agent_observation
- imported_record
- consolidation_output

The default privacy policy should preserve source references and evidence metadata rather than copying all raw conversations.

### 3.4 Event

Represents an input occurrence received by Hippora.

Suggested fields:

- id
- scope_type
- agent_id
- project_id
- event_type
- source_ref
- idempotency_key
- payload_hash
- occurred_at
- received_at
- metadata

An Event is not automatically a Memory.

Some events produce no memory at all.

### 3.5 Entity

Represents an identifiable object or concept.

Examples:

- Person
- Organization
- Project
- AI Agent
- Tool
- Product
- Concept

Suggested fields:

- id
- entity_type
- canonical_name
- normalized_name
- aliases
- metadata
- created_at
- updated_at

### 3.6 Relation

Represents a typed connection between memories or entities.

Suggested fields:

- id
- from_object_id
- from_object_type
- to_object_id
- to_object_type
- relation_type
- confidence
- source_id
- created_at
- metadata

Suggested relation types:

| Type | Meaning |
|---|---|
| supports | Provides supporting evidence |
| contradicts | Conflicts with another claim |
| supersedes | Replaces an earlier fact |
| refines | Adds detail or qualification |
| duplicates | Represents substantially the same information |
| derived_from | Derived from another record |
| related_to | General relationship |
| mentions | Refers to an entity |

### 3.7 EmbeddingRef

Represents a vector generated from a memory.

Suggested fields:

- id
- memory_id
- provider
- model
- dimensions
- vector_ref
- content_hash
- created_at

The model should not assume that vector data must be stored in the same database as canonical memory records.

### 3.8 Conflict

Represents an unresolved or resolved disagreement.

Suggested fields:

- id
- memory_id
- candidate_memory_id
- conflict_type
- status
- analysis
- resolution
- resolved_by
- resolved_at
- created_at

### 3.9 Job

Represents asynchronous work.

Examples:

- Extraction
- Embedding
- Deduplication
- Conflict analysis
- Consolidation
- Index refresh
- Expiry
- Cleanup

Suggested fields:

- id
- job_type
- idempotency_key
- status
- payload
- attempt_count
- available_at
- locked_at
- last_error
- created_at
- updated_at

### 3.10 RetrievalTrace

Records how retrieval results were selected.

Suggested fields:

- id
- request_id
- scope
- query_hash
- retrieval_routes
- candidate_ids
- selected_ids
- token_budget
- latency
- created_at

Raw query retention should be configurable.

### 3.11 EvaluationRun

Represents an evaluation execution.

Suggested fields:

- id
- suite_name
- dataset_version
- configuration
- metrics
- started_at
- completed_at

## 4. Memory Classification

Hippora uses two independent classification axes.

### 4.1 Cognitive Type

| Type | Description |
|---|---|
| Working | Short-lived context for current tasks |
| Episodic | Specific experiences and events |
| Semantic | General facts and knowledge |
| Procedural | How-to knowledge |
| Relational | Relationship-oriented knowledge |

### 4.2 Content Category

| Category | Description |
|---|---|
| Preference | Preferences and choices |
| Project Fact | Project-related facts |
| Decision | Decisions and rationale |
| Lesson | Lessons learned |
| Procedure | Reusable processes |
| Task Summary | Task outcome summaries |
| Goal | Objectives |
| Constraint | Restrictions and conditions |
| Profile Fact | Stable profile information |

The two axes must not be merged.

## 5. Scope Model

The single-machine edition supports three visibility scopes within one local personal memory space:

| ScopeType | Meaning | Default visibility |
|---|---|---|
| Personal / Global | Long-lived personal facts, preferences, and habits | All agents connected to the same Hippora instance |
| Project | Knowledge, constraints, and decisions belonging to a project | Agents operating in the same Project context |
| Agent-private | Information explicitly restricted to one agent | The designated agent |

Core fields:

- scope_type: memory visibility type.
- agent_id: the agent that created the memory or made the request; used for provenance and, only for agent_private memories, visibility.
- project_id: identifier for the Project scope.

Personal memories are shared across agents by default. A memory must not be filtered as Agent-private merely because it records an AgentID.

## 6. Confidence and Importance

Confidence and importance are separate concepts.

### Confidence

Measures how strongly available evidence supports the memory.

Potential factors:

- Explicitness of the source
- Source reliability
- Extraction confidence
- Independent corroboration
- Contradictory evidence

### Importance

Measures the expected value of retaining the information.

Potential factors:

- Long-term usefulness
- Relevance to active projects
- Repeated user emphasis
- Future task applicability
- Consequence of forgetting

Neither field should be treated as absolute truth.

## 7. Temporal Model

Hippora must distinguish between record time and factual time.

| Field | Meaning |
|---|---|
| created_at | When Hippora recorded the memory |
| updated_at | When the record was last changed |
| valid_from | When the fact became true |
| valid_until | When the fact stopped being true |
| last_accessed_at | When the memory was last retrieved |

Example:

A user may have used Product A in January and Product B in March.

The March fact does not mean the January fact was false. The facts describe different time periods.

Temporal retrieval must preserve this distinction.

## 8. Lifecycle States

Suggested states:

- candidate
- pending_review
- active
- superseded
- archived
- expired
- rejected
- deleted

A lifecycle policy determines which transitions are allowed.

Deleted memories must be excluded from retrieval immediately.

## 9. Provenance and Lineage

A memory may originate from:

- An explicit user statement
- A conversation
- A tool result
- An agent observation
- An imported structured record
- A consolidation process

A consolidated memory may have multiple source memories.

Hippora should preserve the lineage chain so that a developer can inspect how a knowledge item was created.

## 10. Domain Invariants

1. A Memory must have an owner and scope.
2. A Memory must have one Cognitive Type.
3. A Memory must have one primary Content Category.
4. A Memory should have provenance unless explicitly created without a source.
5. Confidence and importance must not be conflated.
6. Factual validity must be distinguishable from record timestamps.
7. Versions must preserve meaningful historical changes.
8. Relations must be typed.
9. Deleted memories must not be retrieved.
10. Consolidated memories must preserve lineage.

## 11. Schema Evolution

- Domain schema must be versioned.
- Database migrations must be explicit.
- Taxonomy changes require migration mappings.
- Unknown optional metadata should not break core parsing.
- API compatibility should be maintained where practical.
- Storage adapters must implement the same domain semantics.

## 12. Open Design Questions

- Should Entity be included in the first release or introduced in Stage 2?
- Should Relation be a unified polymorphic object or separate memory/entity relation models?
- How should confidence be calibrated across different extraction models?
- Which metadata fields should be standardized versus extensible?
- Which domain objects require immutable version history?