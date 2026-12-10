# Stage 5.6.22 — Evaluation Reproduction Engine

## 目标

从 Release Decision Ledger 中读取一条历史决策，先验证 Artifact 与所有源证据，再从原始 Baseline、Candidate Run Reports 和 Evaluation Profile 重新执行现有的 Compare、Repeated Evaluation 与 Release Decision 流程，最后比较原始与重放结果。

本阶段不复制比较、统计或决策算法；重放继续调用现有实现：
- `compareRegisteredRuns`
- `summarizeRegisteredRuns`
- `releaseRegisteredRuns`
- `CompareSnapshots`、`SummarizeSnapshots`、`DecideRelease`

## CLI

```bash
go run ./cmd/eval-registry \
  -command reproduce-release \
  -registry artifacts/memory-evaluation.jsonl \
  -baseline-registry artifacts/memory-evaluation-baselines.jsonl \
  -decision-ledger artifacts/release-decisions.jsonl \
  -decision-id <decision-id>
```

默认报告路径：`artifacts/reproductions/<decision-id>.json`。可通过 `-reproduction-report` 指定路径。报告使用独占创建，拒绝覆盖已有文件。

## 状态

| Status | 含义 |
| --- | --- |
| `IDENTICAL` | 完整重放成功，原始与重放 Release Artifact 的决策和捕获证据完全一致。 |
| `DIFFERENT` | 输入证据可用且重放成功，但决策或捕获证据不同。 |
| `NOT_REPRODUCIBLE` | Artifact、Profile、Baseline 或 Run Report 缺失、哈希不匹配、无法读取或无法重放。 |

`IDENTICAL` 返回退出码 0；其他状态返回非零。所有状态均会尝试写出不可覆盖的报告。

## 完整性与边界

1. 通过 Ledger 定位 Artifact，并验证 Artifact SHA-256、Schema、Decision ID。
2. 验证 Baseline Report、Evaluation Profile 和每个 Candidate Run Report 的 SHA-256。
3. 重新加载 Baseline Registry 与 Run Registry，重新验证 provenance。
4. 使用原始 Repeated Summary 中的 Run ID 顺序重新运行比较、重复评测和 Release Decision。
5. 比较完整 Release Artifact，而不只是 APPROVED / REJECTED / INCONCLUSIVE 状态。

这是一种**离线决策重放**：它重新计算存储报告上的评测指标与门禁，不会重新调用原始 LLM、Agent、Embedding 模型或外部服务，也不能证明模型生成过程可重复。重放依赖原始 Registry、Profile 和 Report 文件仍可访问；请保持运行时工作目录和路径解析一致。

哈希校验可检测意外变化，但不是数字签名、可信时间戳或抵御拥有文件写权限的恶意管理员的防篡改系统。CI 使用 synthetic fixtures，只验证工程链路，不代表真实用户记忆或生产模型效果。

## Stage 5.6.23 — 重放诊断

Reproduction Report schema 升级为 `release-reproduction-report-v2`，新增：

- `differences`：字段级差异列表，包含 JSON Path、差异类型（`ADDED` / `REMOVED` / `CHANGED`）及原始值、重放值。
- `differences_truncated`：差异超过 100 项时置为 true，避免报告无限膨胀。
- 稳定的 `reason_code`：用于区分 Artifact 未找到/哈希错误/Schema 不支持、Baseline/Profile/Run 证据不可用或哈希错误、Registry 错误及重放执行失败。

差异比较基于 JSON 序列化后的 Release Artifact，并排除派生字段 `decision_id`。数组按原始顺序比较；JSON 对象键按字典序遍历，以保证输出稳定。差异值是评测证据字段，不应把报告当作脱敏后的公开材料。

常用错误码：
- `DECISION_NOT_FOUND`
- `ARTIFACT_HASH_MISMATCH`
- `ARTIFACT_SCHEMA_UNSUPPORTED`
- `BASELINE_EVIDENCE_UNAVAILABLE` / `BASELINE_HASH_MISMATCH`
- `PROFILE_EVIDENCE_UNAVAILABLE` / `PROFILE_HASH_MISMATCH`
- `RUN_EVIDENCE_UNAVAILABLE` / `RUN_HASH_MISMATCH`
- `REGISTRY_EVIDENCE_UNAVAILABLE`
- `REPLAY_EXECUTION_FAILED`

补充错误码：
- `ARTIFACT_UNAVAILABLE` / `ARTIFACT_INVALID`
- `PROFILE_SCHEMA_UNSUPPORTED`

`DECISION_NOT_FOUND` 仅用于 Ledger 中缺少目标 Release Decision；Baseline 或 Run Registry 中的引用缺失归入 `REGISTRY_EVIDENCE_UNAVAILABLE`，避免把不同证据层级混为一谈。
