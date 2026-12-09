# Hippora — Memory Storage Schema Design

**Document Version:** v1.0  
**Document Status:** Architecture Design Draft  
**Module:** Memory Storage  
**Applicable Version:** Single-machine open-source edition  
**Database Strategy:** Storage Port + SQLite Adapter

---

## 1. Document Objective

This document defines Hippora's memory storage architecture, core data tables, data relationships, index strategy, and data consistency requirements.

Design goals:

1. Establish a unified memory persistence model.
2. Support the formation, retrieval, update, association, and lifecycle management of memories.
3. Support memory versioning and source tracking.
4. Support keyword search and vector search.
5. Support multiple agents on one personal computer sharing a single local memory space.
6. Avoid binding the Cognitive Core to a specific database.
7. Guarantee that derived indexes can be rebuilt without affecting authoritative memory data.

## 2. Storage Architecture Principles

### 2.1 Separation of Domain Model and Physical Schema

Hippora's unified domain model defines business semantics, while the Storage Adapter is responsible for mapping domain objects to a specific database.

```text
Cognitive Core
      |
      v
Domain Repository Interfaces
      |
      v
Storage Port
      |
      v
SQLite Adapter
      |
      v
Local SQLite Database
```

The domain layer must not directly use SQLite-specific data types, SQL functions, or transaction implementations.

### 2.2 Separation of Canonical Data and Derived Data

**Canonical Data:**

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Lifecycle State

**Derived Data:**

- Embedding
- Full-text Index
- Search Cache
- Retrieval Cache
- Consolidated Search Metadata

Canonical data determines the true state of the system. Derived data can be regenerated from canonical data.

### 2.3 Single-Machine Storage Boundary

- The single-machine open-source edition uses SQLite as its only built-in supported database.
- Core is decoupled from SQLite through the Storage Port and SQLite Adapter.
- Do not pre-build adapters for cloud databases outside the current product scope.
- All canonical data belongs to the local personal memory space.

## 3. Database Logical Layering

It is recommended to divide the data into six logical domains:

| Data Domain | Main Contents |
|---|---|
| Memory Domain | Memory subjects, versions, states |
| Source Domain | Sources, evidence, provenance |
| Knowledge Domain | Entities, relations |
| Processing Domain | Events, tasks, conflicts |
| Retrieval Domain | Vectors, full-text indexes, retrieval records |
| Evaluation Domain | Evaluation data and run results |

These are logical groupings; the first version is not required to split them into separate databases.

## 4. Core Data Tables

### 4.1 memories — Memory Main Table

Stores authoritative memory records.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| scope_type | TEXT | personal / project / agent_private |
| agent_id | TEXT | Source agent identifier |
| project_id | TEXT | Project identifier |
| cognitive_type | TEXT | Cognitive type |
| content_category | TEXT | Content category |
| content | TEXT | Memory body |
| normalized_content | TEXT | Normalized body |
| confidence | REAL | Confidence |
| importance | REAL | Importance |
| status | TEXT | Lifecycle state |
| valid_from | TEXT | Start time when the fact is valid |
| valid_until | TEXT | End time when the fact is valid |
| created_at | TEXT | Creation time |
| updated_at | TEXT | Update time |
| last_accessed_at | TEXT | Last access time |
| access_count | INTEGER | Access count |
| current_version | INTEGER | Current version number |
| metadata_json | TEXT | Extended metadata |

Design notes:

- cognitive_type and content_category must be stored separately.
- confidence and importance must not be merged.
- valid_from / valid_until describe the fact's validity time.
- created_at / updated_at describe the system record time.
- metadata_json is only for extended properties; core business fields should not all be stuffed into JSON.

### 4.2 memory_versions — Memory Version Table

Stores the historical changes of memory content.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| memory_id | TEXT | Owning memory |
| version_no | INTEGER | Version number |
| content | TEXT | Content of this version |
| cognitive_type | TEXT | Cognitive type |
| content_category | TEXT | Content category |
| confidence | REAL | Confidence |
| importance | REAL | Importance |
| status | TEXT | State corresponding to this version |
| change_type | TEXT | Change type |
| change_reason | TEXT | Change reason |
| source_id | TEXT | Source of the change |
| created_at | TEXT | Creation time |
| created_by | TEXT | Operator |

