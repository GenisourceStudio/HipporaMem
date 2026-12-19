# Stage 5.6.9 — 标注可靠性与 Gold Dataset 发布

## 目标

在 Stage 5.6.8 双人标注和裁决流程之上，增加可复现的标注质量报告与 Gold Dataset 发布清单。实现保持离线，不调用 LLM、不连接 HipporaMem 主数据库。

## 标注可靠性

`AnalyzeAnnotationReliability` 输出：
- 案例数、标注者数、Action 原始一致率与 Cohen's Kappa。
- Target 精确集合一致率、平均 Jaccard。
- Survivor 适用样本数与精确一致率。
- Labels 精确一致率。
- 按字段统计的分歧数量。

Cohen's Kappa 只用于 Expected Action 这一 nominal 分类字段。若 chance agreement 为 1 且分母为零，返回 nil 和明确原因；完全一致的单类别样本定义为 Kappa=1。Target / Survivor / Labels 使用字段级一致率，不将其误解释为 Kappa。

## Gold Release

`BuildGoldRelease` 将经双人标注与必要裁决生成的 Gold Dataset 封装为 manifest，记录：
- Dataset kind（固定为 `human_curated`）、版本、Fingerprint、案例数。
- 来源 Dataset 版本与 Fingerprint。
- Annotation / Adjudication 内容 SHA-256。
- Schema Version、UTC 发布时间、质量报告摘要。
- 基于内容身份字段计算的确定性 Release ID。

`VerifyGoldRelease` 校验发布数据集与 manifest 的版本、Fingerprint 和案例数。 `WriteGoldRelease` 输出本地发布目录中的 `dataset.json` 与 `manifest.json`，并以只读文件权限写入。

## 数据集类型边界

- 内置与自动生成测试样本属于 synthetic。
- 经过人工双人标注和争议裁决的发布数据属于 human_curated。
- 两类数据的评测结果必须分开解释；synthetic 结果不能作为真实人工 Gold Benchmark 的性能声明。
- 当前仓库没有因此新增真实人工标注数据；测试只使用 synthetic fixture 验证实现。

## 限制

当前不提供 Web 标注平台、身份认证、数字签名、远程协作或远端发布服务。发布目录只读权限是本地防误改措施，不构成密码学不可篡改保证。修订应创建新版本与新 Release ID，不覆盖既有发布目录。
## Stage 5.6.10 — 发布来源验证与不可覆盖保护

在 5.6.9 的 manifest 校验之外，增加强校验 API：

- `VerifyGoldReleaseEvidence` 接收原始 Source Dataset、Annotation Set 与 Adjudication Set。
- 重新计算来源 Dataset Fingerprint、Annotation / Adjudication SHA-256。
- 根据原始标注与裁决重新构建 Gold Dataset，并验证其 Fingerprint 与 Release Manifest 一致。
- 仅调用 `VerifyGoldRelease` 时，只能验证发布包内数据与 manifest 的一致性；要验证真实来源链，必须提供原始证据集。

`WriteGoldRelease` 现在要求发布目录不存在，拒绝覆盖已存在的 release。写入失败时清理本次新建的目录。文件以只读权限保存；这仍是本地防误改措施，不是密码学签名或操作系统层面的绝对不可变存储。

测试覆盖：正确来源证据、缺失裁决证据、数据篡改，以及重复写入同一发布目录必须失败。
