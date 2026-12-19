# Stage 5.6.1 — Consolidation 决策评测基线

**状态：** 首版离线评测框架  
**范围：** 决策分类、目标选择、误写/漏写、Confidence Calibration

## 1. 目标与边界

本阶段建立可版本化、可重复运行的 Consolidation 决策评测数据与指标。评测器是纯 Go、离线、确定性的，不调用真实 LLM，不连接数据库，也不执行 Plan。

当前数据集是人工编写的合成案例，不包含用户会话或真实个人记忆。它是测试框架的 smoke baseline，不代表模型质量，也不能据此宣称生产准确率。

## 2. 决策标签

覆盖当前 Domain 支持的全部 Action：

- `create`：新增记忆。
- `update`：更新一个目标记忆。
- `merge`：合并多个目标，且必须指定 Survivor。
- `relate`：建立一个或多个关系。
- `noop`：不写入。
- `conflict`：存在冲突，暂不执行写入。

案例同时记录目标 ID、预期 Survivor 和可用于分层分析的 Labels。目标 ID 的顺序不敏感，但集合必须完全一致。Merge 的 Survivor 单独计分。

## 3. 数据格式

JSONL 每行一个案例；首行可包含 Dataset Version：

```json
{"version":"v1","case":{"id":"C001","description":"new fact","expected_action":"create","labels":["safe_create"]}}
{"case":{"id":"C002","description":"duplicate","expected_action":"noop","labels":["avoid_write"]}}
```

数据集位于 `internal/consolidation/evaluation/testdata/consolidation_v1.jsonl`。新增案例必须使用合成数据、唯一 ID、明确预期动作和可解释标签。

## 4. 指标定义

| 指标 | 定义 |
|---|---|
| Action Accuracy | 预测 Action 与人工标注 Action 完全一致的比例 |
| Target Selection Accuracy | 预测目标 ID 集合与标注集合完全一致的比例 |\n| Survivor Selection Accuracy | Merge 案例中 Survivor 与标注完全一致的比例（仅统计有 Survivor 标注的样本） |
| Mutation False Positive | 预期 Noop/Conflict，却预测为 Create/Update/Merge/Relate |
| Mutation False Negative | 预期需要写入/建立关系，却预测为 Noop/Conflict |
| Brier Score | 对“Action 是否正确”这一二元结果计算置信度均方误差 |
| ECE | 按置信度分桶，计算桶内平均置信度与实际准确率的加权差 |

Brier Score 和 ECE 衡量的是“Action 正确概率”的校准，不是事实置信度或记忆内容置信度。当前 ECE 使用等宽分桶，报告必须同时给出样本数与分桶数。

## 5. 实验元数据

每次模型评测至少记录：

- Dataset Version
- Model Provider / Model Version
- Prompt Version
- Schema Version
- 测试时间、样本数
- Action Accuracy / Target Selection Accuracy
- False Positive / False Negative
- Brier Score / ECE
- 延迟、Token Usage（仅真实 Provider 提供观测值时填写）

Fake Adjudicator 测试只能验证接口和评测器，不得作为模型延迟或 Token 成本数据。

## 6. 当前实现

- `evaluation.LoadJSONL`：加载并校验 JSONL 数据集。
- `evaluation.Evaluate`：校验预测完整性，计算上述离线指标。\n- `evaluation.LoadBuiltinDataset`：加载内嵌版本化合成数据集。
- 单元测试覆盖数据格式错误、重复 ID、缺失预测、置信度越界和指标计算。
- 数据集包含 12 个合成案例，覆盖六类 Action、重复、更新、冲突、Scope 边界和多目标关系。

## 7. 暂不实现

- 不调用真实 LLM。
- 不引入模型 SDK、Embedding 或外部评测服务。
- 不做自动 Prompt 优化。
- 不将 synthetic dataset 的结果作为模型排行榜。
- 不在此阶段改变 Consolidation 执行策略或阈值。

下一步应增加可复现的 CLI/报告输出和按 Label 分组的指标；接入真实 Provider 前，先定义统一的实验运行记录与原始响应脱敏策略。
