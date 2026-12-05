# Hippora — SaaS Version Architecture Design

**Document version:** v1.0  
**Document status:** Architecture design draft  
**Product form:** Independently operated commercial SaaS  
**Database approach:** To be validated in Stage 0, PostgreSQL as candidate

---

## 1. Document Objective

This document defines the system architecture, tenant model, data isolation, service deployment, task processing, identity and permissions, and commercialization infrastructure of Hippora SaaS.

SaaS is not simply deploying the Desktop version to the cloud.

It needs to establish an independent server-side architecture for multi-user, multi-Agent, multi-project, and team-collaboration scenarios.

## 2. Product Positioning

Hippora SaaS is a Cognitive Infrastructure service for developers, AI Agent product teams, and enterprises.

Core value:

- Provide unified memory capability for multiple Agents.
- Share and manage knowledge within authorized scope.
- Support long-term memory and knowledge evolution.
- Provide unified API, SDK, and MCP integration.
- Provide observable, manageable, and measurable cognitive infrastructure.

## 3. SaaS Architecture Principles

1. Share the domain model and core cognitive logic with Desktop.
2. Build SaaS identity, tenant, permission, and operations systems independently.
3. All data access must have a tenant boundary.
4. Isolate online retrieval from background processing.
5. Task execution must have idempotency, retry, and failure-recovery capability.
6. Evolve according to actual scale; do not microservice prematurely.
7. Support different storage and model strategies for future tenants.
8. Commercial metering must not intrude into the Cognitive Core's domain logic.

## 4. Overall Architecture

```mermaid
flowchart TD
    A[Agent / Customer Application] --> B[API Gateway]
    B --> C[Authentication]
    C --> D[Tenant and Permission Resolver]
    D --> E[Application Services]

    E --> F[Cognitive Core]

    F --> G[Memory Retrieval]
    F --> H[Memory Formation]
    F --> I[Memory Lifecycle]
    F --> J[Context Assembly]
    F --> K[Consolidation]

    F --> L[Storage Port]
    F --> M[Model Port]
    F --> N[Search Port]

    L --> O[Server Database]
    M --> P[Model Providers]
    N --> Q[Search / Vector Infrastructure]

    E --> R[Job Queue]
    R --> S[Background Workers]

    E --> T[Usage Metering]
    T --> U[Quota and Billing]

    V[Admin Console] --> W[Management APIs]
    W --> E
```

## 5. Deployment Architecture

In the early stage, a modular monolith + independent Workers is recommended.

Logical components:

- API Service
- Application Service
- Cognitive Core
- Background Worker
- Database
- Search Infrastructure
- Model Gateway
- Admin Console
- Billing / Metering

Not every logical module is required to be deployed as an independent microservice.

Consider splitting only when throughput, team boundaries, or independent scaling requirements become sufficiently clear.

## 6. Multi-tenant Model

The following hierarchy is recommended:

```text
Platform
  |
  +-- Tenant
        |
        +-- Workspace
              |
              +-- Project
                    |
                    +-- Agent
                          |
                          +-- Memory
```

### Platform

The Hippora SaaS platform.

### Tenant

A paying customer or an independent organization.

### Workspace

A collaboration space within an organization.

### Project

A specific project or business context.

### Agent

An AI Agent integrated with Hippora.

### Memory

A specific memory record.

These levels are a logical model; not all levels are required to be exposed to users in the first version.

## 7. Data Isolation

The first version can evaluate a shared database, shared Schema, Tenant ID isolation approach.

If PostgreSQL is adopted, the following should be considered:

- Enforce tenant_id filtering.
- The data-access layer uniformly injects tenant conditions.
- Row-Level Security (RLS) as a defense-in-depth measure.
- Unique constraints include the tenant dimension.
- Indexes consider tenant_id.
- Background tasks must carry Tenant Context.

Do not rely solely on the frontend passing tenant_id.

Tenant identity must be obtained from a verified authentication context.

### Isolation Testing

Must test:

- User A cannot access Tenant B.
- Agent A cannot access an unauthorized Project.
- Vector retrieval cannot cross tenants.
- Full-text retrieval cannot cross tenants.
- Cache cannot cross tenants.
- Background tasks cannot cross tenants.
- Export interfaces cannot cross tenants.

## 8. Database Strategy

PostgreSQL is the current candidate approach.

Needs validation:

- Multi-tenant data organization.
- Concurrent reads and writes.
- Transaction capability.
- JSON data support.
- Indexing capability.
- Full-text retrieval.
- Vector retrieval extension.
- Backup and recovery.
- Migration capability.
- Operational cost.

Whether to adopt pgvector or an independent vector retrieval service should be determined together with the Stage 0 data-scale and retrieval experiments.

Do not assume an extension must be used just because PostgreSQL supports it.

## 9. Storage Architecture

SaaS uses an independent Storage Adapter.

The Cognitive Core still accesses data through Repository Ports.

The following abstractions are recommended to be retained:

- MemoryRepository
- SourceRepository
- EntityRepository
- RelationRepository
- MemoryVersionRepository
- JobRepository
- EmbeddingRepository
- TransactionManager

Tenant isolation logic should be implemented jointly in the server-side data-access layer and the authorization layer.

## 10. Identity and Permissions

Recommended division:

### Authentication

Responsible for confirming the caller's identity.

Supported directions:

- API Key.
- OAuth 2.0.
- OIDC.
- User login.
- Service accounts.