It is recommended to establish a unique constraint on memory_id + version_no.

### 4.3 sources — Source Table

Records the source of a memory and the location of its evidence.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| source_type | TEXT | Source type |
| source_ref | TEXT | Source reference |
| source_event_id | TEXT | Associated event |
| actor | TEXT | Source subject |
| event_at | TEXT | Time of the source event |
| evidence_pointer | TEXT | Evidence location |
| trust_level | REAL | Source trustworthiness |
| raw_content_retained | INTEGER | Whether raw content is retained |
| metadata_json | TEXT | Extended metadata |
| created_at | TEXT | Creation time |

By default, the full original conversation is not copied.

source_ref may point to a session or message in the Agent's raw data directory, but the case where source data is moved, deleted, or has its permissions changed must be considered.

### 4.4 memory_sources — Memory-Source Association Table

A memory can be supported by multiple sources.

| Field | Suggested Type | Description |
|---|---|---|
| memory_id | TEXT | Memory ID |
| source_id | TEXT | Source ID |
| evidence_role | TEXT | Evidence role |
| created_at | TEXT | Association time |

Examples of evidence_role:

- primary
- supporting
- contradicting
- derived_from

### 4.5 events — Event Table

Records the received Agent events.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| scope_type | TEXT | personal / project / agent_private |
| agent_id | TEXT | Source agent |
| project_id | TEXT | Project |
| event_type | TEXT | Event type |
| source_ref | TEXT | Source reference |
| idempotency_key | TEXT | Idempotency key |
| payload_hash | TEXT | Content hash |
| occurred_at | TEXT | Time the event occurred |
| received_at | TEXT | Receive time |
| processing_status | TEXT | Processing status |
| metadata_json | TEXT | Extended metadata |

If the system does not retain the original event body, payload_hash and source_ref can still support duplicate detection and source tracking.

### 4.6 entities — Entity Table

Stores entities in the knowledge.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| entity_type | TEXT | Entity type |
| canonical_name | TEXT | Canonical name |
| normalized_name | TEXT | Normalized name |
| aliases_json | TEXT | Aliases |
| description | TEXT | Description |
| metadata_json | TEXT | Extended metadata |
| created_at | TEXT | Creation time |
| updated_at | TEXT | Update time |

### 4.7 relations — Relation Table

Connects memories, entities, and other knowledge objects.

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| from_object_id | TEXT | Source object ID |
| from_object_type | TEXT | Source type |
| to_object_id | TEXT | Target object ID |
| to_object_type | TEXT | Target type |
| relation_type | TEXT | Relation type |
| confidence | REAL | Relation confidence |
| source_id | TEXT | Relation source |
| created_at | TEXT | Creation time |
| metadata_json | TEXT | Extended metadata |

Relation types include:

- supports
- contradicts
- supersedes
- refines
- duplicates
- derived_from
- related_to
- mentions

The first version does not need to build a full graph database. The relation table is sufficient for basic association queries.

### 4.8 memory_entities — Memory-Entity Association Table

| Field | Suggested Type | Description |
|---|---|---|
| memory_id | TEXT | Memory ID |
| entity_id | TEXT | Entity ID |
| role | TEXT | Role of the entity in the memory |
| created_at | TEXT | Creation time |

### 4.9 conflicts — Conflict Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| memory_id | TEXT | Existing memory |
| candidate_memory_id | TEXT | New candidate memory |
| conflict_type | TEXT | Conflict type |
| status | TEXT | Processing status |
| analysis | TEXT | Analysis result |
| resolution | TEXT | Resolution |
| resolved_by | TEXT | Resolving subject |
| resolved_at | TEXT | Resolution time |
| created_at | TEXT | Creation time |

