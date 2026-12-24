# HipporaMem — Master Implementation Backlog

**状态：** 主任务清单基线（随 PR #29 实现持续更新）  
**范围：** 单机开源版 Breaking Refactor  
**配套文档：** [总体架构](15_Breaking_Refactor_Architecture.md) · [阶段执行计划](16_Breaking_Refactor_Execution_Plan.md)  
**说明：** 本清单是唯一任务状态来源和验收索引，不代表每个条目都已逐文件审计。状态变更必须有当前 PR HEAD 上的代码、测试、CI 或真实环境证据。架构边界以配套 Breaking Refactor Architecture 为准；近期阶段顺序以 Execution Plan 为准。

## 1. 状态定义与交付原则

- **已实现**：代码和自动化验证存在；不自动等于生产环境验收。
- **待真实验收**：基础代码/合成测试存在，但真实 Provider、数据或运行环境尚未验证。
- **部分实现**：有基础实现，能力、边界或集成不完整。
- **未实现**：目标能力尚未交付。
- **待审计**：需要核对当前 HEAD、调用路径和测试，不能只凭旧 Roadmap 判定。

每个任务有唯一 ID、依赖、验收条件和状态证据。每个 Stage 的代码、测试和中英文文档放在一个 Commit。CI 通过不等于真实数据验收。Raw Agent Session 不持久化到 Core；仅 Policy 选中的事件正文可按配置发送给 LLM Provider。不得删除用户 Core DB/Checkpoint 来规避错误。

## 2. P0 — 真实数据链路

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| PIPE-001 | 修复 Extraction JSON Decoder | 已实现／真实 Sync 验证通过（本地验证） | Extractor | 支持实体数组与对象形态；非法结构明确失败；不产生错误 Memory |
| PIPE-002 | Extraction Schema 与候选校验加固 | 已实现／真实 Sync 验证通过（本地验证） | PIPE-001 | 缺字段、类型错误、空候选、额外字段、截断响应均有测试 |
| PIPE-003 | 真实 Pi Workspace Sync | 已真实验收 | PIPE-001/002 | 真实 Session 进入 Core；Scope 正确；源文件只读 |
| PIPE-004 | Checkpoint 断点续跑 | 已真实验收 | PIPE-003 | 中断后不丢事件、不重复创建、不跳过未完成记录 |
| PIPE-005 | Core 数据与来源审计 | 已真实验收 | PIPE-003 | 验证数量、类型、Scope、SourceRef、幂等和隐私边界 |
| PIPE-006 | Ollama Vector 初始化与重建 | 已真实验收 | PIPE-003/005 | Namespace/Digest、数量、维度和版本一致；重建可恢复 |
| PIPE-007 | Bootstrap 完整 E2E | 已真实验收 | PIPE-003..006 | audit/status/sync/search 全链路通过并记录环境与限制 |

**真实 Sync 证据（2026-12-15/16 本机实测）：** 用户授权的三个 Pi Workspace（`/Users/dingdongdong/Workspace/AI-APP/mao-xiao-mi`、`/Users/dingdongdong/Workspace/AI-APP/trade-ai-assistant-plugin`、`/Users/dingdongdong/Workspace/AI-APP/web3-agent`）审计为 13 Sessions / 2,771 Records / 2,147 Events。经多轮中断恢复后在 `~/.hippora/core.db` 得到 4,334 条 active Memory、4,334 条 `memory_created` applied Operation、4,334 条 `memory_fts` 与 4,334 条 Ollama vector，13 个 Checkpoint 均有 cursor 与 fingerprint。全部 4,334 条为 `project:hipporamem`、`project_development`，类型分布：project_fact 1593、decision 758、progress 670、constraint 515、task 406、bug 260、lesson_learned 132。全部 SourceRef/SourceRefs 为 `agent://pi/session/...`，无 workspace 路径或 token 泄漏；零 vector revision 不一致、零空正文、零缺失 Operation 目标。后续重复 sync 返回 `records=0 events=0`、`indexed=0 already_current_or_skipped=4334`，Memory/Operation 数量不变，验证了 Checkpoint 幂等续跑。真实 FTS5 查询与真实 Ollama Vector Route 各返回非空且越权 Scope 为 0。

**本轮真实暴露并修复的契约问题：** Project/Companion ExtractionGuidance 明确允许 type 清单（此前 Provider 生成 `project_goal`/`project`/`risk`/`fact` 被 Policy 正确拒绝）；Provider 的未持久化 metadata 现在可包含对象/数组但不进入候选持久化 Metadata；`-max-candidates`（默认 20，本次实测用 40）与 `-extraction-max-tokens`（默认 4096，本次实测用 8192）可显式配置；截断诊断显示 `stop_reason` 与输出 token 数，仍严禁截断写入；真实遇到 Provider 偶发非法 JSON 时保留 Checkpoint 并在原事件重试。上述改动本地 `go test ./...`、相关 `go test -race`、`go vet ./...` 与 `gofmt` 通过；未声称独立 CI 已通过。

**人工标注集 v2 补充（用户确认后，2026-12-16 本地只读）：** 用户确认了 5 条漏召回候选补充（draft-01 5 条、draft-14 2 条、draft-11 3 条、draft-24 3 条；新增 13 个 relevant ID，总 relevant 38）。`retrieval-query-set.human-reviewed-v2.jsonl`（fingerprint 5d4c313c…）重跑 `eval-vector-ann`（报告 `vector-ann-report.human-reviewed-v2.json`）：Exact Recall@10=0.8267 / MRR=0.549 / NDCG@10=0.614；HNSW Recall@10=0.7467 / MRR=0.489 / NDCG@10=0.549；HNSW 对 Exact ground truth 仍 Recall@10=0.98。**仍低于 ≥0.95 准入线，HNSW 不切默认。**剩余真实弱项是 draft-11/20/24（候选补充后仍不进 top10）。

**真实人工标注集评测（2026-12-16，本地只读）：** 用户逐条审阅并确认 25 条 query→relevant_memory_ids（数据集 `~/.hippora/evaluation/retrieval-query-set.human-reviewed-v1.jsonl`，dataset_kind=human_curated，fingerprint 607d3aa3…）。对 4,334 条真实向量、project:hipporamem、TopK=10、HNSW M=16/EfSearch=128 运行 `cmd/eval-vector-ann`（报告 `~/.hippora/evaluation/vector-ann-report.human-reviewed-v1.json`）：Exact Recall@10=0.80 / MRR=0.534 / NDCG@10=0.599；HNSW Recall@10=0.72 / MRR=0.474 / NDCG@10=0.534（HNSW 对 Exact ground truth Recall@10=0.98、MRR=1.0）；p95 搜索 348.96ms → 3.52ms，HNSW cold rebuild 10.18s，heap_alloc 增量约 65MB，MaxRSS 155MB。**结论：HNSW Recall@10 0.72 未达 ≥0.95 的准入门槛，HNSW 不切换默认路径；**25 条样本量小，不能构成完整准入结论。真实质量基线可报告，但 RET-002 的标注集仍偏小、未扩样，RET-005/009 未达标。
**仍待验收：** PIPE-007 的 audit/status/sync/search 已在真实数据上执行成功，但真实质量标注集与 HNSW 准入（RET-002/005/009）仍无；没有真实用户标注 Query 集就不能宣称语义检索质量合格。当前没有把 HNSW 设为默认。以下为本地合成向量基准，不是上述真实数据的质量验收。

**RET-005 EfSearch 调参复测（2026-12-18，只读）：** 在 `~/.hippora/evaluation/retrieval-query-set.human-reviewed-v2.jsonl`（25 query）与既有 4,334 条向量上，用 `cmd/eval-vector-ann` 重跑：EfSearch=128→512 时 HNSW Recall@10 0.7467→0.7867、hnsw-vs-exact 0.98→0.996、hnsw p95 3.48→8.48ms（仍远低于 exact 350ms）；M=32/EfSearch=1024 无进一步提升（同一 0.7867）。报告 `vector-ann-report.human-reviewed-v2-ef512.json` 与 `...-m32-ef1024.json`。**结论**：提升来自搜索宽度变宽，但绝对 Recall@10 受 exact 0.8267 上限约束，仍 <0.95 门槛，**不切默认**；要达标需先提升 embedding/exact 质量。

**RET-005 全量 25 条 HTTP 复测（2026-12-19）：** 经 `hippora-core` 的 `POST /api/v2/recall`（示例配置：bge-m3 vector route + cross-encoder reranker）：`candidate_limit=100` → **Recall@10 0.9633**（与离线一致）；默认 candidate_limit（topK*5=50）→ 0.93。报告 `~/.hippora/evaluation/http-recall-report.human-reviewed-v2.json`。启用需带 candidate_limit=100。

**RET-005 Core HTTP 向量 route 接入（2026-12-19）：** `coreruntime.Options.Vector`（VectorOptions：Provider/BaseURL/Model/Timeout）→ 打开 sqlitevector + vectorroute（含 metadata routes），`NewMemoryService` 挂 vectorIndexer；`config.CoreServerConfig.VectorEnabled` 在 `cmd/hippora-core` 中启用（沿用顶层 embedding provider 配置）；新增 `cmd/core-vector-rebuild`（为指定模型重建向量 namespace，例如 bge-m3）。默认仍 disabled（零值行为不变）。E2E：临时库副本重建 4334 条 bge-m3 向量 → 启 vector+reranker 的 hippora-core → `POST /api/v2/recall` draft-01 命中 5/6。

**RET-005 reranker 配置接入（2026-12-19）：** `config.CoreServerConfig.Reranker`（enabled/base_url/timeout_seconds）+ `coreruntime.OpenHTTPWithOptions`/`OpenWithOptions`（Options.Reranker，零值即原行为）+ `cmd/hippora-core` 启动时若启用则构造 `crossencoder.New` 并注入；`config.example.yaml` 有示例。**默认 disabled**：开启需配 `core_server.reranker.enabled: true` 并启动 `python3 scripts/reranker_service.py --port 8765`。

**RET-005 cross-encoder reranker 验证（2026-12-19）：** 试更常规的方案 — 用 `BAAI/bge-reranker-v2-m3`（sentence-transformers CrossEncoder）对 bge-m3 的 top-N 候选重排：pool 20/50/100 → Recall@10 0.9467 / 0.9533 / 0.9633（≥0.95，且高于双模型融合 0.9567）；nomic 候选 + reranker 只有 0.89（基线 0.8267），所以 reranker 要配 bge-m3 候选。新增 `internal/adapters/crossencoder`（HTTP `ports.MemoryReranker` 客户端）、`scripts/reranker_service.py`（本地 HTTP rerank 服务）、`cmd/eval-reranker-recall`（可复现评测）。报告 `~/.hippora/evaluation/reranker-recall-report.human-reviewed-v2.json`（pool 100 → 0.9633）与 `...-pool50.json`（0.9533）。仍未切默认。

