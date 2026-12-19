# Stage 5.6.15 — Unified Memory Evaluation Registry

## 目标

建立跨 Evaluation Domain 的共享实验索引。Consolidation 与 Retrieval 保留各自的 Dataset、指标、Report Schema 和 Quality Gate；统一的是 Run Provenance、Report Artifact Integrity 与 Registry 查询入口，不强迫不同领域使用同一套指标结构。

## Shared Run Record

新增 `internal/benchmark`：

- `RunRecord`：通用实验记录。
- `RegistrySchemaVersion`：Registry Schema 版本。
- `LoadRegistry`：读取 JSONL 并校验结构、Provenance 与 Run ID 唯一性。
- `AppendRunRecord`：校验 Report SHA-256 后追加记录。
- `VerifyReportArtifact`：重新读取 Report 并验证 SHA-256。
- `SHA256`：共享摘要工具。

每条记录包含 Run ID、Evaluation Domain、Dataset Kind / Version / Fingerprint、Runner Version、UTC 时间、Report 路径和 SHA-256。

Domain 当前为 `retrieval` 或 `consolidation`。Registry 不解析领域指标，也不将 Retrieval 与 Consolidation 的数值直接比较。

## 追加与完整性规则

- Run ID 在同一个 Registry 中必须唯一。
- Dataset Kind 必须是 `synthetic` 或 `human_curated`。
- Dataset Version、Fingerprint、Runner Version、Report Path 必填。
- Report SHA-256 必须是有效的 64 位十六进制摘要。
- 追加前必须验证 Report 文件存在且摘要匹配。
- Registry 采用 JSONL append-only 形式，不提供覆盖或删除接口。
- 加载时发现重复 Run ID 或无效记录则拒绝整个 Registry。

这是内容完整性校验，不是数字签名；它不能防止同时拥有 Registry 与 Report 写权限的人恶意重写两者。当前实现也不承诺跨进程并发注册的全局唯一性锁。

## Domain 接入

### Retrieval

`cmd/eval-retrieval` 新增：

```bash
go run ./cmd/eval-retrieval \
  -manifest ./benchmarks/retrieval-v1.json \
  -dataset ./benchmarks/retrieval-v1.jsonl \
  -db ./data/hippora.db \
  -out ./artifacts/retrieval-run.json \
  -run-id retrieval-exp-001 \
  -registry ./artifacts/memory-evaluation.jsonl
```

`-run-id` 与 `-registry` 必须同时提供，使用 Registry 时必须指定 `-out`。报告文件仍然拒绝覆盖。

### Consolidation

`RunBenchmarkManifest` 增加可选的共享 Registry 路径参数。原有三参数调用与旧版 Consolidation Registry 保持兼容；传入第四个参数时，会额外向通用 Registry 发布 `consolidation` Run Record。

共享 Registry 应使用独立文件，不能与旧版 Consolidation 专属 Registry 混用。

## 设计边界

- 不合并领域指标定义。
- 不把不同 Dataset Kind 的实验混在同一数据集比较中。
- 不自动做跨领域分数排名。
- 不改写历史报告或旧 Registry 格式。
- Report Artifact SHA-256 用于检测文件变化。
- 当前只提供通用 Registry 原语和两个 Domain 的写入接入；统一 Comparison / Query API 留待下一阶段。

## 测试

覆盖跨 Domain 记录、Synthetic / Human-curated Provenance、重复 Run ID、无效 Dataset Kind、Report 篡改检测，以及 Consolidation Runner 发布共享 Registry 的集成测试。
