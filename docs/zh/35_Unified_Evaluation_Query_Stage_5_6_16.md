# Stage 5.6.16 — Unified Evaluation Query & Artifact Verification

## 目标

为共享 Memory Evaluation Registry 增加稳定查询入口与报告完整性检查。此阶段不改变 Registry JSONL Schema，也不读取或修改 HipporaMem 记忆数据库。

## API

新增 `internal/benchmark/query.go`：

- `RunFilter`：按 Domain、Dataset Kind、Dataset Version、Runner Version 过滤。
- `QueryRegistry`：读取并完整校验 Registry，返回按 RecordedAt、RunID 稳定排序的记录。
- `FindRun`：按 Run ID 精确定位唯一实验。
- `InspectRun`：在返回实验信息前验证 Report SHA-256。

过滤字段为空时不参与过滤。Dataset Kind 一旦提供必须是 `synthetic` 或 `human_curated`。查询不会跳过损坏行或部分返回结果。

## CLI

新增 `cmd/eval-registry`：

```bash
# 列出全部实验
go run ./cmd/eval-registry -registry ./artifacts/memory-evaluation.jsonl

# 按领域和数据集版本过滤
go run ./cmd/eval-registry -command list -domain retrieval -dataset-version retrieval-v1

# 查看实验并验证 Report
go run ./cmd/eval-registry -command inspect -run-id retrieval-exp-001

# 仅执行验证（输出同样包含验证状态）
go run ./cmd/eval-registry -command verify -run-id retrieval-exp-001
```

## 安全与边界

- Inspect / Verify 必须在读取成功结果前重新计算 Report SHA-256。
- Report 缺失或摘要不匹配时返回错误，不输出“已验证”结果。
- 不提供 Registry 修改、删除或覆盖命令。
- 不混淆 Retrieval 与 Consolidation 指标，也不进行跨领域排名。
- 此阶段提供统一 Query / Inspect / Verify；领域指标 Adapter、同领域比较和 Regression Gate 保持独立演进。

## 测试

覆盖多条件过滤、确定性排序、Run ID 查找、缺失 Run、Artifact 篡改检测和非法 Dataset Kind 过滤。
