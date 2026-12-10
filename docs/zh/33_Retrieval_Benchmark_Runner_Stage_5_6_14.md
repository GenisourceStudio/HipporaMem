# Stage 5.6.14 — Retrieval Benchmark Runner

## 本阶段目标

将 Stage 5.6.13 的离线指标接入 HipporaMem Core 的真实 RetrievalService。Runner 对每条 Benchmark Query 调用 `RetrievalService.Search`，保留实际排序结果和 Route Provenance，再计算 Recall / Precision / HitRate / nDCG / MRR。

## 执行链路

```text
Manifest + JSONL Dataset
        |
        v
Retrieval Evaluation Runner
        |
        v
Core RetrievalService.Search
        |
        +-- FTS5 Route
        +-- Optional Recall Routes
        +-- RRF Fusion
        +-- Graph Expansion
        |
        v
Ranked Memory IDs + Route Trace
        |
        v
Metrics + JSON Report
```

Runner 直接依赖 Searcher 接口，现有 `*application.RetrievalService` 可直接实现，无需包装层。每个 Query 独立执行；失败时报告对应 Case ID 并终止本次运行，不输出看似完整的部分报告。

## Manifest

示例：

```json
{
  "version": "retrieval-runner-v1",
  "dataset_kind": "synthetic",
  "cutoffs": [1, 5, 10],
  "retrieval": {
    "visible_scopes": [
      {"type": "project", "id": "hipporamem"}
    ],
    "top_k": 10,
    "candidate_limit": 50,
    "rrf_constant": 60,
    "max_graph_depth": 1,
    "max_neighbors_per_node": 5,
    "token_budget": 0,
    "include_archived": false,
    "disable_graph_expansion": false
  }
}
```

Manifest 对未知字段、缺失 Version、非法 Dataset Kind、重复或越界 Cutoff、无效 Scope 均拒绝。Runner 将 RetrievalService 的默认值规范化并写入结果，避免隐式参数导致实验不可复现。

## 数据集与预测

Dataset 采用 Stage 5.6.13 JSONL 格式。每条 Case 提供 Query 与 Ground Truth Memory IDs。Runner 生成的 Prediction 记录真实返回顺序，不对结果重排或去重；Core RetrievalService 的输出顺序即评测顺序。

## 实验可观测性

Run Result 包含：

- Dataset Kind / Version / Fingerprint。
- Runner Version。
- 完整 Retrieval 配置与 Visible Scopes。
- 每条 Query 的 Ranked Memory IDs。
- 每条 Query 各 Recall Route 命中数。
- Graph Expansion 返回项数。
- Precision@K / Recall@K / HitRate@K / nDCG@K / MRR。

Route 命中数统计返回结果中带有该 Route 的条目数；同一条目可以被多个 Route 命中，因此不同 Route 的计数不可直接相加作为唯一结果总数。

## 只读保证

CLI 使用 `sqlitecore.OpenReadOnly`：

- SQLite 以 `mode=ro` 打开。
- 不执行 Schema Migration。
- 不修改 Journal Mode / WAL 设置。
- 不修改数据库文件权限。
- SQLite 连接层拒绝写入。
- Runner 仅调用 RetrievalService.Search，不调用 Memory Create / Update / Archive / Delete。
- 输出文件采用独占创建，拒绝覆盖现有报告。

注意：SQLite WAL 数据库在只读模式下仍需要可读取其 WAL 状态。若 SQLite 环境无法以只读方式打开该数据库，CLI 应失败退出，不得退回读写模式。

## CLI

```bash
go run ./cmd/eval-retrieval \
  -manifest ./benchmarks/retrieval-v1.json \
  -dataset ./benchmarks/retrieval-v1.jsonl \
  -db ./data/hippora.db \
  -out ./artifacts/retrieval-run.json
```

省略 `-out` 时 JSON 输出到 stdout。数据库必须是已初始化的 HipporaMem Core 数据库，不能用该命令初始化新库。

## 当前边界

当前 Runner 已接入真实 Core RetrievalService 和 SQLite FTS5。可选 Vector / Semantic Route 通过 `NewRetrievalServiceWithRoutes` 注入；本 CLI 暂时使用默认 FTS5 Route。该阶段没有声称已完成真实向量模型、外部 Embedding Provider 或 Graph Route 的线上验证。

测试覆盖 fake Searcher 的参数传递与失败处理，以及 SQLite-backed Core RetrievalService 的端到端检索。
