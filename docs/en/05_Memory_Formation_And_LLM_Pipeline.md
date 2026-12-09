# Hippora — Memory Formation & LLM Pipeline

**Version:** 1.0  
**Status:** Proposed Architecture  
**Scope:** Memory Formation, Candidate Resolution, and Asynchronous Processing

## 1. Objective

Memory Formation transforms selected agent experiences into structured, reusable memories.

The objective is not to store every conversation.

The objective is to identify information that is likely to be useful in future interactions and preserve it in a form that can be retrieved, updated, and governed.

The pipeline must balance:

- Memory quality
- Processing latency
- Model cost
- Reliability
- Privacy
- Provenance

## 2. High-Level Pipeline

```mermaid
flowchart TD
    A[Agent Event] --> B[Intake]
    B --> C[Normalization]
    C --> D[Scope and Policy Validation]
    D --> E[Rules Filtering]
    E --> F{Worth Processing?}

    F -- No --> G[Discard / Retain Event Metadata]
    F -- Yes --> H[LLM Candidate Extraction]

    H --> I[Structured Output Validation]
    I --> J{Valid?}

    J -- No --> K[Repair / Retry / Quarantine]
    J -- Yes --> L[Classification]

    L --> M[Candidate Resolution]
    M --> N{Existing Memory Relationship?}

    N --> O[Create New Memory]
    N --> P[Duplicate / Reinforcement]
    N --> Q[Conflict / Supersession]
    N --> R[Pending Review]

    O --> S[Canonical Storage]
    P --> S
    Q --> S
    R --> S

    S --> T[Background Embedding and Indexing]
```

## 3. Stage 1 — Event Intake

The input may originate from:

- Conversation messages
- Tool results
- Agent observations
- Task completion events
- Explicit user memory instructions
- External application events

The intake layer should create a normalized Event envelope.

Example:

```json
{
  "event_id": "evt_001",
  "event_type": "conversation_message",
  "scope": {
    "agent_id": "agent_001",
    "project_id": "project_001"
  },
  "source": {
    "type": "conversation",
    "ref": "local://session/123"
  },
  "occurred_at": "2026-12-05T10:00:00Z",
  "content": {
    "text": "..."
  }
}
```

The single-machine edition has one local user and one personal memory space; it does not resolve Owner or Tenant identities. Hippora validates that ScopeType, ProjectID, and AgentID form a valid combination. AgentID is provenance, not a default isolation condition for Personal memories.

## 4. Stage 2 — Normalization

Responsibilities:

- Normalize timestamps.
- Normalize source metadata.
- Identify speaker or actor.
- Normalize event types.
- Generate stable identifiers.
- Calculate payload hash.
- Apply idempotency checks.
- Validate input size and structure.

Normalization should be deterministic.

## 5. Stage 3 — Rules Filtering

Not every event should be sent to an LLM.

Rules filtering reduces unnecessary processing.

Potential filtering rules:

- Empty or malformed content.
- Repeated boilerplate.
- Transient acknowledgements.
- Low-information conversational filler.
- Duplicate event identifiers.
- Content outside the configured memory policy.
- Events that contain no plausible future-useful information.

Potential positive signals:

- Explicit user preferences.
- Project decisions.
- Repeated constraints.
- Important facts.
- Task outcomes.
- Lessons learned.
- Reusable procedures.
- Long-term goals.
- Corrections to previously stored information.

Rules filtering should be conservative enough not to discard valuable but unusual information.

## 6. Stage 4 — Candidate Extraction

LLM extraction transforms unstructured input into structured candidate memories.

An extraction result may contain:

- Content
- Cognitive Type
- Content Category
- Subject
- Entities
- Relations
- Confidence
- Importance estimate
- Temporal information
- Source evidence pointer

Illustrative output:

```json
{
  "candidates": [
    {
      "content": "The project uses SQLite for its initial local edition.",
      "cognitive_type": "semantic",
      "content_category": "project_fact",
      "confidence": 0.96,
      "importance": 0.88,
      "valid_from": null,
      "valid_until": null,
      "evidence": {
        "source_ref": "local://session/123",
        "span": "The project uses SQLite..."
      }
    }
  ]
}
```

The exact schema should be versioned and validated.

## 7. Stage 5 — Classification and Validation

Validation includes:

### Structural Validation

- Required fields exist.
- Field types are correct.
- Enum values are supported.
- Confidence and importance are within valid ranges.
- Timestamps are valid.
- Evidence pointers are well-formed.

### Semantic Validation

- The content expresses a coherent claim.
- The memory is not merely conversational filler.
- Cognitive Type matches the function of the information.
- Content Category matches the subject.
- Temporal qualifiers are not lost.
- The candidate does not contain unsupported conclusions.

### Policy Validation

- Scope is valid.
- Retention policy allows the information.
- Sensitive content follows the configured policy.
- Source handling complies with the user's data-retention settings.

LLM output must never bypass deterministic validation.

## 8. Stage 6 — Duplicate and Conflict Resolution

Candidate resolution determines the relationship between new information and existing memories.

Possible outcomes:

| Outcome | Meaning |
|---|---|
| New | No sufficiently similar memory exists |
| Duplicate | Same information already exists |
| Reinforcement | New independent evidence supports an existing memory |
| Refinement | New information adds detail |
| Supersession | New information replaces an older fact |
| Conflict | New information contradicts existing information |
| Unrelated | Related topic but separate fact |
| Pending Review | Evidence is insufficient for safe automatic resolution |

