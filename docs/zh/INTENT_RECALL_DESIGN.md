# 技术方案：轻量意图检测 + 意图加权重排（仅方案，未实现）

- 日期：2026-12-19
- 状态：**Proposal / 未落地**
- 动机：借鉴 Mnemon 的 Smart Recall（意图检测 → 意图加权图遍历/重排），改善我们当前「所有 query 用同一套 route 权重」的短板，尤其是 multi_hop（evidence recall 0.319 @ TopK=10）与 open_domain（0.255）两类。

## 1. 现状（我们要改什么）

当前 `RetrievalService.search`（`internal/core/application/retrieval_service.go`）：

```
多路召回 → RRF 融合（各 route 等权，k=60）→ 图扩展(1-2跳，统一权重) →
可选 recency 衰减 → 可选 reranker → topK → Context
```

- 每条 query 用同一套 route 权重：`item.Score += 1/(60+rank)`，对所有 route 一视同仁。
- 图扩展用 `relation.Weight`，但**不区分 query 意图**。
- `ports.MemoryReranker` 接口是 `Rerank(ctx, query string, candidates []domain.Memory) ([]domain.MemoryID, error)` —— 它拿不到「当前已融合的分数 / MatchedRoutes / Depth」，只能靠 query 文本和 Memory 内容重排。

可复用的现有组件：
- `internal/retrieval/hybrid`：`BigramOverlap`、`Config{Weights,Alpha}`、`Score`、`Rank`、`LexicalReranker`。
- `internal/adapters/crossencoder`：HTTP reranker 客户端（bge-reranker-v2-m3）。
- `internal/core/application/retrieval_service.go` 的 `RetrievalTrace`（route/候选/融合/图扩展/重排各阶段可观测）。
- `internal/core/domain` 的关系类型（`RelationRefines/Contradicts/DerivedFrom/...`），可用于意图→边类型映射。

## 2. 目标与非目标

**目标**
1. 以最小侵入方式给检索加「意图」维度：WHY / WHEN / ENTITY / GENERAL（对齐 Mnemon 的四类）。
2. 意图影响两处：**route 融合权重**、**rerank 阶段信号权重**。
3. 默认关闭或默认 GENERAL，不改变现有行为；可经配置/请求开关。

**非目标**
- 不做 LLM 改写 query（成本高、延迟大）。
- 不做 Beam Search 图遍历（我们图是 1-2 跳辅助，改造成本高）。
- 不引入新的存储/边类型。
- 不改 RRF k 值、不改安全校验逻辑。

## 3. 设计

### 3.1 意图检测（新包 `internal/retrieval/intent`）

纯本地词法规则，无 LLM、无网络：

```go
type Intent string
const (
    IntentWhy    Intent = "why"     // 原因/决策依据
    IntentWhen   Intent = "when"    // 时间/先后
    IntentEntity Intent = "entity"  // 实体/人物/对象
    IntentGeneral Intent = "general"
)

// Detect 用关键词表 + Unicode 词边界匹配；冲突时回退 GENERAL。
// 中英文 cues 参考 Mnemon：why/reason/because/cause/为什么/原因/理由；
// when/time/before/after/timeline/什么时候/何时；what is/who is/是什么/谁是/关于。
func Detect(query string) Intent

// Explicit 允许调用方/上游直接指定意图（HTTP 请求字段或 trace 覆盖），
// 用于规则误判时的人工纠正。
```

关键设计点：
- **有界启发式**：明确文档化「不是语义理解」，多语言冲突 → GENERAL。
- 允许 `-intent` / HTTP `intent` 字段 override；trace 记录 `intent_source: auto|override`。
- 纯函数 + 表驱动测试（含中英文、冲突、空 query）。

### 3.2 意图如何进入检索管线

最小侵入方案：**给 `RetrievalInput` 加一个可选字段**，不改 `MemorySearchRoute` 接口。

```go
type RetrievalInput struct {
    ...
    Intent string // 可选：""=自动检测；why/when/entity/general；其它值=回退 general
}
```

`search()` 开头：
```go
intent := intentpkg.Resolve(input.Intent, input.Query) // 显式 or 自动检测
```

对现有行为的影响：默认 `Intent=""` 时按 GENERAL 权重——**如果 GENERAL 权重就是当前的等权 RRF，则行为完全不变**。

### 3.3 意图加权重排（核心）

新增 `internal/retrieval/intent/rerank.go`，实现 `ports.MemoryReranker`：

```go
type WeightedReranker struct {
    IntentWeights map[string]float64 // route 名 → 权重
    Alpha         float64            // 词汇重叠加分（复用 hybrid.BigramOverlap）
}

func (r *WeightedReranker) Rerank(ctx, query string, candidates []domain.Memory) ([]domain.MemoryID, error)
```

但**现有 `ports.MemoryReranker` 接口拿不到 MatchedRoutes/Depth**，所以这里有两个备选：

**方案 A（推荐，无侵入）**：意图加权在 `RetrievalService.search` 内部做，作为 RRF 融合阶段的一个可选 hook：

```go
// 在 recallAndFuse 中：
if intent != general {
    score += routeWeight(intent, route.Name()) * reciprocalRank(rank, rrfConstant)
} else {
    score += reciprocalRank(rank, rrfConstant) // 原逻辑
}
```
- 优点：拿到 route 信息；不改 ports 接口；rerank 阶段仍可叠加。
- 缺点：需要在 `RetrievalService` 里加意图逻辑（核心文件改动）。

