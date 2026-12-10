# Stage 5.6.17 — Unified Evaluation Comparison Engine

## 目标

在统一 Registry 上提供跨 Run 的同领域比较、指标方向感知的 Regression Detection，以及可配置 Quality Gate。统一的是实验管理和比较协议，不是不同领域的指标语义。

## 架构

- `internal/benchmark`：定义领域无关的 `MetricSnapshot`、`MetricValue`、`CompareSnapshots` 和 `EvaluateMetricGates`。
- `internal/retrieval/evaluation`：Retrieval Metric Adapter。
- `internal/consolidation/evaluation`：Consolidation Metric Adapter。
- `cmd/eval-registry`：验证 Registry 中两个 Report 的 SHA-256，检查 Report provenance 与 Registry 一致，再调用对应 Adapter。

## 比较约束

- 仅允许相同 Domain。
- Dataset Kind、Dataset Version、Dataset Fingerprint 必须完全一致。
- Run ID 必须不同。
- Metric 名称集合、方向和样本数必须匹配。
- Higher-is-better 指标下降视为 Regression；Lower-is-better 指标上升视为 Regression。
- Relative Delta 在 baseline 为 0 时省略。
- 不允许 Retrieval MRR 与 Consolidation Action Accuracy 等跨领域比较。

## Metric Adapter

Retrieval 包含 MRR、Precision@K、Recall@K、NDCG@K、HitRate@K，均为越高越好。

Consolidation 包含 Action / Target / Survivor Accuracy（越高越好），Mutation False Positives / False Negatives、Brier Score、ECE（越低越好）。每个指标保留其真实样本数；无 Survivor 样本时不输出该指标。

## CLI

```bash
# 同领域比较
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-run-id baseline-001 \
  -candidate-run-id candidate-002

# 比较并执行该领域的 Quality Gate
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-run-id baseline-001 \
  -candidate-run-id candidate-002 \
  -gates ./quality-gates.json
```

Quality Gate JSON 使用指标名映射到 `min` / `max` 阈值，例如：

```json
{
  "mrr": { "min": 0.8 },
  "ndcg_at_10": { "min": 0.75 },
  "confidence_ece": { "max": 0.1 }
}
```

Gate 文件应按 Domain 独立维护。Gate 失败时 CLI 输出比较报告和失败项，并以非零退出码结束。未知指标、非法阈值和不完整 Metric Contract 均 fail closed。

## 测试与边界

覆盖指标方向、Regression、跨领域拒绝、数据集 provenance 不匹配、Quality Gate、两个 Domain Adapter，以及 Registry 驱动的端到端比较。CI 增加真实 Consolidation fixture 的统一 CLI smoke test。

此阶段不修改旧报告格式，不自动推断指标方向，不执行跨领域排名，也不将 Evaluation 数据写入 HipporaMem 记忆库。
