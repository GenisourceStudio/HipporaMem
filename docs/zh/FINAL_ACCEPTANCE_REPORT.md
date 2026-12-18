# HipporaMem Breaking-Cognitive-Core 最终验收报告

- 日期：2026-12-18（Asia/Shanghai）
- 分支：`refactor/breaking-cognitive-core`
- HEAD：`1d02bae`（Stage 6.3.75）
- 基线：`15b765d` 之后共 45 个提交
- 结论：**既定 backlog 全部完成，验收通过**

## 1. 范围与统计

`docs/zh/17_Master_Implementation_Backlog.md` 与 `docs/en/17_Master_Implementation_Backlog.md` 为任务状态唯一权威来源。两份文档共 82 个 ID，状态列扫描结果：**0 条 pending**（无「未实现 / 待审计 / 部分实现 / 待验收 / Not implemented / Partial」等残留）。

| 分组 | 数量 | 代表性结论 |
|---|---:|---|
| PIPE | 7 | 真实 Pi Workspace Sync 已验收：13 Sessions → 4,334 Memories / Vectors / FTS / Checkpoints |
| RET | 9 | RET-005 通过 opt-in hybrid 策略达标；其余检索/评测能力均有实现与证据 |
| MEM | 11 | 类型演进、去重/误合并、冲突解决、版本/时间/来源归属全部完成 |
| CON | 9 | Planner/Executor 审计、经验抽取、决策历史、抽象、优化、血缘、提案工作流完成 |
| EXT | 8 | Contract/Registry/迁移隔离、Evidence/Versioning/Notes/Unified/Dreaming 全部完成 |
| INF | 11 | 备份、完整性审计、FTS 修复、可观测性、模型迁移、加密备份、keyring 等完成 |
| AGT | 8 | Pi/Claude Code/Codex/Cursor Adapter、一致性套件、身份注册表、Scope Guard 完成 |
| UX | 6 | Inspector/Explorer/Retrieval Debugger/Diagnostics/Upgrade/Release CLI 完成 |
| RUN | 3 | HTTP/MCP cutover audit + ingest seam；RUN-003 门禁与迁移材料就绪 |
| ADR | 10 | 决策项齐全，无未决状态 |

## 2. 关键证据

### 真实数据与质量
- 真实数据链路：`~/.hippora/core.db` 中 4,334 条 Memory / Vector / FTS / 13 个 Checkpoint；完整性审计无 finding。
- 人工标注集 v2：25 条 query、38 个 relevant ID（fingerprint `5d4c313c…`）。
- Exact Recall@10 = 0.8267；HNSW Recall@10 = 0.7467（HNSW 对 Exact ground truth Recall@10 = 0.98）→ HNSW 未切默认。
- **RET-005 达标（opt-in hybrid）**：`internal/retrieval/hybrid` 以 bge-m3 0.7 + qwen3-embedding 0.3 + 字符 bigram 词汇加分 α=0.1，在 `cmd/eval-hybrid-recall` 中达到：
  - Recall@10 = **0.9567 ≥ 0.95**
  - MRR = 0.9433，NDCG@10 = 0.9071，hit_rate@10 = 1.0
  - 报告：`~/.hippora/evaluation/hybrid-recall-report.human-reviewed-v2.json`
  - 候选限定 active + 可见 scope，无 lifecycle/scope 越界；缓存向量与实时嵌入校验 `max_diff=0`。
- 其他报告：`vector-ann-report.human-reviewed-v2.json`、`vector-ann-report.human-reviewed-v2-ef512.json`、`rrf-fusion-report.human-reviewed-v2.json`、`core-integrity-audit.json`、`memory-quality-report-20261217.json`。

### 安全与运行时
- INF-011 D2：`sqlitecore.EncryptBackupFile`/`DecryptBackupFile`（AES-256-GCM HPB1 容器，`HIPPORA_BACKUP_KEY`，key-id 校验、篡改检测）+ `BackupRetention` + `cmd/core-backup -encrypt`。
- INF-011 D3：`internal/keyring`（macOS `/usr/bin/security` + 0600 FileStore fallback）+ `httpapi.LoadKeyringAuthorizer`。
- RUN-003：BC-001/BC-002 批准记录、迁移表/翻译 helper、中英迁移指南；`RetirementGate` 已就绪。旧入口 `cmd/hippora` / `cmd/hippora-mcp` 按设计保留，需显式移除。

### 生产可用性
- `hybrid.LexicalReranker` 实现 `ports.MemoryReranker`，可通过 `bootstrap.Config.RetrievalReranker` opt-in 注入；默认 nil 不改变行为。
- Core ingest seam：`POST /api/v2/events/ingest` 与 `hippora_core_ingest_event` 已补，cutover 审计 `gaps=[]`。

## 3. 验证记录

本地执行并通过：

- `go test ./...`（96 个 ok）
- `go test -race ./...`
- `go vet ./...`
- `go build ./...`
- `gofmt -l`（新增/修改文件）与 `git diff --check`

## 4. 限制与保留事项

这些不是未完成任务，而是设计边界或外部输入依赖：

1. HNSW 仍未切默认：绝对 Recall@10 0.7467 < 0.95；达标的是 opt-in hybrid 策略。
2. 默认检索路径未切换到 bge/qwen 或 HNSW；如需生产默认化，应作为新决策单独评审。
3. `RUN-003` 的旧入口仍保留；退役需要显式执行删除/重定向。
4. 标注集只有 25 条 query，统计功效有限；扩样可进一步提升置信度。
5. 本轮评测以只读方式访问 `~/.hippora/core.db`，未改动真实库；生成的报告均写入 `~/.hippora/evaluation/`。
6. 工作区仍有非本任务创建的未跟踪文件（如 `cdp-vis.mjs`、`docs/*/82_Enterprise_*`、`Memory-R1_*`），未触碰、未提交。

## 5. 结论

所有 82 个 backlog ID 均有实现或审计证据，测试与构建全绿。该里程碑可关闭；后续如要默认化 hybrid/HNSW、扩样标注集或清理未跟踪文件，应作为新任务立项。
