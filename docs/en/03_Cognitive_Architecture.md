# Hippora — Cognitive Architecture

**Version:** 1.0  
**Status:** Architecture Baseline Draft

## 1. Architecture Overview

Hippora models cognition as a set of cooperating capabilities.

It does not treat memory as a passive storage operation.

The system receives experiences, identifies useful information, transforms it into structured memories, associates related knowledge, retrieves relevant context, and updates memory over time.

The core cognitive process consists of:

1. Intake
2. Memory Formation
3. Memory Management
4. Memory Association
5. Memory Consolidation
6. Memory Retrieval
7. Context Assembly
8. Cognitive Evaluation

## 2. High-Level Cognitive Flow

```mermaid
flowchart TD
    A[Agent Experience / Events] --> B[Intake]
    B --> C[Normalization and Scope Validation]
    C --> D[Rules and Policy Filtering]
    D --> E[Memory Formation]
    E --> F[Validation and Candidate Resolution]
    F --> G[Memory Management]
    G --> H[Canonical Memory Store]

    H --> I[Memory Association]
    H --> J[Memory Retrieval]
    I --> J

    J --> K[Context Assembly]
    K --> L[AI Agent]

    H --> M[Memory Lifecycle]
    M --> H

    H --> N[Memory Consolidation]
    N --> H

    J --> O[Cognitive Evaluation]
    E --> O
    M --> O
```

## 3. Cognitive Subsystems

### 3.1 Intake — Experience Input

Purpose: Receive experience and events from AI agents.

Input types may include:

- User messages
- Agent responses
- Tool results
- Task outcomes
- Explicit memory instructions
- External structured events

Responsibilities:

- Input normalization
- Source identification
- Timestamp normalization
- Caller authentication
- Scope resolution
- Idempotency
- Payload validation

Intake should not make complex semantic decisions.

### 3.2 Memory Formation — Memory Creation

Purpose: Transform experience into candidate memories.

Main operations:

- Content filtering
- Candidate extraction
- Classification
- Entity recognition
- Relationship extraction
- Confidence estimation
- Duplicate detection
- Conflict detection
- Candidate validation

The output is not necessarily an active memory.

A candidate may be:

- Accepted
- Pending review
- Rejected
- Merged into an existing memory
- Marked as a conflict

### 3.3 Memory Management — Memory Governance

Purpose: Maintain canonical memory records.

Responsibilities:

- CRUD operations
- Version management
- Status transitions
- Validity management
- Scope enforcement
- Provenance management
- Deletion
- Lifecycle policy enforcement

This subsystem is responsible for the authoritative state of each memory.

### 3.4 Memory Association — Knowledge Relationships

Purpose: Connect memories with entities and other memories.

Examples:

- A project decision relates to a project.
- A preference belongs to a user.
- A procedure is associated with a tool.
- A lesson supports a future recommendation.
- A new fact supersedes an older fact.

Association types include:

- supports
- contradicts
- supersedes
- refines
- duplicates
- derived_from
- related_to
- mentions

The initial release may support basic typed relationships without implementing a sophisticated graph engine.

### 3.5 Memory Consolidation — Experience Integration

Purpose: Transform fragmented experiences into more reusable knowledge.

Possible operations:

- Merge repeated episodes.
- Summarize a series of events.
- Extract lessons.
- Identify reusable procedures.
- Abstract recurring patterns.
- Build higher-level semantic memories.
- Optimize redundant memory structures.

Consolidation is primarily a background operation.

It must preserve source lineage and must not silently overwrite or resurrect deleted memories.

### 3.6 Memory Retrieval — Knowledge Recall

Purpose: Retrieve memories relevant to the current task.

Retrieval methods:

- Exact lookup
- Keyword / full-text search
- Vector search
- Temporal retrieval
- Entity-based retrieval
- Relation-based retrieval
- Multi-hop retrieval in later stages

The retrieval subsystem should prioritize deterministic filtering and efficient candidate generation.

### 3.7 Context Assembly — Cognitive Context Construction

Purpose: Convert retrieved memories into a usable context package.

Responsibilities:

- Relevance ranking
- Deduplication
- Diversity selection
- Temporal qualification
- Token budget management
- Provenance preservation
- Structured output generation

The output is a Context Bundle that can be consumed by different AI agents.

### 3.8 Cognitive Evaluation