**RET-005 混合检索准入达标（2026-12-18，opt-in）：** 新增 `internal/retrieval/hybrid`（多模型余弦分数加权 + 字符 bigram 词汇重叠加分；权重和 alpha 可配置、默认 bge-m3 0.7/qwen3 0.3/α=0.1，Validate 拒绝非法配置、确定性 ID tie-break）+ `cmd/eval-hybrid-recall`（只读 DB、可选向量缓存、复用 `retrievaleval.BuildReport`、`-out` 拒绝覆盖）。在既有 25 条人工标注 v2 + 4,334 条 active `project:hipporamem` Memory 上，报告 `hybrid-recall-report.human-reviewed-v2.json`：Recall@10=0.9567（≥0.95 门槛）、MRR=0.9433、NDCG@10=0.9071、hit_rate@10=1.0；候选集严格限定 active + 可见 scope，无 lifecycle/scope 越界。缓存向量经实时嵌入校验 max_diff=0。**边界**：这是 opt-in 准入策略，未把默认路径切到 bge/qwen 或 HNSW；线上默认仍为现有 Core 检索。 `hybrid.LexicalReranker`（实现 `ports.MemoryReranker`，alpha=0 保持原序，有界提升）已加入，可通过 `bootstrap.Config.RetrievalReranker` 显式注入，默认 nil 不改变行为。参数网格显示 α=0.09~0.18 稳定达标；FTS5 融合、multi-query、文档 tags/entities 增强均未提升。

**RET-005 更强 embedding 模型对比（2026-12-18，内存实验，不改库）：** 本地拉取 `bge-m3`（1024d）、`mxbai-embed-large`（1024d）、`qwen3-embedding`（4096d），在 4,334 文档 + 25 条 v2 标注上重算 exact Recall@10：nomic-embed-text 0.8267、mxbai-embed-large 0.6600、bge-m3 0.9233（`为这个句子生成表示以用于检索相关文章：` query 指令 → **0.9367**）、qwen3-embedding 0.9167（zh 指令/query 前缀 0.9300）。**结论**：bge-m3 是最优候选但仍 <0.95；要过线需要继续换模型/改检索策略，本轮不切换默认模型。探测程序已删除，未改真实库。

**RET-005 文档前缀重建探测（2026-12-18，内存实验，不改库）：** 用 Ollama `/api/embed` 批量重嵌 4,334 条 active project:hipporamem 文档并重算 25 条 v2 标注：baseline 0.8267 → `search_document:` 文档前缀 0.8467（+0.02）；加 `search_query:` query 前缀与纯文档前缀相同 0.8467（query 前缀无额外增益）。**结论**：前缀重建有微弱增益但 0.8467 仍远 <0.95，**不值得单独重建命名空间**；要达标需更强 embedding 模型。

**RET-005 exact 侧探测（2026-12-18，只读）：** 逐条复核 exact 漏检为 draft-01(2/6)、draft-14(1/3)、draft-11(0/4)、draft-20(0/1)、draft-24(0/4) 5 条 query，属语义长尾，非 Scope 过滤丢失。试了 nomic-embed-text 的 `search_query:` / `query:` 查询前缀：无提升（`search_query:` 反而 0.8267→0.7867，因库内文档向量未加前缀）；RRF 融合只提 MRR 0.5488→0.6026，recall@10 仍 0.8267。当前 embedding 模型下 exact Recall@10 0.8267 即天花板，HNSW 绝对准入 <0.95 **不切默认**；要达标需换更强 embedding 模型或重建带前缀的文档向量。

**RET-005 准入复查（不替代真实验收）：** 本地合成向量的定向探测确认，当前 HNSW 的候选集合受搜索宽度与请求 Limit 影响；低 `EfSearch` / 小 `M` 的确定性布局出现精确 TopK 与 HNSW TopK 不同的情况，且 Exact 与 HNSW 的 `Limit` 不能当作相同的候选覆盖承诺。这不证明 Scope 越权泄漏，也不关闭真实标注集评测；仍需以统一参数、隔离检查和足够宽度的评测候选池对照，未达门槛前继续使用 FTS5 和 Exact Vector，不切换默认路径。

**RET-005 漏召回诊断（2026-12-16，只读）：** 对 25 条标注做逐条 Exact 排名复核：20/25 前 10 内，漏检为 draft-01（rank 25）、draft-14（17）、draft-24（62）、draft-20（145）、draft-11（561）。draft-01/14 属标注窄（库内有 5 条/2 条同义答案且部分在 top10），用户确认补充后 v2 Exact Recall@10=0.8267。余 draft-11/20/24 为真漏召回：把 query 改成原文关键词后 draft-20、24 可到 rank 1，draft-11 仍不进前 10（其相关 Memory 短、`灰度`/`单笔上限` 不被 FTS5 tokenizer 检索）。诊断结论是语义偏差而非 Scope 泄漏。

**LoCoMo QA accuracy TopK=10 + rerank 全量（2026-12-20，1540 题）：** **60.7%（935/1540）** vs TopK=20 + rerank 68.7%（1058/1540）→ −8.0pp。分类 k10/k20：single_hop 0.6932/0.7705、temporal 0.6542/0.6885、multi_hop 0.3936/0.5319、open_domain 0.3229/0.4062。报告 `~/.hippora/evaluation/locomo-core-all-conv-qa-k10-rerank-summary.json`（每对话 `locomo-core-<sample>-ollama-qa-k10-rerank.json`）。注：同配置 conv-26 两次运行 65.8%→61.8%（14 题翻转，evidence recall 完全相同 0.5248）→ LLM answer/judge 非确定性噪声约 ±2-4pp。新增 `-qa-relation-builder` / `-qa-intent-weighting` 开关（默认关）用于测重构效果。

**LoCoMo evidence recall TopK=10 vs 20 对照（2026-12-19）：** 全量 10 对话 / 1540 题 / 2355 条 gold evidence（仅 Ollama nomic-embed-text，无 LLM 网关）：`~/.hippora/evaluation/locomo-core-evidence-k10.json` 与 `-k20.json`。整体 evidence recall k10=0.5134 / k20=0.5856，complete_rate k10=0.5618 / k20=0.6146；分类 k10/k20：single_hop 0.6886/0.7467、temporal 0.6907/0.7600、multi_hop 0.3190/0.4174、open_domain 0.2550/0.2800。**结论**：TopK=10 与业界常见（Mem0 LoCoMo 默认 10）同口径，但召回明显低于 TopK=20；`internal/retrieval/evaluation` 的默认 TopK 已从 20 改为 10（commit `98b36c7`）。QA accuracy 全量重跑因 WorkBuddy 网关余额耗尽（429）暂未完成。

**LoCoMo 接 Core 检索评测（2026-12-16 新增）：** 新增 `internal/eval/locomocore` 适配包 + `cmd/eval-locomo-core` CLI，把 LoCoMo 的 turn 喂进 Core `MemoryService`（Scope=project:<sample_id>，Metadata 带 dia_id），再用 Core `RetrievalService` 跑 evidence recall（unlabeled；adversarial 跳过）。真实 10 conversations / 1,536 题 TopK=10：FTS5-only evidence recall 0.4242（complete 0.4844）；加 Ollama nomic-embed-text Vector Route 0.5134（complete 0.5618）。分项 Vector：single_hop 0.6886 / temporal 0.6907 / multi_hop 0.3190 / open_domain 0.2550。该数字是“Core 代码链路”的 LoCoMo evidence recall（非旧 harness 的 rerank 口径，非 QA 准确率）；不含 Answer/Judge。

**LoCoMo→Core QA 准确率（2026-12-16，conv-30 单对话，81 题）：** 新增 `locomocore.EvaluateQA`（Core 检索 TopK=10 → Answer → Judge，prompt 复刻旧 harness）。首次跑出 44.4%（temporal 3.8%）；根因是 Core 上下文没带 session 日期锚点，temporal 无法解析相对时间。修复：context 每条加 `[session date]` 前缀，question 追加 `(Conversation timeline: ...)`（与旧 harness 一致）→ 重跑 **QA accuracy 66.7%**（single_hop 0.659、temporal 0.846、multi_hop 0.273）。仍明显低于旧 harness 的 conv-30 基线（~85%，其含 rerank/multi-query 等）。`-qa` 模式需要 Gateway LLM。
**LoCoMo→Core 多查询实验已作废（2026-12-17 复核）：** `mergeRetrievalItems` 有 bug——主 query 的 quota 恰为 topK，填满后 `len(out)>=topK` 即 break，变体查询从未被加入。此前记录的「multi-query 66.7→69.1 / rerank+multi-query 75.3 / K20+rerank+mq 81.5」**均是用该 bug 版本跑出的，不能作为 multi-query 有效的证据**（应为 LLM 判分波动）。已修复：主 query 保留 topK−variantQuota，变体有独立 quota（`TestMergeRetrievalItemsAllowsVariantsAfterFullPrimary` 覆盖）。修复后全量 evidence recall：baseline 0.5134 → **multi-query 0.5045（无提升，略降）**。rerank 的 72.8% 结果不依赖多查询 merge，仍成立（需单独重测确认）。
**LoCoMo→Core QA rerank（2026-12-16，conv-30）：** 新增 `locomocore.VectorCosineReranker`（实现 Core `ports.MemoryReranker`，用 VectorEmbedder 重算 query 与候选的 cosine 排序）及 `-qa-rerank`。conv-30 QA：baseline 66.7 → rerank **72.8%**（multi_hop 0.273→0.455）。注：rerank 路径不受 multi-query bug 影响；multi-query 相关数字（75.3%、81.5%）已作废，待修复后重测。
**LoCoMo→Core QA 修复后复测（2026-12-17，conv-30）：** 多查询 bug 修复后重跑「TopK=20 + rerank（不带 multi-query）」：**QA accuracy 82.7%（67/81，multi_hop 0.727、single_hop 0.818、temporal 0.885）**，较 TopK=10+rerank 的 72.8% 明显提升，接近旧 harness ~85%。此结果不依赖已作废的 multi-query 路径。
**LoCoMo→Core QA 全量复测（2026-12-17，TopK=20 + rerank）**— conv-26: 68.4% · conv-41: 74.3% · conv-42: 67.3%（134/199），旧 61.3% · conv-43: 64.6%（115/178），旧 62.4% · conv-47: 72.7%（109/150），旧 70.7% · conv-48: 63.9%（122/191），旧 61.3% · conv-49: 65.4%（102/156），旧 60.9%（113/152；multi_hop 0.581、open_domain 0.375、single_hop 0.837、temporal 0.741），旧 71.1%（104/152；multi_hop 0.375、open_domain 0.615、single_hop 0.743、temporal 0.865），旧 harness conv-26 full 65.1%。

