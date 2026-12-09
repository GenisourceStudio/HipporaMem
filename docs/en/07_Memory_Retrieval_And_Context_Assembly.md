# Hippora — Memory Retrieval and Context Assembly

**Document Version:** v1.0  
**Document Status:** Architecture Design Draft  
**Module:** Memory Retrieval & Context Assembly

---

## 1. Document Objective

This document defines how Hippora finds relevant information from long-term memory based on the Agent's current task and organizes it into context suitable for model use.

The retrieval system needs to solve not merely "finding similar text," but:

- Finding the correct information.
- Finding information that is currently valid.
- Finding information that belongs to the current user and project.
- Avoiding returning duplicate or outdated information.
- Preserving sources and evidence.
- Organizing the most valuable context within a limited Token budget.

## 2. Design Goals

1. Support multi-route retrieval.
2. Support exact queries and semantic queries.
3. Support temporal validity filtering.
4. Support Scope and permission filtering.
5. Support candidate fusion and reranking.
6. Support deduplication and diversity control.
7. Support Token Budget.
8. Output a structured Context Bundle.
9. Support retrieval process tracing and quality evaluation.

## 3. Overall Retrieval Flow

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

Suggested request structure:

```json
{
  "request_id": "req_001",
  "query": "What is the database architecture of the current project?",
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

Notes:

- Scope in the request describes the current retrieval context; it is not an authentication credential.
- as_of indicates the desired point in time for the queried fact.
- include_archived defaults to false.
- top_k is a limit on candidate count, not equivalent to the final context count.

## 5. Scope Visibility Filtering

Scope filtering must take effect during retrieval and use consistent rules across all retrieval routes.

Main fields:

- scope_type: personal / project / agent_private
- agent_id: the requesting Agent; used to identify Agent-private visibility only
- project_id: the active Project context

Filtering rules:

1. Personal / Global memories are visible to all agents connected to the same Hippora instance and are not filtered by AgentID.
2. Project memories are visible only when project_id matches the request context.
3. Agent-private memories are visible only when agent_id matches the request context.
4. Keyword, exact-ID, vector, and entity retrieval apply the same visibility filters.
5. Scope is validated again after multi-route candidate fusion.
6. Cache keys include the applicable Scope context to prevent project or agent-private results from being reused across scopes.

Filtering cannot happen only at the final result stage, because that would allow invisible data to enter intermediate processing.

## 6. Multi-Route Retrieval

### 6.1 Exact Lookup

Applicable scenarios:

- Querying by Memory ID.
- Querying by entity ID.
- Querying a specific project decision.
- Querying a specific version.
- Querying explicitly identified records.

Characteristics:

- Fast.
- Deterministic results.
- Does not require an LLM.

### 6.2 Keyword / Full-text Retrieval

Applicable scenarios:

- Querying explicit names and terms.
- Finding entities such as projects, products, and tools.
- Querying specific phrases.
- Users using raw vocabulary close to the memory content.

It is recommended to use a full-text index.

Chinese search must focus on evaluating tokenization, synonyms, and morphological variation.

### 6.3 Vector Retrieval

Applicable scenarios:

- Users expressing the same question in a different way.
- Cases requiring semantic similarity matching.
- Queries that do not directly reuse keywords from the memory.

Vector retrieval depends on the Embedding Model.

Must ensure:

- Query vectors and memory vectors use compatible models.
- Vectors from different model versions are not mixed and compared.
- The retrieval process enforces Scope constraints.
- Deletions and updates can synchronously affect index visibility.

### 6.4 Entity Retrieval

Applicable scenarios:

- Retrieving around a specific person, project, product, or tool.
- Querying the decisions, events, and experience associated with an entity.

Depends on entity recognition and memory-entity association.

This capability can be enhanced progressively in later stages.

### 6.5 Temporal Retrieval

Applicable scenarios:

- Querying the project state at a certain point in time.
- Querying historical decisions.
- Querying when a fact became valid or invalid.
- Comparing memories across different time periods.

Temporal retrieval cannot simply use created_at.

It must prioritize valid_from and valid_until.

## 7. Query Understanding

Query Understanding is responsible for parsing retrieval intent.

It may include:

- Keyword recognition.
- Entity recognition.
- Temporal condition recognition.
- Task type recognition.
- Retrieval route selection.
- Query rewriting.

The first version should prioritize a rules-based and lightweight parsing approach.

It should not force an LLM call for every Retrieval Request.

Consider an LLM only in the following cases:

- The query semantics are highly ambiguous.
- Complex implicit conditions need to be recognized.
- Multi-hop relationship retrieval.
- Query Rewrite has been confirmed by evaluation to improve quality.

## 8. Candidate Fusion

Different retrieval routes produce different candidate sets.

The candidate results need to be merged.

Optional methods:

- Weighted Score Fusion
- Reciprocal Rank Fusion (RRF)
- Route-specific Ranking

The first version may prioritize validating RRF.

RRF's advantage is that it can fuse the ranking results of different routes without requiring the scores of each route to be on the same numeric scale.

Points to note:

- The same Memory may be recalled repeatedly by multiple routes.
- Different versions of the same Memory cannot unconditionally enter the final context at the same time.
- Results from different Scopes must not be merged.
- Deleted, invalidated, or inaccessible results must be excluded.

## 9. Ranking and Reranking

After candidate fusion, the final relevance must be computed.

The following factors may be considered:

| Factor | Description |
|---|---|
| Semantic Similarity | Semantic similarity |
| Keyword Match | Keyword match |
| Importance | Memory importance |
| Confidence | Memory confidence |
| Recency | Degree of recency |
| Temporal Validity | Whether currently valid |
| Entity Match | Degree of entity match |
| Relation Relevance | Relevance of relations |
| Source Reliability | Source trustworthiness |

These factors should not simply be summed directly and used as the final score.

It is recommended to determine features and weights through the evaluation dataset.

### Reranking Strategy

Possible approaches:

1. Rules-based ranking.
2. Lightweight Cross-Encoder.
3. LLM Reranking.

The first version should not default to high-cost LLM Reranking.

Its benefit must be judged by Precision, Recall, MRR, nDCG, and latency comparison.

## 10. Deduplication and Diversity

### Deduplication

Need to identify:

- Exactly identical memories.
- Memories with highly similar content.
- Different versions of the same fact.
- Duplicate summaries of the same event.

### Diversity

Avoid the final Context Bundle being entirely from the same topic.

Possible considerations:

- Group by Entity.
- Group by Cognitive Type.
- Group by Content Category.
- Group by time interval.
- Limit the maximum proportion from a single source.

Diversity strategies must not undermine the priority of strongly relevant information.

## 11. Context Assembly

Context Assembly organizes the retrieval results into context that the Agent can use directly.

Basic steps:

1. Sort by relevance.
2. Remove duplicate information.
3. Check fact temporal validity.
4. Preserve necessary qualifiers.
5. Combine related memories.
6. Control the Token Budget.
7. Attach source information.
8. Generate the Context Bundle.

### Context Bundle Example

```json
{
  "request_id": "req_001",
  "items": [
    {
      "memory_id": "mem_001",
      "content": "The Desktop version of the project initially uses SQLite.",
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

## 12. Token Budget Management

The Context Bundle must comply with the Token Budget given by the caller.

Suggested strategy:

1. Reserve space for the system prompt and task instructions.
2. Reserve space for model output.
3. Allocate an independent budget for memory context.
4. Prioritize retaining content with high relevance, high confidence, and high importance.
5. Preserve the qualifiers of important facts.
6. Do not allow truncation to change the meaning of a fact.

Token estimation should use the Tokenizer corresponding to the target model as much as possible.

When the Tokenizer is unavailable, use a conservative estimate and clearly mark it as estimated.

## 13. Retrieval Cache

Caching can reduce the cost of repeated retrieval.

The cache key should at least consider:

- Query Hash
- Scope
- Filter
- Temporal Condition
- Embedding Model Version
- Retrieval Configuration Version

The following cases require invalidation or cache bypass:

- A memory is deleted.
- A memory is updated.
- Scope permissions change.
- A memory's validity period changes.
- The retrieval strategy version changes.

## 14. Retrieval Tracing

Each retrieval may record:

- Request ID
- Scope
- Query Hash
- Retrieval routes used
- Candidate count
- Final selected count
- Ranking strategy
- Token Budget
- Retrieval Latency
- Filtering reasons

By default, do not write the full private query into ordinary runtime logs.

## 15. Performance Optimization

Suggested priorities:

1. Push Scope and lifecycle filtering forward.
2. Reasonably control the candidate count of each retrieval route.
3. Execute independent retrieval routes in parallel.
4. Use lightweight fusion methods such as RRF.
5. Rerank only the necessary candidates.
6. Cache safe and stable query results.
7. Isolate online retrieval from background Embedding.
8. Continuously monitor P50/P95 latency.

## 16. Evaluation Metrics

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

## 17. Stage 0 Validation Items

1. Chinese search effectiveness of SQLite FTS5.
2. Performance of the local vector retrieval approach.
3. Fusion effectiveness of Keyword and Vector.
4. Comparison of RRF and weighted fusion.
5. Quality and cost of different Embedding Models.
6. Whether a Cross-Encoder is needed.
7. Whether LLM Reranking has sufficient benefit.
8. Token estimation error of the Context Bundle.
9. Retrieval isolation under different Scopes.
10. P95 latency after large-scale memory growth.

## 18. Architecture Conclusion

Hippora's Retrieval should not be reduced to a single vector search.

It should be a complete cognitive retrieval process composed of Scope control, multi-route recall, candidate fusion, ranking, deduplication, and context assembly.

The ultimate goal is not to return the most memories, but to provide the most useful, most reliable, and most traceable information within a limited context budget.