**方案 B（更松耦合）**：扩展 `MemoryReranker` 接口为可选 v2：
```go
type MemoryRerankerV2 interface {
    RerankItems(context.Context, string, []RetrievalItem) ([]RetrievalItem, error)
}
```
`search()` 优先用 v2，否则退回 v1。
- 优点：意图加权完全在 adapter 里，核心只加一个类型断言。
- 缺点：新接口 + 兼容层；adapter 要处理 Score/MatchedRoutes。

**建议**：先做 A（改动小、验证快）；若后续需要 LLM 参与重排再引入 B。

### 3.4 权重表（初值，来自 Mnemon 论文，需在本地数据上校准）

| 意图 | fts5 | vector | entity | tag | recency | graph |
|---|---|---|---|---|---|---|
| WHY | 0.1 | 0.3 | 0.1 | 0.05 | 0.05 | **0.4** |
| WHEN | 0.1 | 0.2 | 0.05 | 0.05 | **0.4** | 0.2 |
| ENTITY | 0.15 | 0.25 | **0.4** | 0.1 | 0.05 | 0.05 |
| GENERAL | 0.25 | 0.25 | 0.25 | 0.25 | 0.25 | 0.25（等权，=现状）|

图扩展权重也按意图调整（WHY 更重视能连到 `derived_from`/`contradicts` 的边；WHEN 更重视时间相邻边）。

**注意**：这些数字只是起点，必须用 LoCoMo 25 条 + 全量 1540 题（或至少 evidence recall）**本地校准**，不能直接照搬。

### 3.5 配置与开关

```yaml
core_server:
  intent_recall:
    enabled: false        # 默认关闭；开启后 GENERAL 仍等价于现状
    detect: auto          # auto | explicit
    weights_profile: default
```

- `bootstrap.Config` / `coreruntime.Options` 增加对应字段（与现有 `RetrievalReranker`、`Vector` 一致的模式）。
- HTTP `/api/v2/recall` 可选 `intent` 字段（严格 decode，未知值回退 general 并记录 trace）。

### 3.6 可观测性

`RetrievalTrace` 增加：
```go
Intent       string `json:"intent"`
IntentSource string `json:"intent_source"` // auto | override
RouteWeights map[string]float64 `json:"route_weights,omitempty"`
```
内容无关（不记录 query 文本），符合现有 trace 的隐私约束。

## 4. 涉及文件清单（预计）

| 文件 | 改动 |
|---|---|
| `internal/retrieval/intent/detect.go` + `_test.go` | 新包：意图检测（纯函数）|
| `internal/retrieval/intent/weights.go` + `_test.go` | 新包：意图→route/边权重表 |
| `internal/core/application/retrieval_service.go` | `RetrievalInput.Intent`；`recallAndFuse` 加权 hook；trace 字段 |
| `internal/core/application/retrieval_trace.go` | trace 新字段 |
| `internal/config/config.go` | `IntentRecallConfig` |
| `internal/bootstrap/orchestrator.go` / `internal/coreruntime/*` | 接线（可选）|
| `internal/httpapi/core_server.go` | recall 请求可选 `intent` 字段 |
| `docs/zh|en/17_Master_Implementation_Backlog.md` | 新任务条目 |

## 5. 验证计划

1. **单测**：意图检测（中英文/冲突/override）、权重表、GENERAL 等价现状。
2. **回归**：`go test ./...`；对比开关前后 25 条人工标注 Recall@10 与 LoCoMo evidence recall（TopK=10/20）。
3. **评测**：`eval-locomo-core -intent`（新 flag）跑全量 10 对话，按 category 对比；重点看 multi_hop / open_domain 是否提升。
4. **安全**：意图不能绕过 scope/lifecycle 过滤（权重只影响分数，不影响过滤，过滤仍在召回后重校验）。

## 6. 风险与权衡

- **过拟合风险**：25 条标注集小，意图权重表在它上面调容易过拟合；应主要在 LoCoMo 1540 题上校准，25 条只做回归。
- **规则误判**：本地词法检测对「怎么覆盖」「上限是多少」这类问法可能误判为 GENERAL；提供 override 与 trace 可观测。
- **复杂度增加**：核心检索文件多一个维度；用 GENERAL 默认 + 开关控制可缓解。
- **收益不确定**：Mnemon 的 91.7% 来自整套架构（原始记录 + LLM 搜索规划 + 决策模型），单抄「意图加权」未必能复现其收益；本方案定位为**小步实验**，若 evidence recall 无显著改善则回滚。

## 7. 建议的落地顺序

1. 只做意图检测包 + 单测（无行为变化）。
2. 加 `RetrievalInput.Intent` + trace（GENERAL 等价现状，回归测试）。
3. 加 route 加权 hook（方案 A），默认关闭。
4. 评测校准权重表；若 multi_hop/open_domain 有稳定提升 → 再接入配置开关与 HTTP 字段。
5. 若无明显提升 → 保留检测包与 trace（可观测价值），关闭加权。

## 8. 结论

这是一个**低风险、可回滚、以评测驱动**的方案：借用 Mnemon 的「意图分类 + 意图加权」思想，但不引入 LLM、不改存储、不改安全边界；最坏情况是加了一层可观测的意图标签而检索质量无变化。建议按第 7 节顺序小步推进，每步都用 LoCoMo evidence recall 与 25 条标注回归验证。
