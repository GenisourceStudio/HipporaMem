# Hippora — 认知评测体系

**文档版本：** v1.0  
**文档状态：** 评测框架草案  
**所属模块：** Cognitive Evaluation

---

## 1. 文档目标

本文定义 Hippora 的评测目标、评测维度、指标体系、测试数据集、实验流程和阶段性质量门槛。

Hippora 的质量不能仅通过“能否成功保存记忆”来判断。

需要回答：

- 是否记住了真正重要的信息？
- 是否过滤了不值得保存的信息？
- 是否能够识别重复和冲突？
- 是否能找到正确的历史记忆？
- 是否能理解事实的时间变化？
- 是否能正确处理更新和删除？
- 是否能在可接受的成本和延迟下完成这些操作？

## 2. 评测原则

### 2.1 端到端评测

不能只评估 Extraction 或 Retrieval 单个模块。

最终需要评估完整流程：

```text
Experience
    |
    v
Formation
    |
    v
Memory Management
    |
    v
Lifecycle
    |
    v
Retrieval
    |
    v
Context Assembly
    |
    v
Agent Answer
```

### 2.2 组件级与系统级评测结合

组件级评测用于定位问题。

系统级评测用于验证 Hippora 的实际价值。

### 2.3 数据集版本化

每次评测应记录：

- 数据集版本。
- 模型版本。
- Prompt 版本。
- Schema 版本。
- Retrieval 配置。
- 测试时间。
- 指标结果。

### 2.4 质量、成本、延迟同时评估

不能为了提高 Recall 而无限增加模型调用。

## 3. 评测维度

| 维度 | 核心问题 |
|---|---|
| Memory Extraction | 是否提取了重要信息 |
| Memory Classification | 是否正确分类 |
| Deduplication | 是否识别重复记忆 |
| Conflict Resolution | 是否正确识别冲突 |
| Memory Retrieval | 是否找到了正确记忆 |
| Temporal Reasoning | 是否理解时间变化 |
| Multi-hop Retrieval | 是否能跨多条记忆关联信息 |
| Memory Update | 是否正确更新 |
| Consolidation | 是否能形成可靠的综合知识 |
| Forgetting | 是否能够正确遗忘 |
| Provenance | 是否保留来源 |
| Scope Isolation | 是否防止越权访问 |
| Efficiency | 成本和延迟是否可接受 |

## 4. Memory Formation 评测

### 4.1 Extraction Precision

提取出的候选记忆中，有多少是真正有效的信息。

\[
Precision = \frac{TP}{TP+FP}
\]

### 4.2 Extraction Recall

所有应该提取的信息中，有多少被成功提取。

\[
Recall = \frac{TP}{TP+FN}
\]

### 4.3 Extraction F1

\[
F1 = 2 \times \frac{Precision \times Recall}{Precision+Recall}
\]

### 4.4 Classification Accuracy

评估：

- Cognitive Type 分类。
- Content Category 分类。

两个维度应分别计算指标。

不能将它们合并成一个总体准确率后掩盖具体问题。

### 4.5 Evidence Coverage

评估每条记忆是否具有可追溯的来源证据。

## 5. Deduplication 评测

评估：

- 是否正确识别完全重复。
- 是否正确识别语义重复。
- 是否将不同时间事实误合并。
- 是否将不同 Scope 的记忆错误合并。

核心指标：

- Duplicate Precision
- Duplicate Recall
- False Merge Rate
- False Split Rate

False Merge Rate 尤其重要。

错误合并可能导致不同事实和不同时间状态被混为一谈。

## 6. Conflict Resolution 评测

测试场景：

- 新事实覆盖旧事实。
- 新事实补充旧事实。
- 同一事实存在不同来源。
- 同一事实在不同时间成立。
- 两条记忆确实互相矛盾。
- 用户明确纠正过去的信息。

指标：

- Conflict Detection Precision
- Conflict Detection Recall
- Resolution Accuracy
- Incorrect Supersession Rate
- Pending Review Accuracy

## 7. Retrieval 评测

核心指标：

### Precision@K

前 K 条结果中，相关结果的比例。

### Recall@K

所有相关记忆中，被前 K 条结果召回的比例。

### MRR

衡量第一个正确结果出现的位置。

### nDCG

衡量结果排序与相关性等级之间的一致程度。

此外还需要：

- Context Relevance
- Temporal Retrieval Accuracy
- Entity Retrieval Accuracy
- Multi-hop Accuracy
- Provenance Coverage

## 8. Lifecycle 评测

评估：

- 记忆强化是否合理。
- 衰减是否影响了错误对象。
- 有效期是否正确执行。
- 替代关系是否正确。
- 版本是否完整。
- 删除是否彻底。
- 被删除记忆是否会重新出现。

关键指标：

**Deletion Correctness**

删除请求后，相关记忆是否无法通过任何检索路径返回。

**Memory Resurrection Rate**

已删除记忆在后台处理、索引重建或整合之后重新出现的比例。

目标应为零。

## 9. Temporal 评测

时间推理是记忆系统的重要能力。

测试类型：

- 事实有效时间。
- 记录时间。
- 历史状态查询。
- 当前状态查询。
- 事实替代。
- 多时间段对比。

例如：

