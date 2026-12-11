# Stage 5.6.22 — Evaluation Reproduction Engine

## 目标

从 Release Decision Ledger 中读取一条历史决策，先验证 Artifact 与所有源证据，再从原始 Baseline、Candidate Run Reports 和 Evaluation Profile 重新执行现有的 Compare、Repeated Evaluation 与 Release Decision 流程，最后比较原始与重放结果。

本阶段不复制比较、统计或决策算法；重放继续调用现有实现：
- `compareRegisteredRuns`
- `summarizeRegisteredRuns`
- `releaseRegisteredRuns`
- `CompareSnapshots`、`SummarizeSnapshots`、`DecideRelease`

## CLI

```bash
go run ./cmd/eval-registry \
  -command reproduce-release \
  -registry artifacts/memory-evaluation.jsonl \
  -baseline-registry artifacts/memory-evaluation-baselines.jsonl \
  -decision-ledger artifacts/release-decisions.jsonl \
  -decision-id <decision-id>
```

默认报告路径：`artifacts/reproductions/<decision-id>.json`。可通过 `-reproduction-report` 指定路径。报告使用独占创建，拒绝覆盖已有文件。

## 状态

| Status | 含义 |
| --- | --- |
| `IDENTICAL` | 完整重放成功，原始与重放 Release Artifact 的决策和捕获证据完全一致。 |
| `DIFFERENT` | 输入证据可用且重放成功，但决策或捕获证据不同。 |
| `NOT_REPRODUCIBLE` | Artifact、Profile、Baseline 或 Run Report 缺失、哈希不匹配、无法读取或无法重放。 |

`IDENTICAL` 返回退出码 0；其他状态返回非零。所有状态均会尝试写出不可覆盖的报告。

## 完整性与边界

1. 通过 Ledger 定位 Artifact，并验证 Artifact SHA-256、Schema、Decision ID。
2. 验证 Baseline Report、Evaluation Profile 和每个 Candidate Run Report 的 SHA-256。
3. 重新加载 Baseline Registry 与 Run Registry，重新验证 provenance。
4. 使用原始 Repeated Summary 中的 Run ID 顺序重新运行比较、重复评测和 Release Decision。
5. 比较完整 Release Artifact，而不只是 APPROVED / REJECTED / INCONCLUSIVE 状态。

这是一种**离线决策重放**：它重新计算存储报告上的评测指标与门禁，不会重新调用原始 LLM、Agent、Embedding 模型或外部服务，也不能证明模型生成过程可重复。重放依赖原始 Registry、Profile 和 Report 文件仍可访问；请保持运行时工作目录和路径解析一致。

哈希校验可检测意外变化，但不是数字签名、可信时间戳或抵御拥有文件写权限的恶意管理员的防篡改系统。CI 使用 synthetic fixtures，只验证工程链路，不代表真实用户记忆或生产模型效果。

## Stage 5.6.23 — 重放诊断

Reproduction Report schema 升级为 `release-reproduction-report-v2`，新增：

- `differences`：字段级差异列表，包含 JSON Path、差异类型（`ADDED` / `REMOVED` / `CHANGED`）及原始值、重放值。
- `differences_truncated`：差异超过 100 项时置为 true，避免报告无限膨胀。
- 稳定的 `reason_code`：用于区分 Artifact 未找到/哈希错误/Schema 不支持、Baseline/Profile/Run 证据不可用或哈希错误、Registry 错误及重放执行失败。

差异比较基于 JSON 序列化后的 Release Artifact，并排除派生字段 `decision_id`。数组按原始顺序比较；JSON 对象键按字典序遍历，以保证输出稳定。差异值是评测证据字段，不应把报告当作脱敏后的公开材料。

常用错误码：
- `DECISION_NOT_FOUND`
- `ARTIFACT_HASH_MISMATCH`
- `ARTIFACT_SCHEMA_UNSUPPORTED`
- `BASELINE_EVIDENCE_UNAVAILABLE` / `BASELINE_HASH_MISMATCH`
- `PROFILE_EVIDENCE_UNAVAILABLE` / `PROFILE_HASH_MISMATCH`
- `RUN_EVIDENCE_UNAVAILABLE` / `RUN_HASH_MISMATCH`
- `REGISTRY_EVIDENCE_UNAVAILABLE`
- `REPLAY_EXECUTION_FAILED`

