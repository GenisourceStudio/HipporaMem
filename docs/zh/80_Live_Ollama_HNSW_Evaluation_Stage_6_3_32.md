# Stage 6.3.32 — 真实 Ollama + HNSW 检索评测入口

## 目标

将 Stage 6.3.31 的合成向量原型推进到真实 Ollama Embedding 的评测。新增只读评测命令，使用同一份 Query Embedding，比较 Exact SQLite Vector Route 与 HNSW Route，输出检索质量、查询延迟、HNSW 重建时间和进程内存指标。

本阶段不会自动回填向量、修改 Core Memory、重建/删除持久化向量，也不会切换默认检索路径。真实 Ollama 模型、真实数据规模和 M2 Pro 实测仍需要在用户本机运行。

## Ollama 原生 API 对齐

- Ollama Embedding 请求改用官方原生 `POST /api/embed`，请求字段为 model / input，响应字段为 model / embeddings / total_duration / load_duration / prompt_eval_count。
- 单条 Embed 请求必须得到且只得到一个非空向量；模型响应标识与请求模型不一致时拒绝结果。
- 保留 `/api/tags` Manifest Digest 解析和每次推理后的 Digest 再验证，防止可变 Tag 替换权重后向旧 Model ID 写入新向量。
- 不固定向量维度，实际第一次返回的维度由 Embedder 记录。持久化向量的模型命名空间仍使用 Ollama 模型名 + Manifest Digest。

## 评测命令

新增：

    go run ./cmd/eval-vector-ann \
      -db /path/to/hippora-core.db \
      -dataset /path/to/retrieval-dataset.jsonl \
      -dataset-kind human_curated \
      -ollama-url http://127.0.0.1:11434 \
      -model nomic-embed-text \
      -scope project:my-project \
      -top-k 10 \
      -cutoffs 1,5,10 \
      -out /path/to/vector-ann-report.json

可重复指定 `-scope` 支持多个 Visible Scope；`personal` 不带 ID，Project / Agent Private 使用 `project:<id>` / `agent_private:<id>`。支持 `-include-archived`、`-hnsw-m`、`-hnsw-level-probability`、`-hnsw-ef-search`、`-min-similarity` 和 `-timeout` 参数。

输入数据库必须已经包含指定 Ollama Manifest Digest 对应的当前向量。若数据库只有 LexVec、不同模型版本，或没有该模型向量，命令会失败关闭；不会静默调用 Embedding 回填全部 Memory。

Core SQLite 和 Vector Index 均以只读模式打开。评测不修改数据库，也不写入原始 Query、Memory Content 或 Memory ID 到报告。报告文件使用独占创建并设置 0600 权限，不覆盖既有报告。

## 对照方式

- 每个 Query 只调用一次真实 Ollama Embed；Exact 与 HNSW 共享同一向量，避免模型推理时间或非确定性影响两条索引的 Recall / 延迟比较。
- Query Embedding、Exact Search、HNSW Search 分别记录逐 Query 时延，并输出 p50 / p95 / p99 / mean。
- HNSW 冷启动重建单独计时，记录 Model Vector Count、Visible Vector Count、向量维度、HeapAlloc / HeapInuse / HeapSys / TotalAlloc，以及平台支持时的进程 MaxRSS。
- Exact 和 HNSW 两条路径分别对输入数据集人工标注的 Relevant Memory IDs 计算 MRR、Recall@K、NDCG@K、Precision 和 HitRate。
- 另将 Exact Top-K 作为每条 Query 的 ground truth，计算 HNSW 对精确结果的 Recall@K、MRR 和 NDCG。若 Exact 对某 Query 没有候选，该 Query 的 ANN 对照分数记为 0。
- 评测限定为指定 Visible Scopes 与 lifecycle 过滤条件；建议对单 Scope、多 Scope、Active-only、IncludeArchived 分开运行和存档。

## 重要边界

- 报告的 p50 / p95 是逐 Query 端到端的 Index Search 时段，包含 SQLite 读写与 Core Memory 校验，不包含 Query Embedding；Embedding 有单独分布。
- HNSW rebuild 时间覆盖 SQLite Vector Snapshot 读取、Payload 解码和内存图构建；不调用 Ollama。
- MaxRSS 是进程历史峰值，在 macOS 以 bytes、Linux 以 bytes 归一化；Heap 指标为 Go Runtime 指标。它们不是纯 HNSW 节点的精确内存剖析。
- CLI 在 HNSW Open 前采集 Heap / RSS 基线，Open 后采集一次；其他 goroutine、缓存和 SQLite 页缓存也可能影响进程级读数。
- 本阶段 CI 只验证 Ollama 原生 API 协议 Stub、只读数据库评测流程、结果指标与 CLI 参数；CI 不启动真实 Ollama，也不产生真实模型的性能/召回结论。
- HNSW 仍非默认路径。满足 Stage 6.3.30 的 Recall@10 ≥ 0.95、Scope / lifecycle 零泄漏及 100k Query p95 ≥ Exact 2x 后，才单独评估默认路径切换。

