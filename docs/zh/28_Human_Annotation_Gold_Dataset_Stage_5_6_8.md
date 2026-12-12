# Stage 5.6.8 — Human Annotation & Gold Dataset Curation

## 目标

建立从双人独立标注到争议裁决，再到 Gold Dataset 冻结的离线流程。该流程不调用模型、不连接主 SQLite 数据库。

## 数据结构

- `Annotation`：Case ID、Annotator ID、Action、Target IDs、Survivor ID、Labels、Notes、UTC 标注时间。
- `Adjudication`：Case ID、裁决人、最终 Case、裁决理由、时间。
- `AnnotationReview`：每个 Case 的一致性与分歧字段。

## 工作流

1. 维护人员准备不含答案提示的 Annotation Case Pack。
2. 两名标注者独立提交；每个案例必须恰好两份且 Annotator ID 不同。
3. `ReviewAnnotations` 检查 Action、Target、Survivor、Labels 的分歧。
4. 一致案例直接进入候选 Gold；分歧案例必须有显式 Adjudication。
5. `BuildGoldDataset` 拒绝未解决分歧、多余裁决、未知 Case 和非法最终标注。
6. 对生成的数据集执行 `ValidateDataset`，记录版本与 Fingerprint，再由维护者冻结发布。

## 质量约束

- 禁止标注者查看彼此结果，避免锚定偏差。
- 标注者不得参与自己生成的案例的唯一裁决。
- Rationale 必须记录证据依据，而非只写“同意/不同意”。
- 版本发布后不原地覆盖；修订应生成新版本并运行 Dataset Diff。
- Synthetic fixture 与 Human-curated Gold Dataset 必须分开标识和报告。
- 含真实记忆内容的 Case Pack、Annotation 和裁决记录默认只保存在本地，不提交仓库。

## 边界

当前实现提供双人标注完整性检查、分歧识别和 Gold Dataset 构建 API；不包含 Web 标注界面、身份认证、加密签名或远程协作存储。双人一致性不是统计学上的标注者一致性系数，后续应在足够样本上增加 Cohen's Kappa 等分析。