补充错误码：
- `ARTIFACT_UNAVAILABLE` / `ARTIFACT_INVALID`
- `PROFILE_SCHEMA_UNSUPPORTED`

`DECISION_NOT_FOUND` 仅用于 Ledger 中缺少目标 Release Decision；Baseline 或 Run Registry 中的引用缺失归入 `REGISTRY_EVIDENCE_UNAVAILABLE`，避免把不同证据层级混为一谈。


## Stage 5.6.24 — Reproduction History & Query

每次 `reproduce-release` 成功写出不可覆盖的 Reproduction Report 后，会追加一条 JSONL History Record。History 与 Release Decision Ledger 分离：前者记录“重放尝试”，后者记录“发布决策”。

### CLI

```bash
go run ./cmd/eval-registry -command reproduction-history -reproduction-registry artifacts/reproduction-history.jsonl -decision-id <decision-id> -reproduction-status IDENTICAL
go run ./cmd/eval-registry -command inspect-reproduction -reproduction-registry artifacts/reproduction-history.jsonl -reproduction-id <reproduction-id>
go run ./cmd/eval-registry -command verify-reproduction -reproduction-registry artifacts/reproduction-history.jsonl -reproduction-id <reproduction-id>
```

### Registry 记录

记录包含 `reproduction_id`、`original_decision_id`、`status`、`reason_code`、`report_path`、`report_sha256` 和 `recorded_at`。`reproduction_id` 由报告 SHA-256 与记录时间共同派生，因此即使两次重放产生完全相同的报告，也能作为不同尝试登记；`report_sha256` 单独保存报告原始字节的摘要，报告不需要包含自引用 ID。

Registry 只追加、不覆盖。查询支持 Decision ID 和 Status 过滤。验证会重新计算报告 SHA-256，并检查报告 Schema、Decision ID、Status、Reason Code 是否与 Registry 一致。

### 完整性边界

这是本地单写入者场景的 append-only JSONL 记录。重复 ID 检查采用 load-then-append，不提供跨进程并发事务保证。SHA-256 用于检测报告变化，不是数字签名或恶意管理员防篡改机制。报告路径仍依赖调用时的文件系统布局；移动报告后需要同步处理归档策略，不能把 Registry 视为自包含归档。


## Stage 5.6.25 — Reproduction History Integrity Audit

新增只读全量审计命令：

```bash
go run ./cmd/eval-registry \
  -command verify-reproduction-history \
  -reproduction-registry artifacts/reproduction-history.jsonl
```

该命令先验证 JSONL Registry 的结构、Schema 和重复 ID，再逐条验证引用的 Reproduction Report：文件可读取、SHA-256 匹配、Report Schema 受支持，并且 Decision ID、Status、Reason Code 与 Registry 记录一致。

输出包含 `total`、`verified`、`failed` 和逐条 `failures`。Registry 结构损坏时命令直接报错；Registry 可解析但存在报告完整性失败时，仍输出审计摘要并以非零退出码结束。审计不会修改 Registry 或报告。

该命令适合 CI、归档前检查和定期完整性巡检。它只验证 Registry 当前引用的报告，不验证 Registry 本身是否曾被有权限的操作者重写；SHA-256 也不是签名或防恶意篡改机制。CI 使用 synthetic fixture。


## Stage 5.6.26 — Reproduction Archive & Lifecycle

新增独立归档目录和 JSONL Manifest。归档命令会先验证源 History Registry 及每一份源报告，再将报告复制到归档目录，文件名使用稳定的 `reproduction_id.json`，并在 `manifest.jsonl` 记录原 Decision ID、Status、Reason Code、报告相对文件名、SHA-256 和 RecordedAt。

```bash
go run ./cmd/eval-registry \
  -command archive-reproduction-history \
  -reproduction-registry artifacts/reproduction-history.jsonl \
  -reproduction-archive artifacts/reproduction-archive
go run ./cmd/eval-registry \
  -command verify-reproduction-archive \
  -reproduction-archive artifacts/reproduction-archive
```

