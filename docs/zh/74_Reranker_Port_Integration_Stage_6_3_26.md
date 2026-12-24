# Stage 6.3.26：可选 Reranker Port 与检索排序集成

## 目标

为 Core Retrieval 建立可替换的 Reranker 契约，将候选召回 / RRF / Graph Expansion 与最终排序解耦。本阶段不绑定外部模型，不引入网络依赖。

## 契约与执行位置

- `ports.MemoryReranker` 接收 Query 和候选 Memory，返回 Memory ID 排序。
- 输入候选已通过 Route 阶段的 Scope / lifecycle 过滤，以及 Graph Expansion 的二次可见性校验。
- 执行顺序：Route Recall → RRF → Graph Expansion → Reranker → TopK → Context Bundle。
- 配置 Reranker 后，直接召回池上限采用 CandidateLimit；未配置时仍采用 TopK，保持既有检索路径。

## 安全与失败语义

Reranker 只能重排传入候选，必须返回每个候选 ID 恰好一次。未知 ID、重复 ID、遗漏 ID、返回数量不匹配及底层错误均显式返回错误。候选 Memory 的 Score、Depth、MatchedRoutes、RelationIDs 等元数据由 Core 保留，不由 Reranker 重建。

未配置 Reranker 时继续使用既有确定性排序（RRF / Graph score、Importance、UpdatedAt、ID）。

## 验证

- Fake Reranker 可改变候选顺序，且 TopK 截断与 Context Bundle 跟随新顺序。
- Route provenance 在重排后保留。
- 非法候选排列和 Reranker 错误均被拒绝 / 传播。
- 现有未配置 Reranker 的 Retrieval 测试保持通过。

## 边界

本阶段只完成 Core Port 与排序集成，不包含具体 Cross-Encoder / LLM Reranker Adapter、模型下载、推理服务部署或检索质量基准。