The specific support approach is determined according to first-version customer needs.

### Authorization

Responsible for confirming what operations the caller may perform.

Recommended permission objects:

- Tenant
- Workspace
- Project
- Agent
- Memory

Permission actions:

- read
- write
- update
- delete
- manage
- export

### Service Account

Provide an independent identity for calls between Agents and servers.

API Keys should support:

- Creation.
- Viewing basic metadata.
- Rotation.
- Revocation.
- Scope restriction.
- Usage records.

In principle, the plaintext key is shown only once at creation.

## 11. Model Gateway

SaaS needs unified management of model calls.

Recommended division:

- Tenant Model Configuration
- Provider Adapter
- Model Router
- Usage Metering
- Cost Control
- Retry / Timeout
- Provider Health

Possible model configuration strategies:

1. User brings their own API Key (BYOK).
2. The platform provides model resources.
3. Enterprise self-hosted model Endpoint.

The specific first-version commercial strategy is pending product decision.

Keys and model configurations of different tenants must be isolated.

## 12. Background Processing

Background Workers are responsible for:

- Memory Formation.
- Extraction.
- Deduplication.
- Conflict Analysis.
- Embedding.
- Indexing.
- Consolidation.
- Expiration.
- Cleanup.

Requirements:

- Tenant Context.
- Idempotency keys.
- Retry policy.
- Dead-letter handling.
- Task timeout.
- Task priority.
- Task monitoring.

When the task queue backs up, the resources of online Retrieval should be protected.

## 13. API Gateway

The API Gateway is responsible for:

- Identity authentication.
- Request rate limiting.
- Tenant resolution.
- Request size limits.
- API version routing.
- Unified error handling.
- Request ID.
- Audit information.

Core memory-judgment logic should not be placed in the Gateway.

## 14. Usage Metering and Commercialization

SaaS needs to establish usage metering for commercial operation.

Recommended to record:

- API Request Count
- Memory Write Count
- Memory Read Count
- Embedding Usage
- LLM Token Usage
- Consolidation Jobs
- Storage Usage
- Active Agents
- Team Members

### Metering Principles

- Separate business operations from billing events.
- Metering records are idempotent.
- Metering data is traceable.
- Billing results must not be forged through the client.
- Metering failures must not be silently lost.
- Free quotas and plan rules are managed by an independent Billing module.

In the early stage, plan complexity is not recommended to be introduced into the Cognitive Core.

## 15. SaaS Management Console

Provide progressively:

### Tenant Management

- Organization information.
- User management.
- Workspace management.
- Permission management.

### Agent Management

- Agent registration.
- API Key.
- Integration status.
- Usage statistics.

### Memory Inspector

- Memory viewing.
- Source tracing.
- Memory status.
- Version history.
- Deletion management.

### Usage & Billing

- API usage.
- Token usage.
- Storage usage.
- Quotas.
- Bills.

### Operations

- System status.
- Worker status.
- Error logs.
- Retrieval latency.
- Model invocation status.

## 16. Availability and Disaster Recovery

Need to establish:

- Regular database backups.
- Recovery drills.
- Service health checks.
- Worker health checks.
- Request timeouts.
- Model Provider failure degradation.
- Queue backlog monitoring.
- Critical data audit.

Specific RPO, RTO, and SLA should be determined in the commercialization phase together with the deployment budget, not fabricated as commitments in this phase.

## 17. Desktop and SaaS Shared Boundary

| Module | Shared? |
|---|---|
| Domain Model | Shared |
| Cognitive Core | Shared |
| Formation Logic | Shared |
| Retrieval Logic | Shared |
| Lifecycle Logic | Shared |
| Context Assembly | Shared |
| Evaluation Logic | Shared |
| Storage Adapter | Independent implementation |
| Identity | Independent implementation |
| Tenant Management | SaaS-specific |
| Billing | SaaS-specific |
| Admin Console | Independent implementation |
| Deployment | Independent implementation |

## 18. SaaS Evolution Roadmap

### SaaS Stage A — Basic Cloud Service

- User authentication.
- Tenant management.
- API Key.
- Cloud Memory API.
- Basic retrieval.
- Basic usage statistics.

### SaaS Stage B — Team Capabilities

- Workspace.
- Project.
- Multiple Agents.
- Shared memory.
- Fine-grained permissions.
- Management console.

### SaaS Stage C — Commercialization

- Plans.
- Quotas.
- Billing.
- Bills.
- BYOK.
- Platform model resources.

### SaaS Stage D — Enterprise Capabilities

- Enterprise SSO.
- Audit.
- Private deployment option evaluation.
- Data retention policies.
- Enterprise management API.

## 19. Stage 0 Items to Validate

1. Whether PostgreSQL satisfies the target data model.
2. Whether to adopt a shared Schema.
3. Whether RLS is needed.
4. Whether the vector index uses a PostgreSQL extension or an independent service.
5. How the domain code of Desktop and SaaS is shared.
6. How Tenant Context runs through asynchronous tasks.
7. The configuration boundary of the Model Gateway.
8. The minimal deployment architecture of the SaaS Worker.

## 20. Architecture Conclusion

Hippora SaaS should become an independently commercialized product, rather than a simple cloud version of Desktop.

It shares Hippora's core cognitive capability, but needs to independently build the tenant, identity, permission, usage, billing, and operations systems.

In the early stage, a modular monolith should still be adopted, evolving into a distributed architecture only after real business scale and isolation requirements become clear.