归档是复制，不移动、不删除源报告，也不重写原始 History Registry。重复执行是幂等的：相同 ID 和摘要会计为已归档；同 ID 对应不同摘要或目标文件内容冲突时会失败。归档目标文件采用独占创建，归档清单只追加。验证命令检查 Manifest 结构、重复 ID、报告可读性、SHA-256、Schema 和身份字段，并在发现损坏时返回非零退出码。

Manifest 使用归档目录内的相对文件名，整个目录可以作为一个归档单元复制。当前不提供自动删除源文件、清理策略、跨进程锁或远程对象存储；归档目录应由用户自行备份。SHA-256 是完整性校验，不是签名或防恶意篡改保证。CI 使用 synthetic fixtures。


## Stage 5.6.27 — Archive Snapshot Provenance

归档时现在会额外生成不可覆盖的快照文件：

`snapshots/<source-registry-sha256>.json`

快照记录：
- Archive ID（由归档时源 Registry 原始字节的 SHA-256 派生）
- 创建时间、源 Registry 路径和 SHA-256
- 本次快照包含的 Reproduction ID 列表
- 每条记录对应的归档相对文件名、报告摘要及身份字段

同一个 Registry 字节快照重复归档时复用既有快照；若相同 Archive ID 对应不同内容则拒绝覆盖。Registry 后续追加新记录会产生新的快照 ID，不会使旧快照失效。归档验证会检查快照 Schema、ID/文件名关系、记录列表一致性，以及快照引用的报告是否仍存在于归档清单中。

注意：快照保存的是归档时 Registry 的摘要和记录清单。验证过程不要求原始 Registry 文件仍然存在，因此不能据此证明源 Registry 当前内容未变化，也不能将 SHA-256 当作签名或可信时间戳。



## Stage 5.6.28 — Archive Restore & Portability Verification

新增归档检查与安全恢复能力：

```bash
# 查看归档记录、完整性结果和 Registry 快照摘要
go run ./cmd/eval-registry \
  -command inspect-reproduction-archive \
  -reproduction-archive artifacts/reproduction-archive

# 恢复归档中的全部报告
go run ./cmd/eval-registry \
  -command restore-reproduction-history \
  -reproduction-archive artifacts/reproduction-archive \
  -restore-dir artifacts/restored-reproductions

# 只恢复指定记录（逗号分隔）
go run ./cmd/eval-registry \
  -command restore-reproduction-history \
  -reproduction-archive artifacts/reproduction-archive \
  -restore-dir artifacts/restored-selected \
  -reproduction-ids <reproduction-id>
```

恢复前会执行完整归档验证；只要有报告验证失败，就拒绝恢复。恢复目标目录必须不存在，防止覆盖已有文件。实现先写入目标目录同级的临时 staging 目录，全部报告写入成功后再通过目录重命名发布，失败时清理 staging，避免留下半成品。省略 `-reproduction-ids` 表示恢复全部报告；指定 ID 时仅恢复对应报告，并拒绝未知或重复 ID。

归档清单中的报告文件名必须严格匹配 `<64位十六进制 reproduction_id>.json`，避免将不可信清单内容解释为路径。恢复仅输出报告文件，不会重建原始 Reproduction History Registry，也不会恢复原始 Source Registry 字节。

可移植性由 CI 验证：将整个归档目录移动到另一个路径后，仍可检查并恢复报告。归档 manifest 与 snapshot 使用归档目录内部相对路径；快照中的 `source_registry_path` 仅用于 provenance 说明，不是恢复所需路径。恢复结果不包含 Registry 的原始字节，因此不能宣称是原始 Registry 的精确还原。

该实现面向单机本地文件系统。临时目录与目标目录位于同一父目录，以利用同一文件系统内的目录重命名；不提供跨文件系统复制原子性、跨进程锁或远程对象存储。

## Stage 5.6.29 — Restore Provenance Manifest & Verification

每次恢复现在会在目标目录生成 `restore-manifest.json`，记录：
- Restore Manifest Schema Version 与 UTC 创建时间；
- 来源 Archive Manifest 的 SHA-256；
- 每个恢复的 Reproduction ID、文件名及恢复后文件的 SHA-256。

