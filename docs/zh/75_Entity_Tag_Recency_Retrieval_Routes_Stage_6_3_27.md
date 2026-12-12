# Stage 6.3.27 — Entity / Tag / Recency 检索 Route

## 目标

在现有 FTS5、Vector、Graph Expansion、RRF 与可选 Reranker 体系中补齐结构化元数据和时间新近性召回，不改变 Memory 的规范存储模型。

## 实现

- Entity Route：对 Memory.Entities 中的实体值执行不区分大小写的子串匹配。
- Tag Route：对 Memory.Tags 中的标签值执行不区分大小写的子串匹配。
- Recency Route：按 LastAccessedAt 降序召回；未访问记录使用 UpdatedAt。Query 不参与该 Route 的候选筛选。
- 三条 Route 统一返回 Memory 候选，由现有 RRF 按名次融合；不比较各 Route 的原始分数。
- SQLite 查询在候选限制前应用 VisibleScopes 与 Active / IncludeArchived 状态过滤；Deleted 永远排除。Core 在融合前再次校验。
- 本地 Orchestrator 默认注册三条 Metadata Route；Vector Route 继续由配置显式启用。

## 边界

Entity / Tag 是精确元数据字段上的子串匹配，不是实体消歧、同义词扩展或知识图谱实体解析。Recency 是访问 / 更新新近性召回，不代表语义相关性。

## 验证

GitHub Actions 负责执行 go test ./...、go test -race ./... 与 go vet ./...；测试覆盖元数据匹配、时间排序、Scope / lifecycle 隔离和 RRF provenance。
