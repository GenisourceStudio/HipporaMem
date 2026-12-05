# Hippora — 记忆生命周期与演化

**文档版本：** v1.0  
**文档状态：** 架构设计草案  
**所属模块：** Memory Lifecycle & Evolution

---

## 1. 文档目标

本文定义 Hippora 中记忆从候选产生到最终删除的完整生命周期，以及记忆在不断获得新证据时如何更新和演化。

核心目标：

- 避免错误记忆长期存在。
- 避免重复记忆无限增长。
- 正确处理事实变化。
- 保留历史与来源。
- 支持记忆强化和衰减。
- 支持过期、归档和遗忘。
- 防止已删除记忆被重新召回或重新生成。

## 2. 生命周期设计原则

### 2.1 记忆不是静态数据

记忆需要随着新信息不断更新。

### 2.2 新信息不一定覆盖旧信息

新事实可能：

- 补充旧事实。
- 强化旧事实。
- 修正旧事实。
- 与旧事实冲突。
- 仅描述不同时间段的状态。

不能简单使用“最新内容覆盖旧内容”。

### 2.3 历史记录与当前事实分离

系统需要同时理解：

- 当前有效的事实。
- 过去曾经成立的事实。
- 已被替代的事实。
- 尚未确认的候选事实。

### 2.4 删除必须具有最终性

删除不仅是数据库中增加一个标记。

它必须影响：

- 检索。
- 向量索引。
- 全文索引。
- 缓存。
- 摘要。
- Consolidation。
- 后台任务。

## 3. 生命周期状态

建议使用以下状态：

| 状态 | 中文含义 | 说明 |
|---|---|---|
| candidate | 候选 | 尚未正式接受 |
| pending_review | 待审核 | 存在歧义或冲突 |
| active | 生效 | 当前可参与检索 |
| superseded | 已替代 | 已被新记忆替代 |
| archived | 已归档 | 不参与默认检索 |
| expired | 已过期 | 超过有效期限 |
| rejected | 已拒绝 | 不接受该候选 |
| deleted | 已删除 | 不允许再次检索 |

## 4. 生命周期状态机

```mermaid
stateDiagram-v2
    [*] --> candidate
    candidate --> active: 验证通过
    candidate --> pending_review: 存在歧义
    candidate --> rejected: 不符合策略

    pending_review --> active: 审核通过
    pending_review --> rejected: 审核拒绝

    active --> active: 强化或修订
    active --> superseded: 被新记忆替代
    active --> archived: 归档
    active --> expired: 有效期结束
    active --> deleted: 删除

    superseded --> archived: 历史归档
    archived --> active: 恢复且仍有效
    expired --> archived: 归档
    archived --> deleted: 删除
    rejected --> deleted: 清理
```

说明：

- 状态转换必须通过 Lifecycle Policy。
- 不允许任意模块直接修改状态。
- deleted 应视为终态，不允许普通流程恢复。
- 若用户重新提供相同信息，应作为新的来源事件处理，并由删除策略判断是否允许重新建立记忆。

## 5. 记忆强化 Reinforcement

强化表示新的证据进一步支持已有记忆。

例如：

用户多次明确表示偏好某种工作方式。

强化策略可以考虑：

- 新证据是否独立。
- 来源可信度。
- 是否来自同一重复事件。
- 是否在不同时间再次出现。
- 是否存在反向证据。

强化可能影响：

- Confidence
- Importance
- Evidence Count
- Last Reinforced At

但不能仅因为访问次数增加就认定事实更加可信。

## 6. 记忆衰减 Decay

衰减用于降低某些记忆在未来检索中的优先级。

衰减不应直接等同于删除。

可以考虑：

- 时间衰减。
- 使用频率。
- 事实稳定性。
- 内容类别。
- 项目活跃状态。
- 来源可信度。

例如：

- 一次性的任务上下文可以较快衰减。
- 长期偏好不应仅因为近期未访问而快速衰减。
- 已确认的历史决策不应因为时间久远而被视为从未发生。

建议区分：

**事实置信度衰减：** 对事实可信程度的重新评估。

**检索优先级衰减：** 降低某条记忆在当前任务中的排序。

两者不能混为一谈。

## 7. 记忆有效期 Expiration

记忆可以有明确的有效时间。

例如：

- 项目当前阶段状态。
- 临时任务要求。
- 一次活动的时间安排。
- 短期计划。

过期后：

- 默认不参与当前事实检索。
- 可以参与历史查询。
- 保留原始来源。
- 不应自动删除历史版本。

系统应区分：

- 事实自然过期。
- 记忆被新事实替代。
- 用户明确要求遗忘。

## 8. 记忆更新 Update

新信息进入系统后，需要判断是否更新已有记忆。

建议流程：

```mermaid
flowchart TD
    A[新候选记忆] --> B[检索相关已有记忆]
    B --> C[比较内容与实体]
    C --> D{关系判断}
    D -->|重复| E[合并或强化]
    D -->|补充| F[创建关联或修订]
    D -->|替代| G[新建版本并标记旧事实]
    D -->|冲突| H[冲突处理]
    D -->|无关| I[创建新记忆]
    H --> J{是否能够可靠判断}
    J -->|是| G
    J -->|否| K[待审核]
```