可以在不访问原始 Archive 的情况下验证恢复结果：

```bash
go run ./cmd/eval-registry \
  -command verify-restored-reproduction-history \
  -restore-dir artifacts/restored-reproductions
```

验证器检查 Manifest Schema、来源摘要格式、重复 ID、受限文件名、报告文件存在性及 SHA-256，并返回 total / verified / failed / failures。CI 覆盖恢复后验证及报告被篡改时的失败路径。

Restore Manifest 是可审计的完整性清单，不是数字签名。来源 Archive Manifest 的摘要只能标识恢复时读取到的清单字节；如果攻击者能同时修改恢复报告和 Restore Manifest，SHA-256 本身不能提供真实性或防篡改保证。

## Stage 5.6.30 — Restore Identity & Provenance Verification

恢复清单进一步扩展为可独立核验的来源记录。每个恢复项除文件名和 SHA-256 外，还包含原始 Decision ID、Status、Reason Code、RecordedAt。

`verify-restored-reproduction-history` 现在会：
1. 校验恢复文件 SHA-256；
2. 解析 Reproduction Report，校验 Schema、Decision ID、Status 和 Reason Code；
3. 解析原始 RecordedAt，并按 History Registry 的规则重新计算 Reproduction ID（报告摘要 + UTC RFC3339Nano 时间）；
4. 拒绝身份字段被修改、时间格式非法、Status 非法或 ID 与来源信息不匹配的记录。

因此，恢复目录不再只是“若干哈希正确的 JSON 文件”，而是包含足以重新验证 Reproduction History 身份关系的元数据。测试覆盖篡改恢复清单中的 Status 后验证失败。

边界：该验证只能证明报告与恢复清单内部记录一致，不能证明恢复清单最初由可信主体签发。攻击者若能同时重写报告和清单，仍可重新计算哈希；没有数字签名或外部可信锚点时，不提供真实性保证。

## Stage 5.6.31 — Restore Directory Strict Integrity

恢复目录验证现在同时检查目录结构，而不只检查清单引用的文件：
- `restore-manifest.json` 必须是普通文件，拒绝符号链接；
- 所有恢复报告必须是普通文件，拒绝符号链接及其他非普通文件；
- 拒绝 Manifest 未登记的额外目录项，避免恢复目录混入未受校验的报告或其他内容；
- 每个 Manifest 记录仍需通过 SHA-256、Report 身份及 Reproduction ID 验证。

新增测试覆盖未登记文件和符号链接报告。该策略让恢复目录的内容集合与 Manifest 保持严格一致。

## Stage 5.6.32 — Archive Directory Strict Integrity

归档验证现在会先检查整个目录结构，再读取和验证 Manifest / Report / Snapshot：

- Archive 根路径必须是真实目录；Manifest 必须是普通文件。
- snapshots 目录必须是真实目录，拒绝符号链接。
- 根目录只允许 Manifest、Snapshot 目录和符合 Reproduction ID 命名规则的报告文件。
- Snapshot 目录只允许符合 Archive ID 命名规则的普通 JSON 文件。
- 拒绝未登记的额外文件、目录、符号链接及其他非普通文件。
- 验证在读取归档内容前执行，避免通过 symlink 跟随读取外部文件。

这属于目录结构与文件类型完整性检查，不提供数字签名或来源真实性保证。


## Stage 5.6.33 — Archive Manifest-to-Directory Exact Set Integrity

归档验证现在要求 Manifest 与归档根目录中的报告文件集合完全一致：

- 每个 Manifest 记录都必须有且仅有对应的 `<reproduction_id>.json` 文件。
- 根目录中即使文件名符合 64 位 Reproduction ID 规则，只要没有对应 Manifest 记录，也会被拒绝。
- Manifest 引用的报告文件缺失时，在读取报告内容前直接判定归档结构无效。
- 该检查与 Stage 5.6.32 的文件类型 / symlink 检查配合，避免仅凭合法命名就将未登记文件视为归档内容。

