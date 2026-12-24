# HipporaMem Breaking-Cognitive-Core 最终验收报告

- 日期：2026-12-18（Asia/Shanghai）
- 分支：`refactor/breaking-cognitive-core`
- HEAD：`b69291d`（含 2026-12-19 增补；见附录 A）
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
6. 工作区仍有非本任务创建的未跟踪文件（`cdp-vis.mjs`、`docs/*/82_Enterprise_PRD.md`、`docs/*/企业机密数据文档`、`Memory-R1_images/`、`Memory-R1_论文中文翻译.md`）。2026-12-19 复核：均为企业版 PRD/安全文档、论文资料、CDP 调试脚本等**与本里程碑无关的其他工作**，**未触碰、未提交、未加入 .gitignore**；归属留给相应工作负责人（如需可在后续提交中处理）。

## 5. 结论

所有 82 个 backlog ID 均有实现或审计证据，测试与构建全绿。该里程碑可关闭；后续如要默认化 hybrid/HNSW、扩样标注集或清理未跟踪文件，应作为新任务立项。


---

## 附录 A（2026-12-19 增补）：cross-encoder reranker + Core HTTP 向量 route

最终验收后，按用户授权继续把「跨模型 reranker 检索」做到了可配置的 Core HTTP 运行时路径，并做了全量 25 条 HTTP 复测（HEAD `b69291d`，在 `e7984c7` 之后共 6 个提交）。

### A.1 新增能力
- `internal/adapters/crossencoder`：`ports.MemoryReranker` 的 HTTP 客户端；`scripts/reranker_service.py`：本地 CrossEncoder 服务（`BAAI/bge-reranker-v2-m3`）；`cmd/eval-reranker-recall`：可复现评测 CLI。
- `coreruntime.Options.Vector`：为 Core HTTP 运行时增加语义向量 route（sqlitevector + vectorroute + metadata routes，memory service 挂 vectorIndexer）；`config.CoreServerConfig.VectorEnabled`。
- `config.CoreServerConfig.Reranker`（enabled/base_url/timeout_seconds）+ `coreruntime.OpenHTTPWithOptions` + `cmd/hippora-core` 启动接线。
- `cmd/core-vector-rebuild`：为指定模型（如 bge-m3）重建向量 namespace。
- `config.example.yaml` 示例默认改为：`embedding` ollama/bge-m3、`core_server.enabled: true`、`vector_enabled: true`、`reranker.enabled: true`。

### A.2 评测数字（25 条人工标注 v2，4,334 条 active project:hipporamem）
| 方案 | Recall@10 |
|---|---:|
| nomic（原默认） | 0.8267 |
| bge-m3 | 0.9367 |
| bge-m3 + cross-encoder（离线 eval，候选 pool 100） | **0.9633** |
| **经 hippora-core HTTP /api/v2/recall，candidate_limit=100** | **0.9633** |
| 同上，candidate_limit 默认（topK*5=50） | 0.93 |
| bge-m3+qwen3 双模型融合（此前 opt-in 试验） | 0.9567 |
| nomic + reranker | 0.89 |

报告：`~/.hippora/evaluation/reranker-recall-report.human-reviewed-v2.json`（pool 100 → 0.9633；pool 50 → 0.9533）、`reranker-recall-report.human-reviewed-v2-pool50.json`、`http-recall-report.human-reviewed-v2.json`（25 条 HTTP 复测，含 candidate_limit=100 与默认 50 两组）。

### A.3 端到端验收（隔离 HOME，未改真实库）
- 复制 `config.example.yaml` → `hippora-credentials create` → `core-vector-rebuild -model bge-m3`（4,334 条） → `scripts/reranker_service.py --port 8765` → `hippora-core -config`。
- 启动日志确认 `cross-encoder reranker enabled` + `vector retrieval route enabled provider=ollama model=bge-m3` + `Core HTTP listening 127.0.0.1:8788`。
- `POST /api/v2/recall` 返回 10 条，`MatchedRoutes` 含 `fts5` + `vector`。
- **全量 25 条 HTTP 复测 = 0.9633（candidate_limit=100）**；默认 candidate_limit（50）为 0.93。

### A.4 需注意
- 要让 HTTP 端到端达到 0.9633，请求需带 `"candidate_limit": 100`（默认 topK*5=50 → 0.93）。
- 启用前提：本机 Ollama 的 bge-m3 模型；`python3 scripts/reranker_service.py --port 8765` 服务；`cmd/core-vector-rebuild -model bge-m3` 先建向量。
- 凭据 rotate 后 authorizer 每 1s 刷新，生效需约 1–3s。

---

## 附录 B（2026-12-19）：GitHub Actions CI 结果

- 本地逐条复现 `.github/workflows/go.yml` 的全部 run 步骤（含 5 个 smoke 测试、`go test ./...`、`go test -race ./...`、`go vet ./...`）→ 全部通过（exit 0）。
- 推送分支（`refactor/breaking-cognitive-core`，PR #29）触发 GitHub Actions：
  - 第一次：**Go CI 成功**；**Core MCP Interoperability 失败** —— 原因是旧测试脚本 `scripts/test-core-mcp-pi.sh` 的期望工具列表没有 `hippora_core_ingest_event`（Stage 6.3.54 新增的 MCP 工具），属于测试预期过时。
  - 修复：`scripts/test-core-mcp-pi.sh` 两处工具列表加入 `hippora_core_ingest_event`（commit `861f050`）。
  - 重跑后：**Go CI 成功 + Core MCP Interoperability 成功**（push 与 PR 两条都绿，head `861f050`）。
- 结论：GitHub Actions CI 已通过。
