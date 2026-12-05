# Hippora — Memory Lifecycle and Evolution

**Document Version:** v1.0  
**Document Status:** Architecture Design Draft  
**Module:** Memory Lifecycle & Evolution

---

## 1. Document Objective

This document defines the complete lifecycle of a memory in Hippora, from candidate generation to final deletion, as well as how memories update and evolve as new evidence is continuously obtained.

Core objectives:

- Avoid erroneous memories persisting long-term.
- Avoid unbounded growth of duplicate memories.
- Correctly handle fact changes.
- Preserve history and sources.
- Support memory reinforcement and decay.
- Support expiration, archiving, and forgetting.
- Prevent deleted memories from being re-recalled or regenerated.

## 2. Lifecycle Design Principles

### 2.1 Memories Are Not Static Data

Memories need to be continuously updated with new information.

### 2.2 New Information Does Not Necessarily Overwrite Old Information

A new fact may:

- Supplement an old fact.
- Reinforce an old fact.
- Correct an old fact.
- Conflict with an old fact.
- Only describe the state of a different time period.

One cannot simply use "the latest content overwrites the old content."

### 2.3 Separation of Historical Records and Current Facts

The system needs to simultaneously understand:

- Facts that are currently valid.
- Facts that once held in the past.
- Facts that have been superseded.
- Candidate facts that have not yet been confirmed.

### 2.4 Deletion Must Be Final

Deletion is not merely adding a marker to the database.

It must affect:

- Retrieval.
- Vector indexes.
- Full-text indexes.
- Caches.
- Summaries.
- Consolidation.
- Background jobs.

## 3. Lifecycle States

The following states are recommended:

| State | Chinese Meaning | Description |
|---|---|---|
| candidate | Candidate | Not yet formally accepted |
| pending_review | Pending review | Ambiguity or conflict exists |
| active | Active | Currently participates in retrieval |
| superseded | Superseded | Replaced by a newer memory |
| archived | Archived | Does not participate in default retrieval |
| expired | Expired | Past its validity period |
| rejected | Rejected | The candidate is not accepted |
| deleted | Deleted | Not allowed to be retrieved again |

## 4. Lifecycle State Machine

```mermaid
stateDiagram-v2
    [*] --> candidate
    candidate --> active: Validation passed
    candidate --> pending_review: Ambiguity exists
    candidate --> rejected: Does not meet policy

    pending_review --> active: Review passed
    pending_review --> rejected: Review rejected

    active --> active: Reinforced or revised
    active --> superseded: Replaced by a newer memory
    active --> archived: Archived
    active --> expired: Validity period ended
    active --> deleted: Deleted

    superseded --> archived: Historical archive
    archived --> active: Restored and still valid
    expired --> archived: Archived
    archived --> deleted: Deleted
    rejected --> deleted: Cleanup
```

Notes:

- State transitions must go through the Lifecycle Policy.
- No arbitrary module is allowed to directly modify state.
- deleted should be treated as a terminal state and not be recoverable through ordinary flows.
- If the user provides the same information again, it should be handled as a new source event, and the deletion policy decides whether re-establishing the memory is allowed.

## 5. Memory Reinforcement

Reinforcement means new evidence further supports an existing memory.

For example:

The user explicitly expresses a preference for a certain way of working multiple times.

Reinforcement strategy may consider:

- Whether the new evidence is independent.
- Source trustworthiness.
- Whether it comes from the same repeated event.
- Whether it appears again at a different time.
- Whether contrary evidence exists.

Reinforcement may affect:

- Confidence
- Importance
- Evidence Count
- Last Reinforced At

But a fact cannot be considered more trustworthy merely because its access count has increased.

## 6. Memory Decay

Decay is used to lower the priority of certain memories in future retrieval.

Decay should not be directly equated with deletion.

Possible considerations:

- Temporal decay.
- Usage frequency.
- Fact stability.
- Content category.
- Project activity status.
- Source trustworthiness.

For example:

- One-off task context can decay relatively quickly.
- Long-term preferences should not decay quickly merely because they have not been accessed recently.
- Confirmed historical decisions should not be treated as never having happened simply because they are old.

It is recommended to distinguish:

**Fact confidence decay:** re-evaluation of the trustworthiness of a fact.

**Retrieval priority decay:** lowering the ranking of a memory in the current task.

The two must not be conflated.

## 7. Memory Expiration

A memory can have an explicit validity time.

For example:

- The current phase status of a project.
- Temporary task requirements.
- The schedule of a single event.
- Short-term plans.

After expiration:

- By default, it does not participate in current-fact retrieval.
- It can participate in historical queries.
- The original source is preserved.
- Historical versions should not be automatically deleted.

The system should distinguish:

- A fact expiring naturally.
- A memory being superseded by a new fact.
- The user explicitly requesting forgetting.

## 8. Memory Update

After new information enters the system, it must be determined whether an existing memory should be updated.

Suggested flow:

```mermaid
flowchart TD
    A[New candidate memory] --> B[Retrieve related existing memories]
    B --> C[Compare content and entities]
    C --> D{Relationship judgment}
    D -->|Duplicate| E[Merge or reinforce]
    D -->|Supplement| F[Create association or revise]
    D -->|Supersede| G[Create new version and mark old fact]
    D -->|Conflict| H[Conflict handling]
    D -->|Unrelated| I[Create new memory]
    H --> J{Can it be reliably judged}
    J -->|Yes| G
    J -->|No| K[Pending review]
```

