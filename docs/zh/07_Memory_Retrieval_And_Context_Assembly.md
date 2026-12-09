# Hippora — 记忆检索与上下文组装

**文档版本：** v1.0  
**文档状态：** 架构设计草案  
**所属模块：** Memory Retrieval & Context Assembly

---

## 1. 文档目标

本文定义 Hippora 如何根据 Agent 当前任务，从长期记忆中找到相关信息，并将其组织为适合模型使用的上下文。

检索系统需要解决的不只是“找到相似文本”，而是：

- 找到正确的信息。
- 找到当前有效的信息。
- 找到属于当前用户和项目的信息。
- 避免返回重复或过时信息。
- 保留来源和证据。
- 在有限 Token 预算内组织最有价值的上下文。

## 2. 设计目标

1. 支持多路检索。
2. 支持精确查询和语义查询。
3. 支持时间有效性过滤。
4. 支持 Scope 和权限过滤。
5. 支持候选融合和重排序。
6. 支持去重与多样性控制。
7. 支持 Token Budget。
8. 输出结构化 Context Bundle。
9. 支持检索过程追踪和质量评估。

## 3. 检索总体流程

```mermaid
flowchart TD
    A[Agent Retrieval Request] --> B[Authentication]
    B --> C[Scope Resolution]
    C --> D[Query Understanding]
    D --> E[Retrieval Routing]

    E --> F[Exact Lookup]
    E --> G[Keyword Search]
    E --> H[Vector Search]
    E --> I[Entity Retrieval]
    E --> J[Temporal Retrieval]

    F --> K[Candidate Fusion]
    G --> K
    H --> K
    I --> K
    J --> K

    K --> L[Scope and Lifecycle Validation]
    L --> M[Ranking / Optional Reranking]
    M --> N[Deduplication]
    N --> O[Diversity Selection]
    O --> P[Context Assembly]
    P --> Q[Token Budget]
    Q --> R[Context Bundle]
```

## 4. Retrieval Request

建议请求结构：

```json
{
  "request_id": "req_001",
  "query": "当前项目的数据库架构是什么？",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "filters": {
    "cognitive_types": ["semantic", "episodic"],
    "content_categories": ["project_fact", "decision"],
    "include_archived": false
  },
  "temporal": {
    "as_of": "2026-12-05T00:00:00Z"
  },
  "token_budget": 3000,
  "top_k": 20
}
```

说明：

- request 中的 Scope 描述当前检索上下文，不是身份认证凭据。
- as_of 表示希望查询的事实时间点。
- include_archived 默认 false。
- top_k 是候选数量限制，不等同于最终上下文数量。

## 5. Scope 可见性过滤

Scope 过滤必须在检索过程中生效，并在所有检索路由采用一致规则。

主要字段：

- scope_type：personal / project / agent_private
- agent_id：当前请求 Agent；仅用于识别 Agent-private 可见范围
- project_id：当前 Project 上下文

过滤规则：

1. Personal / Global 记忆对同一 Hippora 实例中的所有 Agent 可见，不按 AgentID 过滤。
2. Project 记忆仅对 project_id 匹配的请求可见。
3. Agent-private 记忆仅对 agent_id 匹配的请求可见。
4. 关键词、精确 ID、向量和实体检索执行相同的可见性过滤。
5. 多路候选融合后再次执行 Scope 校验。
6. 缓存键必须包含适用的 Scope 上下文，避免项目或 Agent-private 结果串用。

不能只在最终结果阶段过滤，因为这会造成不可见数据进入中间处理过程。

## 6. 多路检索

### 6.1 Exact Lookup

适用场景：

- 通过 Memory ID 查询。
- 通过实体 ID 查询。
- 查询特定项目决策。
- 查询特定版本。
- 查询明确标识的记录。

特点：

- 速度快。
- 结果确定。
- 不需要 LLM。

### 6.2 Keyword / Full-text Retrieval

适用场景：

- 查询明确的名称、术语。
- 查找项目、产品、工具等实体。
- 查询特定短语。
- 用户使用与记忆内容相近的原始词汇。

建议使用全文索引。

中文检索必须重点评估分词、同义词和词形变化。

### 6.3 Vector Retrieval

适用场景：

- 用户换一种说法表达相同问题。
- 需要语义相似度匹配。
- 查询没有直接复用记忆中的关键词。

向量检索依赖 Embedding Model。

必须确保：

- 查询向量与记忆向量使用兼容模型。
- 不同模型版本的向量不混合比较。
- 检索过程执行 Scope 约束。
- 删除和更新可以同步影响索引可见性。

### 6.4 Entity Retrieval

适用场景：

- 围绕某个人、项目、产品或工具检索。
- 查询某个实体关联的决策、事件和经验。

依赖实体识别与记忆实体关联。

该能力可以在后续阶段逐步增强。

### 6.5 Temporal Retrieval

适用场景：

- 查询某个时间点的项目状态。
- 查询历史决策。
- 查询某个事实何时生效或失效。
- 比较不同时间段的记忆。

时间检索不能简单使用 created_at。

必须优先考虑 valid_from 和 valid_until。

## 7. Query Understanding

Query Understanding 负责解析检索意图。

可以包含：

- 关键词识别。
- 实体识别。
- 时间条件识别。
- 任务类型识别。
- 检索路由选择。
- 查询改写。

首版应采用规则与轻量解析优先的方式。

不应让每次 Retrieval Request 都强制调用 LLM。

仅在以下情况考虑 LLM：

- 查询语义高度模糊。
- 需要识别复杂隐含条件。
- 多跳关系检索。
- Query Rewrite 经评测确认可以提升质量。

## 8. Candidate Fusion

不同检索路由会产生不同候选集。

需要将候选结果合并。

可选方法：

