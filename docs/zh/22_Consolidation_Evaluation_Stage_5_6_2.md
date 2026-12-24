# Stage 5.6.2 — Consolidation 评测 CLI 与报告

**状态：** CLI / JSON / Markdown 报告首版  
**依赖：** Stage 5.6.1 离线评测数据与指标

## 1. 本阶段交付

- `cmd/eval-consolidation`：独立评测命令。
- JSONL 预测结果读取器。
- Overall 总体指标。
- 按 Expected Action 分组的指标。
- 按 Label 分组的指标。
- 错误案例清单。
- JSON 与 Markdown 报告输出。
- Model Provider、Model Version、Prompt Version、Schema Version 元数据。

## 2. 运行方式

使用内嵌的 v1 合成数据集：

```bash
go run ./cmd/eval-consolidation \
  -predictions internal/consolidation/evaluation/testdata/predictions_v1.example.jsonl
```

同时输出两种报告：

```bash
go run ./cmd/eval-consolidation \
  -predictions predictions.jsonl \
  -model-provider openai-compatible \
  -model-version model-snapshot \
  -prompt-version consolidation-prompt-v3 \
  -schema-version decision-v1 \
  -json artifacts/consolidation-report.json \
  -markdown artifacts/consolidation-report.md
```

指定自定义数据集：

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./predictions.jsonl \
  -markdown ./report.md
```

## 3. 预测文件格式

每行一条 Prediction JSON：

```json
{"case_id":"C001","action":"create","confidence":0.91}
{"case_id":"C004","action":"merge","target_ids":["memory-002","memory-003"],"survivor_id":"memory-002","confidence":0.84}
```

必须为数据集中的每个案例提供且仅提供一条预测。未知 ID、重复 ID、缺失预测、无效 Action、Confidence 越界都会使本次评测失败，不会静默忽略。

## 4. 报告内容

- Overall：Action Accuracy、Target Selection Accuracy、Survivor Selection Accuracy、Mutation FP/FN、Brier、ECE。
- By Expected Action：按标注动作切片，便于定位特定决策类型退化。
- By Label：按语义标签切片，便于分析重复、冲突、Scope 边界等能力。
- Failures：列出 Action、目标集合或 Survivor 不匹配的案例，并保留 confidence 与标签。
- Experiment：数据集、模型、Prompt、Schema 元数据和 UTC 生成时间。

## 5. 回归比较约定

比较两个模型或 Prompt 版本时，必须使用相同 Dataset Version、案例 ID 集合和评测参数。不要只比较总体准确率；应重点观察 Mutation False Positive、Merge Survivor 错误以及关键安全标签的分组结果。

示例预测文件仅用于 CLI smoke test，不能代表真实模型表现。Fake 或人工填写的预测不得被标记为真实 Provider 评测结果。Latency / Token Usage 尚未接入本阶段报告，只有未来真实 Provider 采集到可靠观测后才应加入。

## 6. 质量与边界

- 评测过程纯离线，不发起 LLM 请求。
- 不读取或写入 HipporaMem 数据库。
- 不执行 Consolidation Plan。
- 报告中的错误案例是数据集与预测的差异，不是自动修复建议。
- 缺失预测采用 fail-fast，避免不完整样本造成虚高指标。
