# Stage 5.6.20 — Unified Evaluation Release Decision Engine

## 目标

将 Baseline Governance、Regression Comparison、Repeated Evaluation 和 Quality Gates 汇总为统一的 Release Decision。决策结果只有三种：

- `APPROVED`：证据充分，所有启用的 Gate 均通过。
- `REJECTED`：发现回归或明确违反质量门槛。
- `INCONCLUSIVE`：证据不足，不能安全地批准或拒绝。

缺失或不足的评测证据不会被默认视为通过。

## 决策流程

1. 验证指定的 immutable Baseline 及其源 Run / Report Artifact。
2. 使用同一 Baseline 比较每一个候选 Run，检查 Dataset Provenance 和 Artifact Digest。
3. 使用 Profile 检查 Required Metrics、Comparison Gates 和 Repeated Gates。
4. 对候选 Runs 计算重复评测统计量和 95% Student-t 置信区间。
5. 检查 Domain、Dataset Kind、Version、Fingerprint 在所有比较和重复评测证据中完全一致。
6. 应用 Release Policy，输出结构化决策和原因。

## Release Policy

Profile 可以声明：

- `min_repeated_runs`：最少独立运行次数，至少为 2。
- `min_samples_per_run`：每个指标每次运行的最少样本数。
- `reject_on_regression`：是否将任意候选 Run 的指标回归视为拒绝。
- `confidence_gates`：对 95% 置信区间执行方向感知的门槛。

置信区间规则：

- Higher-is-better：只有 CI95 Lower Bound 达到 Min 才能通过；区间完全低于 Min 则拒绝，跨越 Min 则 Inconclusive。
- Lower-is-better：只有 CI95 Upper Bound 不超过 Max 才能通过；区间完全高于 Max 则拒绝，跨越 Max 则 Inconclusive。

样本量不足、重复次数不足、置信区间跨越阈值、或置信指标缺失，均会产生 Inconclusive。明确回归或 Quality Gate 失败产生 Rejected。

## CLI

```bash
go run ./cmd/eval-registry \\
  -command release \\
  -registry ./artifacts/memory-evaluation.jsonl \\
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \\
  -baseline-ref retrieval-synthetic-v1-2026-12 \\
  -run-ids retrieval-run-002,retrieval-run-003,retrieval-run-004 \\
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

命令返回 JSON，包含 `status`、`reasons`、`comparisons`、`repeated_runs` 和 `confidence_assessments`。`REJECTED` 和 `INCONCLUSIVE` 都会以非零退出码结束，防止 CI 将不确定结果当作成功。决策引擎不自动提升 Baseline，也不修改 Registry。

## CI 与测试边界

CI 使用 synthetic consolidation fixtures 验证完整的 Baseline → Comparison → Repeated Evaluation → Release Decision 路径。单元测试覆盖三种决策、回归拒绝、样本量不足、置信区间跨阈值，以及 Higher-is-better / Lower-is-better 的方向处理。

这些结果只证明合成数据路径和工程逻辑可运行，不代表真实用户记忆、真实模型或生产数据的质量结论。
