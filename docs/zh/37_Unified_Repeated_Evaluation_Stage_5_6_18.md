# Stage 5.6.18 — Unified Repeated Evaluation & Stability Gates

## 目标

将多次独立 Evaluation Run 的统计汇总从 Consolidation 专属能力提升为统一 Benchmark 能力。Retrieval 与 Consolidation 继续使用各自 Metric Adapter，但复用同一套重复运行协议、统计摘要和稳定性 Gate。

## 统计协议

- 至少需要两个不同的 Run ID。
- 所有 Run 必须属于相同 Domain。
- Dataset Kind、Dataset Version、Dataset Fingerprint 必须完全一致。
- Metric 名称集合、方向和每次 Run 的样本数必须一致。
- 每项指标计算 Mean、Sample Standard Deviation、Min、Max 和双侧 95% Student-t Confidence Interval。
- 同时计算 Coefficient of Variation（CV = sample stddev / abs(mean)）；Mean 为 0 时 CV 不定义并省略。
- Higher-is-better / Lower-is-better 方向保留在汇总结果中，不对不同指标做混合平均。

## Registry 与 Artifact 安全

eval-registry summarize 通过共享 Registry 精确解析 Run ID；每个 Report 在读取前都必须通过 SHA-256 校验。随后使用 Domain Adapter 转换 MetricSnapshot，再由通用 Benchmark 层验证相同的 Dataset Provenance 与 Metric Contract。任何缺失、重复或不匹配的 Run 都会导致整个汇总失败。

## CLI

```bash
go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids baseline-001,repeat-002,repeat-003

go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids baseline-001,repeat-002,repeat-003 \
  -gates ./repeated-quality-gates.json
```

Repeated Quality Gate JSON：

```json
{
  "mrr": {
    "min_mean": 0.8,
    "max_std_dev": 0.03,
    "max_coefficient_of_variation": 0.05
  },
  "confidence_ece": {
    "max_mean": 0.1
  }
}
```

支持字段：
- min_mean / max_mean：跨 Run 指标均值上下限。
- max_std_dev：跨 Run 样本标准差上限。
- max_coefficient_of_variation：跨 Run 相对波动上限；Mean 为 0 时 fail closed。

Gate 失败时 CLI 仍输出完整统计摘要和失败项，并以非零退出码结束。

## 与 Consolidation 既有重复评测的关系

Consolidation 原有的 SummarizeRepeatedReports 保持不变，它包含该领域自己的报告结构与参数约束。新能力面向统一 Registry 的跨 Run 统计协议，避免把 Consolidation 专属类型引入 internal/benchmark。

## 测试范围与边界

覆盖均值、样本标准差、Student-t 区间、CV、不同 Dataset Provenance 拒绝、重复 Run ID 拒绝、Metric Contract 不一致拒绝、Quality Gate 和 Registry 驱动的 CLI。CI 使用 synthetic fixture 验证完整流程；不代表真实用户数据或真实模型运行。