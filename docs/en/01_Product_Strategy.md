# Hippora — Product Strategy

**Version:** 1.0  
**Status:** Baseline Draft  
**Category:** Cognitive Engine  
**Project Name:** Hippora (Provisional)

## 1. Executive Summary

Hippora is an open cognitive infrastructure for AI agents.

It enables AI agents to remember, learn from experience, associate knowledge, retrieve relevant context, and evolve their knowledge over time.

**Positioning:**

AI Cognitive Infrastructure for AI Agents.

**Product statement:**

An open cognitive infrastructure that enables AI agents to remember, learn, associate, and evolve.

Hippora is not simply a memory database or conversation-history manager. It aims to provide a reusable cognitive foundation that allows AI agents to accumulate and manage knowledge across interactions.

Memory is the first foundational capability of Hippora, not the entire long-term product.

The initial product should focus on building a reliable Memory Foundation before expanding into more advanced cognitive capabilities.

## 2. Problem Definition

Most AI agents have limited continuity between interactions.

Their knowledge is fragmented across conversations, sessions, tools, and model providers.

Common problems include:

- Agents repeatedly ask users for information they have already provided.
- Important decisions and constraints disappear between sessions.
- Conversation history is stored but not transformed into reusable knowledge.
- Retrieved context is often irrelevant, outdated, or contradictory.
- Existing memory implementations lack consistent lifecycle management.
- Developers must independently implement extraction, deduplication, retrieval, and memory updates.
- Memory quality is difficult to evaluate objectively.

The fundamental problem is not the lack of storage.

It is the lack of a reliable mechanism for transforming experience into persistent, organized, retrievable, and continuously evolving knowledge.

## 3. Product Vision

Enable AI agents to accumulate useful experience and knowledge over time.

An agent should not need to start from zero in every session.

It should be able to:

1. Remember important information from previous interactions.
2. Learn from completed tasks and experiences.
3. Associate related memories, entities, and concepts.
4. Retrieve information relevant to its current task.
5. Recognize outdated, duplicated, or contradictory knowledge.
6. Update its knowledge based on new evidence.
7. Forget information when required.

The long-term vision is to provide a cognitive foundation that can be reused by different AI agents and applications.

## 4. Product Category and Positioning

### 4.1 Product Category

Cognitive Engine.

Hippora should be positioned as a Cognitive Engine rather than:

- A conventional Memory Database
- A Conversation History Manager
- A RAG Framework
- A Vector Database
- An Agent Runtime
- A Complete Artificial Brain

### 4.2 Why Cognitive Engine?

Memory is only one part of cognition.

A useful cognitive infrastructure also needs:

- Memory formation
- Knowledge organization
- Association
- Retrieval
- Consolidation
- Lifecycle management
- Knowledge evolution
- Evaluation

The term Cognitive Engine provides room for these capabilities without implying that Hippora must implement the entire intelligence or execution stack of an AI agent.

## 5. Target Users

### 5.1 Primary Users

**AI Agent Developers**

Developers building agents that need persistent memory across sessions.

Their needs include:

- A standard memory interface
- Structured memory formation
- Reliable retrieval
- Memory lifecycle management
- Model and database flexibility

**Open-source AI Developers**

Developers who want a local, inspectable, extensible memory infrastructure.

Their needs include:

- Local deployment
- Data ownership
- Transparent storage
- Open architecture
- Easy integration

### 5.2 Secondary Users

**Local AI Power Users**

Individuals who use multiple AI agents on one personal computer and want those agents to share long-term personal memories while preserving project and agent-private boundaries.

Their needs include:

- One unified local personal memory space
- Multi-agent integration
- Cross-agent sharing of personal global memories
- Project and agent-private scope controls
- Local data inspection, backup, and deletion

## 6. Core Product Principles

### 6.1 Memory Is Knowledge, Not a Transcript Archive

Hippora should not indiscriminately store all conversations.

It should identify and retain useful knowledge derived from experience.

### 6.2 Evidence Before Confidence

Every memory should preserve its origin and evidence where possible.

The system should distinguish:

- Explicit user statements
- Agent observations
- Tool results
- Inferred knowledge
- Consolidated knowledge

### 6.3 Deterministic First

Use deterministic code for:

- Authentication
- Authorization
- Scope validation
- Schema validation
- Idempotency
- Lifecycle enforcement
- Token budget enforcement
- Deletion guarantees

Use LLMs where semantic judgment is genuinely needed.

### 6.4 Retrieval Is a Core Capability

A memory system that stores information but cannot retrieve the right information is incomplete.

Retrieval quality, relevance, latency, and explainability are core product concerns.

### 6.5 Lifecycle Is First-Class

Memories must be able to evolve.

Hippora must support:

- Reinforcement
- Refinement
- Supersession
- Conflict handling
- Expiration
- Archiving
- Forgetting
- Deletion

### 6.6 Local-First Foundation