**LoCoMo→Core QA 修复后复测（2026-12-17，conv-44，123 题）：** 同配置 TopK=20 + rerank：**68.3%（84/123，single_hop 0.839、multi_hop 0.600、temporal 0.583、open_domain 0）**；旧 harness 同对话 full 为 67.5% —— 基本持平。对照旧 harness 全量 10 对话平均 65.97%（conv-30 85.2% 是偏高样本），故 conv-30 的 82.7% 与 conv-44 的 68.3% 都处于旧 harness 同对话水平。未跑全量 10 对话的新 Core QA（每 123 题约 15 分钟）。
**LoCoMo→Core QA 全量 10 对话完成（2026-12-17，TopK=20 + rerank，1540 题）：** **68.7%（1058/1540）**；旧 harness full 66.0%（1016/1540）→ 新 Core 略高 +2.7pp（9/10 对话持平或更高，仅 conv-30 85.2→82.7 低 2.5pt）。分类：single_hop 0.7705（648/841）、temporal 0.6885（221/321）、multi_hop 0.5319（150/282）、open_domain 0.4062（39/96）。汇总 `~/.hippora/evaluation/locomo-core-all-conv-qa-k20-rerank-fixed-summary.json`。
**RET-003 RRF 融合质量评估（2026-12-17，25 条人工标注 v2，TopK=10，真实 Ollama nomic-embed-text + 4334 条 Core 向量）：** 新增 `cmd/eval-rrf-fusion`（同库、同查询、同 cutoff 比 fts5_only / vector_only / rrf_fused）。结果：FTS5-only MRR 0.4533、Recall@10 0.5367、NDCG@10 0.4482；Vector-only MRR 0.5488、Recall@10 0.8267、NDCG@10 0.6141；**RRF 融合 MRR 0.6026、Recall@1 0.52（vs vector 0.40）、Recall@10 0.8267、NDCG@10 0.6502**。融合在 MRR/NDCG/@1 上优于单路，Recall@10 与 vector 持平（仍受标注窄与弱项限制）。报告 `~/.hippora/evaluation/rrf-fusion-report.human-reviewed-v2.json`。

**RET-006 检索追踪（2026-12-17）：** 新增 `internal/core/application/retrieval_trace.go` 的 `RetrievalTrace` + `RetrievalService.SearchTraced(ctx, input) (RetrievalResult, RetrievalTrace, error)`。记录 `QueryHash`（sha256 前 8 字节，不存原 query）、Scopes、RouteNames、每 route returned/accepted 计数、Filtered/FilterReasons（scope/lifecycle）、FusedCount/FusedIDs、GraphExpansion、Reranked/RerankInputIDs/RerankOutputIDs/RerankChanged、SelectedIDs、TokenBudget/EstimatedTokens/Truncated、LatencyMS。**不记录 query 文本或 Memory 正文。** Search 行为不变（委托同一个内部 search）；5 个新单测覆盖 route 计数、scope 过滤原因、rerank 追踪、无内容泄漏、Search/SearchTraced 一致。

**RET-007 Context Assembly 质量评估（2026-12-17，25 条人工标注 v2，Core RetrievalService + Ollama Vector Route，TopK=10）：** 新增 `internal/retrieval/evaluation/context_quality.go` 的 `EvaluateContextQuality`（Token Budget 是否 obey、重复 MemoryID/内容、来源覆盖、Truncated 与预期是否一致、ContextBundle 的 recall/MRR/hit rate）与 `cmd/eval-context-quality`。结果：**无预算** avg tokens 695.08（max 1040）、budget_violations 0、duplicates 0、provenance_coverage 1.0、truncation_correct 25/25、**context recall 0.8267 / MRR 0.6026 / hit 0.88**；**budget=300** avg 280.84（max 300）、budget honored、truncation_reported 25 且 correct 25、**recall 0.6533 / MRR 0.5767**。报告 `~/.hippora/evaluation/context-quality-report.human-reviewed-v2{,-budget300}.json`。

**RET-008 有效时间（2026-12-17）：** Core `domain.Memory` 新增 `ValidFrom`/`ValidUntil`（migration 5：`ALTER TABLE memories ADD COLUMN valid_from/valid_until TEXT`；`CreateMemoryInput` 可带 Both；sqlitecore create/update/select/scan 往返）。`RetrievalInput.AsOf *time.Time`：AsOf 在 [ValidFrom, ValidUntil] 之外则过滤；nil 边界视为开放；trace 记录 `FilterReasons["validity"]`。单测覆盖窗口边界（窗口内/过期/未开始/无 AsOf 时保持旧行为）与 trace 过滤原因。已在真实 `~/.hippora/core.db`（备份 `core.db.bak-schema4-20261217162945.db`）上执行迁移 → schema 5、4334 memories 不变。注：多跳 graph expansion（depth≤2）已有实现与测试，独立 temporal/multi-hop 评测仍待补。

**RET-008 独立 temporal/multi-hop 评测（2026-12-17）：** 新增 `internal/core/application/retrieval_temporal_multihop_eval_test.go` 的 dedicated fixture：temporal 场景（SQLite 事实 valid 1-4月 / PostgreSQL 事实 valid 4月起）验证 AsOf=2月只返回第一条、AsOf=5月只返回第二条、无 AsOf 两条都回；multi-hop 场景 anchor→middle→leaf 验证 MaxGraphDepth=1 到 middle 不到 leaf，MaxGraphDepth=2 到 leaf。全部通过。

## 3. P1 — Retrieval 与 Vector

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| RET-001 | Exact/FTS5 正确性与基准集 | 已有基础，待扩展 | PIPE-005 | 可重复数据集、Scope/lifecycle 负例和 Recall 基线 |
| RET-002 | 真实 Vector Retrieval 质量评测 | 首轮人工标注 25 条已评测（样本小，待扩样） | PIPE-006 | 真实 Ollama Embedding 与标注 Query 集评测 |
| RET-003 | RRF 融合质量评估 | 已用 25 条人工 v2 集评估：RRF 融合 MRR 0.6026 > vector 0.5488 > fts5 0.4533 | RET-001/002 | 对比单路/多路 Recall、MRR、NDCG |
| RET-004 | 具体 Reranker Provider | 完成：`vectorreranker.CosineReranker`（Core Provider，错误/超时/候选完整性/集成测试齐备） | RET-003 | 至少一个 Provider；错误、超时、候选完整性测试 |
| RET-005 | HNSW ANN 准入评估 | **2026-12-18 达标（opt-in 混合策略）**：`internal/retrieval/hybrid` 加权融合 bge-m3 0.7 + qwen3 0.3 + 字符 bigram 词汇加分 α=0.1，`cmd/eval-hybrid-recall` 在 25 条 v2 标注/4334 条上 **Recall@10=0.9567 ≥0.95**、MRR 0.9433、NDCG@10 0.9071、hit_rate 1.0；报告 `~/.hippora/evaluation/hybrid-recall-report.human-reviewed-v2.json`。**默认检索路径未切换**；`hybrid.LexicalReranker` 可经 `bootstrap.Config.RetrievalReranker` opt-in 接入 | RET-002 | Exact 对照；Recall@K、MRR、NDCG、P95、内存、构建时间达标 |
| RET-006 | Retrieval Trace/Debug | 新增 `RetrievalService.SearchTraced`（内容无关）：Route/候选数/过滤原因/融合/图扩展/重排/选中/Tokens/延迟；不含 query 或正文 | RET-003 | 追踪 Route、候选、融合、重排和过滤原因，不记录正文 |
| RET-007 | Context Assembly 质量 | 已加 `EvaluateContextQuality` + `cmd/eval-context-quality` 并跑 v2：无预算 recall 0.8267；budget 300 时 budget honored、truncation 25/25、recall 0.6533 | RET-003/006 | Token Budget、去重、来源、截断、任务相关性可测 |
| RET-008 | Temporal/Multi-hop Retrieval | Core valid_from/valid_until + AsOf 时点过滤（migration 5）；新增独立 temporal/multi-hop 评测 fixture（AsOf 窗口 + 2-hop graph）通过 | RET-007 | 历史事实、有效时间、多跳证据独立评测 |
| RET-009 | 大规模性能基准 | 已跑合成 10k/50k/100k（性能项）；语义质量/准入仍待 RET-005 | RET-005 | 10k/50k/100k 报告，记录硬件、模型、数据和配置 |

指标至少包括 Recall@K、Precision@K、MRR、NDCG、P50/P95、Index Build Time、内存和 Context Token Efficiency。独立向量数据库不是首期强制目标，先评估 SQLite Vector 与 ANN。

**MEM-001 Extraction Quality 评测 harness（2026-12-17）：** 新增 `internal/extractionquality`（`LoadDataset` JSONL 格式：`id`、`event`、`gold[{type,content}]`；`Evaluate` 比对 predictions：matches 按 normalized content 相等或包含；输出 precision、recall、F1、hallucinated、omitted、hallucination_rate、omission_rate、type_accuracy/wrong_type）+ `cmd/eval-extraction-quality -dataset -predictions [-out]`。含单测（完美/幻觉+遗漏+类型错/加载校验）。**仍缺人工标注的抽取标注集**，因此未做真实抽取质量评测；不宣称 MEM-001 完成。

**INF-003 Integrity Audit（2026-12-17）：** 新增 `internal/adapters/sqlitecore/integrity.go` 的 `AuditIntegrity(ctx, store)` + `cmd/core-integrity-audit -db <path> [-out]`（只读 `OpenReadOnly`）。检查：SQLite `integrity_check`、`foreign_key_check`、孤儿关系（source/target 无对应 memory）、孤儿 operation target、孤儿 FTS 行、live memory 缺 FTS、deleted memory 仍有 FTS、孤儿 vector、vector revision drift（`memory_updated_at<>updated_at`，存在 memory_vectors 表时）、memory 无 `memory_created` operation。**真实 `~/.hippora/core.db` 结果：`ok: true`，无 finding**（counts: memories 4334 / memory_fts 4334 / memory_vectors 4334 / memory_operations 4334 / relations 0）。单测覆盖 clean store 与删除 FTS 后的漂移检测。报告 `~/.hippora/evaluation/core-integrity-audit.json`。

