# Stage 6.3.30 — Vector ANN 评测基线与准入标准

## 目标

在引入 ANN（Approximate Nearest Neighbor，近似最近邻）实现之前，为现有 Core Vector Route 建立可复现的精确检索性能基线，并定义新后端必须满足的正确性、隔离、一致性与性能准入条件。

本阶段不引入 ANN 依赖、不改变 Vector Port、不修改 SQLite Vector Schema，也不声称已完成真实 Ollama 联调或生产规模基准。精确检索仍作为 ground truth。

## 当前精确路径

当前 SQLite Vector Index 将完整向量持久化在独立的 vector-index schema 中；Vector Route 对给定 Embedding Model ID 和 Visible Scope 调用 ListVectors，解码全部匹配向量，计算相似度并排序，再回读 canonical Memory 检查 revision、Scope 和 lifecycle。

因此当前查询开销随可见向量数与向量维度线性增长，且候选向量会在内存中物化。Core 在 RRF 前后仍执行 Scope / lifecycle 校验，这些安全检查不得因 ANN 后端而移除。

## 可复现的精确性能基线

新增 Go benchmark：BenchmarkSQLiteVectorRouteExactSearch。

- 使用临时 SQLite Core 数据库与当前 SQLite Vector Index。
- 数据规模为 1,000、5,000、10,000 条 Memory；所有样本属于同一个 Project Scope，模拟单个可见 Scope 内的向量增长。
- 使用确定性的 128 维本地 fixture Embedder，不访问网络、不依赖 Ollama，也不消耗模型 Token。
- 数据库创建、向量生成与索引填充均在计时开始前完成；计时区间只覆盖 Vector Route Search。
- 输出 Go 标准的 ns/op、B/op、allocs/op，并额外记录 vectors/op。

在仓库根目录执行：

    go test ./internal/adapters/vectorroute -run '^$' -bench '^BenchmarkSQLiteVectorRouteExactSearch$' -benchmem -count=5

该 benchmark 是存储遍历与相似度排序的工程基线，不衡量真实 Embedding 的语义质量，也不代表 Ollama 端到端延迟。Go benchmark 的 ns/op 是重复执行的平均耗时，不等同于线上 p50 / p95。

## ANN 候选方案与边界

| 候选 | 优势 | 需要验证的约束 | 当前判断 |
|---|---|---|---|
| SQLite sqlite-vec | 与 SQLite 集成，部署简单；modernc.org/sqlite 发行包提供 Go 集成入口 | 当前 sqlite-vec KNN 路径不能直接视为 HNSW / IVF ANN；必须测量实际算法、过滤顺序与规模表现 | 可作为 SQLite 集成对照，不预设其解决线性扫描 |
| SQLite Vec1 | 提供 IVFADC / OPQ 近似检索，可继续留在 SQLite 进程内 | 需验证 C 扩展分发 / 加载与当前 CGO-free SQLite 驱动的兼容性；Scope 分区键和多过滤器召回需专项验证 | 研究候选，不直接引入 |
| 纯 Go HNSW（例如 coder/hnsw） | 可嵌入单机进程，避免单独部署向量服务和 CGo | 需自建持久化、启动恢复、模型命名空间和 Scope 分区；依赖版本 / API 稳定性必须锁定 | 优先做原型可行性验证 |
| USearch | 提供 ANN 索引能力与序列化接口 | Go 集成涉及 CGo 与本机编译 / 分发；需确认目标平台构建矩阵和许可证 | 暂不作为默认方案 |
| Qdrant | 独立向量服务，提供 HNSW 与 Payload Filter 索引能力 | 增加服务部署、备份、升级、连接与故障恢复运维；必须验证 filter-aware ANN 的 Recall 和 Scope 隔离 | 保留为独立服务备选 |

特别注意：sqlite-vec 与 SQLite Vec1 是不同项目，不能把 sqlite-vec 的 Go 集成等同于 Vec1 的 IVFADC ANN 能力。当前阶段不因项目名称或 API 看似相似就替换现有精确路径。