The Desktop edition should be useful without requiring a hosted service.

### 6.7 Portable Cognitive Core

The core domain model should not depend on:

- One database
- One LLM provider
- One embedding provider
- One Agent Runtime

## 7. Product Scope

### 7.1 Hippora Owns

**Cognitive Core**

- Memory Formation
- Memory Management
- Memory Association
- Memory Consolidation
- Memory Evolution
- Memory Retrieval
- Context Assembly
- Cognitive Evaluation

**Infrastructure**

- Storage Abstraction
- Model Abstraction
- Embedding Integration
- Indexing and Search
- Event Processing
- Security and Isolation
- API / SDK / MCP

**Developer Experience**

- Agent Integrations
- Memory Inspector
- Developer APIs
- Observability
- Evaluation Tools

### 7.2 Hippora Does Not Own

- Agent Planning
- General-purpose Reasoning
- Agent Runtime
- Tool Execution
- External business operations
- Model Training
- General-purpose enterprise document management
- A complete conversational assistant

These capabilities may be integrated with Hippora, but they are not part of its core product responsibility.

## 8. Product Form and Boundaries

### 8.1 Single-Machine Open-Source Edition

Positioning: Personal Memory Infrastructure.

Runtime model:

- One Hippora local service runs on one personal computer.
- One local user has one personal memory space.
- SQLite is the only built-in supported database for this edition.
- Multiple local AI agents connect to the same Hippora instance through the HTTP API or MCP.
- Local data remains under the user's control; no Hippora cloud account or hosted service is required.

### 8.2 Cross-Agent Sharing

Personal global memories are visible by default to every agent connected to the same instance. AgentID records the creator or requesting agent for provenance; it is not a default isolation condition.

Scope preserves the necessary boundaries:

| Scope | Visibility |
|---|---|
| Personal / Global | All agents connected to the same Hippora instance |
| Project | Agents operating in the same Project context |
| Agent-private | Only the designated agent |

Cross-agent sharing does not mean indiscriminately mixing every memory. Project context and agent-private information must remain distinct.

### 8.3 Architecture Constraints

- Cognitive Core is decoupled from SQLite through the Storage Port and SQLite Adapter.
- Model calls use configurable model interfaces.
- API and MCP reuse the same Application Services.
- Do not introduce tenants, organizations, Workspaces, subscription billing, or a cloud management plane.
- Do not pre-build multiple database adapters for cloud deployment outside the current scope.

## 9. Competitive Differentiation

Hippora should differentiate itself through:

1. A coherent cognitive domain model.
2. Evidence-backed memory and provenance.
3. Temporal correctness.
4. Safe update and conflict handling.
5. Hybrid and relationship-aware retrieval.
6. Explicit lifecycle and forgetting.
7. Evaluation-driven quality.
8. Local-first and provider-independent architecture.

The goal is not to store the largest amount of context.

The goal is to retain and retrieve the most useful knowledge with reliable lifecycle semantics.

## 10. Success Metrics

### Formation Quality

- Extraction Precision
- Extraction Recall
- Classification F1
- Duplicate Detection Accuracy
- Conflict Detection Accuracy

### Retrieval Quality

- Precision@K
- Recall@K
- MRR
- nDCG
- Context Relevance
- Token Efficiency

### Lifecycle Quality

- Update Correctness
- Temporal Consistency
- Deletion Correctness
- Memory Resurrection Rate

### Engineering Quality

- P50/P95 Retrieval Latency
- Cost per Memory Operation
- Integration Time
- Processing Failure Rate
- Scope Isolation Correctness

## 11. Strategic Risks

| Risk | Mitigation |
|---|---|
| Product scope becomes too broad | Keep Memory Foundation as the first release |
| Excessive LLM calls | Rules-first filtering and asynchronous processing |
| Incorrect memories | Provenance, confidence, versioning, and conflict handling |
| Poor retrieval quality | Build evaluation datasets early |
| Database coupling | Use a minimal Storage Port |
| Premature abstraction and feature bloat | Solve the core single-machine multi-agent memory scenario first |
| Data leakage | Enforce scope at every access path |

## 12. Product Roadmap

| Stage | Direction |
|---|---|
| Stage 0 | Technical Validation |
| Stage 1 | Memory Foundation |
| Stage 2 | Memory Intelligence |
| Stage 3 | Knowledge Consolidation |
| Stage 4 | Cognitive Intelligence |
| Stage 5 | Cognitive Platform |

## 13. Naming

Hippora is the current working project name.

The name is inspired by the hippocampus, a brain structure strongly associated with memory formation and spatial memory.

The name remains provisional. Trademark, domain, package, and repository availability have not been verified.

## 14. Strategic Conclusion

Hippora should become a reusable cognitive infrastructure for AI agents.

Its initial success depends on building a dependable memory foundation rather than attempting to implement every aspect of cognition immediately.

The long-term product direction is broad.

The initial implementation scope must remain focused.