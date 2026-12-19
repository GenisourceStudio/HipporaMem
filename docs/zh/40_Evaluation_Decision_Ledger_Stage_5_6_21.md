# Stage 5.6.21 — Evaluation Decision Ledger & Reproducibility

## 目标

为每一次 Release Decision 生成不可覆盖的 JSON Artifact，并将其摘要追加到独立 JSONL Ledger。历史决策可查询、检查和验证；验证时重新检查决策 Artifact、Baseline 报告、候选 Run 报告和 Evaluation Profile 的 SHA-256。

## 持久化模型

- `ReleaseArtifact`：保存 Decision、Baseline 引用、候选 Run 报告路径与摘要、Profile 路径与摘要、Comparison、Repeated Summary 及 Gate Failures。
- `ReleaseLedgerRecord`：保存 Decision ID、状态、Artifact 路径、Artifact SHA-256 和记录时间。
- Decision ID 由规范化后的决策证据 JSON 计算；相同证据产生相同 ID。
- Artifact 使用 `O_EXCL` 创建，禁止覆盖；Ledger 仅追加，拒绝重复 Decision ID。
- Release Ledger 与既有 Run Registry / Baseline Registry 分离，不改变它们的 schema。

## CLI

发布决策时自动持久化：

```bash
go run ./cmd/eval-registry \
  -command release \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-ref retrieval-synthetic-v1 \
  -run-ids run-002,run-003,run-004 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

可选参数：

- `-decision-ledger`：Ledger 路径，默认 `artifacts/release-decisions.jsonl`。
- `-decision-artifact`：Artifact 路径；默认按 Decision ID 写入 `artifacts/releases/`。

查询历史：

```bash
go run ./cmd/eval-registry -command release-history
```

检查并验证一条决策：

```bash
go run ./cmd/eval-registry \
  -command verify-release \
  -decision-id <decision-id>
```

`inspect-release` 同样执行完整完整性验证后输出证据。Release 的 APPROVED / REJECTED / INCONCLUSIVE 状态都会被记录；只有 APPROVED 返回零退出码。

## 验证范围与边界

验证会检查 Ledger 引用的 Artifact SHA-256、Artifact 内 Decision ID、Profile SHA-256、Baseline 报告 SHA-256，以及每个候选 Run 报告 SHA-256。若任何源文件被修改或不可访问，验证失败。

这是一套本地文件完整性与证据引用验证机制，不是数字签名或防恶意管理员篡改的可信时间戳系统。文件路径仍依赖原执行环境；迁移归档时应保持 Artifact、Profile 和报告文件可访问。当前不引入数据库或服务端审批系统。