## M2 Pro 合成向量对照记录

用户在 Apple M2 Pro（darwin/arm64）上运行 Stage 6.3.31 Exact / HNSW 对照 benchmark，5 次中位数：

| 向量数 | Exact | HNSW | 加速比 |
|---:|---:|---:|---:|
| 1k | 6.660 ms | 0.387 ms | 17.2x |
| 5k | 34.874 ms | 0.533 ms | 65.4x |
| 10k | 69.743 ms | 0.629 ms | 111.0x |

10k 时 Exact 分配 34.85 MB / 171,040 allocs，HNSW 分配约 194 KB / 2,294 allocs。以上只代表确定性 128 维单 Scope fixture 上的稳态查询，不代表真实 Ollama 向量或 100k 规模验收。

### 当前工作区复核：本地稳态 fixture

在同一台 Apple M2 Pro（darwin/arm64，12 逻辑核，Go 1.27.1）运行仓内套件，未调用真实 Ollama，也未用用户 Session 或 Core 数据库。以下为 3 个样本各自的中位数（3 次短时采样，样本数随规模变化，非高置信度生产基准）：

| 向量数 | Exact ns/op | HNSW ns/op | 比值 Exact/HNSW |
|---:|---:|---:|---:|
| 1,000 | 7,113,491 | 407,595 | 17.45x |
| 5,000 | 37,167,952 | 561,847 | 66.15x |
| 10,000 | 75,208,653 | 663,239 | 113.40x |

复现：`go test ./internal/adapters/vectorroute -run '^$' -bench '^Benchmark(SQLiteVectorRouteExactSearch|HNSWVectorRouteSearch)$' -benchmem -count=3 -benchtime=200ms`。该测试的 n 随 benchtime 变化；100k、查准率、Scope 隔离的扩展实测及准入决定仍待完成。

### 真实数据 HNSW 冷启动观察（非召回质量）

对已填充的真实 Core 数据库做两次只读 HNSW `Open`（4,334 条 `nomic-embed-text` 向量，默认 HNSW 参数）：冷启动耗时约 9.29 s / 9.22 s；Go HeapAlloc 增量分别约 116 MB / 65 MB（进程级差值，**不是**稳定内存剖析或性能验收）。这是本机真实数据的观察，未测 Recall/MRR/NDCG，也未获得人工标注集，因此不满足 HNSW 准入或默认切换条件。

## 官方接口

- https://docs.ollama.com/api/embed
- https://ollama.com/blog/embedding-models


## RET-009 大规模基准（10k/50k/100k，2026-12-17）

新增 `internal/adapters/vectorroute/ann_scale_benchmark_test.go`：`BenchmarkRetExpr009Exact` / `BenchmarkRetExpr009HNSW`（`HIPPORA_ANN_SCALE` 可覆盖规模，默认 10k/50k/100k）。环境：Apple M2 Pro（darwin/arm64，12 逻辑核，Go 1.27.1）；fixture：确定性 128 维 SHA-256 词袋嵌入（`annBenchmarkEmbedder`），单 project scope，`Limit=10`，内存 SQLite。**这是合成向量的性能基准，不是语义质量、不是 Ollama 嵌入，也不构成 HNSW 准入。**

3 次 count（benchtime=1x）的中位 ns/op：

| 向量数 | Exact ns/op | HNSW ns/op | 加速 |
|---:|---:|---:|---:|
| 10,000 | 73,274,125 | 911,375 | 80.4x |
| 50,000 | 366,962,542 | 1,312,083 | 279.7x |
| 100,000 | 743,023,792 | 1,460,500 | 508.7x |

分配（中位）：Exact 10k 34.85 MB / 171,044 allocs，50k 176.3 MB / 851,143，100k 353.0 MB / 1,701,276；HNSW 10k 192 KB / 2,330，50k 298 KB / 3,153，100k 330 KB / 3,458。HNSW 构建 wall：4.79s / 35.25s / 79.5s；seed+embed：1.4s / 7.2s / 14.7s。复现：`HIPPORA_ANN_SCALE=10000,50000,100000 go test ./internal/adapters/vectorroute -run '^$' -bench '^BenchmarkRetExpr009' -benchmem -count=3 -benchtime=1x -timeout 240m`。注意：单次 op、3 次样本、无 p95（无逐 query 分布）；`go test` 的默认 profile run 会跳过 benchmark。