新增测试覆盖“合法格式但未登记的报告文件”和“Manifest 报告文件缺失”。这仍是本地归档结构及完整性验证，不提供数字签名或来源真实性保证。


## Stage 5.6.34 — Archive Snapshot Provenance Integrity

归档快照验证现在对快照内容执行完整的来源字段一致性校验：

- 快照目录至少包含一个快照；拒绝空快照目录。
- 校验 Archive ID 为有效的 64 位十六进制值，并与文件名、Source Registry SHA-256 一致。
- 校验 CreatedAt 非零、Source Registry Path 非空，以及快照记录列表非空且长度一致。
- 每条快照记录必须与当前 Archive Manifest 中对应记录的全部字段一致，不再只比较报告文件名和 SHA-256。
- 拒绝快照中重复的 Reproduction ID、未登记 ID，以及身份元数据被修改的记录。

测试覆盖快照 Decision ID 被篡改和快照文件缺失。该校验确保快照与当前归档证据保持内部一致，但不提供签名、可信时间戳或来源主体认证。


## Stage 5.6.35 — Archive Reproduction Identity Derivation

归档验证现在会从 Manifest 中的报告 SHA-256 与 RecordedAt 重新计算 Reproduction ID：

`SHA256(report_sha256 + "\n" + UTC(RecordedAt).RFC3339Nano)`

- RecordedAt 必须是有效的 RFC3339Nano 时间。
- 重新计算的 ID 必须与 Manifest 中的 Reproduction ID 完全一致。
- 校验在报告摘要和报告身份字段通过后执行；失败会计入逐条归档验证结果。
- 新增测试：同时篡改 Manifest 与 Snapshot 中的 RecordedAt，保持两者字段一致，但不更新 Reproduction ID，验证必须失败。

该校验补齐归档层的身份派生关系，与 Restore 验证采用相同规则。它仍然是内部一致性校验，不提供数字签名、可信时间戳或来源主体认证。


## Stage 5.6.36 — Restore Root and Manifest Structural Integrity

Restore 验证现在在读取 Manifest 前校验输出根路径，并加强 Manifest 结构约束：

- 输出路径必须非空，且必须是实际目录；拒绝符号链接根目录。
- Restore Manifest 必须具有非零 CreatedAt。
- Restore Manifest 必须至少包含一条记录，拒绝空记录集。
- 新增测试覆盖空路径、符号链接根目录、空 Records 和零 CreatedAt。

这些检查防止将任意目录别名或结构上空洞的 Manifest 误判为有效 Restore。它们仍属于结构与一致性校验，不构成数字签名或真实性证明。


## Stage 5.6.37 — Archive Manifest Record Schema Integrity

归档 Manifest 加载阶段现在会拒绝结构或字段不合法的记录：

- Report SHA-256 必须是 64 位有效十六进制摘要。
- OriginalDecisionID 必须非空。
- Status 必须属于已定义的三种 Reproduction 状态。
- RecordedAt 必须是有效 RFC3339Nano 时间。
- 保留 SchemaVersion、ReproductionID、ReportFile 和重复 ID 校验。

新增回归测试覆盖错误摘要、空决策 ID、未知状态和非法时间戳。上述校验发生在归档报告读取和快照对齐之前，防止无效 Manifest 记录进入后续验证流程。


## Stage 5.6.38 — Archive Snapshot Coverage Integrity

归档验证现在要求 Manifest 中的每一条 Reproduction 记录，至少被一个 Registry Snapshot 完整覆盖。

- 校验 Snapshot 时记录已覆盖的 Reproduction ID。
- 所有 Snapshot 校验完成后，逐条确认 Manifest 记录均已被覆盖。
- 缺少覆盖的记录会导致 Archive verification 失败。
- 多个 Snapshot 允许包含相同记录；覆盖要求是至少一次，不要求每个 Snapshot 都包含全部记录。

新增回归测试：构建包含两条 Reproduction 记录的归档，篡改 Snapshot，同时删除其中一条记录及其 ID，验证归档检查能够发现覆盖缺口。

该校验保证 Archive Manifest 与 Snapshot 集合之间具有完整的引用覆盖关系；不代表对原始 Registry 文件内容进行密码学真实性认证。