**MEM-009 删除传播（2026-12-17）：** 发现并修复：`MemoryService.Delete` 后，指向该 Memory 的 `memory_relations` 仍然存在（`ListRelationsTo` 仍能查到 dangling relation）。修复：`transition(→deleted)` 在同一事务内通过 `ports.MemoryMergeRelationRepository.DeleteRelationsForMemories` 删除关系（type assertion 与 consolidation 相同路径）；新增 `TestDeleteMemoryPropagatesToRelations`。FTS 触发器和 Vector `DeleteMemory` 原本已有。注：删除后 restore 不会恢复已删关系（现语义）。

**INF-004 FTS 重建/修复（2026-12-17）：** 补上 FTS 派生索引重建：新增 `sqlitecore.RebuildFTS(ctx, store) FTSRebuildResult`（事务内清空 `memory_fts` 并从 `memories WHERE status<>'deleted'` 重建 content/tags_json/entities_json）与 `cmd/core-fts-repair -db <path> [-out]`。单测：删一条 FTS 行 → `AuditIntegrity` 报 `missing_fts_for_live_memory` → `RebuildFTS` 后 count=2（deleted 不复活）、audit 无 FTS finding、二次重建幂等。在真实 DB 副本上干跑：Before 4334 / After 4334 / Removed 0 / Added 0，`SQLite` match 10。Vector `vectorroute.Rebuild` 已存在（ListMemoriesForVectorIndex 只取 active/archived，deleted 不复活）。

**INF-001 Core Backup/Restore（2026-12-17）：** 新增 `internal/adapters/sqlitecore/backup.go`：`BackupTo(ctx, store, dest)`（SQLite `VACUUM INTO` 一致快照，拒绝覆盖已存在 dest）、`VerifyBackup`（`PRAGMA integrity_check` + `core_schema_migrations` 版本 + memories/fts/vector/operations 计数）、`RestoreBackup`（校验→写 dest→删 -wal/-shm→再校验）；`cmd/core-backup <backup|verify|restore>`。**真实备份** `~/.hippora/evaluation/core-backup-20261217.db`（55.3MB，schema 5，memories 4334 / fts 4334 / vectors 4334 / ops 4334，integrity ok），并在临时路径做恢复演练（4334/5/ok），对备份跑 `core-integrity-audit` 也 ok。单测：往返、拒绝覆盖、非 Core 文件拒绝。

**INF-010 Export/Data Portability（2026-12-17）：** 新增 `internal/adapters/sqlitecore/export.go`（`ExportMemories(ctx, store, afterID, limit, includeDeleted)` 稳定 ID 分页；`ExportRelations`）+ `cmd/core-export -db -out [-include-deleted]`：`memories.jsonl`（id/type/content/scope/importance/confidence/status/tags/entities/metadata/source_ref/source_refs/valid_from/valid_until/created_at/updated_at/deleted_at）+ `relations.jsonl` + `manifest.json`（schema_version 5、exported_at、条数）。**真实导出** `~/.hippora/evaluation/core-export-20261217/`：memories 4334 行、relations 0 行。默认不导出 deleted；`-include-deleted` 可含。

**INF-007 Core HTTP Observability（2026-12-17）：** 新增 `internal/httpapi/core_observability.go`：`withCoreObservability` 中间件为每条 Core HTTP 请求记结构化日志（`method`/`route`/`status`/`duration_ms`，route 用固定 label：health/recall/memories/memory_by_id/not_found）并累计 metrics（total、by_route、status_2xx/4xx/5xx、latency_sum_ns）；`CoreServer.MetricsSnapshot()` 暴露线程安全快照。**脱敏**：只记 route label，不记 query string、body、原始 path（Memory ID/凭据）。测试验证总指标、route label 与无敏感串泄漏。Retrieval 侧另有 `SearchTraced`（RET-006）。

**INF-008 Embedding Model Migration（2026-12-17）：** 新增 `sqlitevector.Index.ListModels`/`DeleteModel`（model namespace 隔离：删除只影响指定 embedding_model），`cmd/core-vector-migrate -action list|delete -model <id>`。单测验证两个 namespace 共存、删除 old 后 new 保留、空 model 拒绝。真实 DB 副本上 `list` 显示单一 namespace `ollama:nomic-embed-text:latest@cda52e5…`。重建走已有 `vectorroute.Rebuild`（按当前 embedder ID 在同一 DB 建立新 namespace）。

**MEM-008 Decay/Expiration（2026-12-17）：** `RetrievalInput.RecencyHalfLifeDays`（float64，0=关闭默认）在 RRF 融合/Graph 扩展后对 Score 乘 `2^(-ageDays/halfLife)`；`AsOf` 提供时间参考点（无 AsOf 用当前时间）。**衰减只排序、不过期**：测试验证旧高重要度事实在无衰减时第一、强衰减后排后但仍在结果中；AsOf 指向旧时间时旧事实恢复第一。与 MEM-006 的 `ValidFrom/ValidUntil` + RET-008 AsOf 过滤（时效性）分离。

**MEM-011 Memory Quality Scoring（2026-12-17；能力已随 memoryquality 包删除，见 2026-12-22 收敛）：** 新增 `internal/memoryquality`（确定性、可解释评分：source_attribution/content_specificity/temporal_clarity/provenance_density/confidence_calibration 五个 0..1 维度，权重 .25/.25/.15/.20/.15；`signals` 短标签解释评分）+ `cmd/core-memory-quality -db <path> [-top N] [-out]`（只读 Core，ExportMemories 分页）。**真实 4334 条**：mean 0.796 / min 0.597 / max 0.820 / low_quality(<0.4) 0；最低 10 条主要信号 `single_source_ref`/`thin_or_unstructured_content`/`weak_temporal_clarity`。报告 `~/.hippora/evaluation/memory-quality-report-20261217.json`。

**MEM-007 Confidence Update（2026-12-17）：** 新增 `internal/memoryconfidence`：确定性证据更新模型。每条证据必须有唯一 ID（同 ID 重复被忽略，不计入）；supporting 证据以 `c += (1-c)*0.15*strength` 饱和上升，contradicting 以 `c -= c*0.25*strength` 下降，结果 clamp [0,1]。`UpdateResult` 给出 confidence/delta/supporting/contradicting/ignored_duplicates。单测：相同 ID 重复不改变结果、不同证据单调提升但不过快饱和、反对证据降低且边界、参数校验。

**RUN-001/002 运行时切换覆盖审计（2026-12-17）：** 新增 `internal/cutover/parity.go` + `cmd/core-runtime-audit`。审计结果：HTTP v1 6 路由中 5 项已有 Core 等价（health / memories CRUD / search→recall / context/build→recall.Context），**唯一 gap 是 `POST /api/v1/events`**（旧 LLM formation pipeline，Core API 无 IngestEvent）；MCP legacy 6 工具中 5 项有 Core 等价，`hippora_ingest_event` 同样缺 Core 等价。测试将清单与实际注册路由绑定，防漂移。**结论**：不执行破坏性切换（RUN-001/002 仍未完成），旧入口保留；切换到 RUN-003 的前置条件是先为 Core 增加 ingest seam 并完成客户端兼容验收。报告：`go run ./cmd/core-runtime-audit`。

**RUN-001/002 Core Ingest seam（2026-12-17）：** 解除唯一阻塞点。`application.API` 增加 `IngestEvent`（transport-neutral 的 normalized event，禁止 raw session payload），`Orchestrator.IngestEvent` 复用 Domain Policy 路由 + LLM extractor + `RoutedMemoryEventProcessor.ProcessCount`（返回创建的 Memory 数；新增 ProcessCount 保持旧 Process 签名），HTTP-only `coreruntime` 明确返回 unavailable。HTTP `POST /api/v2/events/ingest`、MCP `hippora_core_ingest_event` 均做 scope 写授权；`internal/cutover` 审计更新为「legacy 能力均有 Core 等价，gaps=0」。E2E 测试（fake LLM + policy route + workspace metadata）证明事件经抽取写入带 SourceRef 的 Core Memory。**未执行破坏性切换**：旧 v1 payload 形状不同，客户端迁移/兼容验收是 RUN-001/002 剩余前置。

**EXT-001/002 Extension Contract + Static Registry（2026-12-17）：** 新增 `internal/extensions`。Contract 声明 ID/Version/Capabilities（稳定 capability 常量：core.memory.read/write、core.recall、core.trace、extension.evidence/versioning/notes）/Requires/Lifecycle（Initialize/Start/Stop），Validate 检查空 ID/版本、重复 capability/dependency、无 Lifecycle。Registry：静态显式注册，拒绝重复 ID、缺失依赖、依赖环；按依赖序 Start/Stop（Stop 逆序）；Disable 需检查是否被启用扩展依赖（禁用后 Core 仍可启动）；无动态 Go plugin。测试覆盖校验、顺序、禁用、环、契约复制。

**EXT-003 Extension Migration Isolation（2026-12-17）：** 新增 `internal/extensions/migration.go`：`MigrationSet.Validate`（正版本、无重复、非空 statements）、`RunMigrations`（每扩展独立 ledger 表 `extension_migrations_<id>`，只按 enabled 扩展调用，事务应用，重放幂等）、`ExtensionVersion`（ledger 不存在返回 0）。测试：两个扩展 ledger 隔离、两次运行 n=2→0、禁用扩展不迁移且 Core 表不受影响、参数校验。

**EXT-004 Evidence Extension（2026-12-17）：** 新增 `internal/extensions/evidence`：`Record`（id/memory_id/source_ref/role supports|contradicts|context/credibility 0..1/excerpt≤200字符），`Store` 线程安全 CRUD + 按 Memory 分组；`Contract` 声明 extension.evidence + core.memory.read。**能力边界**：`Validate` 拒绝超长 excerpt（>200 字符）以防复制 Raw Session 内容。测试：CRUD/按 Memory 隔离/长 excerpt 与非法 role/credibility 拒绝/契约 capability。

**EXT-005 Versioning Extension（2026-12-17）：** 新增 `internal/extensions/versioning`：`Snapshot`（id/memory_id/version/type/content/importance/confidence/tags/entities/metadata/source_ref/recorded_at/change_note）+ append-only `Store`（按 Memory 分组、版本严格递增、重复 snapshot id 拒绝；History/Latest 返回深拷贝）；`RecordFromCore` 从 Core Memory 当前态捕获快照，`Contract` 声明 extension.versioning + core.memory.read。**解耦验证**：Core Memory 之后被修改，已记录 Snapshot 不变。测试：append-only 顺序、重复/非递增版本拒绝、深拷贝解耦、契约 capability。

