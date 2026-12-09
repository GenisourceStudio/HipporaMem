# Hippora — API / SDK / MCP Interface Specification

**Document version:** v1.0  
**Document status:** Interface design draft  
**Scope of application:** Single-machine open-source edition  
**Interface style:** HTTP REST + JSON, MCP, SDK

---

## 1. Document Objective

This document defines the Agent integration interfaces that Hippora provides externally.

Core goals:

1. Provide unified memory capability for different Agents.
2. The API and MCP share the same business logic.
3. Provide a stable interface for subsequent SDKs.
4. Support local deployment on a personal computer, with multiple agents connecting to the same instance.
5. Support permissions, Scope, idempotency, and version management.
6. Avoid directly coupling Agents to Hippora's internal data structures.

## 2. Interface Design Principles

### 2.1 Agent-agnostic

The interface is not bound to any specific Agent product.

### 2.2 Stable Domain Contract

The API uses stable domain objects and does not expose database table structures.

### 2.3 API / MCP Shared Logic

The HTTP API and MCP must invoke the same Application Services.

### 2.4 Explicit Scope

All memory operations must explicitly specify the access scope.

### 2.5 Safe by Default

Sensitive operations such as deletion, update, and export must perform authorization checks.

### 2.6 Backward Compatibility

Interface version upgrades must not arbitrarily break existing Agent integrations.

## 3. Interface Layering

```text
Agent
  |
  +--> HTTP API
  |
  +--> MCP Server
  |
  +--> SDK
          |
          v
    Application Services
          |
          v
      Cognitive Core
```

The SDK is a client wrapper of the API and must not implement memory logic itself.

MCP is a protocol adaptation layer and must not maintain a second set of business logic.

## 4. API Basic Specification

Recommended API prefix:

```text
/api/v1
```

Use JSON uniformly.

Unified time format:

ISO 8601, UTC recommended.

Unified ID:

Use a globally unique identifier that does not depend on database auto-increment sequences.

### Request Headers

| Header | Description |
|---|---|
| Content-Type | application/json |
| X-Request-ID | Request tracking ID |
| Idempotency-Key | Idempotency key |
| X-Hippora-Version | Optional client version |

The current edition is a local service and does not resolve Tenant or Workspace identities.

## 5. Scope Specification

A unified Scope object is recommended:

```json
{
  "type": "project",
  "agent_id": "agent_001",
  "project_id": "project_001"
}
```

Rules:

- type supports personal, project, and agent_private.
- If type is omitted on write, project_id implies project; otherwise the scope is personal.
- Project scope requires project_id; Personal and Agent-private scopes must not include project_id.
- Agent-private requires agent_id; this AgentID is a visibility constraint, not memory ownership.
- On retrieval, agent_id and project_id identify the current agent and project context. By default, results include Personal global memories, the current Project memories, and the current Agent's Agent-private memories.
- AgentID is used for provenance and Agent-private visibility; it is not an authentication credential.
- All retrieval routes must enforce the same Scope visibility rules.

## 6. Core Domain Objects

### Memory

```json
{
  "id": "mem_001",
  "cognitive_type": "semantic",
  "content_category": "project_fact",
  "content": "Hippora Desktop initially uses SQLite.",
  "confidence": 0.96,
  "importance": 0.88,
  "status": "active",
  "valid_from": null,
  "valid_until": null,
  "created_at": "2026-12-05T00:00:00Z",
  "updated_at": "2026-12-05T00:00:00Z"
}
```

### Source

```json
{
  "id": "src_001",
  "source_type": "conversation",
  "source_ref": "agent-session://session_001",
  "event_at": "2026-12-05T00:00:00Z",
  "evidence_pointer": "message_001"
}
```

### Retrieval Result

```json
{
  "memory_id": "mem_001",
  "content": "Hippora Desktop initially uses SQLite.",
  "relevance_score": 0.93,
  "confidence": 0.96,
  "provenance": [
    {
      "source_id": "src_001",
      "source_type": "conversation"
    }
  ]
}
```

These objects are API contract examples and do not imply that the internal database Schema must have exactly identical fields.

## 7. API List

### 7.1 Health Check

`GET /api/v1/health`

Used to check the service status.

Returns:

```json
{
  "status": "healthy",
  "version": "1.0.0"
}
```

### 7.2 Ingest Event

`POST /api/v1/events`

Purpose:

Submit Agent interaction events to Hippora for processing by the background memory-formation Pipeline.

Request:

```json
{
  "event_type": "conversation.completed",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "occurred_at": "2026-12-05T00:00:00Z",
  "source": {
    "source_type": "conversation",
    "source_ref": "session_001"
  },
  "content": {
    "text": "The user confirmed that the Desktop version uses SQLite."
  }
}
```

Returns:

```json
{
  "event_id": "evt_001",
  "status": "accepted",
  "processing_status": "pending"
}
```

An accepted event does not mean the memory has already been formed.

### 7.3 Create Memory

`POST /api/v1/memories`

Used to explicitly create a memory.

Request:

```json
{
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "cognitive_type": "semantic",
  "content_category": "project_fact",
  "content": "Desktop uses SQLite.",
  "confidence": 0.95,
  "importance": 0.8,
  "source_ids": ["src_001"]
}
```

### 7.4 Get Memory

`GET /api/v1/memories/{memory_id}?agent_id=...&project_id=...`

Get a single memory. Agent-facing requests must provide the current context through agent_id and project_id query parameters (omit project_id when there is no project). Personal memories are always visible; Project and Agent-private memories are checked against the Scope rules. Out-of-scope requests return 404.

`PATCH /api/v1/memories/{memory_id}`

Update memory content or metadata. The JSON body must include `scope` using the structure in Section 5. The service checks visibility in that context before applying the update.