- 用户 1 月使用方案 A。
- 用户 3 月切换到方案 B。
- 用户询问 2 月采用的方案。

正确答案应该是方案 A，而不是简单返回最新的方案 B。

## 10. Multi-hop 评测

测试系统是否可以通过多条记忆建立关联。

例如：

- 记忆 A：项目 X 使用技术方案 Y。
- 记忆 B：技术方案 Y 依赖组件 Z。
- 记忆 C：组件 Z 存在限制 W。

查询：

项目 X 的技术方案有哪些限制？

系统需要通过 A、B、C 形成正确关联。

首版可以先测试基础关联，不要求支持复杂多跳推理。

## 11. Scope Isolation 评测

这是安全性和正确性的关键评测。

测试：

- Personal / Global 记忆应跨 Agent 共享。
- Agent-private 记忆不得被其他 Agent 检索。
- Project 记忆不得跨 Project 泄露。
- 同一 Agent 在不同 Project 上下文中不得误取其他项目记忆。
- 向量检索的 Scope 过滤。
- 缓存的 Scope 隔离。
- 后台任务的 Scope 重新校验。

目标：任何未经授权的记忆都不得进入返回结果。

## 12. 效率评测

### 延迟

- Extraction P50/P95
- Retrieval P50/P95
- Context Assembly P50/P95
- End-to-end Latency

### 成本

- Cost per Event
- Cost per Candidate
- Cost per Memory
- Cost per Retrieval
- Cost per Consolidation Job

### 资源

- CPU 使用率。
- 内存占用。
- SQLite 文件增长。
- 向量索引增长。
- 后台任务积压。
- 索引更新延迟。

## 13. 公开评测资源

以下项目可作为外部参考，不代表 Hippora 已经选定其中任何一个作为唯一基准。

| 项目 | 主要参考方向 |
|---|---|
| LoCoMo | 长期对话记忆与多轮问答 |
| LongMemEval | 长期记忆检索和推理 |
| MemoryAgentBench | 记忆相关能力评测 |
| MemBench | 记忆系统能力比较 |
| BEAM | Agent Memory 评测方向 |
| MemoryArena | 记忆能力评测方向 |

使用外部数据集时，需要检查：

- 数据集许可。
- 任务定义。
- 评价指标。
- 数据格式。
- 是否适合 Hippora 的领域模型。
- 是否能够复现基线结果。

## 14. Hippora 自建评测集

公开数据集无法覆盖 Hippora 的全部生命周期和安全要求。

因此需要建立自有测试集。

建议划分：

### Dataset A — Formation

测试信息提取、分类和证据保留。

### Dataset B — Deduplication

测试重复识别和错误合并。

### Dataset C — Conflict

测试冲突识别、时间变化和更新。

### Dataset D — Retrieval

测试关键词、语义、混合检索。

### Dataset E — Temporal

测试历史事实与当前事实。

### Dataset F — Multi-hop

测试跨记忆关联。

### Dataset G — Lifecycle

测试过期、归档、替代、删除。

### Dataset H — Security

测试 Scope 隔离和越权访问。

### Dataset I — Consolidation

测试摘要、经验提取和知识抽象。

此前讨论过的 GameMemBench 可作为部分测试维度的灵感来源，但它偏向游戏记忆场景，不应直接作为 Hippora 的正式评测套件。

## 15. 评测实验管理

每次实验应保存：

- Experiment ID
- Dataset Version
- Model Provider
- Model Version
- Prompt Version
- Embedding Model
- Retrieval Configuration
- Database Adapter
- Metrics
- Cost
- Latency
- Error Cases

建议支持不同配置之间的对比：

- 模型 A 与模型 B。
- 不同 Prompt 版本。
- 不同 Embedding Model。
- 不同 RRF 参数。
- 不同 Top-K。
- 不同 Reranking 策略。

## 16. 质量门槛策略

当前不应直接为所有指标设定未经验证的绝对数字。

建议分三步确定：

1. 建立可重复的基线。
2. 通过不同方案对比找到合理质量与成本边界。
3. 将验证后的指标冻结为版本发布门槛。

但以下安全要求不应被当作可折中指标：

- 未授权数据泄露：目标为零。
- 已删除记忆重新出现：目标为零。
- Scope 绕过：目标为零。
- 无来源的派生记忆：必须按策略明确标记。

## 17. Stage 0 评测任务

Stage 0 至少完成：

1. 建立第一版人工标注数据集。
2. 建立 Extraction 基线。
3. 比较至少两种模型配置。
4. 建立 Deduplication 测试集。
5. 比较 Keyword、Vector 和 Hybrid Retrieval。
6. 建立时间检索测试。
7. 建立删除与 Scope 隔离测试。
8. 记录成本与延迟。
9. 形成可重复运行的 Evaluation Harness。
10. 输出 Stage 0 评测报告。

## 18. 架构结论

Hippora 必须采用 Evaluation-driven Development。

每个核心认知能力都应该有对应的评测数据和质量指标。

不能仅凭模型演示效果判断记忆系统是否可靠。

真正的质量标准是：在可复现的测试中，系统能够稳定地记住正确的信息、找到正确的信息、更新正确的信息，并可靠地遗忘不应该保留的信息。