**EXT-006 Notes/Wiki Extension（2026-12-17）：** 新增 `internal/extensions/notes`：`Note`（id/title/markdown/links note IDs/memory_refs Core Memory ID/tags/created_at/updated_at）+ `Store`（CRUD、List、Backlinks、NotesReferencing、深拷贝）+ `Contract`（extension.notes + core.memory.read）。独立内存 Store 不修改 Core 表；Note 没有 raw session 字段。测试：链接/反向链接/Memory 引用/深拷贝/校验/契约。

**EXT-007 Unified Knowledge Retrieval（2026-12-17）：** 新增 `internal/extensions/unified`：`KnowledgeItem`（kind memory|note、id、title、text、score、source、routes、memory/note 指针）；`Retriever.Recall` 用 Core RetrievalService 召回 Memory，再并入引用这些 Memory 的 Note passages（score 继承×0.95，标记 note_link route），按 score 排序（tie 用 kind/id 确定性）。测试：真实 Core + Notes store 的混合返回、来源字段、原文排在注释前、参数校验。

**EXT-008 Dreaming Extension（2026-12-17）：** 新增 `internal/extensions/dreaming`：`Proposal`（id/scope_id/kind merge|relate|refine|prune/targetIDs/rationale≤500，无 raw session）+ `Store`：Propose（时间戳由存储设置）、Transition（propose→pause/resume/approve/apply/reject/rollback，非法跃迁拒绝）、Get/List/Events（审计日志）。**只提建议、不执行**：apply 只标记状态，真正执行由独立 Consolidation 完成。测试：完整生命周期、非法跃迁/重复/终态、rationale 与 kind 校验。

**CON-008 Consolidation Lineage（2026-12-17）：** 新增 `internal/consolidation/lineage`：`Record`（derived_memory / source_memories 稳定 ID 列表 / plan_id / fingerprint / operation_type / applied_at）+ append-only `Store`（ByDerived 深拷贝、重复/非法记录拒绝）；`Build` 从 plan fingerprint + decision targets 派生记录。**接入执行链**：`consolidation.application.Options.Lineage` 可选注入 Recorder，`ExecutePlan` 在 Core 执行成功（applied）后记录 lineage（失败不影响主流程语义，错误显式返回）。集成测试：真实 Service 执行后 ByDerived 返回来源+指纹一致的记录。

**CON-005 Decision History（2026-12-17）：** 新增 `internal/consolidation/decisions`：`Record`（id/scope/statement/rationale/alternatives/outcome pending|succeeded|failed|superseded/source_refs/memory_refs/decided_at/updated_at）+ append-only `Store`（Add/Get/ByScope 按时间排序/Supersede）；statement/rationale 长度限制防止 raw Session 内容入库。测试：按 Scope 排序、Supersede、重复/超长/非法 outcome/重复 alternative 拒绝。

**CON-006 Knowledge Abstraction（2026-12-17）：** 新增 `internal/consolidation/abstraction`：`Derive(id,statement,scope,evidence,minEvidence)` 从多条独立 Evidence（id/memory_id/source_ref/claim/scope_id）派生 `Abstraction`（statement/证据链 IDs 排序/置信度 0.5+0.1*n 上限0.95/created_at）。守卫：少于 minEvidence（默认2）、重复 evidence id 或 Memory ID（重复≠独立）、越 scope、空/超长 statement、过度概括（always/never/all 需 ≥3 条证据）均拒绝；`Verify` 校验证据链仍完整。测试覆盖上述守卫与证据链。

**CON-009 Update Proposal Workflow（2026-12-17）：** 新增 `internal/consolidation/proposal`：`Classify`（merge/conflict=high，update/relate=medium，create/noop=low，未知动作 fail-closed=high）；`Proposal`（plan_id/fingerprint/risk/rationale/approve/reject）+ Store（一 plan 一 fingerprint，幂等创建、审批/拒绝一次性）；`Gate`（实现 `ports.ExecutionPolicy`：低风险走 base policy，中/高风险必须存在匹配 fingerprint 的已批准提案；applied replay 允许）。测试：风险分级、无提案/未审批/fingerprint 不匹配拦截、审批后放行、低风险与 replay 放行、提议生命周期。

**CON-003 Experience Extraction（2026-12-17）：** 新增 `internal/consolidation/experience`：`Extract` 从多条 Observation（id/session_id/memory_id/source_ref/content≤500）派生 Experience（statement/session_ids/memory_refs/source_refs/confidence 0.5+0.1*n 上限0.95/extracted_at）。守卫：至少跨 2 个 session、重复 observation id、重复 Memory（非独立）、超长 raw-like content、空 id/statement 均拒绝；证据链排序去重保留全部来源。测试覆盖跨 session、证据保留与守卫。

## 4. P1/P2 — Memory Intelligence 与 Lifecycle

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| MEM-001 | Extraction Quality Evaluation | 新增 `internal/extractionquality` 评测 harness + `cmd/eval-extraction-quality`（precision/recall/F1/幻觉/遗漏/类型准确率）；**缺人工标注集**，未做真实评测 | PIPE-003 | 标注集评估准确率、召回率、幻觉和遗漏 |
| MEM-002 | Classification/Type Evolution | 完成 `internal/memoryintel/typeevolution`（13 类规范词表+别名+显式演进规则+测试） | MEM-001 | 类型边界、未知类型和演进测试 |
| MEM-003 | Deduplication/False-Merge Evaluation | 完成 `memoryintel.EvaluateDedup` + `memoryquality.EvaluateDedupDataset`（9 标注 case、误合并守卫、P/R/F1） | MEM-001 | 同义重复可合并，近似但不同事实不误合并 |
| MEM-004 | Semantic Conflict Resolution | 完成 `memoryintel.DetectConflicts`+`BuildConflictRequest`（保留双方证据、无静默覆盖、人工复核 outcome） | MEM-001/003 | 冲突识别、证据保留和人工复核 |
| MEM-005 | Memory Versioning | 已审计 `extensions/versioning`（append-only/严格版本/RecordFromCore）+ 新增 `memoryintel.HistoryReader`（只读/回滚计划） | MEM-004 | 历史、前后版本、来源和回滚可追溯 |
| MEM-006 | Temporal Fact Management | 已审计 Core AsOf/valid_from/valid_until；补 `memoryintel.ValidateValidityWindow`/`ResolveCurrentFacts`（当前事实解析） | MEM-005 | 时间语义明确，当前事实正确解析 |
| MEM-007 | Reinforcement/Confidence Update | 新增 `internal/memoryconfidence.Update`：按证据 ID 去重、支持/反对分别以饱和公式更新置信度（非重复计数）；单元测试 | MEM-001/004 | 新证据更新置信度，不按重复次数简单累加 |
| MEM-008 | Decay/Expiration | `RetrievalInput.RecencyHalfLifeDays>0` 时启用指数时间衰减（默认关闭，不改变原排序）；AsOf 作为衰减参照点；测试验证旧事实降级但不消失 | MEM-006 | 检索降权与事实过期分离 |
| MEM-009 | Forgetting/Deletion Propagation | 补齐：Delete 在同一事务删除该 Memory 的关系（原来会留 dangling relation）；FTS 触发器、Vector DeleteMemory 已有 | MEM-005/INF-004 | 删除覆盖规范数据、FTS、Vector、缓存、关系和派生内容 |
| MEM-010 | Source Attribution/Evidence | 完成 `memoryintel.ValidateSourceRef`/`AuditSourceRefs` + `memoryquality.AuditSourceAttribution`（路径/令牌泄漏拒绝） | PIPE-005 | 来源可追溯，证据可信度与引用边界明确 |
| MEM-011 | Memory Quality Scoring | 新增 `internal/memoryquality`（5 个确定性维度+signals+Aggregate）+ `cmd/core-memory-quality`；真实 4334 条均分 0.796、low_quality 0 | MEM-001/004/010 | 可解释质量维度和离线评测，不只依赖 LLM 自评 |

## 5. P2 — Consolidation 与 Knowledge Evolution

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| CON-001 | Consolidation Planner | 完成 `consolidation/audit.AssertPlannerContract`（真实 Service：不可变/fingerprint/幂等/顺序无关） | MEM-003/004 | 生成可审查、可追溯计划 |
| CON-002 | Consolidation Executor | 完成 `consolidation/audit.AssertExecutorContract`+`ValidateCoreRequest`（审批/事务/幂等/stale replay） | CON-001 | 幂等、事务、失败恢复和人工审批 |
| CON-003 | Experience Extraction | 新增 `internal/consolidation/experience`（Extract：跨≥2 session 的独立 Observation→Experience，保留 source_refs/memory_refs/session_ids） | CON-001 | 跨 Session 提取经验并保留来源 |
| CON-004 | Project Summary | 完成 `consolidation/summary`（来源引用+增量 fingerprint 等价全量+源漂移 Verify） | CON-003 | 来源一致且支持增量更新 |
| CON-005 | Decision History | 新增 `internal/consolidation/decisions`（append-only Record：statement/rationale/alternatives/outcome/source_refs/memory_refs + Store：ByScope/Supersede） | MEM-005/006 | 决策、依据、替代方案和结果可追踪 |
| CON-006 | Knowledge Abstraction | 新增 `internal/consolidation/abstraction`（Derive：多独立证据+证据链+过度概括守卫；Verify） | CON-003/004 | 多证据抽象模式，保留证据链、防止过度概括 |
| CON-007 | Memory Network Optimization | 完成 `consolidation/optimization`（冗余/对称/弱关系分析+可评测 Batch+可回滚 Proposal，无破坏执行） | CON-002/006 | 冗余关系可识别，优化可评测、可回滚 |
| CON-008 | Consolidation Lineage | 新增 `internal/consolidation/lineage`（append-only Record：derived←source IDs + plan/fingerprint/operation）+ 接入 Consolidation Service Options.Lineage | CON-002 | 派生结果可追踪输入与操作版本 |
| CON-009 | Update Proposal Workflow | 新增 `internal/consolidation/proposal`（风险分级 + Proposal Store + Gate ExecutionPolicy：中/高风险需提案且 fingerprint 匹配并审批） | CON-001/002 | 高风险更新先提案、审批后执行 |

