# Memory Consolidation — Stage 5.2 候选匹配

**状态：** 已实现 Core Retrieval 到 Consolidation Matcher 的适配。  
**范围：** 精确 Scope、有限 TopK、直接检索结果、生命周期复核。

## 1. 目标

Stage 5.2 将 Stage 5.1 定义的 Matcher Port 连接到现有 Core Retrieval。它只负责召回可能相关的 Memory，不进行语义去重、LLM 判断或写入。

## 2. 架构

```text
MemoryCandidate
      |
      v
Consolidation Matcher
      |
      v
Core Retrieval Service
  | FTS5
  | optional Vector
  | RRF
      |
      v
Exact-Scope Active Matches
```

适配器位于 `internal/consolidation/adapters/coreretrieval`，依赖 Core Retrieval 的应用接口，不让 Core 反向依赖 Consolidation。

## 3. 检索规则

- 查询文本使用候选 Memory 的 `Content`。
- 每次只传入一个完整 Scope，不合并 Personal、Project 或 Agent-private 范围。
- 仅检索 Active Memory；不包含 Archived 或 Deleted。
- `Limit` 必须在 1–50 之间。
- Core Retrieval 的 TopK = Limit，CandidateLimit = Limit × 5。
- 复用已配置的 FTS5 / optional Vector / RRF 路由。
- 禁止 Graph Expansion：关系邻居不等于候选的直接语义匹配。
- 对返回结果再次检查 Scope、Status 和 ID，并去重、截断到 Limit。

## 4. 安全边界

Core Retrieval 仍然执行自己的 Scope 和生命周期过滤；Matcher 再做一次边界过滤。Matcher 是候选生成器，不是授权边界，也不判断重复、更新或冲突。

检索失败必须向上返回错误，不静默降级成空结果，避免把基础设施故障误判成“没有相似记忆”。

## 5. 测试

- SQLite FTS5 集成测试验证精确 Scope 与 Active-only。
- 关系图邻居不会被误当成直接匹配。
- Fake Retriever 测试验证请求边界、重复项过滤、错误传播。
- 限制 Limit 范围并验证候选数据。

## 6. 非目标

- LLM Adjudicator 与 Prompt。
- 自动执行阈值。
- Memory 更新、合并或关系写入。
- 新数据库表、索引或检索算法。
- 修改现有 Agent 写入流程。

## 7. 下一阶段

**Stage 5.3 — LLM Adjudication：** 将候选与有限匹配集交给 provider-neutral Adjudicator，采用结构化输出并通过领域校验；模型输出不能直接触发 Core 写入。