- Weighted Score Fusion
- Reciprocal Rank Fusion（RRF）
- Route-specific Ranking

首版可以优先验证 RRF。

RRF 的优势是可以融合不同路由的排序结果，不要求各路评分必须处于同一数值范围。

需要注意：

- 同一 Memory 可能被多个路由重复召回。
- 同一个 Memory 的不同版本不能无条件同时进入最终上下文。
- 不同 Scope 的结果不得合并。
- 已删除、已失效或不允许访问的结果必须排除。

## 9. Ranking 与 Reranking

候选融合后，需要计算最终相关性。

可考虑以下因素：

| 因素 | 说明 |
|---|---|
| Semantic Similarity | 语义相似度 |
| Keyword Match | 关键词匹配 |
| Importance | 记忆重要性 |
| Confidence | 记忆置信度 |
| Recency | 近期程度 |
| Temporal Validity | 当前时间是否有效 |
| Entity Match | 实体匹配程度 |
| Relation Relevance | 关联关系相关性 |
| Source Reliability | 来源可信度 |

这些因素不应直接简单相加后就作为最终评分。

建议通过评测数据集确定特征和权重。

### Reranking 策略

可以采用：

1. 规则排序。
2. 轻量 Cross-Encoder。
3. LLM Reranking。

首版不应默认采用高成本 LLM Reranking。

必须通过 Precision、Recall、MRR、nDCG 和延迟对比判断其收益。

## 10. 去重与多样性

### 去重

需要识别：

- 完全相同的记忆。
- 内容高度相似的记忆。
- 同一事实的不同版本。
- 同一事件的重复摘要。

### 多样性

避免最终 Context Bundle 全部来自同一主题。

可以考虑：

- 按 Entity 分组。
- 按 Cognitive Type 分组。
- 按 Content Category 分组。
- 按时间区间分组。
- 限制单一来源的最大占比。

多样性策略不能破坏强相关信息的优先级。

## 11. Context Assembly

Context Assembly 将检索结果组织为 Agent 可直接使用的上下文。

基本步骤：

1. 按相关性排序。
2. 删除重复信息。
3. 检查事实时间有效性。
4. 保留必要的限定条件。
5. 组合相关记忆。
6. 控制 Token Budget。
7. 附加来源信息。
8. 生成 Context Bundle。

### Context Bundle 示例

```json
{
  "request_id": "req_001",
  "items": [
    {
      "memory_id": "mem_001",
      "content": "项目 Desktop 版本初期采用 SQLite。",
      "cognitive_type": "semantic",
      "content_category": "project_fact",
      "confidence": 0.96,
      "importance": 0.88,
      "relevance_score": 0.93,
      "valid_from": null,
      "valid_until": null,
      "provenance": [
        {
          "source_id": "src_001",
          "source_type": "conversation"
        }
      ]
    }
  ],
  "meta": {
    "token_budget": 3000,
    "estimated_tokens": 120,
    "retrieval_routes": ["keyword", "vector"],
    "truncated": false
  }
}
```

## 12. Token Budget 管理

Context Bundle 必须服从调用方给定的 Token Budget。

建议策略：

1. 预留系统提示和任务指令空间。
2. 预留模型输出空间。
3. 为记忆上下文分配独立预算。
4. 优先保留高相关性、高置信度、高重要性内容。
5. 保留重要事实的限定条件。
6. 不允许截断导致事实含义发生变化。

Token 估算应尽量使用目标模型对应的 Tokenizer。

无法取得 Tokenizer 时，使用保守估算，并明确标注 estimated。

## 13. Retrieval Cache

缓存可以降低重复检索成本。

缓存 Key 至少考虑：

- Query Hash
- Scope
- Filter
- Temporal Condition
- Embedding Model Version
- Retrieval Configuration Version

以下情况需要失效或绕过缓存：

- 记忆被删除。
- 记忆被更新。
- Scope 权限变化。
- 记忆有效期发生变化。
- 检索策略版本发生变化。

## 14. 检索追踪

每次检索可以记录：

- Request ID
- Scope
- Query Hash
- 使用的检索路由
- 候选数量
- 最终选中数量
- 排序策略
- Token Budget
- Retrieval Latency
- 过滤原因

默认不要将完整私密查询写入普通运行日志。

## 15. 性能优化

建议优先级：

1. Scope 与生命周期过滤前置。
2. 合理控制每条检索路由的候选数量。
3. 并行执行独立检索路由。
4. 使用 RRF 等轻量融合方式。
5. 只对必要候选进行 Reranking。
6. 缓存安全且稳定的查询结果。
7. 在线检索与后台 Embedding 隔离。
8. 对 P50/P95 延迟持续监控。

## 16. 评测指标

- Precision@K
- Recall@K
- MRR
- nDCG
- Context Relevance
- Temporal Accuracy
- Multi-hop Accuracy
- Provenance Coverage
- Token Efficiency
- P50/P95 Latency

## 17. Stage 0 验证事项

1. SQLite FTS5 的中文检索效果。
2. 本地向量检索方案的性能。
3. Keyword 与 Vector 的融合效果。
4. RRF 与加权融合的比较。
5. 不同 Embedding Model 的质量和成本。
6. 是否需要 Cross-Encoder。
7. LLM Reranking 是否具有足够收益。
8. Context Bundle 的 Token 估算误差。
9. 不同 Scope 下的检索隔离。
10. 大规模记忆增长后的 P95 延迟。

## 18. 架构结论

Hippora 的 Retrieval 不应被简化为一次向量搜索。

它应是一个由 Scope 控制、多路召回、候选融合、排序、去重和上下文组装组成的完整认知检索过程。

最终目标不是返回最多的记忆，而是在有限上下文预算内提供最有用、最可靠、最可追溯的信息。