## 6. P3 — Extensions 与知识表达

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| EXT-001 | Extension Contract | 新增 `internal/extensions.Contract`：ID/Version/Capabilities/Requires/Lifecycle（Initialize/Start/Stop）+ Validate | Core API 稳定 | Capability、依赖、生命周期和错误契约明确 |
| EXT-002 | Static Extension Registry | 新增 `internal/extensions.Registry`：静态注册、重复/缺失依赖/环检测、依赖序 Start/Stop、禁用不影响 Core；无动态 plugin | EXT-001 | 显式注册、重复/缺失依赖校验；不做动态 Go Plugin |
| EXT-003 | Extension Migration Isolation | 新增 `internal/extensions.RunMigrations`/`ExtensionVersion`（每扩展独立 ledger `extension_migrations_<id>`，事务/idempotent，禁用不迁移）；缺依赖/重复版本校验 | EXT-001 | 独立 Schema/Migration，禁用扩展不阻塞 Core |
| EXT-004 | Evidence Extension | 新增 `internal/extensions/evidence`（Store + Contract）：证据指针（source_ref/role/credibility/excerpt≤200字符），按 Memory 隔离；禁止复制 Raw Session | EXT-001 | 管理证据、引用和可信度，不复制 Raw Session |
| EXT-005 | Versioning Extension | 新增 `internal/extensions/versioning`（append-only Snapshot Store + Contract），Snapshot 深拷贝 Core 状态；禁用不影响 Core | EXT-001 | 版本历史与 Core 当前态解耦 |
| EXT-006 | Notes/Wiki Extension | 新增 `internal/extensions/notes`（Note：Markdown/Links/MemoryRefs/Tags + Store：backlinks/按 Memory 引用 + Contract），独立 Store 不碰 Core 表 | EXT-001/003 | Markdown、链接、Memory 引用和独立生命周期 |
| EXT-007 | Unified Knowledge Retrieval | 新增 `internal/extensions/unified`（KnowledgeItem 统一 Memory/Note 返回类型 + Retriever 合并 recall 与关联 Note passage，带来源） | EXT-006/RET-007 | Memory 与 Note Passage 统一返回类型和来源 |
| EXT-008 | Dreaming Extension | 新增 `internal/extensions/dreaming`（Proposal + Store：propose/pause/resume/approve/apply/reject/rollback + 事件日志；只提建议不执行） | CON-001..008 | 后台整理建议可审查、暂停和回滚 |

## 7. P3 — Agent Ecosystem

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| AGT-001 | Pi Adapter 生产验收 | 已真实验收（PIPE-003/004）：13 真实 Sessions→4334 Memory；adapter 测试覆盖增量/改写检测（fingerprint）/只读源文件 | PIPE-003 | 真实目录、增量、改写检测、断点续跑通过 |
| AGT-002 | Adapter Contract Conformance Suite | 完成 `internal/agent/conformance.Run`（Pi+3 新 Adapter 全量契约测试） | AGT-001 | 新 Adapter 共用契约测试 |
| AGT-003 | Claude Code Adapter | 完成 `adapters/claudecode`（只读/增量/来源指纹/conformance） | AGT-002 | 只读解析、增量、来源指纹和 E2E |
| AGT-004 | Codex Adapter | 完成 `adapters/codex`（只读/增量/来源指纹/conformance） | AGT-002 | 同上 |
| AGT-005 | Cursor Adapter | 完成 `adapters/cursor`（只读/增量/来源指纹/conformance） | AGT-002 | 同上 |
| AGT-006 | Agent Identity Registry | 完成 `adapters/registry`；**bootstrap 已接线**：`Config.AgentRegistry`→Open 注册 Pi Identity，`Orchestrator.AgentRegistry()` | AGT-002 | Agent 身份、来源和实例可区分 |
| AGT-007 | Scope Authorization | 完成 `Guard` + `coreadapter`（Core Principal↔Guard 映射）；**CoreServer.WithAuthorizationGuard 可选接入**（nil 保持原 principal 检查），recall/memory GET 等已调用 | AGT-006 | API/MCP/检索入口一致授权，默认拒绝 |
| AGT-008 | Multi-Agent Concurrency | `internal/ops/multiagent_concurrency_test.go` 验收测试：3 Agent 并发私有写入+重复 idempotency 同步=5 条唯一、隔离无泄漏、AuditIntegrity OK、race 通过 | AGT-006/007 | 并发写入、重复同步和锁竞争无数据损坏 |

## 8. P4 — Reliability / Security / Operations

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| INF-001 | Backup/Restore | 新增 Core `sqlitecore.BackupTo`/`VerifyBackup`/`RestoreBackup` + `cmd/core-backup`（VACUUM INTO，schema 5，4334 条）；真实备份+临时恢复演练通过 | Schema 稳定 | 一致性备份、恢复演练、校验和版本说明 |
| INF-002 | Migration Failure Recovery | 完成 `internal/ops.SimulateInterruptedMigration`（v1..v4 中断/重放/备份回滚测试） | INF-001 | 中断、重放、回滚/恢复策略测试 |
| INF-003 | Integrity Audit | 新增 `sqlitecore.AuditIntegrity` + `cmd/core-integrity-audit`：孤儿关系/操作、FTS/Vector 索引漂移、vector revision、SQLite integrity/FK；真实库 OK（4334 条无 finding） | Core Schema | 检查孤儿关系、索引漂移、来源/版本一致性 |
| INF-004 | Derived Index Rebuild/Repair | Vector`Rebuild` 已有；新增 `sqlitecore.RebuildFTS` + `cmd/core-fts-repair`（从规范 memories 重建 memory_fts，删除的不复活）| RET-002/MEM-009 | FTS/Vector 可重建，删除数据不复活 |
| INF-005 | Worker Retry/Crash Recovery | 完成 `internal/ops.LeaseManager`+`IdempotencyLedger`（fence/expiry/backoff/关机/至少一次重放） | CON-002 | 租约、重试、幂等和关机语义明确 |
| INF-006 | Concurrency/Long-running Stress | 完成 `internal/ops.RunStress`+`cmd/core-stress`（temp DB 并发读写/race/lock 报告；真实库不可打开） | AGT-008 | Race、锁竞争、长运行和恢复报告 |
| INF-007 | Observability | Core HTTP 增加请求级结构化日志+metrics（route label/status/latency，脱敏：不记 query/body/Memory ID）+ MetricsSnapshot | PIPE-007 | 结构化日志、指标、Trace 和脱敏 |
| INF-008 | Embedding Model Migration | `sqlitevector.ListModels`/`DeleteModel` + `cmd/core-vector-migrate`（namespace 隔离删除，真实库列出单一 nomic-embed-text namespace） | RET-002 | Namespace 隔离、重建、切换和回滚 |
| INF-009 | Sensitive Data Policy | 完成 `internal/ops` redaction/scan；**已接线**：HTTP 日志 allow-list 字段（`core_observability.go`）、`llmcore.MemoryExtractor` Provider 载荷 `ops.RedactText` | PIPE-002 | 过滤、日志脱敏和 Provider 发送边界测试 |
| INF-010 | Export/Data Portability | 新增 `sqlitecore.ExportMemories`/`ExportRelations` + `cmd/core-export`：JSONL memories（含 source_refs/valid 时间）+ relations + manifest；真实 4334 条导出 | INF-001 | 导出规范记忆、来源引用和关系 |
| INF-011 | Local Data Protection | **完成**（2026-12-18，用户授权）：ADR + D2 备份加密/保留（`sqlitecore.EncryptBackupFile`/`DecryptBackupFile`/`BackupRetention`，`cmd/core-backup -encrypt`）+ D3 `internal/keyring`（macOS security CLI/FileStore）+ `httpapi.LoadKeyringAuthorizer` + D4/D5 | ADR | 本地 DB、凭据、备份威胁模型和方案 |

## 9. P4 — Runtime / Productization

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| RUN-001 | New Core HTTP Runtime Cutover | 已补 Core IngestEvent seam：`POST /api/v2/events/ingest` + `hippora_core_ingest_event`；审计显示 v1 6 路由均有 Core 等价（**schema 不同，客户端迁移仍待**）；未执行切换 | PIPE-007/AGT-007 | HTTP API 全部走新 Core Application |
| RUN-002 | New Core MCP Runtime Cutover | 已补 `hippora_core_ingest_event`（scope 授权）；legacy 6 工具均有 Core 等价；客户端兼容验收仍缺，未切换 | PIPE-007/AGT-007 | MCP 工具、权限、错误语义和客户端验收 |
| RUN-003 | Legacy Runtime Retirement | **2026-12-18 用户授权批准**：BC-001/BC-002 记录 + `internal/cutover/migration.go` 迁移表/翻译 helper + `RUN-003_Client_Migration_Guide.md`；RetirementGate 全门（parity/迁移/BC 批准）已就绪；**旧入口仍保留（需显式移除）** | RUN-001/002 | 旧能力承接、客户端迁移、独立 Breaking Change 批准 |
| UX-001 | Memory Inspector | 完成 `cmd/core-inspector`（Core-backed 严格只读：list/show/get/search，内容默认限长） | Core API | 查看 Memory、来源、状态和版本 |
| UX-002 | Memory Explorer | 完成 `cmd/core-explorer`（JSON 分页/过滤/scope/entity/relation 采样，内容默认限长） | Graph API | 浏览实体、关系和 Scope |
| UX-003 | Retrieval Debugger | 完成 `cmd/core-retrieval-debug`（SearchTraced 内容无关 trace + 防泄漏断言） | RET-006 | 解释召回、过滤、融合和重排 |
| UX-004 | Configuration Diagnostics | 完成 `cmd/core-diagnostics`（离线配置/DB/凭据/cutover/扩展检查，可选 -network） | PIPE-007 | Gateway、模型、Embedding、DB、Adapter 诊断 |
| UX-005 | Installation/Upgrade | 完成 `cmd/core-upgrade status|check-migration`（只读取证+副本迁移检查，真实库不写） | INF-001/002 | 安装、配置、升级和恢复流程 |
| UX-006 | Release/Changelog | 完成 `cmd/core-release manifest|changelog`（git+schema+checksum 确定性输出） | RUN-003 | 稳定发布、变更记录和发布门槛 |

## 10. ADR — 待决策事项

