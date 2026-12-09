# Hippora — Overall System Architecture

**Document version:** v1.0  
**Document status:** Architecture baseline draft  
**Architecture direction:** Modular Cognitive Engine  
**Applicable version:** Single-machine open-source edition

---

## 1. Document Objective

This document defines the overall system architecture of Hippora, including:

- System layering.
- Core modules.
- Module responsibilities.
- Dependencies between modules.
- Data flow.
- Model abstraction.
- Storage abstraction.
- Asynchronous processing.
- The boundary between the local service and multiple agent clients.
- Evolution strategy.

The goal is to build a lightweight, maintainable personal memory service that lets multiple agents share one memory space without introducing distributed-system complexity the current product does not need.

## 2. Architectural Design Principles

### 2.1 Modular Monolith First

Adopt a modular monolith architecture in the early stage.

Do not split into microservices in the first phase.

Modules interact through explicit interfaces to avoid forming unmaintainable code coupling.

### 2.2 Cognitive Core Independence

The Cognitive Core does not depend on:

- SQLite.
- PostgreSQL.
- A specific LLM Provider.
- A specific Embedding Provider.
- A specific Agent Runtime.
- A specific frontend framework.

### 2.3 One Local Core, Multiple Agent Clients

Multiple local agents connect to the same Hippora service and share one personal memory space.

Agent adapters handle protocol and input-format conversion. Memory visibility is determined by Scope, not automatically isolated by AgentID.

### 2.4 Online and Background Separation

Low-latency retrieval and time-consuming memory-processing tasks must be isolated.

### 2.5 Evaluation Built-in

Evaluation capability should enter the system design from the first phase, rather than being added after the product is complete.

## 3. System Layering

Four main layers are recommended:

```text
+------------------------------------------------------+
|                 Integration Layer                    |
|                                                      |
|       Agent SDK / API / MCP / Agent Adapters          |
+------------------------------------------------------+
|                  Cognitive Layer                     |
|                                                      |
|  Formation | Management | Association | Retrieval    |
|  Consolidation | Evolution | Context Assembly        |
+------------------------------------------------------+
|               Infrastructure Layer                   |
|                                                      |
|  Storage Port | Model Adapter | Embedding Adapter    |
|  Indexing | Job Processing | Observability            |
+------------------------------------------------------+
|                 Deployment Layer                     |
|                                                      |
|       Local Hippora Runtime                        |
|       SQLite Adapter / Local Workers               |
+------------------------------------------------------+
```

## 4. Core Modules

### 4.1 Integration Layer

Responsible for the interaction between Hippora and external Agents.

Modules:

- HTTP API
- MCP Server
- SDK
- Agent Adapter
- Request / Scope Validation

Responsibilities:

- Receive external requests.
- Verify the caller's identity.
- Transform input formats.
- Invoke the Cognitive Core.
- Return standard results.

The Integration Layer should not contain core memory-judgment logic.

### 4.2 Cognitive Core

The core domain layer of Hippora.

Modules:

**Memory Formation**

Responsible for generating memory candidates from experience.

**Memory Management**

Responsible for memory CRUD, version, and state management.

**Memory Association**

Responsible for associations between entities and memories.

**Memory Retrieval**

Responsible for multi-path retrieval and candidate fusion.

**Memory Consolidation**

Responsible for cross-session integration and knowledge abstraction.

**Memory Evolution**

Responsible for reinforcement, decay, conflict, replacement, and forgetting.

**Context Assembly**

Responsible for building context consumable by Agents.

**Cognitive Evaluation**

Responsible for evaluating cognitive capability.

### 4.3 Infrastructure Layer

Provides general technical capabilities.

Modules:

- Storage Abstraction
- Model Adapter
- Embedding Adapter
- Indexing Adapter
- Job Queue
- Cache
- Observability
- Configuration
- Migration

Infrastructure should not define the domain semantics of the Cognitive Core in reverse.

### 4.4 Local Runtime Layer

Provides the runtime environment on the user's personal computer:

- Local HTTP API.
- MCP stdio Server.
- SQLite database.
- Local Workers and background job table.
- Configurable local or external model adapters.
- Local logs, health checks, and backup/restore.

## 5. Dependency Relationships