### 4.10 jobs — Background Job Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| job_type | TEXT | Job type |
| idempotency_key | TEXT | Idempotency key |
| status | TEXT | Job status |
| payload_json | TEXT | Job parameters |
| attempt_count | INTEGER | Attempt count |
| max_attempts | INTEGER | Maximum attempt count |
| available_at | TEXT | Executable time |
| locked_at | TEXT | Lock time |
| last_error | TEXT | Most recent error |
| created_at | TEXT | Creation time |
| updated_at | TEXT | Update time |

Suggested job statuses:

- pending
- processing
- succeeded
- retrying
- failed
- cancelled

### 4.11 memory_vectors — Persistent Vector Table

The current single-machine edition stores vectors in SQLite so independent HTTP / MCP processes can share the same vector index.

| Field | Actual Type | Description |
|---|---|---|
| memory_id | TEXT | Corresponding Memory ID |
| embedding_model | TEXT | Embedder ID / model-version identifier |
| vector_json | BLOB | Vector serialized by the matching Embedder Codec |
| memory_version | INTEGER | Canonical Memory.current_version used to generate this vector; 0 means unknown and requires rebuild |
| updated_at | TEXT | Most recent write time |

The primary key is (memory_id, embedding_model). Vectors from different embedding models are stored separately and must not be compared together. Deleting a memory removes its vectors for all model versions.

The current implementation persists vectors in SQLite and performs exact similarity scans locally. It does not depend on a vector database service or SQLite vector extension. Vector data is a derived index; canonical Memory records in SQLite remain authoritative.

### 4.12 retrieval_traces — Retrieval Trace Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| request_id | TEXT | Request ID |
| scope_json | TEXT | Retrieval scope |
| query_hash | TEXT | Query hash |
| routes_json | TEXT | Retrieval routes used |
| candidate_ids_json | TEXT | Candidate IDs |
| selected_ids_json | TEXT | Final selected IDs |
| token_budget | INTEGER | Token budget |
| latency_ms | INTEGER | Elapsed time |
| created_at | TEXT | Creation time |

By default, avoid persisting the full user query without desensitization.

### 4.13 evaluation_runs — Evaluation Run Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| suite_name | TEXT | Evaluation suite |
| dataset_version | TEXT | Dataset version |
| configuration_json | TEXT | Run configuration |
| metrics_json | TEXT | Metric results |
| started_at | TEXT | Start time |
| completed_at | TEXT | Completion time |
| status | TEXT | Run status |

## 5. Relationships Between Tables

```mermaid
erDiagram
    MEMORIES ||--o{ MEMORY_VERSIONS : has
    MEMORIES ||--o{ MEMORY_SOURCES : supported_by
    SOURCES ||--o{ MEMORY_SOURCES : referenced_by
    EVENTS ||--o{ SOURCES : produces
    MEMORIES ||--o{ MEMORY_ENTITIES : mentions
    ENTITIES ||--o{ MEMORY_ENTITIES : appears_in
    MEMORIES ||--o{ RELATIONS : participates
    MEMORIES ||--o{ EMBEDDINGS : indexed_by
    MEMORIES ||--o{ CONFLICTS : involved_in
    JOBS }o--|| MEMORIES : processes
```

Note: This diagram expresses logical relationships. The specific foreign keys and polymorphic association approach must be decided by the database adapter design.

## 6. Index Strategy

### 6.1 Basic Indexes

Recommendations:

- memories(scope_type, project_id, status)
- memories(scope_type, agent_id, status)
- memories(cognitive_type, content_category)
- memories(valid_from, valid_until)
- memory_versions(memory_id, version_no)
- events(idempotency_key)
- sources(source_ref)
- relations(from_object_id, relation_type)
- relations(to_object_id, relation_type)
- jobs(status, available_at)

Unique constraints and indexes must be validated against actual query patterns to avoid over-indexing.

### 6.2 Full-text Index

Full-text search is a derived index.

Requirements:

- Support incremental updates.
- Support index rebuilding.
- Immediately exclude search results after a memory is deleted.
- Support language tokenization strategies.
- Record the index version.

For SQLite, the first version may evaluate FTS5, but Chinese tokenization effectiveness requires separate testing.