参考：
- SQLite Vec1: https://www.sqlite.org/vec1.html
- sqlite-vec: https://github.com/asg017/sqlite-vec
- modernc SQLite: https://pkg.go.dev/modernc.org/sqlite
- coder/hnsw: https://github.com/coder/hnsw
- USearch: https://github.com/unum-cloud/usearch
- Qdrant Indexing: https://qdrant.tech/documentation/concepts/indexing/
- Qdrant Filtering: https://qdrant.tech/documentation/concepts/search/#filtering

## ANN 后端准入标准

任何 ANN Adapter 或独立向量服务进入默认启用路径前，都必须与同一数据集、同一 Embedding Model ID、同一 Scope / lifecycle 条件下的精确检索进行对照。

### 1. 检索质量

- 使用精确结果作为 ground truth，至少报告 Recall@1、Recall@5、Recall@10、MRR 和 NDCG@K。
- 初始准入目标：各主要过滤场景的 Recall@10 不低于 0.95；低于目标必须明确记录质量损失和适用限制。
- 至少覆盖单 Scope、多 Visible Scopes、Active-only、IncludeArchived，以及不同向量规模。
- 不能只在无过滤的全局集合上计算 Recall；必须单独报告 Scope 过滤后的 Recall。
- ANN 返回的候选必须由 Core 重新加载 canonical Memory 并复核 revision、Scope、lifecycle；任何越权或 Deleted Memory 命中均为零容忍。

### 2. 数据一致性与恢复

- Embedding Model ID 必须包含足以区分模型权重 / Manifest 的稳定身份；不同模型空间绝不混用。
- 更新 Memory 后，旧 revision 的向量不能覆盖新 revision；归档 / 恢复 / 删除后的可见性必须与精确路径一致。
- 支持稳定 ID 分页的历史向量重建；若 ANN 图可从持久化向量重建，不应无故重新调用 LLM / Embedding 服务。
- 验证进程重启、索引重建、部分写入失败、重复写入、并发更新和删除。
- 向量索引属于派生数据；索引故障不得回滚 canonical Memory。

### 3. 性能与资源

正式对比至少覆盖每个 Model ID / 代表性 Scope 下的 1k、5k、10k、100k 向量；若目标数据预计更大，应继续扩展规模。

记录：
- Query p50 / p95 / p99 与吞吐量；
- 索引构建 / 增量写入 / 删除延迟；
- 冷启动 / 持久化索引加载 / 故障后重建时间；
- 进程 RSS、索引内存、数据库 / 索引磁盘占用；
- 过滤条件下的 Recall@K 和候选数量；
- Embedding 生成时间与 ANN 查询时间，分别计量，不能混为一个数字。

暂定性能决策门槛：在 100k 向量场景，ANN 的 Query p95 应较精确基线至少改善 2 倍，同时达到前述质量与隔离门槛；若收益不足以覆盖内存、磁盘和运维复杂度，则保留精确检索或采用混合策略。最终门槛须以目标设备上的实测结果确认。

## 后续实施顺序

1. 在目标 Mac 上运行本阶段 benchmark，保存 Go 版本、CPU、数据库配置和完整输出，形成可复现的 exact baseline。
2. 用真实 Ollama Model ID / Manifest 完成 embedding 与写入 / 检索联调，独立测量 Embedding 和 Search 延迟；真实服务验证不由 CI 中的 HTTP Stub 替代。
3. 使用相同数据集和过滤条件分别原型验证 SQLite Vec1、纯 Go HNSW；只有当进程内方案无法满足目标时，再评估 Qdrant。
4. 通过质量、恢复和资源门槛后，单独阶段再新增 ANN Port / Adapter 或专用数据库集成；默认 FTS5 和精确路径在验收前保持可用。

## 本阶段验证范围

CI 的 go test ./... 会编译 benchmark 文件并执行普通单元测试；GitHub Actions 不会自动运行耗时基准，也不产生真实性能结论。本阶段没有运行目标 Mac benchmark、没有联系真实 Ollama 服务，也没有提交生产设备上的 p50 / p95 数据。
