# Stage 5.6.7 — Consolidation Benchmark Dataset Governance

## 目标

为 Consolidation 离线评测建立可审计的数据集治理能力。该模块只处理评测文件，不调用 LLM、不连接 HipporaMem 主数据库，也不执行 Consolidation Plan。

## 能力

- **结构校验**：校验版本、非空案例、稳定且唯一的 Case ID、Action、Description 和标签。
- **分布报告**：输出案例数、Expected Action 分布、Label 分布及规范化 Dataset Fingerprint。
- **版本差异**：按 Case ID 识别新增、删除、修改和未变化案例。
- **确定性切分**：基于 SHA-256(seed + Case ID) 分配 Train / Validation / Test；相同数据与 seed 得到相同切分，且案例互斥、无遗漏。

## API

`ValidateDataset(dataset)` 返回治理报告；`DiffDatasets(from, to)` 返回版本差异；`SplitDataset(dataset, seed, train, validation, test)` 返回三个独立数据集。

## 数据治理约束

1. Dataset Version 由维护者显式维护，不从文件名推断。
2. Case ID 是跨版本追踪同一案例的稳定标识；修改标注时保留 ID。
3. Dataset Fingerprint 用于识别具体内容，不代替 Version。
4. Split 是可复现的工程切分，不代表统计学分层抽样；小数据集可能出现空 split。
5. 不应将合成 fixture 的分数宣称为真实模型能力。正式基准应保留人工标注来源、审核记录和争议处理说明。
6. 含有真实用户记忆内容的评测文件默认仅本地保存，不提交 Git。

## 标注规范

- Expected Action 必须来自受支持的 Action 枚举。
- Expected Target IDs 表示完整且无重复的目标集合；Create / Noop 不应标注目标。
- Expected Survivor ID 仅在需要选择幸存记忆的案例中填写。
- Labels 使用稳定、可枚举的短标签；同一案例内不得重复。
- Description 描述判定上下文，不应直接泄漏答案。

## 边界

本阶段提供可复现的数据校验、差异与切分 API；不自动生成标签、不做语义去重、不声称按标签分层，也不管理远程数据集仓库。
