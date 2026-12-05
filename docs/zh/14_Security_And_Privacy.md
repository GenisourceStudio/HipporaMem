# Hippora — 安全与隐私设计

**文档版本：** v1.0  
**文档状态：** 安全设计基线草案  
**适用范围：** Desktop / SaaS

---

## 1. 文档目标

Hippora 处理用户的长期记忆、知识、项目事实和交互来源，可能包含高度敏感的信息。

因此安全与隐私不能只作为 API 的附加功能，而必须成为整个 Cognitive Engine 的基础约束。

本文定义：

- 数据安全原则。
- 身份认证与授权。
- Scope 隔离。
- 本地数据保护。
- SaaS 租户隔离。
- 模型调用安全。
- 来源与隐私保护。
- 删除和遗忘。
- 审计与安全测试。

## 2. 安全设计原则

### 2.1 Privacy by Default

默认不复制不必要的原始对话。

### 2.2 Least Privilege

每个 Agent、用户和服务账号只获得完成任务所需的最小权限。

### 2.3 Explicit Scope

所有记忆访问必须限定 Scope。

### 2.4 Secure Deletion

删除请求必须影响权威数据、索引、缓存和后台任务。

### 2.5 Data Minimization

只保留实现记忆功能所必需的数据。

### 2.6 Provider Independence

不能假设所有模型服务商都具有相同的数据处理和隐私政策。

## 3. 安全威胁模型

需要考虑：

| 威胁 | 风险 |
|---|---|
| Unauthorized Access | 未授权访问记忆 |
| Scope Leakage | 不同 Agent 或项目之间的数据泄露 |
| Tenant Leakage | SaaS 租户之间的数据泄露 |
| API Key Exposure | 模型密钥泄露 |
| Prompt Injection | 恶意输入影响记忆形成或检索 |
| Memory Poisoning | 错误或恶意信息污染长期记忆 |
| Data Exfiltration | 记忆数据被非法导出 |
| Index Resurrection | 删除数据从索引恢复 |
| Cache Leakage | 缓存返回其他用户的数据 |
| Background Job Leakage | 后台任务访问错误 Scope |
| Provider Exposure | 敏感内容被发送给外部模型服务 |
| Supply Chain Risk | 依赖包或构建流程存在安全问题 |

## 4. 数据分类

建议将数据分为：

| 分类 | 示例 | 处理原则 |
|---|---|---|
| Public | 公开配置 | 一般保护 |
| Internal | 系统运行信息 | 限制访问 |
| Private | 用户记忆、项目知识 | 严格隔离 |
| Sensitive | 密钥、凭证、个人敏感内容 | 最小化保存、严格保护 |

记忆内容不能因为经过 LLM 提取就自动变成普通数据。

## 5. 身份认证

### Desktop

- 本地 API 需要访问令牌或等效认证机制。
- MCP 客户端使用独立凭证。
- 用户可撤销 Agent 访问权限。
- 本地服务默认只监听回环地址。

### SaaS

支持方向：

- API Key。
- OAuth 2.0。
- OIDC。
- 用户身份认证。
- Service Account。

API Key 应：

- 使用安全随机数生成。
- 仅保存安全哈希或等效安全表示。
- 支持轮换。
- 支持撤销。
- 支持权限范围。
- 避免写入日志。

## 6. 授权模型

建议采用 RBAC 与 Scope 约束结合的方式。

### 角色示例

- Owner
- Admin
- Developer
- Agent
- Viewer

### 权限动作

- memory.read
- memory.create
- memory.update
- memory.delete
- memory.export
- agent.manage
- project.manage
- tenant.manage

角色只是权限集合的管理方式。

最终授权应基于：

身份 + 角色 + 资源 Scope + 操作类型。

## 7. Scope 隔离

Scope 维度：

- Owner
- Tenant
- Workspace
- Project
- Agent

要求：

1. 写入时绑定可信 Scope。
2. 查询时验证 Scope。
3. 所有检索路由执行相同的隔离规则。
4. 缓存 Key 包含完整 Scope。
5. 后台任务携带 Scope。
6. 索引重建不绕过 Scope。
7. 导出操作执行权限验证。

不能把 Scope 过滤仅实现为最终结果过滤。

## 8. 本地数据保护

Desktop 应考虑：

- 数据库文件访问权限。
- 配置文件权限。
- API Key 安全存储。
- 本地服务访问认证。
- 备份文件保护。
- 日志脱敏。
- 用户数据目录隔离。

建议将密钥放在操作系统安全存储中。

数据库是否加密、采用何种加密方案，需要结合平台支持、性能和备份兼容性验证后确定。

不能声称 SQLite 数据库文件天然具有加密能力。

## 9. SaaS 数据保护

建议：

