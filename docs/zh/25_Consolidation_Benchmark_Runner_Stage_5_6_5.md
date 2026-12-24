# Stage 5.6.5 — Consolidation Benchmark Runner 与 Experiment Registry

**状态：** 初版实现  
**范围：** 离线、可复现的评测运行编排；不调用真实 LLM，不访问 HipporaMem 数据库。

## 1. 目标

把 Dataset、Prediction、Experiment Metadata 和 Evaluation Report 组织成可重复执行的 Benchmark 工作流，并为每次运行生成可追溯的 Registry 记录。

## 2. Manifest

Manifest 使用 JSON：

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "model-a-prompt-v1",
      "dataset_path": "../datasets/consolidation-v1.jsonl",
      "predictions_path": "../predictions/model-a.jsonl",
      "model_provider": "openai-compatible",
      "model_version": "model-snapshot",
      "prompt_version": "prompt-v1",
      "schema_version": "decision-v1",
      "calibration_bins": 10
    },
    {
      "id": "model-b-prompt-v1",
      "dataset_path": "../datasets/consolidation-v1.jsonl",
      "predictions_path": "../predictions/model-b.jsonl",
      "model_provider": "openai-compatible",
      "model_version": "another-model-snapshot",
      "prompt_version": "prompt-v1",
      "schema_version": "decision-v1",
      "calibration_bins": 10
    }
  ]
}
```

- `version` 和唯一、文件名安全的 run `id` 必填。
- `predictions_path` 必填；`dataset_path` 可省略，省略时使用内置 v1 数据集。
- 相对输入路径相对于 Manifest 文件所在目录解析。
- `calibration_bins` 默认为 10。
- 每个 run 独立执行数据集校验、Prediction 校验和评测。

## 3. 运行 Benchmark

```bash
go run ./cmd/eval-consolidation \
  -manifest ./benchmarks/consolidation-v1.json \
  -out-dir ./artifacts/consolidation \
  -registry ./artifacts/experiments.jsonl
```

每个 run 生成：
- `<run-id>.json`：机器可读完整评测报告。
- `<run-id>.md`：人类可读 Markdown 报告。

输出文件使用临时文件写入后原子替换，避免留下半写入的报告。

## 4. Experiment Registry

Registry 是 append-only JSONL。每条记录包含：
- Run ID 与 UTC 记录时间。
- Dataset Version、Dataset Fingerprint。
- Dataset、Prediction、Report 的 SHA-256 内容摘要。
- JSON / Markdown 报告路径。
- Model Provider / Version、Prompt Version、Schema Version。
- Overall Metrics。

内容摘要用于追踪实验输入与产物是否变化；Dataset Fingerprint 用于判断评测案例集合是否一致。数据集 SHA-256 与规范化 Dataset Fingerprint 是不同概念：前者针对输入文件原始字节，后者针对解析后的案例集合。

## 5. 当前边界

- Runner 顺序执行，不做并发调度。
- Registry 为本地 JSONL 文件，不提供查询服务、锁协调或多进程并发写入保证。
- 当前不自动调用模型生成 Prediction；Prediction 必须由外部流程提供。
- 同一 run ID 再次执行会覆盖同名报告文件并追加新的 Registry 记录；建议每次实验使用唯一 ID。
- 若 Manifest 中后续 run 失败，之前已完成的报告和 Registry 记录会保留；Runner 不提供跨 run 全局事务回滚。
- 本阶段不做模型排名或显著性结论；需结合相同 Dataset Fingerprint 的报告比较和重复实验统计解释结果。

## 6. CI

CI 使用仓库内 synthetic predictions 执行 Manifest Runner，并检查 JSON 报告、Markdown 报告及 Registry 文件均成功生成。该 fixture 只验证执行链路，不代表真实模型质量。
