# Stage 6.3.28 — Source-aware Memory Merge

## 目标

补齐 Core Consolidation Merge 的来源保留和关系图重连，确保多条 Memory 归并为 survivor 时，规范数据、关系与 Operation Ledger 在同一 SQLite Unit of Work 中原子提交。

## 实现

- Memory 增加 SourceRefs；保留 SourceRef 作为兼容的主来源字段。SQLite Core schema v4 新增 source_refs_json，并将已有 source_ref 回填为单元素来源集合。
- Merge 按目标 Memory ID 的稳定顺序归集来源引用，去重但不覆盖 survivor 的主来源。FTS / Facet / Vector 使用的 Memory 读取路径均能读取来源集合。
- Merge 在写入前读取所有目标 Memory 的入边和出边，并一次性计算完整重连方案。
- 关系端点落在任意被合并 Memory 上时，替换为 survivor；合并集合内部的自环关系被移除。
- 多条关系重连后落到相同方向 / 目标 / 类型时，若权重一致且元数据键无冲突，则合并不冲突元数据并保留最早的关系记录；权重或同名元数据值冲突时返回并持久化 needs_review，不修改 Memory 或关系。
- 成功合并时，来源归集、survivor 更新、重复 Memory 归档、关系删除与重建、Operation Ledger 写入全部位于同一事务。
- 幂等重放先读取 Operation Ledger，再检查 revision；同一请求不会重复归集关系。NeedsReview 结果及原因同样可重放。Vector 派生索引仍在事务提交后同步，失败可通过同一请求重试修复。

## 冲突边界

Core 负责检测 revision / Scope / lifecycle 变化，以及关系重连导致的确定性数据冲突。语义事实是否矛盾由上游 Consolidation Planner 明确提交 Conflict 动作；Core 不在存储事务中调用 LLM，也不猜测事实语义。

## 验证

测试覆盖来源引用持久化与去重、FTS 读取、入边 / 出边重连、内部自环移除、兼容关系去重、关系元数据冲突 fail-safe、needs_review 幂等重放和原子性。GitHub Actions 负责 go test ./...、go test -race ./... 与 go vet ./...。
