# Stage 5.6.3 — Consolidation 回归比较与质量门禁

**状态：** 首版实现  
**依赖：** Stage 5.6.1 离线评测集与指标、Stage 5.6.2 评测报告 CLI

## 1. 本阶段交付

- 基线报告与候选报告比较。
- 输出每项指标的 Baseline、Candidate、绝对变化、相对变化和退化标记。
- 对比前校验 Dataset Version、完整数据集指纹、Calibration Bins、样本数及 Survivor 样本数。
- 可配置质量门禁；任一门禁失败时 CLI 返回退出码 2。
- GitHub Actions 增加 CLI smoke test，验证报告生成、基线比较和门禁参数链路。

## 2. 数据集一致性

报告现在包含：

- `dataset_version`：显式数据集版本。
- `dataset_fingerprint`：对规范排序后的完整 Case 内容计算 SHA-256。
- `calibration_bins`：ECE 校准分箱数量。

仅仅版本号相同并不足以保证评测可比。比较时要求版本和 fingerprint 同时一致，并要求校准分箱与样本数一致。任何不一致均 fail-fast。

## 3. 比较指标与方向

| 指标 | 更优方向 | 退化判定 |
|---|---|---|
| Action Accuracy | 越高越好 | Candidate < Baseline |
| Target Selection Accuracy | 越高越好 | Candidate < Baseline |
| Survivor Selection Accuracy | 越高越好 | Candidate < Baseline |
| Mutation False Positives | 越低越好 | Candidate > Baseline |
| Mutation False Negatives | 越低越好 | Candidate > Baseline |
| Confidence Brier Score | 越低越好 | Candidate > Baseline |
| Confidence ECE | 越低越好 | Candidate > Baseline |

相对变化定义为 `(candidate - baseline) / abs(baseline)`。Baseline 为 0 时不输出相对变化，避免除零或误导性数值。

## 4. CLI 使用

先生成基线报告：

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./baseline-predictions.jsonl \
  -calibration-bins 10 \
  -json ./artifacts/baseline.json
```

评测候选版本并比较：

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./candidate-predictions.jsonl \
  -calibration-bins 10 \
  -baseline ./artifacts/baseline.json \
  -comparison ./artifacts/comparison.json \
  -json ./artifacts/candidate.json
```

配置质量门禁：

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./candidate-predictions.jsonl \
  -min-action-accuracy 0.90 \
  -min-target-accuracy 0.85 \
  -min-survivor-accuracy 0.90 \
  -max-mutation-fp 1 \
  -max-mutation-fn 1 \
  -max-brier 0.15 \
  -max-ece 0.10 \
  -json ./artifacts/candidate.json
```

阈值均为可选参数，不设置则不启用对应门禁。准确率阈值范围为 [0,1]。门禁作用于 Candidate 的总体指标；比较报告用于观察相对基线的变化，两者是互补机制。

## 5. CI 策略与边界

- CI 使用仓库内固定的 synthetic prediction fixture，仅验证 CLI 能运行、报告可生成、同一报告可比较、门禁可通过。
- Synthetic fixture 不代表真实模型质量，不应作为生产质量基线。
- 真实项目应将人工标注或真实 Provider 输出的预测结果作为受版本管理的评测产物，并在 Prompt / 模型升级时比较。
- 当前 CI 不对合成数据的模型质量设定业务门槛，避免把 smoke test 误当作真实模型评估。
- 不调用真实 LLM，不访问或修改 HipporaMem 数据库，不执行 Consolidation Plan。
- 报告 JSON 增加 fingerprint 和 calibration bins；不包含原始记忆内容之外的数据源，也不写入数据库。

## 6. 后续方向

- 引入可版本化的门禁配置文件。
- 支持按 Action / Label 的切片门禁。
- 支持多次运行的置信区间与统计显著性分析。
- 将真实 Provider 的延迟、Token Usage 与质量结果关联，但仅采集真实观测数据。
