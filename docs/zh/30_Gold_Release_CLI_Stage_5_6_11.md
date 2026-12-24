# Stage 5.6.11 — Annotation Review 与 Gold Release CLI

## 目标

将 Stage 5.6.8–5.6.10 的标注、裁决、Gold Dataset 构建与来源验证 API 接入离线命令行。该 CLI 不调用 LLM、不连接 HipporaMem 主数据库，也不上传标注数据。

## 命令

### 1. 生成双人标注 Review

```bash
go run ./cmd/eval-consolidation \
  -annotation-review ./artifacts/annotation-review.json \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl
```

- Source Dataset 使用现有 JSONL 格式。
- Annotations 使用 JSONL，每个 case 必须恰好有两名不同标注者的记录。
- 输出包含每个 Case 的一致性与分歧字段。
- Review 不会自动解决分歧。

### 2. 构建并发布 Gold Release

```bash
go run ./cmd/eval-consolidation \
  -gold-release ./artifacts/gold-v1 \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl \
  -adjudications ./private/adjudications.json \
  -gold-version gold-v1 \
  -released-at 2026-12-11T00:00:00Z
```

Adjudications 是 JSON 数组；没有争议时可以使用空数组 `[]`。存在争议时，必须为每个争议 Case 提供显式裁决。发布时间必须通过 RFC3339 参数显式指定，避免命令执行时间导致发布元数据不可复现。

Release 目录包含：
- `dataset.json`：最终 Gold Dataset。
- `manifest.json`：版本、Fingerprint、来源 Dataset 身份、Annotation / Adjudication SHA-256、质量摘要与 Release ID。

CLI 不会将原始 Annotation / Adjudication 复制进 Release 目录。真实标注证据默认由维护者在本地安全保存。

### 3. 验证 Release 与完整来源链

```bash
go run ./cmd/eval-consolidation \
  -verify-gold-release ./artifacts/gold-v1 \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl \
  -adjudications ./private/adjudications.json
```

验证过程重新计算来源 Dataset Fingerprint、标注与裁决 SHA-256，并根据原始证据重新构建 Gold Dataset，确保其 Fingerprint 与 Manifest 一致。仅验证发布包自身时，应调用底层 `VerifyGoldRelease`；CLI 的完整验证路径要求提供原始证据。

## 输入约束与安全边界

- 三种操作 `-annotation-review`、`-gold-release`、`-verify-gold-release` 互斥。
- Annotation 文件为 JSONL；Adjudication 文件为 JSON 数组。
- 只允许两名独立标注者；重复标注、缺失标注、未解决分歧、多余裁决均拒绝。
- Gold Release 不覆盖已有目录；修订必须发布新目录与新版本。
- 本地文件只读权限仅用于防止误修改，不是密码学签名或绝对不可变存储。
- CI 使用合成 fixture 验证 CLI，不代表已有真实人工 Gold Dataset，也不接触用户私有数据。