```mermaid
flowchart TD
    A[Agent / External Application] --> B[API / MCP / SDK]
    B --> C[Application Services]
    C --> D[Cognitive Core]

    D --> E[Memory Formation]
    D --> F[Memory Management]
    D --> G[Memory Retrieval]
    D --> H[Memory Evolution]
    D --> I[Context Assembly]
    D --> J[Consolidation]

    E --> K[Model Port]
    G --> L[Search Port]
    H --> K
    J --> K
    I --> L

    F --> M[Repository Port]
    G --> M
    H --> M
    J --> M

    K --> N[Model Adapter]
    L --> O[Search Adapter]
    M --> P[Storage Adapter]

    N --> Q[LLM / Embedding Providers]
    O --> R[FTS / Vector Index]
    P --> S[SQLite Database]
```

Architectural constraints:

- The Core depends on Ports.
- Adapters implement Ports.
- The Core must not call a concrete database client directly.
- The Core must not bind directly to a specific model SDK.
- Adapters should not leak database-specific behavior into the domain layer.

## 6. Application Layer

It is recommended to add Application Services as a business-use-case orchestration layer.

Examples:

- IngestEventUseCase
- CreateMemoryUseCase
- UpdateMemoryUseCase
- DeleteMemoryUseCase
- RetrieveMemoryUseCase
- BuildContextUseCase
- ConsolidateMemoryUseCase
- RunEvaluationUseCase

The Application Layer is responsible for:

- Invoking multiple domain services.
- Controlling transaction boundaries.
- Scheduling background tasks.
- Handling business use cases.
- Returning standard results.

Complex semantic rules still belong to the Cognitive Core and should not all be piled into the Application Service.

## 7. Storage Abstraction

The following are recommended to be defined:

- MemoryRepository
- MemoryVersionRepository
- SourceRepository
- EventRepository
- EntityRepository
- RelationRepository
- JobRepository
- EmbeddingRepository
- TransactionManager

The first version should implement only the interfaces actually needed.

Do not abstract a large number of database features that are not currently used merely for theoretical generality.

## 8. Model Abstraction

It is recommended to establish a unified Model Adapter.

Main capabilities:

- Chat Completion
- Structured Output
- Embedding
- Token Usage
- Model Metadata
- Provider Capability Discovery

It is recommended to add a Model Router:

Select a model based on the task type.

For example:

| Task | Model strategy |
|---|---|
| Simple candidate extraction | Low-cost model |
| Classification | Rules or low-cost model |
| Complex deduplication | Upgrade the model as needed |
| Conflict explanation | Stronger model |
| Consolidation | Select a model based on quality requirements |
| Embedding | Independently configured |

The model routing strategy should be configurable and decided through evaluation, rather than hard-coding model selection into the domain code.

## 9. Asynchronous Task Architecture

Tasks that need asynchronous execution:

- Memory Extraction
- Embedding Generation
- Semantic Deduplication
- Conflict Analysis
- Consolidation
- Index Update
- Expiration
- Cleanup

### Desktop

In the early stage, a local database task table and Worker can be used.

There is no need to introduce Redis, Kafka, or a standalone message middleware.

### Local Worker

The current edition uses a SQLite job table and local Worker. Add other local task infrastructure only when real throughput and reliability requirements demonstrate the need.

## 10. Online and Background Processing Boundary

### Online Path

```text
Request
  |
Authentication
  |
Scope Validation
  |
Retrieval
  |
Ranking
  |
Context Assembly
  |
Response
```

Goal: stable, low-latency, predictable.

### Background Path

```text
Event
  |
Queue
  |
Formation
  |
Validation
  |
Candidate Resolution
  |
Persistence
  |
Embedding / Indexing
```

Goal: reliable, retryable, observable.

Online retrieval must not depend on all background tasks having completed processing.

When a memory has not yet finished vector indexing, degraded results can be provided through exact queries or full-text indexing according to product policy.

## 11. API and MCP

It is recommended to provide a unified core-capability interface.

First-phase focus:

- ingest_event
- create_memory
- get_memory
- update_memory
- delete_memory
- search_memories
- build_context

API and MCP should share the same Application Services.

Do not maintain a separate set of memory business logic for API and MCP respectively.

## 12. Local Security and Privacy Boundaries

The local edition's security boundary is the personal computer and its local service:

- The HTTP API binds to the loopback interface by default and is not exposed as a public network service.
- MCP uses stdio and is launched by a local agent.
- Every retrieval path must enforce Scope filters.
- Deleted memories must not reappear through keyword, vector, exact-ID, or entity retrieval.
- Local API keys and model secrets must not be written to logs.
- AgentID is provenance metadata, not an authentication credential. Agent-private is a logical visibility scope, not a security sandbox against malicious processes on the same computer.

## 13. Observability

The following should be recorded uniformly:

### Application Metrics

- Request Count
- Error Rate
- Request Latency

### Cognitive Metrics

- Extraction Success Rate
- Candidate Acceptance Rate
- Duplicate Rate
- Conflict Rate
- Retrieval Quality
- Context Token Usage

### Infrastructure Metrics

- Database Latency
- Indexing Delay
- Job Queue Depth
- Worker Failure Rate
- Model Latency
- Model Cost

### Local Safety Metrics

- Scope Violation Attempts
- Invalid Scope Requests
- Deletion Processing Status

Logs should not record complete private conversations by default.

## 14. Personal Memory Space and Scope Boundaries

| Scope | Meaning | Retrieval visibility |
|---|---|---|
| Personal / Global | Long-lived user facts, preferences, and habits | All agents connected to the same instance |
| Project | Knowledge and decisions belonging to a specific project | Agents in the current Project context |
| Agent-private | Information explicitly restricted to one agent | The designated agent |

AgentID is used to trace memory provenance and identify the requesting agent; it does not automatically create data isolation. All retrieval adapters must apply consistent visibility rules for Personal, Project, and Agent-private memories.

## 15. Technology Selection Principles

The entire technology stack should not be frozen prematurely at this stage.

It is recommended to select according to the following principles:

1. Prioritize the Mac local development experience.
2. Prioritize mature, easy-to-maintain components.
3. Prioritize a modular monolith.
4. Do not build a distributed system prematurely for hypothetical cloud deployment.
5. Do not let database technology dictate the domain model.
6. Do not let a specific LLM Provider dictate the cognitive process.
7. Use Stage 0 experimental data to support key technical decisions.

## 16. Architectural Evolution

### Stage 0 — Technical Validation

Validate:

- SQLite.
- Storage Port.
- FTS.
- Vector Retrieval.
- Model Adapter.
- LLM Pipeline.
- Background Worker.
- API / MCP.
- Multiple agents sharing one local personal memory space.

### Stage 1 — Memory Foundation

Establish:

- Modular core architecture.
- SQLite Adapter.
- Basic retrieval.
- Memory formation.
- Context Assembly.
- Basic Inspector.
- Evaluation framework.

### Stage 2 — Memory Intelligence

Add:

- Conflict handling.
- Relationship management.
- Lifecycle policies.
- Version management.
- Update proposals.

### Stage 3 — Knowledge Consolidation

Add:

- Cross-session integration.
- Experience extraction.
- Knowledge abstraction.
- Memory network optimization.

### Stage 4 — Cognitive Intelligence

Add:

- Multi-hop retrieval.
- Dynamic context assembly.
- Adaptive strategies.
- Advanced cognitive evaluation.

### Stage 5 — Personal Cognitive Experience

After the core memory capabilities are stable, evaluate local experience improvements for individual users, such as a better Inspector, agent connection management, data backup, and memory maintenance tools. This stage does not introduce accounts, organizations, tenants, or billing.

## 17. Architectural Risks

| Risk | Mitigation strategy |
|---|---|
| Over-abstraction | Build only the Ports currently necessary |
| Premature microservices | Adopt a modular monolith first |
| Too many LLM calls | Rules-first and model tiering |
| Excessive retrieval latency | Isolate online and background paths |
| Database coupling | Storage Adapter |
| Incorrect overwrite of memory | Versioning and conflict handling |
| Reappearance after deletion | Deletion markers and task validation |
| Scope visibility errors | Consistent enforcement across all retrieval routes |
| Insufficient evaluation | Build a fixed evaluation set |

## 18. Overall Architecture Conclusion

Hippora should adopt:

**Modular monolith + Domain-Driven Design + Ports and Adapters + asynchronous task processing.**

At its core is a Cognitive Core decoupled from databases, model providers, and the Agent Runtime.

The single-machine open-source edition is the only product form in scope: one local user, one personal memory space, and multiple agent clients. The first architecture should establish a reliable Memory Foundation at low cost while preserving clear boundaries for future personal cognitive capabilities.