### 更新策略

| 关系 | 处理方式 |
|---|---|
| Duplicate | 合并重复信息 |
| Reinforcement | 增加证据 |
| Refines | 补充限定条件 |
| Supersedes | 新事实替代旧事实 |
| Contradicts | 创建冲突记录 |
| Unrelated | 独立创建 |

## 9. 冲突解决 Conflict Resolution

冲突是记忆系统的重要问题。

常见冲突：

- 用户偏好发生变化。
- 项目技术方案被修改。
- Agent 获取到不一致的外部信息。
- 不同来源对同一事实有不同描述。
- 同一事实在不同时间成立。

### 冲突判断因素

1. 来源可信度。
2. 信息明确程度。
3. 时间有效性。
4. Scope 是否相同。
5. 是否属于同一实体和属性。
6. 是否为显式纠正。
7. 是否有多个独立来源支持。

### 冲突处理策略

**自动处理：**

适用于高置信度、低风险且具有明确时间语义的情况。

**待审核：**

适用于来源不一致、重要事实冲突、无法确定有效时间的情况。

**保留并行事实：**

适用于不同事实适用于不同时间、项目或上下文的情况。

系统不应为了得到单一答案而删除合理的历史事实。

## 10. 版本管理

对有意义的记忆变化保留版本。

版本变更类型：

- created
- refined
- corrected
- superseded
- consolidated
- restored

版本记录至少包含：

- 变更前后内容。
- 变更原因。
- 来源证据。
- 操作主体。
- 时间。
- 使用的策略或模型版本。

不需要为每次访问或排序分数变化创建新版本。

## 11. 记忆整合 Consolidation

Consolidation 将多条相关记忆转化为更高层次知识。

例如：

多次项目讨论可以形成：

- 项目背景摘要。
- 已确认决策集合。
- 项目约束。
- 技术方案演进。
- 经验教训。

整合结果必须保留来源链路。

要求：

1. 不丢失关键限定条件。
2. 不将推测变成事实。
3. 不覆盖不同时间段的真实状态。
4. 不将相互矛盾的证据强行合并。
5. 不允许被删除的记忆重新进入整合结果。
6. 支持重新生成派生摘要。

## 12. 遗忘与删除 Forgetting

Hippora 应支持不同层级的遗忘：

- 忽略：当前检索不使用。
- 归档：保留但默认不检索。
- 过期：事实有效期结束。
- 逻辑删除：立即阻断访问。
- 物理清理：按照策略清除数据。

### 删除流程

```text
Deletion Request
      |
      v
Authorization Check
      |
      v
Mark as Deleted
      |
      v
Block Retrieval Immediately
      |
      v
Invalidate Cache
      |
      v
Cancel / Revalidate Related Jobs
      |
      v
Remove Derived Indexes
      |
      v
Apply Retention and Physical Cleanup Policy
      |
      v
Record Deletion Audit
```

### 删除不变量

删除后：

- 不得通过向量检索重新召回。
- 不得通过全文索引重新召回。
- 不得从缓存中返回。
- 不得被后台任务重新创建。
- 不得被 Consolidation 重新生成。
- 不得通过旧版本恢复。
- 不得因索引重建而复活。

如果法律或审计政策要求保留删除记录，应将必要的删除审计元数据与已删除内容分离保存。

## 13. 生命周期策略引擎

建议将生命周期策略独立为 Policy Engine。

输入：

- Memory
- Evidence
- Scope
- Current Time
- Lifecycle Configuration
- Conflict Information

输出：

- Proposed State
- Proposed Action
- Reason
- Confidence
- Requires Review

Policy Engine 不应将所有判断交给 LLM。

时间计算、状态合法性和权限验证必须由程序控制。

## 14. 自动化与人工审核边界

适合自动化：

- 明确的过期处理。
- 高置信度重复合并。
- 简单证据强化。
- 已授权的删除。
- 可确定的索引清理。

适合人工审核：

- 重要事实冲突。
- 涉及用户长期偏好的重大变化。
- 低置信度更新。
- 可能改变历史决策含义的整合。
- 需要解释复杂上下文的替代操作。

## 15. 评测指标

- Update Correctness
- Conflict Resolution Accuracy
- Temporal Consistency
- Version Integrity
- Reinforcement Accuracy
- Expiration Accuracy
- Deletion Correctness
- Memory Resurrection Rate
- Consolidation Lineage Coverage

## 16. Stage 0 / 后续阶段验证

Stage 0：

- 状态机与数据模型可实现性。
- 删除后的检索屏蔽。
- 幂等与后台任务重试。
- 版本表与事务设计。

Stage 2：

- 冲突判断。
- 强化与衰减。
- 有效期处理。
- 更新提案。
- 人工审核。

Stage 3：

- 跨会话整合。
- 经验抽取。
- 知识抽象。
- 整合结果的来源追踪。

## 17. 架构结论

记忆生命周期不是存储层的附属功能，而是 Hippora Cognitive Core 的核心能力。

一个成熟的记忆系统必须理解信息如何产生、何时有效、如何更新、如何被替代，以及何时应当遗忘。

生命周期管理的首要原则是：

**允许知识演化，但不能牺牲历史真实性、来源可追溯性和删除可靠性。**