- TLS 传输加密。
- 服务端存储加密。
- 密钥管理系统。
- 数据库访问权限限制。
- 备份加密。
- 租户隔离。
- 操作审计。
- 数据导出控制。
- 数据保留策略。

如果未来支持客户自带密钥或客户管理密钥，应单独设计密钥生命周期和恢复机制。

## 10. LLM Provider 安全

Hippora 的记忆形成、冲突分析和整合可能需要将内容发送给外部模型服务。

必须明确：

- 哪些内容会被发送。
- 发送给哪个 Provider。
- 使用哪个模型。
- 用户是否允许发送。
- 是否需要脱敏。
- Provider 的数据保留政策。
- 请求失败后如何处理。

### Model Call Policy

建议为模型调用设置策略：

- Allowed Provider。
- Allowed Model。
- Data Classification。
- Sensitive Content Policy。
- Retention Policy。
- Logging Policy。

### 敏感数据处理

可以考虑：

- 规则检测。
- PII 识别。
- 脱敏。
- 最小上下文发送。
- 本地模型。
- 禁止外部调用。

不能仅依赖 LLM 自己判断是否可以发送敏感信息。

## 11. Prompt Injection 与 Memory Poisoning

长期记忆系统需要防止恶意输入被固化为可信事实。

例如：

- 对话内容要求系统忽略原有规则。
- 外部网页伪造用户偏好。
- Agent 输出未经验证的事实。
- 恶意内容要求删除或覆盖已有记忆。

建议：

1. 区分用户明确陈述、Agent 推断和外部来源。
2. 保存来源可信度。
3. 重要事实更新需要更高验证要求。
4. 外部内容不能自动获得用户级可信度。
5. 高风险操作不能由记忆内容直接触发。
6. 记忆中的指令不得自动成为系统指令。
7. 冲突和异常变化进入审核流程。

记忆内容是数据，不是系统权限或执行指令。

## 12. Source Provenance

每条记忆尽可能保留：

- Source Type
- Source Reference
- Source Timestamp
- Evidence Pointer
- Extraction Method
- Model Version
- Confidence

不需要为了追踪来源而复制全部原始对话。

如果来源文件已删除或不可访问，必须明确标记来源不可用。

## 13. 删除与遗忘

用户应能删除：

- 单条记忆。
- 某个 Agent 的记忆。
- 某个 Project 的记忆。
- 某个 Workspace 的记忆。
- 整个 Tenant 的数据。

删除流程必须：

1. 验证权限。
2. 记录删除请求。
3. 立即阻断读取。
4. 使缓存失效。
5. 阻止后台任务重新生成。
6. 清理全文和向量索引。
7. 按策略清理备份中的数据。
8. 保留必要且不包含已删除内容的审计信息。

对于备份中的数据，应明确备份保留周期和到期清理策略。

## 14. 日志与审计

日志不应默认包含：

- 完整原始对话。
- 完整记忆正文。
- API Key。
- Authorization Header。
- 敏感个人信息。

建议记录：

- Request ID。
- Actor ID。
- 操作类型。
- 资源 ID。
- Scope。
- 操作结果。
- 时间。
- 必要的变更摘要。

审计日志本身也需要权限控制和保留策略。

## 15. 安全测试

首版至少覆盖：

### Authentication

- 无效 Token。
- 已撤销 Token。
- 过期 Token。
- 错误权限。

### Scope Isolation

- 跨 Agent 访问。
- 跨 Project 访问。
- 跨 Tenant 访问。
- 跨 Workspace 访问。

### Retrieval Security

- 向量检索越权。
- 全文检索越权。
- 缓存越权。
- 多路融合越权。

### Deletion Security

- 删除后检索。
- 删除后缓存。
- 删除后索引重建。
- 删除后后台任务重试。
- 删除后 Consolidation。

### Secret Security

- 配置文件泄露。
- 日志泄露。
- 崩溃报告泄露。
- 备份泄露。

## 16. 安全事件响应

SaaS 需要建立基本响应流程：

1. 识别事件。
2. 评估影响范围。
3. 隔离受影响资源。
4. 撤销或轮换凭证。
5. 修复漏洞。
6. 恢复服务。
7. 记录事件。
8. 按适用要求通知受影响方。

## 17. 安全验收条件

- 所有记忆访问执行授权。
- 所有检索路由执行 Scope 隔离。
- API Key 不出现在日志。
- 删除后无法通过检索恢复。
- 后台任务不能绕过删除标记。
- 模型调用遵循 Provider Policy。
- 敏感数据发送具备明确控制。
- 安全测试具备自动化用例。

## 18. 架构结论

Hippora 的安全边界必须覆盖记忆形成、存储、检索、整合和遗忘全过程。

最重要的原则是：

**记忆可以被 Agent 使用，但不能因此获得超越调用者的权限；记忆可以被模型处理，但不能因此失去用户对数据的控制。**