### 6.3 Vector Index

The current single-machine implementation serializes vectors into SQLite's memory_vectors table, shared by local processes.

Retrieval requirements:

- Query and write vectors using the same Embedding Model ID.
- Load candidate memories from the canonical Memory table and re-apply Scope / lifecycle filters after vector lookup.
- Replace a model's vector when memory content changes, and record the corresponding current_version.
- On startup, rebuild only missing vectors or rows whose memory_version differs from the canonical Memory.current_version, avoiding duplicate embedding work across local Agent processes.
- Existing vector rows receive memory_version = 0 and are refreshed during the first rebuild after upgrade.
- Remove vectors for all model versions when a memory is deleted.
- Check for missing vectors and rebuild them at process startup.
- Never compare vectors belonging to different Embedding Model IDs.

The current implementation uses a local exact scan, which is appropriate for the initial single-machine scale. Whether ANN or a SQLite extension is needed should be decided from measured workloads.

## 7. Transactions and Consistency

### 7.1 Memory Creation Transaction

A single memory creation must at least guarantee:

1. Memory write succeeds.
2. Initial Version write succeeds.
3. Source association write succeeds.
4. Background job or Outbox event write succeeds.

These canonical records should be completed within the same transaction boundary.

### 7.2 Derived Index Consistency

Embeddings and the full-text index do not need to be completed synchronously with the Memory write.

Approach:

```text
Canonical Write
      |
      v
Transaction Commit
      |
      v
Outbox / Job
      |
      v
Background Worker
      |
      +--> Embedding
      |
      +--> Full-text Index
      |
      +--> Search Metadata
```

### 7.3 Deletion Consistency

After a deletion request succeeds:

- The canonical record enters the deleted state.
- All retrieval paths immediately exclude the record.
- The cache is immediately invalidated or blocked via a deletion marker.
- Derived data is cleaned up in the background.
- Subsequent jobs are not allowed to regenerate the index of a deleted memory.

## 8. Storage Abstraction

It is recommended to define the following minimum interfaces:

- MemoryRepository
- MemoryVersionRepository
- SourceRepository
- EntityRepository
- RelationRepository
- EventRepository
- JobRepository
- EmbeddingRepository
- TransactionManager
- MigrationManager

Do not build a complex abstraction for every possible database capability in the first version.

Interfaces should be centered on the domain operations Hippora actually needs, rather than simply copying the API of a particular database.

## 9. Single-Machine Storage Strategy

- Built-in database: SQLite.
- Runtime: a local service on the user's personal computer.
- Multiple agents on one computer connect to the same Hippora instance.
- Personal global memories are shared by default; project and agent-private memories use scope_type, project_id, and agent_id to express visibility.
- AgentID is provenance, not default memory ownership or an isolation condition.
- Vector data is persisted in SQLite's memory_vectors table and shared by HTTP / MCP processes.
- Vector retrieval currently uses a local exact scan; canonical Memory records remain authoritative and the vector index can be rebuilt.

## 10. Schema Versioning

- The current single-machine edition initializes a versioned local schema.
- Structural changes in future releases should use verifiable, versioned migrations.
- Early prototype databases are outside the compatibility scope; no old-database data migration is provided. Recreate the local database before using the current edition.
- Derived data such as FTS and vector indexes should be rebuildable.

## 11. Stage 0 Items to Validate

1. SQLite transaction and concurrent write behavior.
2. FTS5 Chinese search effectiveness.
3. Performance and maintenance cost of the local vector retrieval approach.
4. Data organization approach for Hybrid Retrieval.
5. Index growth with a large number of memories.
6. SQLite data migration and backup mechanisms.
7. Minimum interface boundary of the Storage Port.
8. Local SQLite data volume, indexing, and backup strategy.

## 12. Architecture Conclusion

Hippora's storage architecture should be based on a unified domain model, with Storage Adapters achieving database decoupling.

SQLite is the only built-in supported database for the current single-machine open-source edition.

The first version should prioritize a correct data model, clear transaction boundaries, rebuildable derived indexes, and reliable deletion and scope isolation.
