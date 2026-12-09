# Hippora — Desktop Standalone Architecture Design

**Document version:** v1.0  
**Document status:** Architecture design draft  
**Product form:** Open-source standalone edition  
**Target platform:** macOS first, Windows / Linux supported later  
**Core database:** SQLite

---

## 1. Document Objective

This document defines the runtime architecture, module division, data storage, process model, configuration management, and local deployment approach of Hippora Desktop standalone edition.

Desktop is Hippora's first deployment form, primarily aimed at individual developers and AI Agent users.

Core goals:

1. Run a complete Memory Foundation on a personal computer.
2. Not depend on a Hippora cloud account or hosted service.
3. Support local Agent integration.
4. Use SQLite to store core memory data.
5. Allow users to configure LLM and Embedding Providers themselves.
6. Minimize installation, upgrade, and maintenance costs as much as possible.
7. Let multiple agents on the same computer reuse one core memory service.

## 2. Product Positioning

Hippora Desktop is a locally running AI Cognitive Engine.

It is not a chat client, nor a new Agent Runtime.

It provides independent memory and cognitive capabilities for existing Agents.

Typical usage:

```text
WorkBuddy / Claude Code / Other Agents
                  |
                  v
             Hippora API
                  |
                  v
             Cognitive Core
                  |
          +-------+-------+
          |               |
          v               v
      SQLite DB       Model Adapter
          |               |
          v               v
      Local Index    LLM / Embedding
```

The Agent continues to be responsible for task planning, reasoning, and tool execution. Hippora is responsible for memory formation, management, retrieval, and context provisioning.

## 3. Design Principles

### 3.1 Local-first

Core memory data is saved locally by default.

### 3.2 Offline-capable

Basic queries, memory browsing, and management functions that do not require an LLM should work offline as much as possible.

Capabilities that require remote models may degrade or pause when the network is unavailable.

### 3.3 SQLite as Initial Adapter

SQLite is the initial storage implementation for Desktop.

The Cognitive Core does not depend directly on SQLite.

### 3.4 User-controlled Model

Users can configure model services themselves, including:

- Provider
- Base URL
- API Key
- Model
- Embedding Model
- Timeout and invocation parameters

### 3.5 Minimal Infrastructure

The first version does not introduce infrastructure such as Redis, Kafka, or Kubernetes.

## 4. Recommended Runtime Architecture

A local service process + desktop management interface architecture is recommended.

```mermaid
flowchart TD
    A[Desktop UI] --> B[Local Application Service]
    C[External Agent] --> D[Local HTTP API / MCP]
    D --> B

    B --> E[Application Layer]
    E --> F[Cognitive Core]

    F --> G[Storage Port]
    F --> H[Model Port]
    F --> I[Search Port]

    G --> J[SQLite Adapter]
    H --> K[LLM Provider Adapter]
    I --> L[FTS / Vector Adapter]

    E --> M[Local Job Worker]
    M --> F

    J --> N[Local Data Directory]
    L --> N
```

The Desktop UI and core services should communicate through explicit interfaces.

Do not write all business logic into the frontend.

## 5. Process Model

The first version recommends two logical processes:

### 5.1 Desktop Application

Responsible for:

- User interface.
- First-run configuration.
- Agent integration management.
- Model configuration.
- Memory browsing and management.
- Runtime status display.
- Log viewing.

### 5.2 Hippora Local Service

Responsible for:

- HTTP API.
- MCP Server.
- Application Services.
- Cognitive Core.
- SQLite access.
- Local task Worker.
- Retrieval and context assembly.

Whether to split the API and Worker into separate operating-system processes is to be decided after performance and stability verification.

The first version need not force the splitting of multiple processes merely for architectural tidiness.

## 6. Technology Stack Selection Principles

This project currently uses Mac as the main development environment.

The specific UI framework and desktop container need to be verified through Stage 0.

The following are recommended to be prioritized:

- Desktop container: Wails or another mature cross-platform solution.
- Local service: Go or another backend language suitable for long-term maintenance.
- Database: SQLite.
- API: HTTP / JSON.
- Agent protocol: MCP.
- Local tasks: database task table + Worker.
- Logging: structured local logs.

If Wails is adopted, it should be made clear that Wails is responsible for the desktop shell and frontend-backend communication, and should not be allowed to bind to the Cognitive Core's domain model.

## 7. Local Data Directory

It is recommended to separate data from the application.

Logical directory:

```text
Hippora/
├── config/
│   ├── app.yaml
│   ├── providers.yaml
│   └── integrations.yaml
│
├── data/
│   ├── hippora.db
│   ├── indexes/
│   ├── embeddings/
│   └── cache/
│
├── logs/
│   ├── app.log
│   └── worker.log
│
└── backups/
```

The actual path should follow each operating system's user data directory conventions.

macOS should preferentially use standard directories such as Application Support, and should not place the database inside the application installation directory.

## 8. Data Storage Strategy

### 8.1 SQLite

Stores:

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Job
- Retrieval Trace
- Evaluation Run

### 8.2 Full-text Index

Evaluate SQLite FTS5.

Focus on verifying Chinese word segmentation and retrieval results.

### 8.3 Vector Index