Purpose: Evaluate the quality of the entire cognitive process.

It measures:

- Whether important information was remembered.
- Whether irrelevant information was filtered.
- Whether memories were classified correctly.
- Whether retrieval returned useful information.
- Whether updates preserved temporal correctness.
- Whether deletion worked correctly.
- Whether processing cost and latency are acceptable.

## 4. Memory Taxonomy

Hippora uses a two-axis classification model.

The two axes must remain independent.

### 4.1 Cognitive Type

Describes the cognitive function of a memory.

| Type | Meaning |
|---|---|
| Working | Short-lived task-relevant context |
| Episodic | Specific experiences or events |
| Semantic | Generalized facts and knowledge |
| Procedural | Knowledge about how to perform tasks |
| Relational | Knowledge emphasizing relationships between entities or concepts |

### 4.2 Content Category

Describes the semantic subject of a memory.

| Category | Meaning |
|---|---|
| Preference | User or agent preference |
| Project Fact | Project-related fact |
| Decision | A decision and its rationale |
| Lesson | A lesson learned from experience |
| Procedure | A reusable process or instruction |
| Task Summary | Summary of a completed task |
| Goal | An objective or desired outcome |
| Constraint | A restriction or condition |
| Profile Fact | A relatively stable profile attribute |

### 4.3 Why Two Axes?

A memory's cognitive function is different from its content.

For example:

- A project decision can be Episodic when tied to a specific meeting.
- The same decision can become Semantic when represented as a durable current project fact.
- A procedure can be Procedural in cognitive type.
- A user preference can be Semantic or Working depending on its role and duration.

Do not combine both dimensions into one enum.

## 5. LLM and Deterministic Responsibilities

| Capability | Primary implementation |
|---|---|
| Authentication | Deterministic |
| Authorization | Deterministic |
| Scope validation | Deterministic |
| Schema validation | Deterministic |
| Idempotency | Deterministic |
| Simple duplicate detection | Deterministic |
| Semantic extraction | LLM |
| Classification | LLM-assisted |
| Ambiguous duplicate comparison | LLM-assisted |
| Complex conflict interpretation | LLM-assisted |
| Temporal validity enforcement | Deterministic |
| Deletion enforcement | Deterministic |
| Context budget | Deterministic |
| Consolidation | LLM-assisted |

The architecture should avoid calling an LLM for operations that can be handled reliably by deterministic code.

## 6. Execution Planes

### 6.1 Online Plane

Handles user-facing low-latency operations:

- Authentication
- Scope validation
- Retrieval
- Candidate fusion
- Ranking
- Context Assembly

### 6.2 Background Plane

Handles expensive or asynchronous operations:

- Memory extraction
- Embedding generation
- Semantic deduplication
- Conflict analysis
- Consolidation
- Index maintenance
- Expiry and cleanup

### 6.3 Offline Plane

Handles evaluation and optimization:

- Benchmark execution
- Dataset preparation
- Prompt comparison
- Model comparison
- Retrieval tuning
- Regression testing

## 7. Architectural Invariants

1. Canonical memory records are authoritative.
2. Search indexes are derived data.
3. Every memory has an explicit scope.
4. Every memory should preserve provenance where possible.
5. LLM outputs are untrusted until validated.
6. Deleted memories must never be returned by retrieval.
7. Consolidation must preserve lineage.
8. Online retrieval must not wait for unrelated background processing.
9. Cognitive Core must not depend directly on a specific database.
10. Cognitive Core must not depend directly on a specific model provider.

## 8. Architecture Evolution

### Stage 1 — Memory Foundation

- Intake
- Formation
- Basic Management
- Basic Retrieval
- Context Assembly
- Evaluation baseline

### Stage 2 — Memory Intelligence

- Conflict handling
- Entity recognition
- Relation management
- Lifecycle policies
- Versioning and update proposals

### Stage 3 — Knowledge Consolidation

- Cross-session consolidation
- Lesson extraction
- Procedure abstraction
- Memory network optimization

### Stage 4 — Cognitive Intelligence

- Multi-hop retrieval
- Dynamic context assembly
- Adaptive memory policies
- Task relevance judgment

### Stage 5 — Personal Cognitive Experience

- Multi-agent connection management
- Memory inspection across Personal / Project / Agent-private scopes
- Local memory maintenance tools
- Local backup and restore