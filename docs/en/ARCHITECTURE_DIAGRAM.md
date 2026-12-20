# HipporaMem Architecture Diagram (all modules)

> Generated 2026-12-21. Based on current `internal/` (26 top-level packages) and `cmd/` (42 entries).
> Source: `docs/en/diagrams/architecture.mmd` · Rendered: `architecture.svg` / `architecture.png`

## Full-module architecture

```mermaid
flowchart TB
    subgraph L1["① Agent Adapter layer · internal/agent"]
        direction LR
        A1["contract · runtime<br/>Sync / Checkpoint"]
        A2["adapters<br/>pi · claudecode · codex · cursor<br/>registry · authorization"]
        A3["application<br/>MemoryEventProcessor / RoutedProcessor"]
        A4["conformance"]
    end

    subgraph L2["② Composition Root · internal/bootstrap · internal/coreruntime"]
        direction LR
        B1["bootstrap.Open / Orchestrator<br/>assembles the full chain"]
        B2["coreruntime<br/>Core HTTP runtime + in-process worker"]
    end

    subgraph L3["③ Domain Policy · internal/domainpolicy"]
        direction LR
        C1["contract · registry"]
        C2["builtin: project · companion"]
    end

    subgraph L4["④ Core · internal/core"]
        direction LR
        D1["domain<br/>Memory / Relation / RawRecord / status machine"]
        D2["ports<br/>MemoryRepository / VectorIndex / Reranker"]
        D3["application<br/>MemoryService · RetrievalService<br/>RelationService · RelationBuilder<br/>ConsolidationExecutor · intent detection"]
    end

    subgraph L5["⑤ Retrieval · internal/retrieval"]
        direction LR
        E1["hybrid<br/>RRF · bigram · LexicalReranker"]
        E2["evaluation<br/>runner · context quality"]
    end

    subgraph L6["⑥ Adapters · internal/adapters (15)"]
        direction LR
        F1["sqlitecore<br/>Core SQLite + WAL · migrations"]
        F2["sqlitevector · hnswvector<br/>vector index"]
        F3["sqliteagent · sqlitedreaming<br/>Checkpoint · persistent proposals"]
        F4["vectorroute · vectorbridge · vectorreranker"]
        F5["ollama · lexvec · embedding"]
        F6["llm · llmcore · crossencoder"]
    end

    subgraph L7["⑦ Extensions · internal/extensions"]
        direction LR
        G1["contract · registry · unified"]
        G2["evidence"]
        G3["versioning"]
        G4["notes"]
        G5["dreaming"]
    end

    subgraph L8["⑧ Consolidation · internal/consolidation"]
        direction LR
        H1["domain · ports · application<br/>Matcher → Adjudicator → Plan → Executor"]
        H2["adapters<br/>coreretrieval · llmadjudicator · sqliteplan"]
        H3["worker (Background Worker)<br/>Dedup · Conflict · Consolidation<br/>Lifecycle · Index · Expire · Decay"]
        H4["audit · decisions · lineage · proposal<br/>summary · evaluation · experience<br/>abstraction · optimization"]
    end

    subgraph L9["⑨ Transport"]
        direction LR
        I1["httpapi<br/>/api/v2/*"]
        I2["mcp<br/>MCP Server"]
    end

    subgraph L10["⑩ Cross-cutting capabilities"]
        direction LR
        J1["config<br/>YAML / env / defaults"]
        J2["ops<br/>backup · restore · migration drill · stress"]
        J3["keyring<br/>backup encryption"]
        J4["memoryintel · memoryconfidence<br/>memoryquality · extractionquality"]
        J5["benchmark · eval"]
        J6["cutover<br/>legacy migration / BreakingChanges"]
        J7["ux<br/>diagnostics · explorer · release<br/>retrievaldebug · upgrade"]
        J8["legacy: app · application<br/>domain · storage"]
    end

    subgraph L11["⑪ Entry points · cmd/ (42)"]
        direction LR
        K1["services: hippora · hippora-core · hippora-core-mcp · hippora-mcp<br/>hippora-bootstrap · hippora-background · hippora-review<br/>hippora-admin · hippora-credentials · hippora-inspector · hippora-pi-audit"]
        K2["ops: core-backup · core-export · core-fts-repair · core-vector-rebuild<br/>core-vector-migrate · core-integrity-audit · core-diagnostics · core-upgrade<br/>core-stress · core-runtime-audit · core-inspector · core-explorer<br/>core-release · core-memory-quality · core-retrieval-debug<br/>core-graph-rebuild · core-raw-backfill"]
        K3["eval: eval · eval-locomo · eval-locomo-core · eval-locomo-summary<br/>eval-consolidation · eval-context-quality · eval-extraction-quality<br/>eval-hybrid-recall · eval-reranker-recall · eval-retrieval<br/>eval-rrf-fusion · eval-vector-ann · eval-registry · eval-suite"]
    end

    L1 --> L2 --> L3 --> L4 --> L5 --> L6
    L4 --> L7
    L4 --> L8
    L9 --> L4
    L10 -.-> L4
    L11 -.-> L2
```

## Layers

- **① Agent Adapter**: read-only ingestion of Agent sessions (Pi / ClaudeCode / Codex / Cursor) → Unified Session Event.
- **② Composition Root**: `bootstrap.Open` assembles the full chain; `coreruntime` provides the standalone Core HTTP runtime (with optional in-process Background Worker).
- **③ Domain Policy**: static policies for project / companion scenarios.
- **④ Core**: `domain` (Memory / Relation / RawRecord / lifecycle states), `ports`, `application` (MemoryService / RetrievalService / RelationService / RelationBuilder / ConsolidationExecutor / intent detection).
- **⑤ Retrieval**: hybrid (RRF / bigram / LexicalReranker), evaluation.
- **⑥ Adapters**: sqlitecore / sqlitevector / hnswvector / sqliteagent / sqlitedreaming / vectorroute / vectorbridge / vectorreranker / ollama / lexvec / embedding / llm / llmcore / crossencoder.
- **⑦ Extensions**: evidence / versioning / notes / dreaming + contract / registry / unified.
- **⑧ Consolidation**: Matcher → Adjudicator → Plan → Executor; includes the **Background Worker** (Dedup / Conflict / Consolidation / Lifecycle / Index / Expire / Decay) and audit / decisions / lineage / proposal / summary / evaluation / experience / abstraction / optimization.
- **⑨ Transport**: httpapi (`/api/v2/*`), mcp (MCP Server).
- **⑩ Cross-cutting**: config / ops / keyring / memoryintel·memoryconfidence·memoryquality·extractionquality / benchmark·eval / cutover / ux / legacy (app·application·domain·storage).
- **⑪ Entry points**: 42 `cmd/` binaries in services / ops / eval groups.

## Layer dependency rules (docs 15 §9)

| Module | May depend on | Must not depend on |
|---|---|---|
| Core Domain | stdlib, domain types | SQLite, Agent Adapter, Domain impl, Extension impl |
| Core Application | Core Domain, Ports | DB drivers, Agent file formats |
| Agent Adapter | Adapter Contract, Unified Event | Core SQL, policy details |
| Domain Policy | Policy Contract, common model | SQLite, Agent Parser, Extension private impl |
| Extension | Extension Contract, Core Public API | Core private impl, other Extension private tables |
| Storage Adapter | Storage Port, DB driver | Agent Adapter, Domain Policy |
