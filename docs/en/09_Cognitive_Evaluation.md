# Hippora — Cognitive Evaluation Framework

**Document Version:** v1.0  
**Document Status:** Evaluation Framework Draft  
**Module:** Cognitive Evaluation

---

## 1. Document Objective

This document defines Hippora's evaluation objectives, evaluation dimensions, metric system, test datasets, experiment workflow, and staged quality gates.

Hippora's quality cannot be judged solely by "whether memories can be saved successfully."

The following must be answered:

- Does it remember the truly important information?
- Does it filter out information not worth saving?
- Can it identify duplicates and conflicts?
- Can it find the correct historical memory?
- Can it understand temporal changes of facts?
- Can it correctly handle updates and deletions?
- Can it accomplish these operations at an acceptable cost and latency?

## 2. Evaluation Principles

### 2.1 End-to-End Evaluation

One cannot evaluate only the Extraction or Retrieval module in isolation.

Ultimately, the complete flow must be evaluated:

```text
Experience
    |
    v
Formation
    |
    v
Memory Management
    |
    v
Lifecycle
    |
    v
Retrieval
    |
    v
Context Assembly
    |
    v
Agent Answer
```

### 2.2 Combining Component-Level and System-Level Evaluation

Component-level evaluation is used to locate problems.

System-level evaluation is used to verify the actual value of Hippora.

### 2.3 Dataset Versioning

Each evaluation should record:

- Dataset version.
- Model version.
- Prompt version.
- Schema version.
- Retrieval configuration.
- Test time.
- Metric results.

### 2.4 Evaluating Quality, Cost, and Latency Together

One cannot infinitely increase model calls merely to improve Recall.

## 3. Evaluation Dimensions

| Dimension | Core Question |
|---|---|
| Memory Extraction | Is important information extracted |
| Memory Classification | Is classification correct |
| Deduplication | Are duplicate memories identified |
| Conflict Resolution | Are conflicts correctly identified |
| Memory Retrieval | Is the correct memory found |
| Temporal Reasoning | Are temporal changes understood |
| Multi-hop Retrieval | Can information be associated across multiple memories |
| Memory Update | Is the update correct |
| Consolidation | Can reliable consolidated knowledge be formed |
| Forgetting | Can forgetting be performed correctly |
| Provenance | Are sources preserved |
| Scope Isolation | Is unauthorized access prevented |
| Efficiency | Are cost and latency acceptable |

## 4. Memory Formation Evaluation

### 4.1 Extraction Precision

Of the extracted candidate memories, how many are truly valid information.

\[
Precision = \frac{TP}{TP+FP}
\]

### 4.2 Extraction Recall

Of all the information that should be extracted, how much was successfully extracted.

\[
Recall = \frac{TP}{TP+FN}
\]

### 4.3 Extraction F1

\[
F1 = 2 \times \frac{Precision \times Recall}{Precision+Recall}
\]

### 4.4 Classification Accuracy

Evaluate:

- Cognitive Type classification.
- Content Category classification.

The two dimensions should be measured separately.

They must not be merged into a single overall accuracy that hides specific problems.

### 4.5 Evidence Coverage

Evaluate whether each memory has traceable source evidence.

## 5. Deduplication Evaluation

Evaluate:

- Whether exact duplicates are correctly identified.
- Whether semantic duplicates are correctly identified.
- Whether facts from different times are mistakenly merged.
- Whether memories from different Scopes are incorrectly merged.

Core metrics:

- Duplicate Precision
- Duplicate Recall
- False Merge Rate
- False Split Rate

False Merge Rate is especially important.

Erroneous merging can cause different facts and different temporal states to be conflated.

## 6. Conflict Resolution Evaluation

Test scenarios:

- A new fact overwrites an old fact.
- A new fact supplements an old fact.
- The same fact has different sources.
- The same fact holds at different times.
- Two memories genuinely contradict each other.
- The user explicitly corrects past information.

Metrics:

- Conflict Detection Precision
- Conflict Detection Recall
- Resolution Accuracy
- Incorrect Supersession Rate
- Pending Review Accuracy

## 7. Retrieval Evaluation

Core metrics:

### Precision@K

The proportion of relevant results among the top K results.

### Recall@K

The proportion of all relevant memories recalled by the top K results.

### MRR

Measures the position at which the first correct result appears.

### nDCG

Measures the degree of agreement between result ranking and relevance levels.

Additionally required:

- Context Relevance
- Temporal Retrieval Accuracy
- Entity Retrieval Accuracy
- Multi-hop Accuracy
- Provenance Coverage

## 8. Lifecycle Evaluation

Evaluate:

- Whether memory reinforcement is reasonable.
- Whether decay affected the wrong objects.
- Whether the validity period is enforced correctly.
- Whether supersession relationships are correct.
- Whether versions are complete.
- Whether deletion is thorough.
- Whether deleted memories reappear.

Key metrics:

**Deletion Correctness**

After a deletion request, whether the relevant memory can no longer be returned through any retrieval path.

**Memory Resurrection Rate**

The proportion of deleted memories that reappear after background processing, index rebuilding, or consolidation.

The target should be zero.

## 9. Temporal Evaluation

Temporal reasoning is an important capability of a memory system.

Test types:

- Fact validity time.
- Record time.
- Historical state queries.
- Current state queries.
- Fact supersession.
- Multi-time-period comparison.

For example:

- The user used approach A in January.
- The user switched to approach B in March.
- The user asks which approach was used in February.

The correct answer should be approach A, not simply returning the latest approach B.

## 10. Multi-hop Evaluation

Test whether the system can establish associations across multiple memories.

For example:

- Memory A: Project X uses technical approach Y.
- Memory B: Technical approach Y depends on component Z.
- Memory C: Component Z has limitation W.

Query:

What are the limitations of project X's technical approach?

The system needs to form the correct association through A, B, and C.

The first version may test basic associations first, without requiring support for complex multi-hop reasoning.

## 11. Scope Isolation Evaluation

This is a key evaluation for security and correctness.

Tests:

- Personal / Global memories must be shared across agents.
- Agent-private memories must not be retrieved by other agents.
- Project memories must not leak across projects.
- The same agent must not retrieve memories from another project context.
- Scope filtering in vector retrieval.
- Scope isolation in caches.
- Scope re-validation in background jobs.

Objective: no unauthorized memory may enter the returned results.

## 12. Efficiency Evaluation

### Latency

- Extraction P50/P95
- Retrieval P50/P95
- Context Assembly P50/P95
- End-to-end Latency

### Cost

- Cost per Event
- Cost per Candidate
- Cost per Memory
- Cost per Retrieval
- Cost per Consolidation Job

### Resources

- CPU usage.
- Memory footprint.
- SQLite file growth.
- Vector index growth.
- Background job backlog.
- Index update latency.

## 13. Public Evaluation Resources

The following projects may serve as external references, which does not mean Hippora has selected any of them as its sole benchmark.

| Project | Main Reference Direction |
|---|---|
| LoCoMo | Long-term conversational memory and multi-turn QA |
| LongMemEval | Long-term memory retrieval and reasoning |
| MemoryAgentBench | Memory-related capability evaluation |
| MemBench | Memory system capability comparison |
| BEAM | Agent Memory evaluation direction |
| MemoryArena | Memory capability evaluation direction |

When using external datasets, the following must be checked:

- Dataset license.
- Task definitions.
- Evaluation metrics.
- Data format.
- Whether it suits Hippora's domain model.
- Whether baseline results can be reproduced.

## 14. Hippora's Own Evaluation Sets

Public datasets cannot cover all of Hippora's lifecycle and security requirements.

Therefore, it is necessary to build an in-house test set.

Recommended division:

### Dataset A — Formation

Tests information extraction, classification, and evidence preservation.

### Dataset B — Deduplication

Tests duplicate identification and erroneous merging.

### Dataset C — Conflict

Tests conflict identification, temporal change, and updates.

### Dataset D — Retrieval

Tests keyword, semantic, and hybrid retrieval.

### Dataset E — Temporal

Tests historical facts and current facts.

### Dataset F — Multi-hop

Tests cross-memory association.

### Dataset G — Lifecycle

Tests expiration, archiving, supersession, and deletion.

### Dataset H — Security

Tests Scope isolation and unauthorized access.

### Dataset I — Consolidation

Tests summarization, experience extraction, and knowledge abstraction.

GameMemBench, discussed previously, may serve as a source of inspiration for some test dimensions, but it leans toward game-memory scenarios and should not be used directly as Hippora's formal evaluation suite.

## 15. Evaluation Experiment Management

Each experiment should save:

- Experiment ID
- Dataset Version
- Model Provider
- Model Version
- Prompt Version
- Embedding Model
- Retrieval Configuration
- Database Adapter
- Metrics
- Cost
- Latency
- Error Cases

It is recommended to support comparison between different configurations:

- Model A versus Model B.
- Different Prompt versions.
- Different Embedding Models.
- Different RRF parameters.
- Different Top-K.
- Different Reranking strategies.

## 16. Quality Gate Strategy

For now, one should not directly set unvalidated absolute numbers for all metrics.

It is recommended to determine them in three steps:

1. Establish a reproducible baseline.
2. Find a reasonable boundary between quality and cost through comparison of different approaches.
3. Freeze the validated metrics as version-release gates.

However, the following security requirements should not be treated as negotiable metrics:

- Unauthorized data leakage: target is zero.
- Deleted memories reappearing: target is zero.
- Scope bypass: target is zero.
- Derived memories without sources: must be explicitly marked according to policy.

## 17. Stage 0 Evaluation Tasks

Stage 0 must at least complete:

1. Establish the first version of a human-annotated dataset.
2. Establish an Extraction baseline.
3. Compare at least two model configurations.
4. Establish a Deduplication test set.
5. Compare Keyword, Vector, and Hybrid Retrieval.
6. Establish temporal retrieval tests.
7. Establish deletion and Scope isolation tests.
8. Record cost and latency.
9. Form a repeatably runnable Evaluation Harness.
10. Output the Stage 0 evaluation report.

## 18. Architecture Conclusion

Hippora must adopt Evaluation-driven Development.

Every core cognitive capability should have corresponding evaluation data and quality metrics.

One cannot judge whether a memory system is reliable based solely on model demonstration effects.

The true quality standard is: in reproducible tests, the system can consistently remember the correct information, find the correct information, update the correct information, and reliably forget the information that should not be retained.
