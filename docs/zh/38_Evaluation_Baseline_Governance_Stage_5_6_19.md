# Stage 5.6.19 — Evaluation Baseline Governance & Reusable Profiles

## 目标

在 Unified Evaluation Registry 和 Comparison / Repeated Evaluation 之上增加可审计的基准管理与可复用评测策略。Baseline Ledger 和 Run Registry 分开存储：Run Registry 记录每次运行，Baseline Ledger 只记录被明确提升为正式基准的 Run。

## Immutable Baseline Ledger

- 独立 JSONL 文件，Schema：`benchmark-baseline-v1`。
- 每条记录固定 Baseline ID、Domain、Dataset Kind / Version / Fingerprint、源 Run ID、Report SHA-256 和提升时间。
- `promote-baseline` 只接受 Registry 中存在且 Artifact SHA-256 校验通过的 Run。
- 已存在的 Baseline ID 不允许覆盖或重复提升；需要替换基准时创建新的 ID，保留旧记录作为审计历史。
- `verify-baseline` 会重新解析源 Run，比较所有 Provenance 与 Digest，并重新验证 Report Artifact。
- `compare -baseline-ref` 直接引用已提升的 Baseline；每次比较前都会验证 Baseline 与 Artifact。

默认路径：`artifacts/memory-evaluation-baselines.jsonl`。可通过 `-baseline-registry` 覆盖。

### Baseline CLI

```bash
# 将一个已验证的 Run 提升为不可覆盖的 Baseline
go run ./cmd/eval-registry \
  -command promote-baseline \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-id retrieval-synthetic-v1-2026-12 \
  -run-id retrieval-run-001

# 列出 Baseline
go run ./cmd/eval-registry \
  -command list-baselines \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl

# 验证 Baseline 及其 Artifact
go run ./cmd/eval-registry \
  -command verify-baseline \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-id retrieval-synthetic-v1-2026-12

# 使用 Baseline ID 做比较，不必手动复制源 Run ID
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-ref retrieval-synthetic-v1-2026-12 \
  -candidate-run-id retrieval-run-002
```

## Reusable Evaluation Profiles

Profile 是独立 JSON 策略文件，Schema：`evaluation-profile-v1`。它包含：
- `profile_id`：稳定的策略标识。
- `domain`、`dataset_kind`、可选 `dataset_version`：限制适用的评测范围。
- `required_metrics`：要求报告必须包含的指标。
- `comparison_gates`：单次 Baseline / Candidate 比较 Gate。
- `repeated_gates`：多次 Run 的均值与稳定性 Gate。

当前提供示例：
- `configs/evaluation-profiles/retrieval-synthetic-v1.json`
- `configs/evaluation-profiles/consolidation-synthetic-v1.json`

这些示例中的 0 / 1 阈值是宽松的结构和 CI Smoke Test 示例，不是生产质量标准。实际项目应根据业务 SLO、数据集难度和历史分布设定门槛。

### 使用 Profile

```bash
# 使用 Profile 进行单次比较
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-ref retrieval-synthetic-v1-2026-12 \
  -candidate-run-id retrieval-run-002 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json

# 使用 Profile 进行重复评测与稳定性检查
go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids retrieval-run-002,retrieval-run-003,retrieval-run-004 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

`-profile` 与独立 `-gates` 文件不能同时指定，避免 Gate 来源优先级不明确。Profile 的 Domain、Dataset Kind、可选 Dataset Version 和 Required Metrics 必须与所有输入 Run 匹配。Dataset Fingerprint 仍由底层 Compare / Repeated Evaluation 协议严格校验。

## 当前边界

- Baseline Ledger 是追加式文件账本，不提供删除、覆盖或隐式“latest”指针。
- Baseline 记录指向一个已存在的 Run，不复制 Report，也不改变原始 Run。
- Profile 目前是本地 JSON 文件；尚未建立 Profile Registry、签名或远程策略分发。
- Baseline 提升是显式人工操作；CI 只用 synthetic fixture 验证流程，不自动提升真实基准。
- 这套机制不代表真实模型或真实用户数据的性能承诺。

## 测试

覆盖 Baseline 提升、重复 ID 拒绝、Artifact 篡改检测、Baseline Provenance 核验、Profile Schema / Threshold 验证、Profile 与 Run 匹配、单次比较 Gate、重复评测 Gate，以及 CI 中 Baseline / Profile CLI Smoke Test。