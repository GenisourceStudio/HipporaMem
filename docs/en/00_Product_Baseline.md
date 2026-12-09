# Hippora Single-Machine Open-Source Product Baseline

**Status:** Product and architecture baseline  
**Applies to:** Single-machine open-source edition  
**Core positioning:** Personal Memory Infrastructure

## 1. Product Positioning

Hippora is a local memory service running on a person's computer. It provides a unified, persistent, searchable memory foundation for the user's multiple AI agents.

Hippora does not replace agent planning, reasoning, or tool execution. It turns selected information into structured memories and exposes consistent interfaces for agents to write, retrieve, and maintain those memories.

## 2. User and Deployment Boundary

The single-machine edition follows an explicit single-user, local-first model:

- One Hippora local service instance runs on a personal computer.
- One local user has one personal memory space.
- Data is stored locally in SQLite by default.
- Multiple local AI agents can connect to the same Hippora instance.
- Agents integrate through the local HTTP API or MCP; the integration method does not change memory-sharing semantics.
- The edition does not depend on Hippora cloud accounts, organizations, or tenant services.

## 3. Cross-Agent Sharing

Personal global memory is shared by all agents connected to the same local Hippora instance.

For example, when Agent A writes a personal preference, Agent B can retrieve and use it by default when searching personal global memory.

**AgentID identifies the source agent or the agent making a request. It is not memory ownership and must not automatically create isolation between agents.**

AgentID remains useful for provenance, debugging, and evaluation: it records which agent created, updated, or accessed a memory.

## 4. Scope

Cross-agent sharing does not mean indiscriminately mixing every memory. Scope expresses where a memory applies:

| Scope | Meaning | Default visibility |
|---|---|---|
| Personal / Global | Long-lived personal facts, preferences, and habits | All agents connected to the same Hippora instance |
| Project | Context and knowledge belonging to a specific project | Agents explicitly operating in that project |
| Agent-private | Information explicitly restricted to one agent | The designated agent |

The implementation must distinguish source agent from access scope. A memory must not become agent-private merely because it records an AgentID.

## 5. Core Domain Concepts

The following concepts remain part of the single-machine core:

- **Memory:** Structured memory and its lifecycle.
- **Source:** Provenance and evidence references.
- **Event:** Input events submitted by agents.
- **Agent:** A local AI agent connected to Hippora; AgentID is used for provenance.
- **Project:** Project context boundary.
- **Scope:** Memory visibility and retrieval boundary.
- **Entity / Relation:** Entities and relationships associated with memories.

Tenant, TenantID, organization hierarchy, and tenant isolation are not part of the single-machine product model.

## 6. Storage and Runtime

- SQLite is the built-in and only supported database for the single-machine open-source edition.
- Core is decoupled from SQLite through a Storage Port and SQLite Adapter.
- Keep necessary storage boundaries, but do not pre-build multiple database adapters for a cloud edition that is not in scope.
- The local service must support backup, restore, data inspection, and deterministic schema initialization. The current release does not migrate earlier prototype databases; incompatible database files must be recreated.
- Model calls use configurable model interfaces; providers may be local or external services configured by the user.

## 7. Explicit Non-Goals

The current edition does not include:

- Hosted SaaS services.
- Multi-tenancy or tenant data isolation.
- User registration, account centers, or organization management.
- Workspace collaboration or organization-wide permission centers.
- Subscriptions, plans, quotas, or billing.
- Cloud management consoles or platform operations backends.
- Tenant Context or multi-tenant database adapters reserved for SaaS.

## 8. Design Constraints

1. Prioritize shared memory across multiple agents used by one person.
2. Share personal global memories by default; use Scope for real boundaries.
3. Retain AgentID as provenance/request identity, not as a default isolation filter.
4. Do not remove Project, Scope, or agent-private capabilities just because the edition is single-user.
5. Avoid account, tenant, and billing complexity that the current product does not need.
6. The current release does not promise compatibility with or migration from earlier prototype databases; the new schema is initialized from scratch.