The current single-machine edition serializes vectors into SQLite's memory_vectors table. Multiple HTTP / MCP processes share the same persistent vector index.

Requirements:

- Distinguish embedding model versions using the Embedding Model ID.
- Update and delete vectors with the Memory lifecycle.
- Check for missing vectors and rebuild them at startup.
- Re-apply Scope / lifecycle filters against canonical Memory records after vector lookup.
- Never compare vectors from different Embedding Models.

The current implementation performs local exact similarity scans in SQLite. It does not depend on an external vector service or SQLite vector extension. Whether ANN is needed should be decided from measured local data volumes and performance.

## 9. Model Configuration

Support for multiple Provider Profiles is recommended.

Configuration items:

| Field | Description |
|---|---|
| provider_id | Provider identifier |
| provider_type | Provider type |
| base_url | Service address |
| api_key_ref | Key reference |
| chat_model | Chat model |
| embedding_model | Embedding model |
| timeout | Timeout duration |
| enabled | Whether enabled |

The API Key should not be written to ordinary configuration files or logs in plaintext.

Prioritize the operating system's key storage capability.

## 10. Local API

By default, it is recommended to listen only on the local loopback address.

For example:

- 127.0.0.1
- ::1

It should not listen on all network interfaces by default.

If a user needs LAN access, explicit configuration and access authentication should be provided.

The local API still needs authentication or an access token; local calls must not be assumed to be inherently trusted.

## 11. MCP Integration

Desktop should support a local MCP Server.

MCP tools should map to the unified Application Services.

Recommended first-batch capabilities:

- ingest_event
- create_memory
- search_memories
- get_memory
- update_memory
- delete_memory
- build_context

The specific MCP Tool Schema is defined by the API / SDK / MCP specification document.

## 12. Local Background Tasks

The first version uses a SQLite Job Table + Worker.

Background tasks include:

- Extraction
- Classification
- Deduplication
- Embedding
- Index Update
- Conflict Analysis
- Expiration
- Consolidation

Task requirements:

- Idempotent.
- Retryable.
- Support timeouts.
- Support failure states.
- Support recovery after application restart.
- Deletion tasks must re-check the target memory state.

## 13. Startup and Shutdown

Startup flow:

1. Load configuration.
2. Check the data directory.
3. Check the database version.
4. Perform necessary migrations.
5. Initialize the Storage Adapter.
6. Initialize the Model Adapter.
7. Initialize the Index Adapter.
8. Recover unfinished tasks.
9. Start the local API.
10. Start the Worker.
11. Load the Desktop UI.

Shutdown flow:

1. Stop accepting new tasks.
2. Wait for transactions that can complete in a short time.
3. Save task state.
4. Release database connections.
5. Stop the service process.

Unfinished tasks must not be incorrectly marked as successful when the application shuts down.

## 14. Backup and Recovery

The first version should support at least:

- Database backup.
- Configuration backup.
- Data recovery.
- Backup integrity check.

Points to note:

- Database backups should use a safe, consistent backup method.
- The vector index is stored in SQLite's memory_vectors table and included in the database backup; it is still derived data and can be rebuilt from canonical Memory records.
- API Keys should not enter ordinary backups by default.
- The Schema and index versions need to be checked after recovery.

## 15. Upgrade Mechanism

Upgrade process:

1. Check the current version.
2. Back up the database.
3. Execute Migration.
4. Check critical tables and indexes.
5. Start the new version.
6. Prompt a recovery plan on failure.

Migrations must carry a version number and must not automatically modify unknown structures at startup.

## 16. Observability

The Desktop Inspector should at least display:

- Service runtime status.
- Database status.
- Number of memories.
- Number of background tasks.
- Number of failed tasks.
- Model configuration status.
- Recent model invocation latency.
- Recent retrieval latency.
- Token usage.
- Local storage usage.

## 17. Desktop First-version Scope

Included:

- Local service.
- SQLite Adapter.
- Basic Memory CRUD.
- Memory Formation.
- First-version implementation of Hybrid Retrieval.
- Basic Context Assembly.
- Local Worker.
- HTTP API.
- MCP Server.
- Model configuration.
- Memory Inspector.
- Data backup and recovery.

Not yet included:

- Team-shared memory.
- Hosted cloud and multi-user organization management.
- Subscriptions and billing.
- Distributed task queue.
- Enterprise-grade management console.
- Complete multi-database support.

## 18. Stage 0 Acceptance Criteria

Before the Desktop architecture enters formal development, the following should be verified:

1. The Mac local service can start stably.
2. The SQLite database can be correctly created and migrated.
3. The Storage Port does not depend on SQLite types.
4. The local API can be invoked by a test Agent.
5. MCP can correctly invoke core tools.
6. The Worker can process tasks and recover after restart.
7. Model Providers can be switched.
8. FTS and vector retrieval approaches can be compared.
9. Data can be backed up and restored.
10. Local data and keys have basic protection.

## 19. Architecture Conclusion

Hippora Desktop should adopt a Local-first modular monolith architecture.

SQLite is the first storage adapter, the local Worker handles asynchronous memory processing, and the HTTP API and MCP are the Agent integration entry points.

The first version should prioritize data reliability, retrieval quality, and local runtime stability, rather than pursuing complex desktop infrastructure.
