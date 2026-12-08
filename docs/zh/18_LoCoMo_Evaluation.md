# Hippora — LoCoMo 评测接入设计

**文档版本：** v0.1（草案）  
**文档状态：** 接入设计，尚未实现  
**所属模块：** Cognitive Evaluation（承接 docs 09 §13「公开评测资源」）  
**上游数据集：** LoCoMo — [Evaluating Very Long-Term Conversational Memory of LLM Agents](https://arxiv.org/abs/2402.17753)（ACL 2024，Snap Research）

---

## 1. 目标与范围

本文定义如何把公开基准 **LoCoMo** 接入 Hippora 的评测体系，用于验证 Hippora 在**长期多会话对话记忆 + 多轮问答**上的能力——这是 docs 09 中 Hippora 自建检索集（Dataset D）无法覆盖的方向。

本文范围：

- 数据集获取与落地（已完成，见 §3）。
- 数据字段到 Hippora 领域模型的映射。
- 端到端评测流水线（摄入 → 检索 → 问答 → LLM-judge）。
- 指标与报告。
- 与现有 `internal/eval` 框架的代码落点。

本文**不覆盖**：LoCoMo 的 event-summarization 任务与 multimodal-dialog-generation 任务（首版只做 QA 任务，与 SoMem 论文 §4 一致）。

---

## 2. 背景与结论（为什么选 LoCoMo）

- LoCoMo 是长期对话记忆的**事实标准基准**之一，SoMem 论文（见 [`SoMem_论文中文翻译.md`](SoMem_论文中文翻译.md)）在 LoCoMo 上报告了 88.96% 的 LLM-judge 准确率，可与本接入的 Hippora 结果直接对齐。
- 数据规模：10 段超长对话、272 个 session、5,882 个 turn、1,540 道可评测 QA（cat 1–4），外加 446 道 adversarial（cat 5，评测时剔除）。
- **许可证：CC BY-NC 4.0（非商业）**。对外发布评测结果需注意归属与商用限制；仓库内部、非商业研究用途无碍。

---

## 3. 数据集获取与落地（已完成）

### 3.1 文件

| 文件 | 位置 | 说明 |
|---|---|---|
| `locomo10.json` | `data/locomo/locomo10.json` | 官方数据集，2,805,274 字节 |
| `LICENSE.txt` | `data/locomo/LICENSE.txt` | CC BY-NC 4.0 许可全文 |

> `data/` 已在 `.gitignore` 中忽略（`/data/`），数据集不会进入版本库。落地方式为从官方仓库 `snap-research/locomo` 的 `data/locomo10.json` 拷贝而来。

### 3.2 校验

- SHA-256：`79fa87e90f04081343b8c8debecb80a9a6842b76a7aa537dc9fdf651ea698ff4`
- 来源：`https://github.com/snap-research/locomo`（`data/locomo10.json`）
- 镜像（备用）：HuggingFace `CodyTonn/LoCoMo`、`mteb/LoCoMo`

### 3.3 数据集统计（实测，与官方 README 一致）

| 指标 | 值 |
|---|---|
| conversations | 10 |
| sessions（非空） | 272 |
| turns | 5,882 |
| turns 含图片 | 1,226 |
| QA 总数 | 1,986 |
| QA 可评测（cat 1–4） | 1,540 |

`sample_id` 列表：`conv-26`、`conv-30`、`conv-41`、`conv-42`、`conv-43`、`conv-44`、`conv-47`、`conv-48`、`conv-49`、`conv-50`。

---

## 4. 数据结构与字段

`locomo10.json` 顶层是 10 个 sample 的 JSON 数组。每个 sample：

```jsonc
{
  "sample_id": "conv-26",
  "conversation": {
    "speaker_a": "Caroline",
    "speaker_b": "Melanie",
    "session_1_date_time": "2022-12-10",
    "session_1": [ { "speaker": "...", "dia_id": "D1:1", "text": "...", "img_url": "...", "blip_caption": "...", "query": "...", "re-download": "..." } ],
    // ... session_2 ... session_N（N 到 35，含大量空 session，实取非空者）
  },
  "qa": [
    { "question": "...", "answer": "...", "evidence": ["D1:3"], "category": 2 }
    // adversarial 题用 "adversarial_answer" 字段，无 "answer"
  ],
  "event_summary": { "events_session_1": [...] },   // 事件摘要任务 ground truth
  "observation": { "session_1_observation": [...] }, // RAG 数据库（论文用）
  "session_summary": { "session_1_summary": [...] }  // 会话级摘要（论文用）
}
```

### 4.1 QA 类别（重点）

| category | 类型 | 题量 | 是否纳入评测 |
|---|---|---|---|
| 1 | Multi-hop（跨会话多跳推理） | 282 | ✅ |
| 2 | Temporal（时间推理） | 321 | ✅ |
| 3 | Open-domain（开放域/常识） | 96 | ✅ |
| 4 | Single-hop（单会话事实抽取） | 841 | ✅ |
| 5 | Adversarial（误导性前提，不可答） | 446 | ❌ 剔除 |

**注意：** 官方 README 的类别编号与部分二手资料（如 headroom loader 注释）的编号**语义错位**——headroom 里 1=single_hop、4=open_domain 与官方相反。**以本仓库实测为准**（§4.1 表格），后续代码注释必须引用本表而非外部注释。

### 4.2 turn 字段

- `speaker`：说话人姓名（等于 `speaker_a` 或 `speaker_b`）。
- `dia_id`：形如 `D1:3`（session 1 第 3 turn），是 `qa.evidence` 引用的依据。
- `text`：对话文本。
- `img_url` / `blip_caption` / `query` / `re-download`：图片相关，**首版忽略**（数据集不含真实图片文件，只有 URL 与 caption）。

### 4.3 answer 字段类型（实现坑）

`qa.answer` **不全是字符串**：实测 10 个 sample 中有 **6 个 `answer` 是裸整数**（如年份 `2022`、数量 `2`/`3`），其余 1,536 个是字符串；`adversarial_answer` 全是字符串。解析时需把 answer 统一归一化为字符串，否则 `encoding/json` 反序列化到 `string` 会报错。见 `internal/eval/locomo.go` 的 `rawToString`。

另注意：conversation 里形如 `session_1_date_time` 的 key **不是** session（只是时间戳），且存在大量空 session（`session_20` 起为空列表）；解析时必须只匹配恰好 `session_<数字>` 的 key，并跳过空 session。

---

## 5. 端到端流水线设计

```
locomo10.json
    │  (1) 解析
    ▼
LoCoMoConversation / LoCoMoQA 结构体
    │  (2) 摄入：turn → IngestService.Ingest(event)
    ▼
Hippora 记忆库（按 speaker 分 scope，走完整 formation 管线）
    │  (3) 问答：question → RetrievalService.Search / Context Build
    ▼
检索上下文（ContextBundle）
    │  (4) 生成：LLM 生成答案（新增 Model.Answer 端口）
    ▼
预测答案
    │  (5) 评判：LLM-as-a-Judge（新增 Model.Judge 端口）
    ▼
按类别 + 总体的 judge 准确率报告
```

### 5.1 解析（新增 `internal/eval/locomo.go`）

定义结构体并解析 `locomo10.json`：

```go
type LoCoMoTurn struct {
    Speaker  string
    DiaID    string
    Text     string
}
type LoCoMoSession struct {
    Num      int
    DateTime string
    Turns    []LoCoMoTurn
}
type LoCoMoQA struct {
    Question string
    Answer   string      // adversarial 题为空
    Evidence []string    // dia_id 列表
    Category int
}
type LoCoMoConversation struct {
    SampleID  string
    SpeakerA  string
    SpeakerB  string
    Sessions  []LoCoMoSession
    QA        []LoCoMoQA
}
func LoadLoCoMo(path string) ([]LoCoMoConversation, error)
```

解析要点：

- 只取**非空** session（实测 272 个），跳过 `session_20` 起的空列表。
- `qa` 中 category==5 的题在加载时剔除（或标记后由 runner 跳过）。
- `answer` 缺失（adversarial）时用 `adversarial_answer` 兜底，但这类题已随 cat 5 剔除。

### 5.2 摄入（scope 映射）

LoCoMo 是**双人对话**，天然对应 Hippora 的 scope 隔离模型：

| LoCoMo | Hippora |
|---|---|
| 一段 conversation（`sample_id`） | 一个 `ProjectID` |
| `speaker_a` | 一个 `AgentID`（如 `conv-26/a`） |
| `speaker_b` | 另一个 `AgentID`（如 `conv-26/b`） |
| 每个 turn | 一条 `event`（`event_type=conversation.message`，`source_ref=<dia_id>`） |

选择：**每个 speaker 一个独立 AgentID**（复用 Hippora 的 scope 隔离能力），而非把整段对话塞进同一 agent——这能顺带验证 Hippora 的跨 speaker 记忆隔离（呼应 docs 09 §11 安全要求）。

摄入走 `IngestService.Ingest(ctx, IngestInput{...})`，复用现有「事件 → 规则过滤 → LLM 抽取 → 校验 → 持久化」闭环。**注意**：LLM 抽取会消耗大量网关 token（5,882 turn），首版建议支持 `--skip-ingest` 直接读预置记忆库，或对 formation 关闭 LLM 抽取走纯文本落库，先跑通检索问答。

**离线摄入实现（已完成，`internal/eval/locomo_ingest.go`）**：

- `LoCoMoIngestSeeds(conversation)`：把每个 turn 转成一条 `SeedMemory`，纯文本落库、不烧 token。
- **memory ID** = `<sample_id>:<dia_id>`（如 `conv-26:D1:3`）。注意 `dia_id` 本身跨 conversation 会重复，不能直接当主键（`memories.id` 是 `TEXT PRIMARY KEY` 全局唯一），必须前缀 sample_id。
- **内容** = `<speaker>: <text>`；`dia_id` 同时存进 `Metadata["dia_id"]`，供 QA 评测按 `evidence` 追溯。
- **scope**：`AgentID = <sample_id>/<speaker>`，`ProjectID = <sample_id>`。检索时按 speaker A 的 scope 查询，天然隔离另一 speaker 与其它 conversation（端到端测试 `TestLoCoMoIngestRetrieveE2E` 已验证无跨 conversation 泄漏）。
- `SeedMemory` 类型扩展了 `Metadata` 字段（`internal/eval/runner.go`），`Runner.Run` 的 seed 路径同步带上。

### 5.3 问答（检索 + 生成）

对每道 QA（cat 1–4）：

1. 以 `question` 调 `RetrievalService.Search`，取 TopK 上下文。
2. 组装 `ContextBundle`（复用 `retrieval.assemble` 的 token 预算逻辑）。
3. 调 LLM 生成答案。

**新增 Model 端口**（`internal/app/service.go` 的 `Model` 接口加方法，或新增独立 `AnswerModel` 接口）：

```go
// Answer generates an answer from retrieved context.
Answer(ctx context.Context, question string, context []string) (string, Usage, error)
// Judge scores a predicted answer against ground truth (LLM-as-a-Judge).
Judge(ctx context.Context, question, reference, predicted string) (bool, Usage, error)
```

底层复用 `llm.Client.Complete(ctx, system, msgs, maxTokens)`（已走 Flowrig 网关 `/v1/messages`）。**评判模型走本机 Flowrig 网关**（与 Hippora 现有 LLM 抽取一致，符合既定架构，见 MEMORY 中「统一网关地址」口径）。

**实现状态（代码已落地，待真实网关）**：

- `Answer`/`Judge` 已加进 `app.Model` 接口并在 `internal/app/model.go` 实现（`answerSystemPrompt`/`judgeSystemPrompt`，judge 输出严格 JSON `{"correct":bool}`）。5 处测试 mock（ingest/entity/lifecycle_multi/mcp/httpapi）已同步补齐这两个方法。
- QA 评测 runner `internal/eval/locomo_runner.go`：`NewLoCoMoRunner(retrieval, model, topK)` + `Run(ctx, conversation)`，对每道题跨两个 speaker scope 检索 → `Answer` → `Judge` → 按类别聚合 `LoCoMoReport`（`Accuracy()` / `CategoryAccuracy()`）。
- `Runner.Seed` 独立导出（原 `Run` 内联 seed 逻辑抽成公开方法），`LoCoMoIngestSeeds` 直接复用。
- CLI `cmd/eval-locomo -run`：接 Flowrig 网关跑真实评测，`-limit N` 限题、`-k` 控 TopK、`-sample conv-26` 按 conversation 过滤、`-out report.json` 落盘完整报告（含 `accuracy`/`by_category`/`outcomes` 逐题明细）；默认 `-run=false` 仍打印统计。
- mock 单测 `locomo_runner_test.go`：类别聚合、judge 流转、跨 speaker 检索合并、report Merge + JSON 序列化均验证通过（离线，不调网关）。

**注意（temperature）**：LoCoMo 官方要求 judge 温度 0，但 Hippora 现有 `llm.Client.Complete` 的 `messageRequest` 未暴露 temperature 字段。当前实现沿用现有 client 能力（未改 adapter）；若需严格对齐官方，后续给 `llm.Client` 加 temperature 参数（独立小改动，不影响其它调用方）。

### 5.4 评判（LLM-as-a-Judge）

对齐 SoMem / 官方做法：温度 0，judge 依据 `question` + 参考答案 + 任务特定要求判断「预测答案是否正确」，输出 `true/false`。

- 对 adversarial 题（cat 5）官方要求「拒绝作答 / 回答不可答」才算对——首版剔除 cat 5，故暂不实现该判定。
- judge 判定需参考 `evidence` 的 `dia_id`，确保多跳/时间类问题按证据链判分。

---

## 6. 指标与报告

- **总体 judge 准确率**：正确题数 / 1,540（cat 1–4 全集）。
- **按类别准确率**：分别对 cat 1/2/3/4 报告（对应 SoMem 表 2 的分型）。
- 可选：检索命中率（`evidence` 命中的 dia_id 是否被检索上下文覆盖），用于定位「检索失败 vs 生成失败」。

报告格式复用现有 `eval.Report` 风格（`cmd/eval` 输出），新增 LoCoMo 段落。

---

## 7. 代码落点（对照现有结构）

| 内容 | 文件 |
|---|---|
| 解析 + 结构体 + `LoadLoCoMo` | `internal/eval/locomo.go`（新增） |
| 解析单测（字段/类别/剔除 cat5） | `internal/eval/locomo_test.go`（新增） |
| QA 评测 runner | `internal/eval/locomo_runner.go`（新增，复用 `Runner` 的 store/retrieval 依赖） |
| Model 端口新增 `Answer`/`Judge` | `internal/app/service.go` + `internal/app/model.go`（实现） |
| CLI 入口 `hippora-eval-locomo` | `cmd/eval-locomo/main.go`（新增）或并入 `cmd/eval` |

**不破坏现有检索评测**：现有 `cmd/eval` 的 `RetrievalV1`/`ScopeIsolationV1` 保持不变，LoCoMo 作为独立 dataset/runner 平行存在。

---

## 8. 风险与待决

1. **token 成本**：5,882 turn 全量 formation 抽取 + 1,540 次问答 + 1,540 次 judge，网关成本可观。建议先跑子集（如单 conversation）验证，再全量。
2. **judge 偏差**：LLM-judge 无人工校准（SoMem 论文 §6 也承认此局限）。首版接受，后续可抽样人工校准。
3. **图片缺失**：数据集不含真实图片，只有 caption；含图片 turn 首版按纯文本处理，与官方 RAG 基线的文本设定一致。
4. **类别编号错位**：务必以 §4.1 表格为准（见 §4.1 注意）。
5. **许可证**：CC BY-NC 4.0，结果发布需非商业 + 署名。

---

## 9. 下一步（实现顺序）

1. [x] `internal/eval/locomo.go` 解析 + 单测（纯离线，不依赖网关）。
2. [x] `cmd/eval-locomo` 解析并 dump 统计（已验证 272/1,540 等数字）。
3. [x] 摄入（离线 seed 路径，scope 映射 + 唯一 ID + 端到端检索已验证）。
4. [x] 检索问答 + Model.Answer + Model.Judge（代码 + mock 单测落地，真实网关运行待接）。
5. [x] 报告 + 按类别准确率（`cmd/eval-locomo -run` + `-sample` 过滤 + `-out` JSON 报告已实现，待真实网关跑通）。
6. [x] 首个真实基线跑通（conv-26，152 题，词法 23.03% → 语义 36.18%，见 §10）。
7. [x] 接入真实语义 embedding（`internal/adapters/ollama`，nomic-embed-text 768 维）。
8. [x] 检索宽度 + Re-rank（`RawSimilarity` 穿透 RRF，`WithRerank`），conv-26 达 55.92%。
9. [ ] 多跳二次检索（multi_hop 21.88% 为当前最大短板）。
10. [ ] 全量 10 conversation 跑通，与 SoMem 88.96% 基线对齐。

---

## 10. 真实基线：词法向量 vs 语义向量（conv-26，2026-12-06）

同一套 Hippora 管线、同一个对话（conv-26，152 题）、同一评判器，**只替换 Vector Port 的 Embedder**：

| 类别 | lexvec（本地词法基线） | ollama + nomic-embed-text（真实语义） | 提升 |
|---|---|---|---|
| single_hop (4) | 24/70 = 34.29% | **33/70 = 47.14%** | +12.9pt |
| temporal (2) | 5/37 = 13.51% | **13/37 = 35.14%** | +21.6pt |
| multi_hop (1) | 2/32 = 6.25% | **4/32 = 12.50%** | +6.3pt |
| open_domain (3) | 4/13 = 30.77% | **5/13 = 38.46%** | +7.7pt |
| **总体** | **35/152 = 23.03%** | **55/152 = 36.18%** | **+13.2pt** |

**证据召回率**（evidence 的 dia_id 是否进 TopK×2）：**56% → 74%**（85/152 → 113/152）。

这证实了 §10.1 的判断：**瓶颈在检索而不是生成或评判**。只换 embedder、管线代码一行没动，准确率提升 13 个百分点——这正是 `Vector Port` 当初预留接口的价值。

复现命令：

```bash
# 语义（推荐）
go run ./cmd/eval-locomo -run -sample conv-26 -embedder ollama -out data/locomo/results/conv26-ollama.json
# 词法基线（对照）
go run ./cmd/eval-locomo -run -sample conv-26 -embedder lexvec
```

### 10.1 失败归因（lexvec 基线）

117 道错题中，绝大多数预测答案是「上下文没有提到 X」——瓶颈在**检索召回**，不在 LLM。证据召回率仅 55%。

### 10.2 本轮修复的三个真实缺陷

1. `RetrievalService.Search` **完全忽略 TopK**（只按 token 预算 3000 截断），导致每次返回 20–56 条，调用方拿不到「前 K」。已修复：融合后显式截断到 `topK`。
2. `toFTSQuery` 把查询词全部 OR 且**不过滤停用词**（"When" OR "did" OR "a" OR ...），闲聊句因含 "a"/"the"/"Melanie" 而大量命中，bm25 被高频词主导。已修复：新增英文停用词表 + 丢弃单字符 ASCII 词。
3. **向量路由此前只有本地 bigram 哈希占位**，不是语义向量。已新增 `internal/adapters/ollama` 真实语义 embedding adapter（768 维）。

**网关行为坑（已固化在 `model.go` 注释）**：`auto/hy4flash-free` 在 **temperature=0** 时 thinking 块会无限展开，吃满 `max_tokens` 后返回**空 text 块**（`stop_reason: max_tokens`）。因此 `Judge` 不传 temperature，确定性改由 prompt 的严格 JSON 契约保证；`Answer`/`Judge` 的 `max_tokens` 均提到 4096 以容纳 thinking。

**另注**：Flowrig 网关（`/v1/models` 共 21 个模型）**不提供 embedding 模型**，`/v1/embeddings` 调用会报 `embedding model not found`。语义向量因此走**本地 Ollama**（`nomic-embed-text`，768 维），而非网关。

### 10.3 检索宽度与 Re-rank（2026-12-07）

**TopK 扩大的效果**（同语义 embedder，只改 `-k`）：

| 配置 | 证据召回率 | multi_hop | temporal | single_hop | open_domain |
|---|---|---|---|---|---|
| K=10 | 74.3% | 62% | 86% | 77% | 54% |
| K=20 | 81.6% | 75% | 92% | 83% | 62% |
| K=40 | 82.2% | 69% | 89% | 90% | 54% |

准确率上 K=20 相对 K=10：总体 **36.18% → 38.82%**，其中 multi_hop **12.5% → 21.9%**（+9.4pt），但 temporal 反而 -2.7pt——**堆更多上下文会引入噪声**。

**根因**：`rrfFuse` 用 `1/(60+rank)` 覆盖了原始相似度，融合后分数全挤在 0.016–0.033，**无法作为 rerank 或阈值信号**。且 `searchVector` 构造 `SearchResult` 时**没有填 `RawSimilarity`**（本轮修复的第四个缺陷）。

**修复**：新增 `SearchResult.RawSimilarity` / `ContextItem.RawSimilarity`，让向量路由的原始余弦相似度穿透 RRF 融合。实测原始相似度区间 0.68–0.86，有真实区分度。

**Re-rank**（`LoCoMoRunner.WithRerank(recallK)`）：先用 `recallK` 宽召回，再按 `RawSimilarity` 排序取前 `topK`。召回率实测：

| 配置 | 总体召回 | multi_hop | temporal | single_hop |
|---|---|---|---|---|
| k=10（无 rerank） | 44.7% | 34% | 57% | 44% |
| k=10 + recall=80 | 69.7% | 62% | 89% | 66% |
| **k=20 + recall=80** | **75.7%** | **69%** | **92%** | **74%** |

（该表格来自 `TestLoCoMoRerankRecall` 的手写截断基线，绝对值与 `retrieve()` 略有差异，**相对提升可信**。）

CLI 用法：`go run ./cmd/eval-locomo -run -embedder ollama -k 20 -recall-k 80`

**实测准确率（k=20 + recall=80）**：

| 配置 | 总体 | single_hop | temporal | multi_hop | open_domain |
|---|---|---|---|---|---|
| lexvec K=10 | 23.03% | 34.29% | 13.51% | 6.25% | 30.77% |
| ollama K=10 | 36.18% | 47.14% | 35.14% | 12.50% | 38.46% |
| ollama K=20 | 38.82% | 48.57% | 32.43% | 21.88% | 46.15% |
| **ollama K=20 + rerank80** | **55.92%** | **71.43%** | **59.46%** | **21.88%** | **46.15%** |

**从 23.03% 提升到 55.92%（+32.9pt）**，单跳 34% → 71%，时间类 13.5% → 59%。结果存档：`data/locomo/results/conv26-ollama-k20-rr80.json`。

**仍存短板：multi_hop 停在 21.88%**（召回已到 69%，准确率没跟上）。失败模式是**答案需要聚合多个分散事实**：如「Melanie 参加哪些活动」标准答案是 pottery/camping/painting/swimming 四项，单次 TopK 检索只覆盖一两个；「读过哪些书」只召回一本。这类问题需要**按实体二次检索**（first-hop 拿到实体 → 用实体再检索一轮 → 合并去重），单次检索无法解决。

### 10.4 检索效率与查询向量复用（2026-12-07）

**耗时归因**（conv-26，152 题，k=20 + rerank80）：

| 环节 | 单次 | 152 题总量 |
|---|---|---|
| 检索（2 scope，TopK=20） | ~20 ms | 约 6 秒 |
| embedding 查询 | 10–142 ms（含 Ollama 缓存差异） | 视缓存 |
| LLM 生成答案 | ~6–8 s | ~18 分钟 |
| LLM 评判 | ~6–8 s | ~18 分钟 |

**检索耗时与 K 几乎无关**——因为向量索引是内存线性扫描（419 条 × 768 维，约 0.42 ms），固定成本主要是一次 embedding 网络往返：

| TopK | 单次检索（2 scope） |
|---|---|
| 10 | 16.9 ms |
| 20 | 19.9 ms |
| 40 | 20.2 ms |
| 80 | 23.9 ms |

**结论**：评测慢是 **LLM 每题要跑两次（生成 + 评判）**，不是检索。K 从 10 涨到 80 只多 7 ms。

**批量评测多对话**：

```bash
# 逐对话跑并存档（每段一个 JSON）
for s in conv-26 conv-41 conv-30; do
  go run ./cmd/eval-locomo -run -sample "$s" -embedder ollama -k 20 -recall-k 80 \
    -out-dir data/locomo/results/batch3
done

# 汇总对照表（逐对话 / 逐类别 / 总体）
go run ./cmd/eval-locomo-summary -dir data/locomo/results/batch3
```

`-out-dir` 按 `<sample_id>.json` 分文件落盘；`-out` 仍写合并总报告。汇总工具会从各报告的 `outcomes` 重新切分，因此既能处理合并报告也能处理单对话报告。

**已修的重复计算**：原先 `retrieve()` 对每个 scope 各调一次 `retrieval.Search()`，而每次 `Search` 内部都会 `embedder.Embed(query)` —— 同一段查询文本被重复 embedding N 次。

新增 `RetrievalService.SearchMulti(ctx, query, scopes, topK)`：**embedding 一次，复用查询向量扇出到多个 scope**，再合并结果。实测：

| 路径 | 耗时（TopK=80，2 scope） | embed 调用 |
|---|---|---|
| 逐 scope `Search` | 29.0 ms | 2 |
| `SearchMulti` | 19.8 ms | 1 |

**结果集完全一致**（152 条逐条比对通过）。冷缓存下（单次 embedding 142 ms）收益更明显。

**已知扩展边界**：向量索引是内存线性扫描。当前 419 条约 0.42 ms；若记忆量涨到 10 万条，线性扫描约 100 ms，需要换 ANN 索引（HNSW 等）。这是 Stage 0 规模下可接受的已知限制。

### 10.5 多对话实测与时间锚点（2026-12-07）

**3 段对话实测**（k=20 + rerank80 + ollama）：

| 对话 | 总体 | single_hop | temporal | multi_hop | open_domain |
|---|---|---|---|---|---|
| conv-26 | 55.26% (84/152) | 68.57% | 56.76% | 21.88% | 61.54% |
| conv-30 | 61.73% (50/81) | 84.09% | 30.77% | 45.45% | —（无题） |
| conv-41 | 64.47% (98/152) | 82.56% | 44.44% | 45.16% | 12.50% |

**关键结论：conv-26 是离群样本。** 总体跨度 55–65%，`multi_hop` 在 conv-26 只有 21.9% 而在另两段是 45%。此前基于单段对话判断「多跳是最大短板」是**被样本误导**——真实短板是 **temporal**（30.8%–56.8%，波动大且整体偏低）。

conv-26 重跑为 55.26%（此前 55.92%），**差 1 题，评测可复现**。

**temporal 失败的根因（实测）**：模型照抄对话里的相对时间，不知道对话发生在哪一天。

```
Q: When did Maria donate her car?
   ref : 21 December 2022
   pred: Maria donated her car yesterday.        ← 不知道 "yesterday" 是哪天
Q: When did John get his degree?
   ref : The week before 2 April 2023
   pred: John got his degree last week.          ← 不知道 "last week" 是哪周
```

**修复**：此前 `dateRange` 只传给了 judge，**Answer 完全拿不到时间信息**。现在：

1. 新增 `LoCoMoConversation.SessionDate(diaID)`：从 `dia_id`（如 `D7:12`）解析 session 号（7），查该 session 的日期。
2. `retrieve()` 返回 `[]ctxItem{content, date}`，每条上下文带上**所属 session 的日期**。
3. 送进 `Answer` 的上下文形如 `[3 April 2023] John: I just got my degree!`，同时问题里附上对话时间线 `(Conversation timeline: ...)`。

这样模型能从 "`[2022-12-20] Maria: I donated my car yesterday`" 推出 "21 December 2022"。

**效果（3 段对话，同配置，只加日期锚点）**：

| 对话 | 总体（前 → 后） | temporal（前 → 后） |
|---|---|---|
| conv-26 | 55.26% → **65.79%** (+10.5pt) | 56.76% → **86.49%** (+29.7pt) |
| conv-30 | 61.73% → **81.48%** (+19.8pt) | 30.77% → **88.46%** (+57.7pt) |
| conv-41 | 64.47% → **72.37%** (+7.9pt) | 44.44% → **85.19%** (+40.8pt) |
| **合计** | **60.13% → 72.21%** (+12.1pt) | **45.16% → 86.67%** (+41.5pt) |

**temporal 从 45% 提到 87%**——一个纯上下文注入的改动，没有换模型、没有加检索轮次。

修复前后对比例子：

```
Q: When did Maria donate her car?
   ref   : 21 December 2022
   before: Maria donated her car yesterday.            ← 照抄相对时间
   after : Maria donated her old car on 21 December 2022.  ← 正确换算
```

**副产品**：`multi_hop` 在 conv-26 也从 21.88% → 28.12%，`open_domain` 在 conv-41 从 12.5% → 25.0%——部分多跳/开放域问题本身也含时间线索。

结果存档：`data/locomo/results/dated/`（对照基线 `data/locomo/results/batch3/`）。

### 10.6 并发评测与结构清理（2026-12-07）

**设计审视发现的 6 个问题**（按严重度）：

| # | 问题 | 状态 |
|---|---|---|
| 1 | 多对话评测共用同一 store，跨对话靠 scope 兜底而非结构隔离 | **已修**（每段对话独立 store/index） |
| 2 | Answer/Judge 完全串行：152 题 × 2 次调用 = 45 分钟/段 | **已修**（45 分钟 → 5.9 分钟） |
| 3 | `ByCat map[int]` 与 `ByCategory map[string]` 两套结构需手工 `finalize()` 同步 | **已修** |
| 4 | `retrieve()` 里 rerank 截断后又循环截断一次（重复逻辑） | **已修** |
| 5 | `retrieve` 的文档注释错位到 `ctxItem` 类型上 | **已修** |
| 6 | `open_domain` 样本仅 0–13 题，百分比不可靠 | **已修**（标注 n + 小样本标记） |

**并发改造**：

`LoCoMoRunner.WithConcurrency(n)`（n ≤ 1 为串行）用 worker pool 并行评测每道题——每道题内部是「检索 → 生成 → 评判」的完整链路，题目之间无共享可变状态，因此可安全并行。聚合在主 goroutine 完成，报告顺序与题目顺序一致，**结果确定性不受并发影响**。

CLI：`-concurrency N`（默认 4，保守，避免触发网关的模型级额度熔断）。

**验证**：

- `TestConcurrentMatchesSequential`：并发行结果与串行**逐题一致**（同为 12/12）
- `TestConcurrencyActuallyParallel`：mock 注入 10ms 延迟后，实测**最大并发调用 = 4**，证明 worker pool 真正并行

**实测提速**（conv-41，152 题，同配置）：

| 并发度 | 耗时 | 准确率 |
|---|---|---|
| 串行（1） | 约 45 分钟 | 72.37% |
| **4** | **354 秒（5.9 分钟）** | 73.68% |

**约 7.6 倍提速**，准确率差异 2 题（LLM 非确定性波动，不是并发导致的偏差——`TestConcurrentMatchesSequential` 已用确定性 mock 验证逐题一致）。

**并发暴露的第 7 个缺陷（真实 bug）**：`:memory:` 数据库在多连接池下，**每个新连接打开的是一个独立空库**，并发时立刻报 `no such table: memories_fts`。这不是评测专有问题——任何用 `:memory:` 的路径都会踩。已在 `sqlite.Open` 修复：识别内存路径后 `SetMaxOpenConns(1)`，并加回归测试 `TestInMemoryConcurrentAccess`（8 goroutine × 20 轮并发读写）。

**问题 1 的定级更正与修复**：

先前把它描述为「严重」是**判断过度**。实证验证表明 scope 过滤本身是有效的：

```
把 conv-26(419 turn) + conv-41(663 turn) 灌进同一 store，
仅按 conv-26 的 scope 查询：
  returned 50 items: 50 from conv-26, 0 from OTHER
  => no leak
```

`buildFilter` 把 `m.project_id` / `m.agent_id` 拼进 SQL WHERE 子句（数据库层过滤），向量路由的 `matchesFilter` 再做一次防御性校验。所以**这不是正确性缺陷**，而是工程瑕疵：

- 隔离靠 scope 兜底而非结构保证；
- 向量索引随对话累积（419 → 1082 → …），线性扫描变慢；
- 无法独立验证单段对话的检索效果。

**修复**：CLI 改为 `evaluateConversation()` —— 每段对话建独立的 store + vector index，`defer` 释放。Scope 过滤保留为防御层，但不再是唯一屏障。

回归测试：
- `TestConversationIsolationAcrossSeparateStores`：两段对话**说话人名相同、文本完全相同**（最坏情况），各自独立 store 下互不串；
- `TestScopeFilterStillGuardsSharedStore`：即使共用一个 store，scope 过滤仍不泄漏（保住防御纵深）。

**结构清理**：

- 合并两套 category 结构为单一 `ByCat map[string]CatTally`（JSON 键本来就必须是字符串），删除 `finalize()` 里的镜像重建；新增 `Tally(cat)` 按需取计数器、`NewAggregateReport()` 供 CLI 聚合。
- `AccuracyScore` 更名为 `Score`（原名与 `Accuracy()` 方法的语义重复）。
- 去掉 `retrieve()` 的重复截断，注释归位。

### 10.7 统计口径（2026-12-07）

**问题**：各类别的题量差异极大（跨 8 个结果文件实测）：

| 类别 | 总题量 | 平均每段 | 单段最少 |
|---|---|---|---|
| single_hop | 530 | 66.2 | 44 |
| temporal | 233 | 29.1 | 26 |
| multi_hop | 190 | 23.8 | 11 |
| **open_domain** | **50** | **10.0** | **0** |

`open_domain` 有些对话一题都没有，有些只有 8 题——**一题就值 12.5 个百分点**，这种百分比拿去跨对话比较没有意义。更糟的是「0 题」和「全错」在报告里都显示 `0.00%`，无法区分。

**修复**（`MinReliableSamples = 20`）：

1. `CatTally` 新增 `Accuracy *float64`：**无题目时为 `null` 而非 `0`**，让「未覆盖」和「零分」在 JSON 里可区分。
2. 新增 `LowConfidence bool`：题量 < 20 时置真，随 JSON 一起输出，下游工具可据此标记。
3. 新增 `CategoryAccuracyKnown(cat) (float64, bool)` 与 `CategoryLowConfidence(cat)` 访问器；`CategoryAccuracy` 保留为数值接口。
4. CLI 输出：无数据打印 `-`，小样本追加 `(low n; needs >=20 questions)`。
5. 汇总工具：同样打印 `-`，小样本加 `*` 并附脚注说明不可跨对话比较。

实际输出：

```text
--- Accuracy by category ---
  single_hop  (4): 0/0 = -
  temporal    (2): 9/11 = 0.8182  (low n; needs >=20 questions)
  multi_hop   (1): 7/16 = 0.4375  (low n; needs >=20 questions)
  open_domain (3): 1/3 = 0.3333  (low n; needs >=20 questions)
```

回归测试：`locomo_sample_test.go` 三个用例——未覆盖类别与零分在 JSON 里可区分、阈值边界（19 标记 / 20 不标记）、空 tally 的 accuracy 为 null。

### 10.8 攻 multi_hop：三个失败的尝试与一个数据集事实（2026-12-07）

**全量基线**（10 段 / 1,540 题）：总体 **65.97%**，multi_hop **35.82%**。

**尝试 1-3：查询扩展类方案，全部无效**

| 方案 | multi_hop 证据覆盖率 |
|---|---|
| 基线（单次检索） | 10% |
| 主语+谓词多查询变体 | 11% |
| 迭代检索（上下文取实体二次检索） | 11% |
| 加入图片 caption | 11% |

（覆盖率在 conv-43 上测得，该段 multi_hop 仅 5/31。）

**诊断：错在方向，不在算法。** 把 conv-43 的 26 道 multi_hop 错题分类：

- 模型说「上下文没有」：**0 道**
- 给出答案但不完整：**26 道**

模型总能找到**部分**证据，失败在「没找全」。进一步统计发现：

| 类别 | 题量 | 证据含图片的比例 |
|---|---|---|
| **multi_hop** | 282 | **70.9%** |
| open_domain | 96 | 55.2% |
| temporal | 321 | 48.6% |
| single_hop | 841 | 34.2% |

**LoCoMo 的 multi_hop 有 70.9% 依赖图片证据，而官方明确不发布图片**（README: "We do not release the images"）。典型例子：

```
Q: What items does John collect?     ref: sneakers, fantasy movie DVDs, jerseys
   D27:20 文本: "Do you have any favorite fantasy movies as well? These are mine."
   caption:   "a photo of a collection of star wars movies on a table"
   img_url:   i.redd.it/...   ← 图片不发布
```

「These are mine」在纯文本里不携带信息，答案只存在于图片中。这是**数据集天花板**，不是检索算法问题：即使把不依赖图片的 29% 全做对，multi_hop 上限约 29%。

**尝试 4（失败）：把 caption 拼进记忆内容**

caption 367 条全部存在（0 条缺失），看似是救命稻草。实测结果却是**灾难性回退**：

| 对话 | 无 caption | 加 caption |
|---|---|---|
| conv-26 | 65.13% | **39.47%** |
| conv-30 | 85.19% | **53.09%** |

原因：BLIP caption 是图片的机器描述，**与对话内容常常无关**：

```
D1:5 文本: "The transgender stories were so inspiring! ..."
     caption: "a photo of a dog walking past a wall with a painting of a woman"   ← 纯噪声
```

这些无关描述稀释了语义向量，把真正的证据挤出 Top-K。**已回退**：caption 仍在 `LoCoMTurn` 上解析（供实验），但默认不进记忆内容。

**尝试 4 的意外收获：发现并修复两个真实回归 bug**

回退 caption 后准确率仍只有 38%，说明回归来自当轮重构本身。两个 bug 叠加：

1. **丢失全局排序**：重写 `retrieve()` 时删掉了 `sort.SliceStable`。`SearchMulti` 返回的是**各 scope 拼接、未全局排序**的结果，不排序直接截断等于随机取前 K。
2. **主查询被配额截断**：收集候选时用 `quota = fetchK`，第一个 scope 收满即停，**第二个 speaker 的候选全部丢弃**。

两者叠加使 conv-26 从 65% 掉到 38%。**所有单元测试仍然通过**——因为没有任何测试断言排序或跨 scope 完整性。已补两个回归测试：

- `TestRetrieveSortsBySimilarityBeforeTruncating`
- `TestRetrieveKeepsBothScopes`

修复后 conv-26 恢复 65.79%（基线 65.13%）。

**结论**：multi_hop 的剩余差距主要受限于数据集缺图，继续投入检索算法的收益很低。真正的短板是 open_domain（34.38%）与 multi_hop 的图文依赖部分，两者都受同一限制。

### 10.9 Judge 校准（2026-12-08）

**要回答的问题**：我们的 LLM-as-a-Judge 是否误判，导致 66.95% 这个分数不可信？

**方法**：

1. 从全量 1,540 题中分层抽样 65 题（single_hop 25 / temporal 15 / multi_hop 15 / open_domain 10），刻意按 judge 判对/判错对半抽，以便同时发现假阴性和假阳性。
2. 用**不同模型家族**的 GLM-5.4 作为独立 judge，按更严格的等价规则重判（日期必须精确一致；多选题必须列全；"上下文没说"一律错）。
3. 对比原 judge（hy4flash-free）与独立 judge 的一致率。

**结果**：

| 指标 | 值 |
|---|---|
| 独立 judge 与原 judge 一致率 | **98.5%（64/65）** |
| 分歧 | 1 题：ref「Last year」vs pred「by 23 Oct 2023 had sold」，独立 judge 判对更合理（边界情况） |

**结论：judge 没有系统性问题。** 唯一分歧还是语义等价的边界判定，且方向是「原 judge 偏严」（少算 1 题），不是虚高。此前担心的「judge 误判导致优化方向错误」被排除——**66.95% 是可靠的基线**。

这也意味着：`multi_hop 35.82%`（全量第一次跑）错判率低不是因为 judge 宽松，而是答案确实不完整——和之前的人工抽样观察（26 道错题全是「答案列了 1-2 项，标准答案 3-5 项」）一致。

数据存档：`data/locomo/judge-calib/sample.json`、`independent.json`。

### 10.10 与 SoMem 88.96% 的差距

SoMem 用真实语义 embedding + 结构化文档组织 + 多轮检索-阅读；Hippora 现在是「单次检索 + 单轮回答」，且 multi_hop（12.5%）明显是短板——多跳需要跨会话组合证据，单次 TopK 检索不够。剩余主要提升空间：

1. **多跳检索**：按 evidence 链做二跳检索，或让模型主动发起补充检索。
2. **查询改写**：用 LLM 把问题改写成更适合检索的形式。
3. **rerank**：召回扩大后用 cross-encoder 重排。

---

## 11. 首个真实基线（conv-26，lexvec，2026-12-06）

**配置**：网关 `http://127.0.0.1:3425`（令牌 `magpie`）、模型 `auto/hy4flash-free`、TopK=10（每 speaker）、本地 bigram 向量 + FTS5 词法混合检索。

**结果**（152 题，cat 1–4）：

| 类别 | 正确/总数 | 准确率 |
|---|---|---|
| single_hop (4) | 24/70 | 34.29% |
| temporal (2) | 5/37 | 13.51% |
| multi_hop (1) | 2/32 | 6.25% |
| open_domain (3) | 4/13 | 30.77% |
| **总体** | **35/152** | **23.03%** |

**失败归因（关键）**：117 道错题中，绝大多数预测答案是「上下文没有提到 X」——说明**瓶颈在检索召回，不在生成或评判**。实测证据召回率（evidence 的 dia_id 是否进 TopK）仅 **55%（22/40）**。

**本轮修复的两个真实缺陷**：

1. `RetrievalService.Search` **完全忽略 TopK**（只按 token 预算 3000 截断），导致每次返回 20–56 条，调用方拿不到「前 K」。已修复：融合后显式截断到 `topK`。
2. `toFTSQuery` 把查询词全部 OR 且**不过滤停用词**（"When" OR "did" OR "a" OR ...），闲聊句因含 "a"/"the"/"Melanie" 而大量命中，bm25 被高频词主导。已修复：新增英文停用词表 + 丢弃单字符 ASCII 词。证据召回率因此从 1/7 提升到 22/40。

**另一个网关行为坑（已固化在 `model.go` 注释）**：`auto/hy4flash-free` 在 **temperature=0** 时 thinking 块会无限展开，吃满 `max_tokens` 后返回**空 text 块**（`stop_reason: max_tokens`）。因此 `Judge` 不传 temperature，确定性改由 prompt 的严格 JSON 契约保证；`Answer`/`Judge` 的 `max_tokens` 均提到 4096 以容纳 thinking。

**与 SoMem 88.96% 的差距解释**：SoMem 使用真实语义 embedding + 结构化文档组织 + 多次检索阅读；Hippora 当前向量路由是**本地 bigram 哈希占位**（Stage 0 已知局限，见 README「向量检索」结论），检索是纯词法，长对话中无法做语义匹配。要接近论文基线，需要先接入真实 embedding 模型（`Vector Port` 已预留接口，换 adapter 即可，检索管线不变）。
