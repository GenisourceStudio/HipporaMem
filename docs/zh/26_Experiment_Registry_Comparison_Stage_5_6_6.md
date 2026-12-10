# Stage 5.6.6 — Experiment Registry 查询与实验比较

**状态：** 初版实现

## 1. 目标

为 Stage 5.6.5 的本地 Experiment Registry 增加检索和比较入口。使用 Run ID 定位基线与候选实验，加载对应报告，并在比较前验证报告完整性。

## 2. CLI

比较两个已登记实验：

```bash
go run ./cmd/eval-consolidation \
  -registry ./artifacts/experiments.jsonl \
  -compare-runs model-a-prompt-v1,model-b-prompt-v1 \
  -comparison ./artifacts/comparison.json
```

参数顺序为 `baseline,candidate`。不指定 `-comparison` 时，结果输出到 stdout。

## 3. Registry API

- `LoadExperimentRegistry`：读取并校验 JSONL Registry。
- `FindExperimentRun`：按 Run ID 精确定位记录。
- `CompareRegisteredRuns`：加载两个报告并调用既有 `CompareReports`。
- 同一 Run ID 出现多条记录时视为歧义并失败，不任意选择最新记录。
- 报告 SHA-256、Dataset Version、Dataset Fingerprint 必须与 Registry 元数据匹配，否则拒绝比较。

## 4. 数据集一致性

比较仍然要求两份报告的 Dataset Version、Dataset Fingerprint、Calibration Bins 和样本数量兼容。模型或 Prompt 不同是比较目的；数据集或评测参数不同则不能直接比较。

## 5. 安全与边界

- Registry 与报告均为本地文件。
- SHA-256 用于检测产物意外变化，不提供数字签名或防御有写权限的恶意篡改。
- 报告路径按 Registry 记录的路径读取；移动 Registry 或报告目录后，需要同步调整路径。
- Run ID 重复会导致检索歧义；建议每次实验使用全新 ID。
- 该功能只比较已有离线 Prediction，不触发模型调用、数据库写入或 Consolidation Plan 执行。

## 6. CI

CI 生成两个独立 Run ID 的 synthetic fixture 实验，通过 Registry 完成比较，并检查比较 JSON 产物。该步骤只验证端到端执行链路，不代表模型效果。