### Resolution Strategy

Use a cascade:

1. Exact identifier or idempotency check.
2. Normalized content/hash comparison.
3. Entity and attribute matching.
4. Embedding similarity.
5. LLM semantic comparison for ambiguous cases.

Do not invoke an LLM for every candidate comparison.

### Conflict Policy

Do not apply a universal “latest statement wins” rule.

Consider:

- Source reliability
- Explicitness
- Factual time
- Scope
- Confidence
- Whether the new information is a correction
- Whether the two claims describe different periods

Ambiguous conflicts should be preserved and marked for review.

## 9. Stage 7 — Persistence

Canonical writes should be transactional.

A successful memory creation should persist:

- Memory record
- Initial memory version
- Source reference
- Relevant relations
- Processing metadata
- Background job or outbox event

Embedding generation and search-index updates can run asynchronously.

A failure in embedding generation must not invalidate an already committed canonical memory.

## 10. Stage 8 — Background Processing

Background jobs may include:

- Embedding generation
- Full-text index updates
- Entity linking
- Relation creation
- Semantic duplicate analysis
- Conflict analysis
- Consolidation
- Expiration
- Cleanup

Every job should support:

- Idempotency
- Retry
- Timeout
- Failure state
- Observability
- Scope revalidation

## 11. LLM Responsibilities

LLMs may participate in:

1. Candidate extraction.
2. Cognitive Type classification.
3. Content Category classification.
4. Entity and relation extraction.
5. Semantic duplicate comparison.
6. Complex conflict interpretation.
7. Memory consolidation.
8. Experience summarization.
9. Lesson extraction.
10. Procedure abstraction.

Not every capability must use an LLM in every execution.

## 12. Deterministic Responsibilities

The following must remain under programmatic control:

- Authentication
- Authorization
- Scope enforcement
- Idempotency
- Schema validation
- Status transitions
- Temporal validity checks
- Deletion enforcement
- Token budget enforcement
- Transaction boundaries
- Job scheduling
- Retry policy
- Audit recording

## 13. LLM Cost and Latency Optimization

### 13.1 Rules-First Processing

Filter obvious low-value content before model calls.

### 13.2 Call Consolidation

Where quality remains acceptable, combine extraction and classification into one structured call.

Avoid unnecessary multi-call pipelines.

### 13.3 Model Cascade

Use a cheaper model for routine extraction.

Escalate to a stronger model only when:

- Confidence is low.
- The candidate is ambiguous.
- A conflict requires semantic interpretation.
- The operation has high consequence.

### 13.4 Batch Processing

Batch independent events when latency requirements allow.

### 13.5 Asynchronous Processing

Do not block an agent's online retrieval request while unrelated extraction or consolidation jobs are running.

### 13.6 Caching

Cache only when cache keys account for relevant inputs, including:

- Source content hash
- Model identifier
- Prompt version
- Schema version
- Relevant policy version

### 13.7 Failure Controls

Use:

- Timeouts
- Bounded retries
- Exponential backoff
- Circuit breakers
- Dead-letter states
- Provider fallback where policy allows

## 14. Model Adapter

The Model Adapter should expose provider capabilities rather than assume all providers are identical.

Potential capabilities:

- Structured output
- JSON mode
- Embedding generation
- Batch processing
- Context window
- Token usage
- Streaming
- Rate limits
- Tool support

Model selection and routing should be handled through a separate policy layer.

The initial implementation should support user-configured model providers rather than attempting to build a complex model marketplace.

## 15. Prompt and Schema Governance

Every processing run should record:

- Provider
- Model
- Prompt version
- Schema version
- Source reference
- Processing time
- Token usage
- Cost estimate
- Validation result
- Error information

Prompts and schemas should be version-controlled and evaluated against a fixed dataset.

## 16. Failure Handling

| Failure | Handling |
|---|---|
| Invalid model output | Bounded repair attempt, then quarantine |
| Provider timeout | Retry with backoff |
| Duplicate event | Idempotent no-op |
| Duplicate candidate | Merge or reinforce according to policy |
| Ambiguous conflict | Pending review |
| Embedding failure | Keep canonical memory; retry indexing |
| Worker crash | Reclaim expired job lease |
| Scope mismatch | Reject processing |
| Deleted memory encountered | Exclude and prevent reactivation |

## 17. Observability

Track:

- Events received
- Events filtered
- Candidates extracted
- Candidates accepted
- Candidates rejected
- Duplicate rate
- Conflict rate
- Extraction latency
- Validation failure rate
- Model tokens and cost
- Job retry count
- Indexing delay
- End-to-end formation latency

Avoid storing raw private content in operational logs by default.

## 18. Stage 0 Validation

Stage 0 must answer:

1. Which models provide acceptable extraction quality?
2. Can extraction and classification be combined?
3. How effective is rules-first filtering?
4. How accurate is the deduplication cascade?
5. When does LLM comparison materially improve results?
6. What are the cost and latency differences between models?
7. Which operations should run synchronously?
8. Which operations should be background jobs?
9. How should failed jobs be retried?
10. How can provenance be preserved without copying raw conversations?

## 19. Design Principle

The central design principle is:

**Use deterministic systems to guarantee correctness; use LLMs to provide semantic understanding.**

Hippora should not become a chain of unnecessary LLM calls.

Its processing pipeline should be measurable, policy-driven, asynchronous where appropriate, and designed around the quality of the resulting memories.