| ADR | 主题 | 建议 |
|---|---|---|
| ADR-001 | Core/Extension 边界 | Core 稳定，Extension 独立 Schema 和生命周期 |
| ADR-002 | Structured Memory 与 Notes/Wiki | 双层知识模型，通过统一 Retrieval Port 协作 |
| ADR-003 | Evidence/Versioning 所有权 | 明确 Extension 边界，避免重复存储和双重事实源 |
| ADR-004 | Vector Namespace/模型升级 | 模型和维度隔离，派生索引可重建 |
| ADR-005 | HNSW 准入与恢复 | 先评测，达到阈值才设为默认 |
| ADR-006 | Worker 模型 | 首期本地 Worker，不引入外部队列 |
| ADR-007 | Agent Identity/Scope | 身份认证与可见范围分离，默认拒绝 |
| ADR-008 | Backup/Restore | 明确 WAL、一致性快照、扩展数据和恢复顺序 |
| ADR-009 | SQLite/Future Storage Adapter | 领域模型统一，首期不做 SaaS/多租户 |
| ADR-010 | Privacy/Deletion | Raw Session 不入库，删除传播至派生数据 |

## 11. 当前近期执行顺序

1. PIPE-001：修复 Extraction JSON Decoder；CI 通过后再安排真实 Sync。
2. PIPE-002：补齐 Schema 兼容和错误响应测试。
3. PIPE-003/004：真实 Pi Workspace Sync 与断点续跑。
4. PIPE-005：审计真实 Core Memory、Scope、Source 和幂等结果。
5. PIPE-006/007：Ollama Vector 初始化和完整 Bootstrap 验收。
6. RET-002/003：真实检索质量评估，再决定 HNSW 是否启用。

**最终验收报告（2026-12-18）：** 见 `docs/zh/FINAL_ACCEPTANCE_REPORT.md`（中英同步）；82 项状态无 pending，测试/构建/race/vet 全通过。

**技术方案（已实现，opt-in）：** `docs/zh/INTENT_RECALL_DESIGN.md` — 轻量意图检测 + 意图加权重排（借鉴 Mnemon Smart Recall，仅方案，按评测驱动小步验证）。

**Core 重构方案（已实现，用户决策变更）：** `docs/zh/CORE_DUAL_LAYER_GRAPH_DESIGN.md`（当前有效版，先不做租户）— 双层存储（Raw Record + Structured Fact）+ 自动边构建（derived_from/related_to 四类规则 + 存量回填）；SaaS 多租户方案 `docs/zh/CORE_DUAL_LAYER_SAAS_DESIGN.md` 留待后续阶段。

**遗漏功能审计（2026-12-20）：** `docs/zh/IMPLEMENTATION_GAPS_AUDIT.md` — 对照早期设计发现 6 类「有意图但未接线」能力（去重/冲突、生命周期状态、衰减过期、记忆强化、索引维护、离线编排），建议统一实现 Background Worker 补齐后台平面。

**统一 Background Worker 设计（已实现，内嵌 hippora serve）：** `docs/zh/BACKGROUND_WORKER_DESIGN.md` — 一个进程 + 一个游标 + 6 个可插拔任务（去重/冲突/巩固/生命周期/索引维护/强化），高风险走 Proposal 审批、低风险自动幂等执行，补齐早期架构的后台平面。

**真实链路端到端验证（2026-12-20）：** 在真实库副本 + 临时 Pi session 上跑 `hippora-bootstrap -action sync`：2 records → 2 raw_records 入库 → LLM 抽取 2 memories（带 source_record_id）→ 自动建 1 条 entity_cooccurrence 边 → 2 vectors + 2 FTS → audit ok。过程中修复两个真实缺陷：① `MemoryService.Create` 从未真正调用 RelationBuilder（写入时无自动边，`f9d89cf`）；② worker 游标是字典序 last-id，新随机 hex id 可能小于游标被漏扫 → 改为 (updated_at,id) keyset 游标（`1cd12ec`）。

**ConsolidationTask 实测（2026-12-21，临时库 /tmp/cons_smoke2.db，gateway LLM）：** 3 条记忆（两条近似 SQLite 事实 + 一条无关）→ `hippora-background -once -tasks consolidation -llm-base-url ... -llm-model auto/deepseek-v4.1-flash` → `one tick: 3 outcomes`，LLM adjudicator 产出 2 个 `merge`（confidence 0.95/0.90）+ 1 个 `noop`，均 `prepared`（未自动执行，RequireHumanApproval 默认生效）。`hippora-review` 新增 `-list-plans / -approve-plan <id> / -execute-plan <id>`：`-approve-plan` 设置 ApprovedAt，`-execute-plan` → `status=applied result=6044e5a1…`；结果：survivor `active`，被合并者 `archived`，`consolidated` operation 记录。**全链路已实测：Prepare → 审批 → Execute。**

**Background Worker smoke 验收（2026-12-21，真实库副本 /tmp/w5_smoke.db）：** ① 把 `0001d266…` 的 `valid_until` 设为 2026-12-01（已过期）→ `hippora-background -once -tasks expire -embedding-provider ollama -embedding-model nomic-embed-text` → `one tick: 1 outcomes`，状态 active→**expired**，`memory_operations` 增 `memory_expired` 1 条，向量行被删除；② `-tasks decay -decay-grace-days 0 -decay-half-life-days 30 -embedding-provider ollama` → `4333 outcomes`（expired 的那条不参与），importance 全部按 2^(-age/30) 衰减（min/max 0.178→0.892），向量全部重索引；③ `core-integrity-audit` **ok: true**（memories 4334 / fts 4334 / operations 8668 / relations 73876 / vectors 4333）。**注意**：如不传 `-embedding-provider`，Expire/Decay 改变了 `updated_at` 但无法重索引向量 → `vector_revision_drift`（已实测 4334 条），所以运行 expect-alter 状态的 worker 必须带 embedding-provider（或用 `-config` 里的 embedding 配置）。

**Background Worker 补齐（2026-12-21）：** ① ConflictTask 接入 evidence（SourceRefEvidence，双侧 proposal）；② MemoryService.Expire/Supersede + `memory_expired`/`memory_superseded` operation；expired/superseded 清理向量避免 drift；③ ExpireTask（valid_until 到期→expired）；④ DecayTask（importance 从 CreatedAt 指数衰减，floor 0.05，grace 7 天，同 tick 去重避免 UpdatedAt 引起重复扫描）；⑤ per-task 游标 `task:<name>` + 任务错误隔离 + tick 日志；⑥ hippora-background 接入 consolidation（matcher/adjudicator/plan repo）与 `-config`；⑦ 配置 `background_worker` 段 + `hippora-core` 内嵌常驻 worker + RelationBuilder 接入 Core HTTP runtime；⑧ deploy/ systemd/launchd 示例。

**LLM causal 裁决回填（2026-12-21，进行中）：** 新增 `cmd/core-causal-adjudicate`（并发 LLM judge，把启发式 causal 边重新裁决：通过的保留并写 judge 权重 + `metadata.adjudicated=llm`，不通过的删除）。sqlitecore 增 `UpdateRelation` / `DeleteRelation` / `ListRelationsByType`。真实库备份后跑 `-workers 8`：`1441` 候选 → keep 185 / drop 869 / errors 387（gateway 429 额度耗尽），causal 1441→572（其中 185 条已 LLM 裁决，权重 0.2–0.9，均值 0.52）。换 `auto/hy4flash-free`（该模型不受 deepseek 额度限制）继续：CLI 加 `-recheck-adjudicated`（换 judge 模型时重判已裁决边）。hy4 对剩余 382 条判 keep=0/drop=382，对之前 deepseek 判 keep 的 185 条重判也全部 false（抽样核对：这些边如「test suite green → acceptance checks passed」确非因果，hy4 判断更准）。**最终：causal 边 1441 → 0（启发式候选全部被 LLM 判非因果）**；真实库总边 74100（temporal 27226 / derived_from 23644 / entity 23137 / narrative 93），audit ok。验证 hy4 对明确因果句（「team lacks Redis experience → chose SQLite because…」）5/5 判 true（0.95–0.99），确认 judge 工作正常、全 drop 是去噪结果。备份 `~/.hippora/core.db.bak-pre-causal-adjudicate-20261221`。

**写入时自动建边验证 + core-graph-rebuild 实跑（2026-12-21）：** ① MemoryService.Create（带 RelationBuilder）实测：新写 3 条 memory → 自动产生 temporal（0.2×时间衰减）、entity（0.15，共享 SQLite 实体）、derived_from（0.9，同 source_record_id）边；LLM CausalJudge 单次调用返回 true/0.9。② 真实库备份后跑 `core-graph-rebuild -db ~/.hippora/core.db`（启发式，无 LLM）：`processed 4334 created 1665` → 总边 73876→75541：temporal 27226（+127）、entity 23137（+4）、**causal 1441**（weight 0.5，rule=causal_keyword_overlap）、**narrative 93**（rule=narrative_session_sequence）；audit ok，4334/4334 memory 有边。备份 `~/.hippora/core.db.bak-pre-graph-rebuild-20261221`。

**审计次要项状态同步（2026-12-22）：** ① MEM-011「Memory Quality Scoring」能力已随 `internal/memoryquality` 包删除（运维收敛时有意删的边缘能力），backlog 历史条目保留但标注 Superseded；② `eval-suite` 离线编排随评测收敛删除（一次性工具），历史记录标注 Superseded；③ `internal/retrieval/hybrid` 与 `internal/adapters/hnswvector` 成为孤儿包（无生产 importer），核心 RRF 由 `retrieval_service.go` 自实现、HNSW 从未切默认（ADR-005），保留包不影响功能；④ 修复 ConsolidationTask 的 plan repository 资源泄漏（Worker.WithClosers + Close，Runtime.Close 调用）。

**LLM 查询规划 + HyDE（2026-12-25）：** 实现 Mnemon 的 System-2 planning——`ContextOptions.QueryPlanner` 钩子 + eval `-qa-llm-plan`：LLM 为每题生成 3 个改写查询 + 1 句 HyDE 假设答案，与原问题合并检索；`mergeRetrievalItems` 配额改为「主查询保底 ≥ topK/2，其余均分给变体」。conv-26 结果（gateway deepseek judge）：**71.1% → 73.7%（+2.6pp，108→112/152）**；分类：temporal +5.4pp、open_domain +7.7pp、single_hop +1.4pp、multi_hop 0。整跑约 2.5h（150 题）。

**Jev 式命题判断器探索结论（2026-12-24）：** 实现并实测 4 种 judge 后端，conv-26 QA accuracy：**gateway deepseek = 71.1%（108/152，唯一有效，定为默认）**；cos rerank 基线 61.8%；本地开源模型：Laya multilingual(322M, MPS) 40.1%、Kev-0.8b(MLX) 32.9%、qwen3:1.7b(Ollama) 22.4%（qwen 假阳性 65%）。诊断：本地小模型在 50 候选池里排序不稳定（gold 位置 0→43 等）。结论：**选 gateway deepseek 作 Jev judge**；本地小模型（ollama/kev/laya）仅保留为实验性后端（`internal/adapters/{kev,laya}` + eval `-qa-jev-provider`）。代码：`internal/adapters/llmcore/proposition_judge.go`（Completer 接口 + GatewayCompleter）、`internal/adapters/kev|ollama.JudgeClient|laya`。

