# HipporaMem 架构图（全模块）

> 生成日期：2026-12-21。基于当前 `internal/`（26 个顶层包）与 `cmd/`（42 个入口）。
> 图源：`docs/zh/diagrams/architecture.mmd` · 渲染：`architecture.svg` / `architecture.png`

## 全模块架构图

```mermaid
flowchart TB
    classDef layer fill:#eef4ff,stroke:#4a6fa5,color:#111,stroke-width:1.5px
    classDef sub fill:#ffffff,stroke:#8aa4c8,color:#111

    subgraph L1["① Agent Adapter 层 · internal/agent"]
        direction LR
        A1["contract · runtime<br/>Sync / Checkpoint"]
        A2["adapters<br/>pi · claudecode · codex · cursor<br/>registry · authorization"]
        A3["application<br/>MemoryEventProcessor / RoutedProcessor"]
        A4["conformance"]
    end

    subgraph L2["② Composition Root · internal/bootstrap · internal/coreruntime"]
        direction LR
        B1["bootstrap.Open / Orchestrator<br/>装配全链路"]
        B2["coreruntime<br/>Core HTTP 运行时 + 内嵌 worker"]
    end

    subgraph L3["③ Domain Policy · internal/domainpolicy"]
        direction LR
        C1["contract · registry"]
        C2["builtin: project · companion"]
    end

    subgraph L4["④ Core · internal/core"]
        direction LR
        D1["domain<br/>Memory / Relation / RawRecord / 状态机"]
        D2["ports<br/>MemoryRepository / VectorIndex / Reranker"]
        D3["application<br/>MemoryService · RetrievalService<br/>RelationService · RelationBuilder<br/>ConsolidationExecutor · 意图检测"]
    end

    subgraph L5["⑤ Retrieval · internal/retrieval"]
        direction LR
        E1["hybrid<br/>RRF · bigram · LexicalReranker"]
        E2["evaluation<br/>runner · context quality"]
    end

    subgraph L6["⑥ Adapters · internal/adapters (15)"]
        direction LR
        F1["sqlitecore<br/>Core SQLite + WAL · migrations"]
        F2["sqlitevector · hnswvector<br/>向量索引"]
        F3["sqliteagent · sqlitedreaming<br/>Checkpoint · 持久化 proposals"]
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
        H3["worker（Background Worker）<br/>Dedup · Conflict · Consolidation<br/>Lifecycle · Index · Expire · Decay"]
        H4["audit · decisions · lineage · proposal<br/>summary · evaluation · experience<br/>abstraction · optimization"]
    end

    subgraph L9["⑨ Transport"]
        direction LR
        I1["httpapi<br/>/api/v2/*"]
        I2["mcp<br/>MCP Server"]
    end

    subgraph L10["⑩ 横切能力"]
        direction LR
        J1["config<br/>YAML / env / 默认值"]
        J2["ops<br/>备份 · 恢复 · 迁移演练 · 压力"]
        J3["keyring<br/>备份加密"]
        J4["memoryintel · memoryconfidence<br/>memoryquality · extractionquality"]
        J5["benchmark · eval"]
        J6["cutover<br/>旧版迁移 / BreakingChanges"]
        J7["ux<br/>diagnostics · explorer · release<br/>retrievaldebug · upgrade"]
        J8["legacy: app · application<br/>domain · storage"]
    end

    subgraph L11["⑪ 入口 · cmd/ (42)"]
        direction LR
        K1["服务: hippora · hippora-core · hippora-core-mcp · hippora-mcp<br/>hippora-bootstrap · hippora-background · hippora-review<br/>hippora-admin · hippora-credentials · hippora-inspector · hippora-pi-audit"]
        K2["运维: core-backup · core-export · core-fts-repair · core-vector-rebuild<br/>core-vector-migrate · core-integrity-audit · core-diagnostics · core-upgrade<br/>core-stress · core-runtime-audit · core-inspector · core-explorer<br/>core-release · core-memory-quality · core-retrieval-debug<br/>core-graph-rebuild · core-raw-backfill"]
        K3["评测: eval · eval-locomo · eval-locomo-core · eval-locomo-summary<br/>eval-consolidation · eval-context-quality · eval-extraction-quality<br/>eval-hybrid-recall · eval-reranker-recall · eval-retrieval<br/>eval-rrf-fusion · eval-vector-ann · eval-registry · eval-suite"]
    end

    L1 --> L2 --> L3 --> L4 --> L5 --> L6
    L4 --> L7
    L4 --> L8
    L9 --> L4
    L10 -.-> L4
    L11 -.-> L2
```

## 分层说明

- **① Agent Adapter 层**：只读接入各 Agent 的 Session（Pi / ClaudeCode / Codex / Cursor）→ 统一 Session Event。
- **② Composition Root**：`bootstrap.Open` 装配全链路；`coreruntime` 提供独立 Core HTTP 运行时（可选内嵌 Background Worker）。
- **③ Domain Policy**：project / companion 等场景的静态策略。
- **④ Core**：`domain`（Memory / Relation / RawRecord / 生命周期状态）、`ports`（接口）、`application`（MemoryService / RetrievalService / RelationService / RelationBuilder / ConsolidationExecutor / 意图检测）。
- **⑤ Retrieval**：hybrid（RRF / bigram / LexicalReranker）、evaluation。
- **⑥ Adapters**：sqlitecore / sqlitevector / hnswvector / sqliteagent / sqlitedreaming / vectorroute / vectorbridge / vectorreranker / ollama / lexvec / embedding / llm / llmcore / crossencoder。
- **⑦ Extensions**：evidence / versioning / notes / dreaming + contract / registry / unified。
- **⑧ Consolidation**：Matcher → Adjudicator → Plan → Executor 全链路；含 **Background Worker**（Dedup / Conflict / Consolidation / Lifecycle / Index / Expire / Decay）以及 audit / decisions / lineage / proposal / summary / evaluation / experience / abstraction / optimization。
- **⑨ Transport**：httpapi（`/api/v2/*`）、mcp（MCP Server）。
- **⑩ 横切能力**：config / ops / keyring / memoryintel·memoryconfidence·memoryquality·extractionquality / benchmark·eval / cutover / ux / legacy（app·application·domain·storage）。
- **⑪ 入口**：`cmd/` 42 个命令，分服务 / 运维 / 评测三类。

## 分层依赖规则（docs 15 §9）

| 模块 | 可依赖 | 禁止依赖 |
|---|---|---|
| Core Domain | 标准库、领域类型 | SQLite、Agent Adapter、Domain 实现、Extension 实现 |
| Core Application | Core Domain、Ports | 具体数据库驱动、Agent 文件格式 |
| Agent Adapter | Adapter Contract、Unified Event | Core SQL、领域策略细节 |
| Domain Policy | Policy Contract、通用模型 | SQLite、Agent Parser、Extension 私有实现 |
| Extension | Extension Contract、Core Public API | Core 私有实现、其他 Extension 私有表 |
| Storage Adapter | Storage Port、数据库驱动 | Agent Adapter、Domain Policy |
