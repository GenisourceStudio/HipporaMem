# Stage 5.6.12 — Synthetic / Human-curated Benchmark 隔离

## 目标

在 Benchmark Manifest、Evaluation Report、Experiment Registry 与 Comparison 中端到端传递 Dataset Kind，防止 Synthetic Benchmark 与 Human-curated Gold Benchmark 的结果被无意混合比较。

## Dataset Kind

支持两种值：

- `synthetic`：合成数据、测试夹具或内置演示数据。
- `human_curated`：经过人工标注与裁决流程构建、可追溯来源的 Gold Dataset。

Gold Release 固定为 `human_curated`。该值是数据来源类别，不代表样本数量、质量等级或已获得外部认证。

## Manifest

使用内置合成数据时，Runner 自动记录 `synthetic`：

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "synthetic-baseline",
      "predictions_path": "./predictions.jsonl"
    }
  ]
}
```

使用外部 Dataset 时，必须显式声明 `dataset_kind`，不能依靠默认值猜测：

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "gold-baseline",
      "dataset_kind": "human_curated",
      "dataset_path": "./gold-dataset.jsonl",
      "predictions_path": "./gold-predictions.jsonl"
    }
  ]
}
```

外部 Dataset 未声明合法类型时，Manifest 校验失败。内置 Fixture 不能声明为 `human_curated`。

## Report 与 Registry

每份 JSON / Markdown Report 和 Repeated-run Summary 均展示 `dataset_kind`。Repeated-run Summary 也拒绝混合类型的报告。Experiment Registry 将其作为独立字段写入 append-only JSONL，并在加载时验证类型。

读取 Registry Report 时，同时核对 Report 与 Registry 中的 Dataset Kind、Version、Fingerprint。任一不一致均视为元数据完整性错误。

## Comparison 隔离规则

`CompareReports` 和 `CompareRegisteredRuns` 只允许相同 Dataset Kind 之间比较：

- synthetic ↔ synthetic：允许，仍需 Dataset Version、Fingerprint、样本数和 Calibration Bins 一致。
- human_curated ↔ human_curated：允许，仍需相同数据集身份与评估配置。
- synthetic ↔ human_curated：拒绝，不计算指标差异。

该规则不替代 Fingerprint 校验；同一 Kind 下不同 Dataset 仍不可直接比较。

## 单次 CLI 评测

内置数据集自动归类为 synthetic。指定外部 `-dataset` 时，必须同时提供：

```bash
-dataset-kind synthetic
```

或：

```bash
-dataset-kind human_curated
```

## 测试边界

测试覆盖缺失 Dataset Kind、Human-curated provenance 传递、Registry 持久化、缺失/非法类型拒绝，以及跨类型 Comparison 拒绝。CI 使用 synthetic fixture，不代表真实人工标注数据已经建立。