## Stage 5.6.39 — Archive Manifest Reason Code Integrity

Archive Manifest records now require a non-empty `reason_code` in addition to the existing schema, identity, digest, status, and timestamp checks.

- Whitespace-only reason codes are rejected while loading the manifest, before report verification or snapshot alignment.
- A regression case mutates a valid record's reason code to whitespace and confirms archive verification rejects the malformed manifest.
- The rule preserves the report-to-manifest identity check: a valid reason code must still match the archived Reproduction Report.

This is schema and internal-consistency validation. It does not authenticate who created or modified the archive.


## Stage 5.6.40 — Archive JSON Strict Parsing Integrity

归档 Manifest 与 Registry Snapshot 现在采用严格 JSON 解析：

- 拒绝同一个 JSON 对象中出现重复 Key，避免解析器对重复字段采用覆盖语义。
- 拒绝结构体 Schema 未声明的未知字段，避免归档内容携带未受验证的元数据。
- 拒绝单个 JSON 文档后出现额外 JSON 值。
- 严格规则覆盖 Manifest JSONL 每一行，以及 Snapshot 对象和其中嵌套的 Manifest Record。
- 新增回归测试覆盖 Manifest / Snapshot 的重复 Key、未知字段，以及尾随 JSON 值。

该阶段收紧归档输入格式，不改变 Archive Schema Version 或生命周期。此类解析与一致性校验仍不构成数字签名、来源主体认证或防恶意管理员篡改保证。


## Stage 5.6.41 — Archive Reproduction Report Strict Parsing

Archive verification now parses each archived Reproduction Report with the same strict JSON rules as its Manifest and Registry Snapshots:

- Duplicate object keys are rejected.
- Unknown fields are rejected.
- Additional JSON values after the report document are rejected.
- Report schema and identity consistency checks continue to run after strict decoding.

Regression tests cover duplicate keys, unknown fields, and trailing JSON values in Reproduction Report payloads. This prevents ambiguous report interpretation during archive verification without changing the report or archive schema versions.

These checks provide parsing and internal-consistency guarantees only; they do not provide digital signatures, source-actor authentication, or protection against a malicious administrator.


## Stage 5.6.42 — Restore Evidence Strict Parsing

Restore verification now applies strict JSON parsing to the Restore Manifest and every restored Reproduction Report. Archive inspection also uses strict parsing for Registry Snapshots, matching the archive verifier.

- Duplicate object keys, unknown fields, and trailing JSON values are rejected in the Restore Manifest.
- Restored Reproduction Reports reject duplicate keys, unknown fields, and trailing JSON values after their SHA-256 is verified.
- Snapshot inspection no longer uses a permissive JSON decoder.
- Regression tests cover ambiguous Restore Manifest inputs and a restored Report whose digest is updated to match its ambiguous bytes, ensuring parsing—not merely hash mismatch—rejects it.

No Restore Manifest, Report, or Archive schema version changes. These checks establish strict parsing and internal consistency, not signatures or authenticity.

## Stage 5.6.43 — Restore Manifest Record Schema Integrity

Restore verification now rejects Restore Manifest records whose Reason Code is empty or whitespace-only. This aligns restored evidence validation with the Archive Manifest schema rule and prevents a structurally incomplete record from being accepted merely because its report carries the same empty value.

A regression test restores a valid archive, changes the Restore Manifest Reason Code to whitespace, and confirms that verification reports the record as failed.

This is schema and internal-consistency validation only. It does not provide signatures, source-actor authentication, or protection against an administrator who can rewrite both reports and manifests.

## Stage 5.6.44 — Restore Manifest Reason Code Boundary Coverage

扩展 Restore Manifest Reason Code 的回归测试边界：分别验证空字符串和仅包含空格、制表符及换行符的值都会被拒绝。两种输入均通过真实 Archive → Restore 流程生成合法恢复目录后再篡改 Manifest，确保测试验证的是 Restore schema 校验，而不是无效 fixture。

本阶段仅补齐 Stage 5.6.43 已实现规则的独立边界覆盖，不改变运行时行为、Manifest Schema Version 或恢复流程。
