# Hippora — 安全与隐私设计

**文档版本：** v1.0  
**文档状态：** 安全设计基线草案  
**适用范围：** 单机开源版

---

## 1. 文档目标

Hippora 处理用户的长期记忆、知识、项目事实和交互来源，可能包含高度敏感的信息。

因此安全与隐私不能只作为 API 的附加功能，而必须成为整个 Cognitive Engine 的基础约束。

本文定义：

- 数据安全原则。
- 身份认证与授权。
- Scope 隔离。
- 本地数据保护。
- 多 Agent 与 Project 的 Scope 可见性。
- 模型调用安全。
- 来源与隐私保护。
- 删除和遗忘。
- 审计与安全测试。

## 2. 安全设计原则

### 2.1 Privacy by Default

默认不复制不必要的原始对话。

### 2.2 Local Access Boundary

Hippora 默认作为本地服务运行，只监听回环地址。多个本地 Agent 通过 HTTP API 或 MCP 接入同一个个人记忆空间。

### 2.3 Explicit Scope

Personal / Global、Project 与 Agent-private 是记忆可见范围。AgentID 记录来源和请求主体，不自动形成访问隔离；Agent-private 是逻辑边界，不是抵御本机恶意进程的安全沙箱。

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
| Scope Leakage | Agent 或 Project 之间的记忆越界可见 |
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

## 5. 本地接入边界

### HTTP API

- 默认只监听回环地址（127.0.0.1）。
- 不应默认暴露到局域网或公网。
- 如用户主动配置远程访问，应由用户自行承担网络访问控制和传输保护。

### MCP

- 使用 stdio 与本地 Agent 通信。
- MCP 客户端由本地用户配置和启动。
- AgentID 作为请求元数据用于来源追踪，不应被视为可信身份凭据。

单机版不提供用户注册、账号中心、组织身份或服务端账号认证体系。AgentID 由本地调用方提供，不是经过认证的主体身份。

## 6. Scope 可见性模型

单机版不使用 RBAC、Tenant 或 Workspace 层级。记忆可见范围由以下字段共同表达：

- ScopeType：personal / project / agent_private
- ProjectID：项目上下文
- AgentID：来源 Agent，且在 agent_private 范围内用于限定可见对象

检索规则：

1. Personal / Global 记忆对同一 Hippora 实例中的所有 Agent 可见。
2. Project 记忆只对处于相同 Project 上下文的请求可见。
3. Agent-private 记忆只对 AgentID 匹配的请求可见。
4. AgentID 仅作为来源元数据时，不得作为默认过滤条件。
5. 关键词、精确 ID、向量、实体检索，以及按 ID 直接读取、更新和删除的 Agent-facing API，必须执行同样的可见性规则。
6. 项目或 Agent-private 记忆不能跨 Scope 覆写 Personal / Global 记忆。

**安全边界说明：** 当前 AgentID 是本地请求元数据，不具备防伪造能力。Scope 检查用于避免正常接入流程中的越界读取和误操作，不构成对同一台电脑上恶意本地进程的强隔离。若未来需要抵御恶意本地进程，必须增加可信的 Agent 凭据或独立进程身份验证。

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

## 9. 本地数据保护补充

- 数据库文件应保存在用户控制的数据目录，并使用操作系统文件权限限制访问。
- 备份文件应视为与数据库同等敏感的数据。
- API Key 和模型密钥不得硬编码或写入日志。
- 日志应避免记录完整记忆正文和原始对话。
- 是否启用数据库文件加密，应结合操作系统能力、性能和备份兼容性验证；不得假设 SQLite 文件天然加密。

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
- 用户显式筛选并确认要删除的来源记录。
- 某个 Project 的记忆。
- 某个 Agent-private 范围的记忆。
- 整个本地个人记忆空间。

AgentID 是来源信息，不代表记忆所有权。按 Agent 清理数据时，只能默认作用于该 Agent-private 范围；删除来自某个 Agent 的个人全局或项目记忆，必须由用户显式筛选并确认。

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

### Local Access Boundary

- 服务默认只监听回环地址。
- MCP 使用本地 stdio。
- 远程访问不属于默认配置。

### Scope Visibility

- Personal 全局记忆可跨 Agent 共享。
- Project 记忆必须限定当前 Project。
- Agent-private 记忆必须限定目标 Agent。
- 精确 ID、关键词、向量、实体和多路融合路径均执行相同过滤。

### Deletion Security

- 删除后立即无法检索。
- 删除后缓存与索引失效。
- 删除后后台任务不得重新生成已删除记忆。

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

单机版的本地安全事件响应流程：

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