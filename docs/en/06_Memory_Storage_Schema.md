# Hippora — Memory Storage Schema Design

**Document Version:** v1.0  
**Document Status:** Architecture Design Draft  
**Module:** Memory Storage  
**Applicable Versions:** Desktop / SaaS  
**Database Strategy:** Storage Abstraction + Database Adapters

---

## 1. Document Objective

This document defines Hippora's memory storage architecture, core data tables, data relationships, index strategy, and data consistency requirements.

Design goals:

1. Establish a unified memory persistence model.
2. Support the formation, retrieval, update, association, and lifecycle management of memories.
3. Support memory versioning and source tracking.
4. Support keyword search and vector search.
5. Support different database implementations for Desktop and SaaS.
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
Storage Abstraction
      |
      +-------------------+
      |                   |
      v                   v
SQLite Adapter       SaaS DB Adapter
      |                   |
      v                   v
SQLite Database      Server Database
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

### 2.3 The First Version Does Not Pursue Simultaneous Multi-Database Support

Phase One:

- Desktop uses SQLite.
- Storage Abstraction provides the minimum necessary interfaces.
- It is not required to implement multiple adapters such as PostgreSQL, MySQL, and MongoDB simultaneously.
- The SaaS database is determined only after Stage 0 validates capacity, concurrency, transactions, and vector search.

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
| owner_id | TEXT | Owning user |
| tenant_id | TEXT | Tenant ID, may be empty on Desktop |
| agent_id | TEXT | Agent identifier |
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
| owner_id | TEXT | Owning user |
| tenant_id | TEXT | Tenant |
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
| owner_id | TEXT | Owning user |
| tenant_id | TEXT | Tenant |
| agent_id | TEXT | Agent |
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
| owner_id | TEXT | Owning user |
| tenant_id | TEXT | Tenant |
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
| owner_id | TEXT | Owning user |
| tenant_id | TEXT | Tenant |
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

### 4.11 embeddings — Vector Record Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| memory_id | TEXT | Memory ID |
| provider | TEXT | Embedding provider |
| model | TEXT | Model identifier |
| dimensions | INTEGER | Vector dimensions |
| vector_ref | TEXT | Vector storage reference |
| content_hash | TEXT | Hash of the corresponding content |
| created_at | TEXT | Creation time |

The specific storage method for vectors is decided by the Vector Adapter.

For SQLite, the first version may evaluate SQLite extensions, standalone vector indexes, or other local implementations, but the decision must be made only after Stage 0 field testing.

### 4.12 retrieval_traces — Retrieval Trace Table

| Field | Suggested Type | Description |
|---|---|---|
| id | TEXT | Primary key |
| request_id | TEXT | Request ID |
| owner_id | TEXT | Owning user |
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

- memories(owner_id, status)
- memories(tenant_id, owner_id)
- memories(agent_id, project_id)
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

Requirements:

- Support search restricted by scope.
- Support model and dimension version management.
- Support index rebuilding.
- Support vector invalidation after content changes.
- Support index cleanup after deletion.

Vectors generated by different embedding models cannot be directly mixed and compared.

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

## 9. Desktop and SaaS Storage Strategies

### Desktop

- Initial database: SQLite.
- Operating mode: local single-machine.
- Data is stored by default in a user-controlled local environment.
- Uses the SQLite Adapter.
- A standalone vector index adapter can be added later.

### SaaS

- Server database: to be frozen after Stage 0 and capacity evaluation.
- PostgreSQL: current candidate.
- Must consider multi-tenant isolation, concurrent writes, job scheduling, and index strategy.
- The Desktop database should not simply be moved to run in SaaS unchanged.

## 10. Data Migration

Requirements:

- All schema changes use versioned migrations.
- Migrations must be repeatably verifiable.
- Provide backup or rollback plans for critical data changes.
- Derived indexes must be rebuildable.
- Domain model upgrades must have a compatibility strategy.

## 11. Stage 0 Items to Validate

1. SQLite transaction and concurrent write behavior.
2. FTS5 Chinese search effectiveness.
3. Performance and maintenance cost of the local vector retrieval approach.
4. Data organization approach for Hybrid Retrieval.
5. Index growth with a large number of memories.
6. SQLite data migration and backup mechanisms.
7. Minimum interface boundary of the Storage Port.
8. Multi-tenant implementation approach for the SaaS database.

## 12. Architecture Conclusion

Hippora's storage architecture should be based on a unified domain model, with Storage Adapters achieving database decoupling.

SQLite is the initial implementation choice for Desktop, not an architectural constraint for the entire product.

The first version should prioritize a correct data model, clear transaction boundaries, rebuildable derived indexes, and reliable deletion and scope isolation.
