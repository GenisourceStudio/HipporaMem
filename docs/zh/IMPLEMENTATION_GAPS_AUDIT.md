# 遗漏功能审计：早期设计中有意图但未落地的能力

- 日期：2026-12-20
- 方法：对照 `03_Cognitive_Architecture.md` 的执行平面（在线/后台/离线）、`08_Memory_Lifecycle_And_Evolution.md` 的生命周期状态机、`15_Breaking_Refactor_Architecture.md` 的非目标，检查代码实现状态。
- 结论：除了已发现的 **Consolidation 触发层缺失**，还有 **6 类**类似缺口。

## 审计标准

一项能力算"落地"必须满足：① 有实现代码；② **被生产路径调用**（不是只在评测/测试里用）；③ 有数据或状态变更。只在 `internal/*intel*/` 里作为纯函数存在、没人调用的，算**未落地**。

## 已确认的缺口

### 缺口 1：语义去重 / 冲突分析（后台平面）— 只有纯函数，无生产调用

**设计意图**（`03` 6.2 后台平面）：
- 语义去重
- 冲突分析

**实现状态**：
- `internal/memoryintel/dedup.go` — `EvaluateDedup`（有，纯函数）
- `internal/memoryquality/dedup_eval.go` — 评测包装（有）
- `internal/memoryintel/conflict.go` — `DetectConflicts`（有，纯函数）
- **生产路径调用**：`grep -rn 'memoryintel.EvaluateDedup\|DetectConflicts' --include='*.go' .` 在非 test 中**只有 memoryintel 和 memoryquality 包内部** → **没有任何生产调用**

**后果**：写入新 Memory 时不做去重/冲突检测，重复事实被直接创建；冲突事实并存但无人标记。

**应补**：后台 worker 的一部分（与异步 Consolidation Worker 合并）——扫描新 Memory，调用 dedup/conflict 检测，产出提案。

### 缺口 2：生命周期完整状态机（08 文档）— 只实现 3 状态

**设计意图**（`08` 第 3 节生命周期状态）：
`candidate → pending_review → active → superseded → archived → expired`

**实现状态**（`internal/core/domain/memory.go`）：
```go
MemoryActive / MemoryArchived / MemoryDeleted  // 只有 3 个
```
- 没有 `candidate`、`pending_review`、`superseded`、`expired` 状态
- 没有 Lifecycle Policy Engine（`grep LifecyclePolicy` 无结果）

**后果**：新 Memory 直接是 active，没有候选/审核阶段；过期事实只能靠 valid_until 在检索时过滤，没有状态标记；supersede 关系有，但 source Memory 状态不变。

**应补**：扩展 MemoryStatus + 状态机 + 生命周期策略引擎（与 Worker 配合）。

### 缺口 3：记忆衰减 / 过期清理（后台平面）— 只有检索时衰减，无后台清理

**设计意图**（`03` 6.2 + `08` 6/7）：
- 记忆衰减（Decay）：后台更新重要性/状态
- 过期与清理（Expiration）：后台标记/归档

**实现状态**：
- `MEM-008 RecencyHalfLifeDays`：检索时**分数衰减**（`retrieval_service.go`），不改存储
- `valid_from/until`：检索时 AsOf 过滤
- **后台衰减/归档/清理**：无（`grep AutoPrune/Expire/Prune` 在 core application 无结果）

**后果**：4334 条记忆的 importance 永不衰减，过期记忆永不归档；数据库只增不减。

**应补**：后台 worker 定期执行衰减/过期策略（复用 `memoryintel` 的时间语义）。

### 缺口 4：记忆强化（08 第 5 节）— 只有 confidence 更新纯函数，无接线

**设计意图**（`08` 第 5 节）：记忆被重复引用时强化（confidence/importance 提升）

**实现状态**：
- `internal/memoryconfidence/update.go`：基于证据 ID 的置信度更新（有，纯函数/单测）
- **生产调用**：无（只在测试里）
- `access_count` / `last_accessed_at` 字段：有，但只记录不用于 confidence

