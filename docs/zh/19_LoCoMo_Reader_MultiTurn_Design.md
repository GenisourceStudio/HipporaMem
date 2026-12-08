# Hippora — LoCoMo Reader 多轮检索设计

**文档版本：** v0.3（阶段 1 已验证失败；Full Context 基线已测得）  
**所属模块：** Cognitive Evaluation / Retrieval  
**依据：** docs 18 §10、[SoMem 公开评测协议](https://github.com/Qi202/SoMem/blob/main/docs/benchmarks/locomo.md)

---

## 0. 决定性对照：Full Context 基线（2026-12-08）

在讨论任何 Reader 改造之前，先做了最朴素的对照——**不构建记忆，不检索，把整段对话原文（带 session 日期）直接喂给模型回答**。

| 方案 | LoCoMo 全量 1,540 题 |
|---|---|
| Hippora 检索式（TopK=20 + rerank） | **66.95%** |
| **Full Context（全文直塞）** | **75.91%** |

Full Context 高出 **8.96 个百分点**。这直接证明：

> **我们差的不是"记忆组织方式"，而是检索把信息弄丢了。**

单段对话最多约 3 万 token（约 9 万字符），而 `auto/deepseek-v4.1-flash` 上下文 100 万 token——**全文完全放得下**。我们却用 TopK=20 只喂约 3,000 token，丢掉 85%-95% 内容，然后在那 5% 里反复优化排序/轮数/caption。

**这才是此前十余次优化中只有 embedding / 时间锚点 / rerank 有效的原因**：它们改善的是那 5% 的质量，改变不了"只有 5%"这个事实。

### Full Context 逐段结果

| 对话 | 准确率 |
|---|---|
| conv-30 | 86.4% |
| conv-41 | 85.5% |
| conv-47 | 82.7% |
| conv-26 | 80.9% |
| conv-44 | 78.9% |
| conv-49 | 78.8% |
| conv-42 | 76.4% |
| conv-43 | 76.4% |
| conv-50 | 74.1% |
| conv-48 | 50.8%（25 次网关调用失败，偏低） |

**说明**：judge 不统一（8 段 GLM-5.4、2 段 deepseek-v4.1-flash），但 judge 校准显示一致率 98.5%，8.96pt 差距远超噪声。数据存 `data/locomo/results/fullctx.json`。

---

## 1. 为什么要改

### 1.1 关键数字

| 方法 | LoCoMo 准确率 | 是否构建记忆 |
|---|---|---|
| Full Context（原对话全文直接答） | **84.22%** | ❌ 不构建 |
| SoMem | **88.96%**（论文主表）/ 93.25%（最佳配置） | ✅ 多轮 Reader |
| **Hippora 现状** | **66.95%** | ✅ 单次检索 |

**我们比「不做记忆、直接读全文」低 17.3 个百分点。**

这个对比推翻了此前「multi_hop 因缺图片而有天花板」的判断：

- Full Context 也只用文本（不喂图片），仍达 84.22%
- 说明**信息就在文本里**，我们是在检索环节把它弄丢的
- multi_hop 37.59% 的短板，主因是**单轮检索取不全**，不是数据集缺图

### 1.2 SoMem 的做法（对照）

SoMem 的 Reader 是 **agentic** 的，有 20 轮工具调用：

- 先预加载 Core（长期稳定上下文）+ Recent（最近记忆）
- 用 **BM25 与 embedding 分离**的搜索工具，可按路径前缀限定搜索范围
- 读文档、沿链接追溯原始 Source 证据
- 信息不足就继续检索，最后才给答案

我们目前是：**一次 SearchMulti → 一次 Answer → 一次 Judge**。

---

## 2. 设计目标

把 Reader 从「单次检索」升级为「**有限轮 agentic 检索**」，在**不改记忆写入管线、不改向量索引**的前提下，提升 multi_hop 与 open_domain。

约束：

- 保持现有 `Vector Port`、`RetrievalService`、`IngestService` 不变
- 只改评测侧的 Reader（LoCoMoRunner），先验证收益
- 若有效，再把 agentic 能力沉淀到 `app` 层作为通用能力

---

## 3. 核心设计

### 3.1 Reader 循环（最多 N 轮，建议 N=5 起步）

```text
输入：question + Core/Recent 预加载上下文
  │
  ▼
┌─────────────────────────────────────────┐
│  每轮：                                  │
│  1. 模型决定动作                         │
│     - search(query, scope_hint)          │
│     - read(memory_id)                    │
│     - answer(text)                       │
│  2. 执行动作，把结果追加到工作记忆        │
│  3. 若 answer 或达到轮数上限 → 结束       │
└─────────────────────────────────────────┘
  │
  ▼
输出：完整答案 → Judge
```

### 3.2 工具集（最小三件套）

| 工具 | 输入 | 输出 | 用途 |
|---|---|---|---|
| `search` | 查询词 + 可选作用域 | Top-K 记忆（id + 摘要 + 日期） | 广撒网，发现候选 |
| `read` | memory_id | 完整内容 + dia_id + 同 session 前后 turn | 精确取证（**这是当前缺失的能力**） |
| `answer` | 最终答案文本 | — | 结束循环 |

关键点：**`read` 让模型能"展开"一条记忆的上下文**——拿到 D27:20 后，能读同 session 的相邻 turn，这正是 multi_hop 聚合所必需的。

### 3.3 Core / Recent 预加载（Hippora 等价物）

| SoMem | Hippora 对应 | 实现来源 |
|---|---|---|
| Core（稳定长期上下文） | 高频实体 + 用户偏好类记忆 | `internal/app/entity.go` 已有实体/关系表；`ContentCategory=user_preference` 过滤 |
| Recent（最近记忆） | 每个 speaker 最近 N 条 turn | 按 `dia_id` 的 session 号倒序取，N 建议 10-20 |
| Topic 文档 | （暂无对应，先不做） | — |

预加载的 token 预算建议 ≤ 1500，避免挤占检索上下文。

### 3.4 与现有架构的映射

| 能力 | 现状 | 需要 |
|---|---|---|
| `app.Model` 接口 | Extract/Compare/ExtractEntities/Answer/Judge | 新增 `Decide`（模型输出下一步动作） |
| `llm.Client` | 只支持纯文本 Complete | 支持 tool_use 或 JSON 动作协议 |
| `LoCoMoRunner` | 单轮 for 循环 | 改成 agent loop |
| `RetrievalService` | 单次 SearchMulti | 复用，按轮调用 |
| `storage` | 按 id 取 memory 已有 | `Get(ctx, id)` 可直接用 |

**最小侵入方案**：先不改 `llm.Client`，用**文本 JSON 协议**约定动作格式（模型输出 `{"action":"search","query":"..."}`），在 prompt 里说明。验证有效后再考虑原生 tool_use。

---

## 4. 分阶段实施

### 阶段 0：基线确认（已完成）

- 全量 66.95%（1,540 题）
- Full Context 84.22% 是隐含上限参照

### 阶段 1：两轮检索（最小验证，优先）— ✅ 已实现

**实现要点**：

- 新增**可选接口** `app.CompletenessChecker`（`CheckCompleteness(question, contexts) → (sufficient, followUp)`）。故意不并入 `app.Model`，这样不实现它的 5 个测试 mock 与单轮路径完全不受影响。
- `internal/app/model.go` 实现该接口：严格 JSON `{"sufficient":bool,"follow_up":"..."}`，prompt 要求「多选题只列一两项算不足」「follow-up 必须针对主题而非人名」。
- `LoCoMoRunner.WithTwoRound(true)`：首轮 Answer 后检查充分性；不足时用模型给的 follow-up 再检索一次，合并上下文（去重、截断到 topK）后**重新生成答案**，再送 Judge。
- 合并上下文时日期标注保留（`[date] content`）。
- CLI：`-two-round` 开关。
- 单测 3 个：不足时确实二次回答、充分时不多做、model 无该能力时静默退化为单轮。

**验证结果（2026-12-08）：失败，方案不采纳。**

同模型（auto/deepseek-v4.1-flash）对照 conv-26：

| | 单轮 | 两轮 |
|---|---|---|
| 总体 | **66.45%** (101/152) | 65.13% (99/152) |
| multi_hop | **43.75%** | 40.62% |
| 耗时 | 229 秒 | 380 秒（+65%） |

逐题分析：单轮对→两轮错 9 题，单轮错→两轮对 7 题，净 -2 题；类别层面 multi_hop -1、temporal -1、其余持平。而且多个「变错」的题两轮答案**内容几乎相同**（如 "8 May 2023" vs "8 May, 2023"），说明主要是 judge 的非确定性，不是答案真的变差。

**结论：两轮方案是中性改动，不值得 65% 的额外耗时，默认不启用。** `-two-round` 开关保留作为实验入口，但文档不再推荐。

**为什么失败**：充分性检查只在「上下文不足」时触发，但首轮答案已经基于当时的上下文生成；二次检索拿到的新证据被合并后重新生成，模型往往只是**换种说法重复首轮答案**，并没有真正利用新证据做聚合。这印证了一个更本质的判断——**问题不在检索轮数，而在模型从已有上下文里做多跳聚合的能力**。

不引入完整 agent loop，**只加一次"信息充分性判断 + 补充检索"**：

```text
question → 首轮 SearchMulti → 生成初答
         → JudgePrompt 风格问模型："证据够吗？不够则给出补充查询词"
         → 若不够：二次 SearchMulti（补充查询）→ 重新生成答案
         → Judge
```

- 改动小：复用现有 `Answer`/`Judge` 风格，只需一个"是否充分"的 prompt
- 成本低：最多多 1 次检索 + 1 次生成
- 验证目标：multi_hop 是否从 37.59% 明显提升

### 阶段 2：完整 agent loop（5 轮）

实现三件套工具 + `Decide` 动作，加入 Core/Recent 预加载。

### 阶段 3：沉淀到 app 层

若验证有效，把 agentic Reader 做成 `app.AgenticReader` 通用服务，供 MCP/HTTP API 复用——这符合 Hippora「记忆基础设施」的定位，而不是评测特有 hack。

---

## 5. 成本估算

以 deepseek-v4.1-flash-sg 实测（conv-26 152 题 = 103 秒）：

| 阶段 | 每题 LLM 调用 | 全量 1,540 题耗时（估） |
|---|---|---|
| 现状 | 2（Answer + Judge） | ~17 分钟 |
| 阶段 1 | 3-4 | ~30-40 分钟 |
| 阶段 2（5 轮） | 7-10 | ~1-2 小时 |

注：hy4flash-free 因 thinking token 不稳定，实际耗时约为 5-10 倍。

---

## 6. 风险与对策

| 风险 | 对策 |
|---|---|
| 多轮引入噪声，反而降分（K=20 时已观察到） | 每轮结果由模型判断取舍，而非全量堆进上下文 |
| token 成本失控 | 严格轮数上限 + 每轮上下文预算 |
| 模型不遵守动作协议 | 先在小样本验证协议遵循率，失败则回退单轮 |
| judge 误判掩盖真实收益 | 阶段 1 前先做 judge 人工校准抽样（见讨论） |

---

## 7. 成功标准

阶段 1 的最低有效收益：

- multi_hop：**37.59% → ≥ 45%**
- 总体：**66.95% → ≥ 70%**
- 且 single_hop / temporal 不回退

若达不到，说明多轮检索也不是解法，需要重新审视整体架构。

---

## 8. 待决问题

1. 先做阶段 1（两轮）还是直接阶段 2（完整 agent）？建议阶段 1。
2. 用哪个模型验证？建议 deepseek-v4.1-flash-sg（无 thinking、快、便宜），但注意账号额度限制。
3. judge 校准是否前置？建议前置——如果 judge 有 10% 误判，所有收益判断都不可信。
