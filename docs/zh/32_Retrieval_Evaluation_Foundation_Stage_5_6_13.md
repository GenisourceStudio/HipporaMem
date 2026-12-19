# Stage 5.6.13 — 通用 Benchmark Provenance 与 Retrieval Evaluation 基础

## 目标与范围

本阶段开始把评测能力从 Consolidation 专属实现中抽离。第一步建立共享的 Benchmark 数据来源类型，并增加独立的 Retrieval Evaluation 数据契约和离线指标。

本阶段不调用真实 RetrievalService、Embedding Provider、向量数据库或 LLM；输入为可复现的 JSONL 数据集和 ranked prediction。后续阶段再增加 Retrieval Runner，将真实检索结果适配为 Prediction。

## 共享数据来源类型

新增 `internal/benchmark`：

- `DatasetKind`：`synthetic` / `human_curated`
- `ValidDatasetKind`
- `ValidateDatasetKind`

Consolidation Evaluation 改为复用共享类型，保持 JSON 值和现有调用接口不变。新的 Evaluation Domain 不再依赖 Consolidation package 来表达数据来源。

## Retrieval Dataset Contract

新增 `internal/retrieval/evaluation`：

```json
{"version":"retrieval-v1","case":{"id":"q1","query":"Where is the API design?","relevant_memory_ids":["mem-1","mem-2"]}}
```

每条 Case 包含稳定 ID、自然语言 Query 和相关 Memory ID 集合。Dataset Version 在 JSONL 文件内保持一致；Case ID 和 Relevant Memory ID 不允许重复或为空。

Prediction 使用已排序的 Memory ID：

```json
{"case_id":"q1","ranked_memory_ids":["mem-2","mem-9","mem-1"]}
```

评测器验证 Query 与 Prediction 一一对应、无未知或重复 Case、单条结果中无重复 Memory ID。

## 指标定义

对配置的每个 K 计算宏平均：

- Precision@K：前 K 个结果中相关结果数 / K。
- Recall@K：前 K 个结果中相关结果数 / 该 Query 的相关结果总数。
- HitRate@K：至少命中一个相关结果的 Query 比例。
- nDCG@K：使用二值相关性计算 DCG / IDCG。
- MRR：每个 Query 首个相关结果排名倒数的宏平均；无命中 Query 计 0。

K 必须在 [1,1000]，不允许重复。预测结果不足 K 时，Precision@K 仍以 K 为分母，体现结果列表未填满的惩罚。

## Fingerprint 与 Report

Dataset Fingerprint 基于规范化 Case 内容计算 SHA-256：Case 按 ID 排序，Relevant Memory ID 按字典序排序。因此 Case 顺序和相关 ID 输入顺序不会改变 Fingerprint。

Report 保存 Dataset Kind、Version、Fingerprint 和指标。Human-curated 只表示标注来源类别，不代表数据集已通过人工质量审查或外部认证。

## 测试边界与下一步

当前测试使用 synthetic fixtures，覆盖指标计算、输入校验、Fingerprint 稳定性和 Provenance。尚未接入 Core RetrievalService、向量召回、Graph Expansion 或真实用户记忆。

下一阶段应实现 Retrieval Benchmark Runner：读取 Manifest、构造检索请求、执行真实 RetrievalService、收集 Ranked Memory IDs，并复用统一的 Registry / Report / Comparison 生命周期。执行必须保持只读，不写入或修改 HipporaMem 记忆数据。