**后果**：被反复检索命中的记忆不会变强；MEM-007 的能力闲置。

**应补**：检索后异步更新 access_count → confidence（注意避免写放大）。

### 缺口 5：索引维护自动化（后台平面）— 有工具，无调度

**设计意图**（`03` 6.2）：索引维护是后台任务

**实现状态**：
- `cmd/core-fts-repair`、`core-vector-rebuild`、`orchestrator.RebuildVectorIndex` — 有工具
- **自动调度**：无——全靠手动执行

**后果**：向量索引滞后（updated_at 变化但 vector 未重建）只能靠人工发现；HNSW 图不重建。

**应补**：后台 worker 定期扫描 stale 向量并重建（与 Worker 合并）。

### 缺口 6：离线平面（03 6.3）— 有 CLI，无编排

**设计意图**（`03` 6.3）：基准、数据集、prompt/模型对比、回归测试

**实现状态**：
- CLI 齐全：`eval-*`、`core-memory-quality`、`core-integrity-audit`
- **编排**：无——没有统一入口跑全套并追踪趋势（`eval-registry` 有但仍需手动）

**后果**：无法一键回归、无法自动发现质量退化。

**应补**：`cmd/eval-suite` 编排所有评测 + registry 追踪（低优先级，不影响生产路径）。

## 设计边界（不是缺口，但需确认）

| 项 | 状态 | 说明 |
|---|---|---|
| 动态插件加载 | 非目标 | 明确不做，不算缺口 |
| SaaS / 多租户 | 非目标 | 用户已决定未来做，v1 方案已覆盖，v2 暂缓 |
| 数据库迁移 | 非目标 | 用户已决定未来做 |
| LLM 引入 Core | 非目标 | Core 保持 provider-neutral，正确 |

## 与 Core v2 方案的关系

这 6 个缺口中，**1、2、3、4、5 都应该并入「异步后台 Worker」**——早期设计中"后台平面"本就是一个统一概念：

```
后台 Worker（统一）
  ├── 语义去重 / 冲突分析（缺口 1）→ 产出 Proposal
  ├── 生命周期状态推进（缺口 2）：candidate → active → superseded/expired
  ├── 衰减 / 过期清理（缺口 3）
  ├── 记忆强化（缺口 4）：access_count → confidence
  ├── 索引维护（缺口 5）：stale vector rebuild / FTS repair check
  └── 巩固（已发现的缺口）：Matcher → Adjudicator → Plan → 边
```

**这不是多个零散功能，而是一个统一的后台平面**——早期设计里就叫 Background Plane。之前只实现在线平面（检索/写入），后台平面几乎全空。

## 建议

把 v2 方案的「异步 Consolidation Worker」扩展为**统一的 Background Worker**，覆盖上述 5 个缺口（缺口 6 离线评测单独做）。这样：
- 一次解决所有"设计有意图、实现没接线"的问题
- 与早期认知架构对齐（在线/后台/离线三平面）
- 边数据、生命周期状态、索引新鲜度、置信度都会随后台运行逐步正确

## 落地顺序（修订）

1. RelationBuilder + 回填（先解决 0 边）
2. Background Worker 骨架：扫描游标 + 任务分发（单一 ticker）
3. 巩固任务（Consolidation）→ 强边
4. 去重/冲突任务 → Proposal
5. 生命周期任务：状态推进 + 衰减 + 过期
6. 索引维护任务：stale vector/FTS 检测与重建
7. 记忆强化任务（低频，避免写放大）
8. 离线评测编排（eval-suite）
9. 文档更新 + 全量评测

## 结论

除了已发现的 Consolidation 触发层，**还有 5 个生产路径未接线的能力**（去重/冲突、生命周期状态、衰减过期、记忆强化、索引自动维护），它们都属于早期设计里的「后台平面」。正确做法不是逐个打补丁，而是实现一个统一的 Background Worker，一次性补齐整个后台平面。