### Update Strategy

| Relationship | Handling |
|---|---|
| Duplicate | Merge duplicate information |
| Reinforcement | Add evidence |
| Refines | Add qualifiers |
| Supersedes | New fact replaces old fact |
| Contradicts | Create a conflict record |
| Unrelated | Create independently |

## 9. Conflict Resolution

Conflict is an important problem for a memory system.

Common conflicts:

- User preferences change.
- A project's technical approach is modified.
- The Agent obtains inconsistent external information.
- Different sources describe the same fact differently.
- The same fact holds at different times.

### Conflict Judgment Factors

1. Source trustworthiness.
2. Degree of information clarity.
3. Temporal validity.
4. Whether the Scope is the same.
5. Whether they belong to the same entity and attribute.
6. Whether it is an explicit correction.
7. Whether multiple independent sources support it.

### Conflict Handling Strategies

**Automatic handling:**

Applicable to cases with high confidence, low risk, and clear temporal semantics.

**Pending review:**

Applicable to cases with inconsistent sources, conflicts over important facts, or an undeterminable validity time.

**Preserve parallel facts:**

Applicable to cases where different facts apply to different times, projects, or contexts.

The system should not delete reasonable historical facts merely to obtain a single answer.

## 10. Version Management

Preserve versions for meaningful memory changes.

Version change types:

- created
- refined
- corrected
- superseded
- consolidated
- restored

A version record must at least include:

- Content before and after the change.
- Reason for the change.
- Source evidence.
- Acting subject.
- Time.
- The strategy or model version used.

There is no need to create a new version for every access or ranking-score change.

## 11. Memory Consolidation

Consolidation transforms multiple related memories into higher-level knowledge.

For example:

Multiple project discussions can form:

- A project background summary.
- A set of confirmed decisions.
- Project constraints.
- The evolution of the technical approach.
- Lessons learned.

Consolidation results must preserve the source lineage.

Requirements:

1. Do not lose key qualifiers.
2. Do not turn speculation into fact.
3. Do not overwrite the real state of different time periods.
4. Do not forcibly merge mutually contradictory evidence.
5. Do not allow deleted memories to re-enter the consolidation results.
6. Support regenerating derived summaries.

## 12. Forgetting and Deletion

Hippora should support forgetting at different levels:

- Ignore: not used in current retrieval.
- Archive: retained but not retrieved by default.
- Expire: the fact's validity period has ended.
- Logical deletion: access is blocked immediately.
- Physical cleanup: data is cleared according to policy.

### Deletion Flow

```text
Deletion Request
      |
      v
Authorization Check
      |
      v
Mark as Deleted
      |
      v
Block Retrieval Immediately
      |
      v
Invalidate Cache
      |
      v
Cancel / Revalidate Related Jobs
      |
      v
Remove Derived Indexes
      |
      v
Apply Retention and Physical Cleanup Policy
      |
      v
Record Deletion Audit
```

### Deletion Invariants

After deletion:

- Must not be re-recalled through vector retrieval.
- Must not be re-recalled through the full-text index.
- Must not be returned from the cache.
- Must not be recreated by background jobs.
- Must not be regenerated by Consolidation.
- Must not be restored through old versions.
- Must not be resurrected due to index rebuilding.

If legal or audit policies require retaining deletion records, the necessary deletion audit metadata should be stored separately from the deleted content.

## 13. Lifecycle Policy Engine

It is recommended to separate the lifecycle policy into a Policy Engine.

Inputs:

- Memory
- Evidence
- Scope
- Current Time
- Lifecycle Configuration
- Conflict Information

Outputs:

- Proposed State
- Proposed Action
- Reason
- Confidence
- Requires Review

The Policy Engine should not delegate all judgments to the LLM.

Time computation, state validity, and permission verification must be controlled by the program.

## 14. Automation and Human Review Boundaries

Suitable for automation:

- Explicit expiration handling.
- High-confidence duplicate merging.
- Simple evidence reinforcement.
- Authorized deletion.
- Determinable index cleanup.

Suitable for human review:

- Conflicts over important facts.
- Major changes involving the user's long-term preferences.
- Low-confidence updates.
- Consolidation that may change the meaning of historical decisions.
- Supersession operations that require explaining complex context.

## 15. Evaluation Metrics

- Update Correctness
- Conflict Resolution Accuracy
- Temporal Consistency
- Version Integrity
- Reinforcement Accuracy
- Expiration Accuracy
- Deletion Correctness
- Memory Resurrection Rate
- Consolidation Lineage Coverage

## 16. Stage 0 / Later-Stage Validation

Stage 0:

- Implementability of the state machine and data model.
- Retrieval blocking after deletion.
- Idempotency and background job retries.
- Version table and transaction design.

Stage 2:

- Conflict judgment.
- Reinforcement and decay.
- Validity period handling.
- Update proposals.
- Human review.

Stage 3:

- Cross-session consolidation.
- Experience extraction.
- Knowledge abstraction.
- Source tracking of consolidation results.

## 17. Architecture Conclusion

The memory lifecycle is not an auxiliary feature of the storage layer, but a core capability of Hippora's Cognitive Core.

A mature memory system must understand how information is produced, when it is valid, how it is updated, how it is superseded, and when it should be forgotten.

The primary principle of lifecycle management is:

**Allow knowledge to evolve, but never sacrifice historical truthfulness, source traceability, and deletion reliability.**