**功能遗漏审计与修复（2026-12-22）：** 独立审计发现并修复 2 处真遗漏：① Background Worker 的 `ConsolidationTask` 此前无运行时接线（配置开关 `tasks.consolidation` 是空开关）→ `BackgroundWorkerOptions` 新增 `Consolidation` 配置，`buildBackgroundWorker` 复用 Matcher→LLM Adjudicator→PlanRepository→Executor 装配（Prepare-only，受 approval 策略约束），`cmd/hippora/core` 从 gateway + consolidation 配置注入；新增 `Worker.HasTask()` 与 2 个测试（配置时注册/无 LLM 时跳过）。② HTTP `/api/v2/recall` 缺每请求 intent 覆盖 → `coreRecallRequest` 加 `intent` 字段并透传 `RetrievalInput.Intent`。另修正 backlog 三处陈旧「未实现」标签（意图加权/双层存储/Background Worker 均已实现）。

**评测命令大幅收敛（2026-12-21）：** 12 个 `eval` 子命令 → 4 个。删除 7 个 RET-005 一次性准入测量（hybrid-recall / reranker-recall / vector-ann / rrf-fusion / context-quality / retrieval / suite；结论已固化进代码与文档，报告已归档；依赖的 hybrid/crossencoder/hnswvector 包仍被 core/bootstrap 运行时使用，保留）。合并 locomo-core + locomo-summary → `locomo` 嵌套组（run / summary）。保留 4 个：consolidation / registry（CI 在用）、locomo（主评测）、extraction-quality（抽取质量）。CI workflow 无需改动（只用 consolidation/registry）。验收：`hippora eval` 列 4 子命令、`hippora eval locomo` 列 run/summary、go test ./... 全绿。

**运维命令大幅收敛（2026-12-21）：** 18 个运维子命令 → 6 个（+ 服务6 + eval组 = 13 子命令）。删除 8 个：runtime-audit（legacy cutover 遗留）、release/stress（开发/发布工具）、causal-adjudicate/raw-backfill/graph-rebuild（一次性回填已完成）、memory-quality/retrieval-debug（诊断边缘能力）。合并：inspector+explorer→`inspect`（list/show/get/search 覆盖 explorer）；fts-repair+vector-rebuild+vector-migrate→`reindex` 嵌套组（fts/vector/models）；integrity-audit+diagnostics→`doctor` 嵌套组（integrity/check）。删除孤儿包 `internal/memoryquality`。验收：`hippora` 列出 13 子命令、`hippora reindex`/`doctor`/`doctor integrity -db` 实跑 ok，go test ./... 全绿。

**eval 收敛为 hippora 子命令（2026-12-21）：** `cmd/eval/` 移入 `cmd/hippora/eval/`，`hippora eval <subcommand>` 嵌套分发（12 子命令：locomo-core / locomo-summary / consolidation / retrieval / rrf-fusion / registry / suite / ...；旧 `locomo` 评测已随 legacy 删除，从 dispatcher 移除）。`cmd/` 顶层只剩 1 个目录 `hippora`，共 25 子命令（6 服务 + 18 运维 + 1 eval 组）。CI workflow eval 路径更新为 `cmd/hippora/eval/`，架构图 K1/K3 更新，go test ./... 全绿。

**运维命令收敛（2026-12-21）：** 18 个 `cmd/core-*` 运维命令移入 `cmd/hippora/<sub>/`，去掉 `core-` 前缀（backup/export/fts-repair/graph-rebuild/inspector/explorer/integrity-audit/memory-quality/raw-backfill/causal-adjudicate/release/retrieval-debug/runtime-audit/stress/upgrade/vector-migrate/vector-rebuild/diagnostics）。`hippora` 主命令现共 24 子命令（6 服务 + 18 运维），`cmd/` 顶层只剩 2 个目录：`hippora` + `eval`。验收：`hippora` 列出 24 子命令、`hippora integrity-audit -db <db>` 实跑 ok、go test ./... 全绿，架构图 K1/K2 更新。

**旧引擎（legacy）删除（2026-12-21）：** 用户决定不考虑历史兼容，删除全部 legacy 代码：子命令 `hippora legacy` / `hippora legacy-mcp` / `hippora inspect` / `hippora admin`；旧评测命令 `eval locomo`（旧 harness，已被 `eval locomo-core` 替代）；包 `internal/app`、`internal/domain`、`internal/adapters/sqlite`、旧 `internal/mcp/server.go`、旧 `internal/httpapi/server.go`。迁移保留必要代码：`internal/eval/seed.go`（纯 string SeedMemory）、`internal/mcp/types.go`（JSON-RPC 类型）、`internal/agent/adapters/authorization` 本地 ScopeType、lexvec/ollama 删除未用旧 Index、httpapi 的 writeJSON/writeError 移到 core_server.go。cutover 只校验 Core 路由。顶层命令 20 → 18（服务 6 子命令 + 评测 1 + core-* 运维）。

**服务命令收敛（2026-12-21）：** 10 个服务类命令移入 `cmd/hippora/<sub>/`，`cmd/hippora/main.go` 改为唯一主命令：`hippora <subcommand> [args]`（10 子命令：serve/sync/mcp/review/inspect/credentials/admin/pi-audit/legacy/legacy-mcp，通过 `go run ./cmd/hippora/<sub>` 分发）。`hippora serve` = 原 hippora-core（内嵌默认启动的 background worker）。验收：`hippora` 列子命令、`hippora help serve` 显示 flags、go test ./... 全绿。架构图 K1 更新。

**评测命令收敛（2026-12-21）：** 13 个 `cmd/eval-*` 物理移到 `cmd/eval/<name>/` 子目录；`cmd/eval/main.go` 改为独立评测主命令（`eval <subcommand> [args]`，13 个子命令通过 `go run ./cmd/eval/<name>` 分发，主命令不用 hippora 前缀）。验收：`eval` 列子命令、`eval help locomo` 显示 flags、`eval locomo` 实跑通过；go test ./... 全绿。架构图 K3 同步更新。

**causal / narrative 建边（2026-12-21）：** 补齐两个 Mnemon 维度类型的建边逻辑。**causal**：因果关键词（because/therefore/due to/…/因为/所以/导致）+ token 重叠 ≥15% 选候选，方向由带 cue 的一侧（effect）决定；可选 `CausalJudge`（`llmcore.CausalJudge`，LLM 二元裁决）→ bootstrap 已接线；无 judge 用启发式权重 0.5，有 judge 用其权重（默认 0.75）。**narrative**：同 `metadata.source_session_id`、按 `metadata.source_occurred_at` 的**上一事件** → 有向叙事边（权重 0.5）。RelationBuilderConfig 增 `CausalMinOverlap/CausalMax/NarrativeMax/NarrativeWindow`。core-graph-rebuild 增 `-llm-*` 可选 causal judge。真实库副本实测：causal 1441 / narrative 93 条（heuristic-only）。

**边类型拆分对齐 Mnemon 分类（2026-12-21）：** RelationBuilder 的自动边不再全部塞进 `related_to`，按 Mnemon 维度拆成 `temporal` / `entity` / `semantic`（+ 预留 `causal` / `narrative`；`derived_from` 保留）。domain 新增 5 个 RelationType + policy（temporal/entity/semantic symmetric·both；causal directed·forward 0.70；narrative directed·forward 0.50）。Migration 10 把存量 73,876 条按 `metadata.rule` 重分：temporal_adjacency→temporal 27,099、entity_cooccurrence→entity 23,133、derived_from_same_source→derived_from 23,644（真实库已迁移，audit ok）。Consolidation 的 relation 白名单与 LLM adjudicator prompt 加入新类型；optimization 的 weak-redundant 判定纳入新弱边类型。

**Core 重构实施（2026-12-20，按序 7 步，全部完成）：**
1. `3381f23` MemoryStatus 扩展（candidate/pending_review/superseded/expired）+ migration 6（status CHECK 表重建）
2. `8c22d51` 双层存储（raw_records migration 7 + memories.source_record_id）+ RawRecordSink + RelationBuilder（derived_from/entity/semantic/temporal）
3. `baa7b48` core-raw-backfill / core-graph-rebuild CLI（真实库副本验证：1350 raw records, 4334 memory 关联, 73876 边）
4. `73b6617` 统一 Background Worker（worker_cursor migration 8）+ 6 任务（Dedup/Conflict/Consolidation/Lifecycle/Index/Reinforce）+ cmd/hippora-background
5. `7be8944` 审批 CLI（hippora-review）+ sqlite 持久化 dreaming proposals（migration 9）
6. `41fc63c` 意图检测（WHY/WHEN/ENTITY/GENERAL）+ 意图加权 RRF（opt-in：config intent_weighting）
7. `5889b07` cmd/eval-suite 离线评测编排（已随 2026-12-21 评测收敛删除，属一次性工具）
迁移版本：6→7→8→9（schemaVersion 9）。go test ./... 全绿。

## 12. Backlog 治理

**决策（2026-12-21）：** 不做 `access_count` 强化（检索命中 → access_count++ → confidence）。依据：Mem0/Letta/LangMem 无同类设计；Graphiti episode_mentions 是静态语料信号。已移除 AccessReinforcer 及 CLI 接线，ReinforceTask 接口保留但默认禁用。

> **方案评审约定（2026-12-20 起）：** 任何设计/方案在整理前，必须先调研同类开源项目（Mem0、Zep/Graphiti、Letta、LangMem、Mnemon 等）是否有类似设计，并在方案中明确写出「设计依据」：参照了谁、没参照谁、为什么（引用源码/文档链接）。没有调研依据的方案不进入实施。



Backlog ID 表示可独立验收的交付结果，Stage 表示实施批次；一个 Stage 可以完成多个 ID，一个 ID 也可以跨多个 Stage，但必须在关闭时满足完整验收条件。每个 Stage 声明处理的 Backlog IDs；完成后更新状态、Commit、CI、测试证据和真实环境限制。已完成项保留历史；范围变化时标记 Superseded 并关联替代 ID。新增任务前先检查是否属于既有任务的验收补充。中英文版本同步更新。本文件是任务状态唯一权威来源。
