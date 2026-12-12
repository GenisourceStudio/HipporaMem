# Stage 6.3.29 — Relation Type Policy

## 目标

为 Core Memory Graph 建立单一、静态、可测试的关系类型策略，统一约束类型语义、端点方向、权重范围和 Graph Expansion 可遍历性。

## 内置策略

| 类型 | 方向 | Graph Expansion | 建议默认权重 |
|---|---|---|---:|
| supports | 有向：From 支持 To | 双向查找邻居 | 0.75 |
| contradicts | 对称 | 双向 | 0.90 |
| supersedes | 有向：From 替代 To | 仅从 To 反向发现 From | 0.95 |
| refines | 有向：From 细化 To | 双向查找邻居 | 0.75 |
| duplicates | 对称 | 不参与图扩展 | 0.95 |
| derived_from | 有向：From 源自 To | 双向查找邻居 | 0.80 |
| related_to | 对称 | 双向 | 0.50 |

## 规则

- 所有类型的 Weight 都表示关系强度，合法范围为 [0,1]。Weight 为 0 的关系可存储，但不会触发 Graph Expansion。
- 建议默认权重由静态 Policy 暴露，但不会覆盖调用方显式传入的数值；尤其不会把显式 0 改写成默认值。
- 对称关系在写入前按 Memory ID 字典序规范化端点，保证 A↔B 与 B↔A 对应同一存储方向；有向关系保留 From / To 语义。
- Relation Service 在计算幂等指纹前规范化对称端点，因此反向重复请求可命中同一幂等操作。
- Graph Expansion 根据 Traversal 策略决定邻居方向。supersedes 从旧目标反向发现替代它的新来源；duplicates 仅用于去重 / 合并语义，不作为召回跳转。
- Core Domain、Relation Service、SQLite Repository、Consolidation 校验、Memory Merge 重连和 Retrieval Graph Expansion 共用同一策略表；未知类型 fail closed。

## 验证

测试覆盖七种类型的策略完整性、权重边界、对称端点规范化、有向端点保留、反向请求幂等、Supersedes 单向遍历以及 Duplicates 不参与图扩展。GitHub Actions 执行 go test ./...、go test -race ./... 和 go vet ./...。
