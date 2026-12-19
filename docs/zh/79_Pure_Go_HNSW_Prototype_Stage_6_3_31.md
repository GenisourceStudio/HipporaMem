# Stage 6.3.31 — 纯 Go HNSW ANN 原型

## M2 Pro 精确检索基线

Apple M2 Pro（darwin/arm64）上 Stage 6.3.30 的五次运行中位数：

| 向量数 | 精确查询中位数 | B/op 中位数 | allocs/op 中位数 |
|---:|---:|---:|---:|
| 1,000 | 7.08 ms | 3,385,539 | 17,995 |
| 5,000 | 36.81 ms | 17,194,618 | 86,020 |
| 10,000 | 72.89 ms | 34,849,560 | 171,039 |

5k 到 10k 的查询时间和分配量均接近翻倍，支持当前全量向量读取、解码和精确排序路径呈线性增长的判断。1k 结果有较明显波动；Go benchmark 平均值不是线上 p95。

## 原型决策

使用纯 Go coder/hnsw，固定版本为 `v0.0.0-20260622133054-36cab6028fed`（上游提交 `36cab6028fed`，2026-06-22），包含 Search-Layer 搜索边界与提前终止修正。上游许可证 CC0-1.0。

本阶段不启用为默认检索路径，不修改 Bootstrap。FTS5 与精确 SQLite Vector Route 保持不变。

## 架构和一致性

- SQLite Vector Index 继续保存持久化向量快照；新增按 Model ID 列出当前 revision / Scope / lifecycle 的快照接口。
- HNSW 图驻留内存，启动时从 SQLite payload 重建，不重新调用 Embedding。
- 新增可选 Float32Vector 视图。Ollama float64 坐标转换为 float32；LexVec 稀疏向量按 4,096 维空间稠密化；原始持久化格式不变。
- 可选 ApproximateVectorIndex 路径按请求的 Scope 与 Active / Archived 分区查询，不先做全局 ANN Top-K 再过滤。
- Vector Route 对 ANN 候选重新读取 canonical Memory 并复核 revision、Scope 和 lifecycle。
- HNSW 图按 Model ID + Scope + Active / Archived 分区。使用读写锁保护图修改和搜索。
- PutIfCurrent 先通过 SQLite 条件写入，再更新图；旧 revision 不覆盖新节点。DeleteMemory 同时删除持久化向量并清理当前图节点。
- HNSW 是可丢弃的派生缓存；不同 Model ID 不会混用。没有实现图文件持久化或 mmap，重启时从 SQLite 重建。

## 验证

测试覆盖 Scope 隔离、Active-only、IncludeArchived、删除后不可检索、旧 revision 重放保护、从持久化 payload 重建且不重新调用 Embed，以及 900 个合成向量上的 Recall@10 对精确 cosine ground truth。

执行 Exact / HNSW 对照基准：

    go test ./internal/adapters/vectorroute -run '^$' -bench 'Benchmark(SQLiteVectorRouteExactSearch|HNSWVectorRouteSearch)$' -benchmem -count=5

数据库准备和 HNSW 图构建均在计时前完成；该 benchmark 测量稳态查询，不包含启动重建。

## 限制与后续

- 图按 Scope 和 lifecycle 分区，Scope 数量增长会增加内存图数量。
- LexVec 稠密 float32 视图比稀疏 payload 更耗内存。
- HNSW 全驻留内存；还需测量生产规模下 RSS、构建时间、删除重连和重启重建时间。
- 尚未运行真实 Ollama + M2 Pro HNSW benchmark，也未宣称满足 100k p95 门槛或切换默认路径。
- 下一步用真实 Ollama 测量 Recall@1/5/10、MRR、NDCG、RSS、冷启动重建时间，并在目标 Mac 比较 Exact / HNSW。

上游：
- https://github.com/coder/hnsw
- https://github.com/coder/hnsw/commit/36cab6028fed4adc9c3edf2323a06f0a95c1f030
- https://qdrant.tech/documentation/manage-data/indexing/
