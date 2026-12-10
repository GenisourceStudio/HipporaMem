# Stage 5.6.4 — Slice Quality Gates 与重复实验统计

**状态：** 初版实现  
**依赖：** Stage 5.6.1–5.6.3 离线评测、报告、基线比较与总体质量门禁

## 1. 目标

总体指标可能掩盖特定决策类别的质量问题。本阶段允许对 Expected Action 和 Label 切片单独配置质量门禁，并对同一数据集上的多次独立运行计算均值、样本标准差和 95% Student-t 置信区间。

## 2. 切片质量门禁

CLI 新增 `-slice-gates`，读取 JSON 配置：

```json
{
  "by_expected_action": {
    "merge": {
      "min_action_accuracy": 0.95,
      "min_target_selection_accuracy": 0.90,
      "min_survivor_selection_accuracy": 0.95,
      "max_mutation_false_positives": 0
    },
    "noop": {
      "min_action_accuracy": 0.98,
      "max_mutation_false_positives": 0
    }
  },
  "by_label": {
    "high_risk": {
      "min_action_accuracy": 0.98,
      "max_mutation_false_positives": 0
    }
  }
}
```

运行：

```bash
go run ./cmd/eval-consolidation \
  -predictions ./predictions.jsonl \
  -slice-gates ./quality-gates.json \
  -json ./artifacts/report.json
```

规则：
- 只对配置中明确列出的切片启用门禁。
- 支持总体门禁相同的七项指标。
- 配置引用不存在的 Action 或 Label 时 fail-fast，避免拼写错误导致门禁被静默跳过。
- 任一切片门禁失败，CLI 返回退出码 2。
- Slice 质量门禁不替代总体门禁；两者可以同时启用。

## 3. 重复实验统计

重复实验输入为多个已生成的 Report JSON 组成的 JSON 数组。所有报告必须具有相同的 Dataset Version、Dataset Fingerprint、Calibration Bins、样本总数和 Survivor 样本数。

```bash
# reports.json 是多个独立运行生成的报告 JSON 数组
go run ./cmd/eval-consolidation \
  -predictions ./candidate-run.jsonl \
  -repeated-reports ./reports.json \
  -repeated-summary ./artifacts/repeated-summary.json
```

输出每个总体指标的：
- Runs / Samples：重复运行次数。
- Mean：跨运行均值。
- Std Dev：样本标准差。
- Min / Max：观察到的最小值和最大值。
- CI95 Lower / Upper：基于 Student-t 分布的双侧 95% 均值置信区间。

至少需要两份报告。不同数据集或评测参数的报告不能混合汇总。

## 4. 统计解释与边界

- 置信区间描述重复运行指标均值的不确定性，不等同于单次运行准确率的二项分布区间。
- 重复运行必须代表独立实验；复制同一份报告不能提供真实统计证据。
- 当前结果是跨运行的描述性统计，不进行配对 Bootstrap、显著性检验或模型优劣的因果判断。
- 数据集样本量较小、重复次数较少时，区间会较宽；不应只看均值而忽略区间。
- 目前切片门禁作用于单次 Candidate Report；重复统计对总体指标汇总，不对切片做跨运行统计。
- 真实模型质量评估仍需要人工标注或真实 Provider 预测数据。仓库内 synthetic fixture 只用于 CI smoke test。

## 5. CI 与安全边界

- CI 应验证切片门禁配置解析、切片门禁通过、重复报告汇总与数据集不一致拒绝。
- 不调用真实 LLM，不访问或修改 HipporaMem 数据库，不执行 Consolidation Plan。
- 不把合成数据的结果解释为模型质量结论。