### 7.5 Update Memory

Important fact updates should enter version management.

For updates that may cause conflicts, a pending-confirmation result can be returned rather than forced overwrite.

### 7.6 Delete Memory

`DELETE /api/v1/memories/{memory_id}?agent_id=...&project_id=...`

Visibility is checked against the supplied requester context before deletion. Out-of-scope requests return 404.

Requirements:

- Validate permissions.
- Block retrieval.
- Invalidate cache.
- Handle derived indexes.
- Record audit information.

The returned result should distinguish:

- Deletion request accepted.
- Logical deletion completed.
- Physical cleanup still in progress.

### 7.7 Search Memories

`POST /api/v1/memories/search`

Request:

```json
{
  "query": "What is the database approach of Hippora Desktop?",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "filters": {
    "cognitive_types": ["semantic", "episodic"],
    "content_categories": ["project_fact", "decision"]
  },
  "top_k": 10,
  "token_budget": 2000
}
```

Returns:

```json
{
  "request_id": "req_001",
  "results": [
    {
      "memory_id": "mem_001",
      "content": "Hippora Desktop initially uses SQLite.",
      "relevance_score": 0.93,
      "confidence": 0.96,
      "provenance": []
    }
  ]
}
```

### 7.8 Build Context

`POST /api/v1/context/build`

Purpose:

Combine the current task and memory retrieval results into context that the Agent can use directly.

Request:

```json
{
  "task": "Design the database migration approach for the Desktop version.",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "token_budget": 3000
}
```

Returns:

```json
{
  "context_id": "ctx_001",
  "items": [],
  "meta": {
    "estimated_tokens": 0,
    "token_budget": 3000,
    "truncated": false
  }
}
```

## 8. API Error Specification

A unified error structure is recommended:

```json
{
  "error": {
    "code": "MEMORY_NOT_FOUND",
    "message": "Memory not found.",
    "request_id": "req_001",
    "details": {}
  }
}
```

Recommended error codes:

| Error code | Meaning |
|---|---|
| INVALID_ARGUMENT | Invalid argument |
| UNAUTHENTICATED | Unauthenticated |
| PERMISSION_DENIED | Permission denied |
| SCOPE_INVALID | Invalid Scope |
| MEMORY_NOT_FOUND | Memory not found |
| MEMORY_CONFLICT | Memory conflict |
| IDEMPOTENCY_CONFLICT | Idempotency key conflict |
| RATE_LIMITED | Request rate limited |
| MODEL_PROVIDER_ERROR | Model service error |
| STORAGE_ERROR | Storage error |
| INTERNAL_ERROR | Internal error |

Do not return database connection strings, keys, or internal stack traces externally.

## 9. Idempotency Design

Event ingestion, task creation, and operations that may be executed repeatedly need to support idempotency.

Recommendations:

- The client provides an Idempotency-Key.
- The server saves idempotency records.
- The same Key and the same request return the existing result.
- The same Key but different request content returns a conflict.
- The retention period of idempotency records is determined by product policy.

## 10. MCP Server

MCP is an important entry point for Agents to access Hippora.

The following Tools are recommended for the first version:

| Tool | Purpose |
|---|---|
| hippora_ingest_event | Submit an event |
| hippora_create_memory | Create a memory |
| hippora_search_memories | Search memories |
| hippora_get_memory | Get a memory (memory_id + scope) |
| hippora_update_memory | Update a memory |
| hippora_delete_memory | Delete a memory (memory_id + scope) |
| hippora_build_context | Build context |

### MCP Tool Design Principles

- Tool names are stable.
- Parameter structures are clear.
- Descriptions are explicit.
- Returns structured results.
- Error messages are understandable.
- High-risk tools such as deletion should clearly state their impact.
- Permission checks must not rely on Tool descriptions.

The specific transport method and protocol version of MCP should follow the official specification at the time of implementation.

## 11. SDK Design

Recommended to provide first:

- TypeScript SDK
- Python SDK

Consider a Go SDK later based on user needs.

The SDK should provide:

- Client initialization.
- Identity configuration.
- Memory CRUD.
- Event Ingestion.
- Search.
- Context Build.
- Error handling.
- Timeout and retry.
- Type definitions.

The SDK should not embed an independent memory engine.

## 12. API Version Management

Recommendations:

- Write the major version into the URL.
- Non-breaking new fields do not upgrade the major version.
- Removing fields, changing semantics, or changing required-field requirements needs version migration.
- The SDK should clearly state the supported API version.
- Provide deprecation notices and a migration window.

## 13. Interface Security

- The local service listens on the loopback address by default.
- Do not expose the local API to the public internet. Users who configure remote access must separately configure network access controls and transport protection.
- Model secrets and local credentials must not be written to logs.
- Scope visibility must be enforced by every retrieval route.
- AgentID is caller metadata, not a trusted authentication identity; local agent clients are assumed to be within the user's trust boundary.

## 14. First-version Interface Scope

Stage 1 priority implementation:

1. Health.
2. Event Ingestion.
3. Memory Create / Get / Update / Delete.
4. Memory Search.
5. Context Build.
6. Basic MCP Tools.

The SDK can be provided after the API contract stabilizes.

## 15. Interface Acceptance Criteria

- HTTP API and MCP results are semantically consistent.
- Scope validation is effective.
- Writes are idempotent.
- Deleted memories cannot be retrieved.
- API error formats are unified.
- Requests and responses have stable Schemas.
- The SDK contains no independent business logic.
- The API version can evolve.

## 16. Architecture Conclusion

Hippora provides a unified cognitive-capability interface externally.

The HTTP API is the general interface, MCP is the Agent tool protocol adaptation, and the SDK is the developer client wrapper.

The three share Application Services and the Cognitive Core, avoiding duplicated business logic.
