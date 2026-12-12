# Memory Consolidation — Stage 5.3 LLM Adjudication

**状态：** 实现 provider-neutral LLM Adjudicator；不接入现有 Agent 写入链路。

## 1. 目标与边界

Stage 5.3 将 Stage 5.2 召回的有界同 Scope Memory 候选集交给 LLM，输出 Stage 5.1 定义的六种 Decision。模型只负责判断，不具备 Core 写入能力。

`Matcher → Adjudicator → Decision`

本阶段不创建 Plan，不写入、更新、合并或建立 Memory Relation，也不改变 Agent → Core 当前路径。

## 2. Provider 边界

实现位于 `internal/consolidation/adapters/llmadjudicator`。适配器只依赖本包定义的最小 `Provider.Complete` 接口，不依赖 Anthropic、OpenAI 或现有具体 SDK。后续可通过小型 wrapper 复用现有模型客户端。

## 3. 输入约束

- 候选 MemoryCandidate 必须通过 Core Domain 校验。
- 最多接收 50 条匹配 Memory。
- 所有匹配必须属于请求的完全相同 Scope。
- 仅允许 Active Memory；Archived / Deleted 一律拒绝。
- 每条匹配必须有非零 UpdatedAt，作为可信版本快照。
- Memory ID 必须唯一。
- Prompt 输入以 JSON 编码；候选文本和 Memory 内容均视为不可信数据，不得当作指令执行。

## 4. 输出协议

模型必须只返回一个 JSON 对象：

- `action`：create / update / merge / relate / noop / conflict。
- `target_ids`：所引用的目标 ID。
- `proposed`：Update / Merge 的完整 MemoryCandidate，其他动作必须为 null。
- `relations`：Relate 的目标、关系类型和权重。
- `confidence`：0–1。
- `rationale`：简短解释。

适配器启用严格 JSON 解码：拒绝 Markdown 围栏、未知字段、尾随文本、无效 JSON 和未知目标 ID。目标快照的 Scope 与 UpdatedAt 不由模型生成，而是从已验证的输入 Memory 中复制。

随后调用领域层 `Decision.Validate`，再次校验 Action 形状、Confidence、关系类型和权重。

## 5. 失败策略

- Provider 错误直接向上传播。
- 空响应、格式错误、未知字段、未知目标、重复目标、非法 Action 结构均返回错误。
- 不把失败解释成 Create / Noop。
- 不静默降级成规则判断。
- 不自动重试或执行低置信度决策；置信度阈值属于后续策略阶段。

## 6. 测试覆盖

使用 Fake Provider，不依赖真实 LLM 服务：

- Update 输出与输入目标版本快照绑定。
- Relate 输出和关系提案校验。
- 未知 Action / 目标、重复目标、非法 Action 形状、额外字段、尾随文本、畸形 JSON、越界置信度。
- 跨 Scope、Archived、缺失 UpdatedAt、重复 ID 和超量候选拒绝。
- Provider 错误传播与空响应拒绝。

## 7. 非目标

- Core Memory 写入、更新、Merge 或 Relation API。
- Consolidation Application / Planner / 执行器。
- 自动置信度阈值、人工审批和队列。
- 真实 Provider 配置、模型选择与生产 Prompt 调优。
- 修改当前 Agent → Core 写入流程。

## 8. 下一阶段

Stage 5.4 应设计安全执行边界：执行前重新读取目标并核对 Scope、Status、UpdatedAt；将幂等、事务和并发冲突交给 Core 应用层处理。LLM Decision 不能绕过这些校验。
