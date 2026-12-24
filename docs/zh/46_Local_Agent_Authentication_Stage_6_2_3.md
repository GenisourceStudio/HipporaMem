# Stage 6.2.3：本机 Agent 身份认证

## 目标与边界

为 Core HTTP API 建立可审计的本机 Agent 认证机制。身份与 Scope 授权必须来自服务端保护的凭据注册表，不能来自请求体、Query、可伪造的 Agent ID Header，也不能因为请求来自 loopback 就自动信任。

本阶段只提供 Authorizer 实现和安全契约；不将 Core HTTP API 注册到生产监听端口，不改变旧服务入口。

## 认证方案

- 使用 HTTP `Authorization: Bearer <opaque-token>`。
- 每个 Agent 对应独立凭据、Subject、Readable Scopes 和 Writable Scopes。
- 注册表只保存 Token 的小写 SHA-256 十六进制摘要，不保存原始 Token。
- 加载时要求注册表是普通文件、拒绝符号链接，且 group/other 权限位必须为零（通常 chmod 0600）。
- JSON 使用严格解码，拒绝未知字段、尾随内容、未知版本、空凭据集合、重复 Token 摘要及无效 Principal。
- 未知、缺失或格式错误的 Bearer Token 均返回未认证。
- Scope 授权是精确匹配；不支持通配符或隐式继承。
- Writable Scope 必须同时存在于 Readable Scope。

## 注册表格式

```json
{
  "version": 1,
  "credentials": [
    {
      "token_sha256": "<64-character-lowercase-hex>",
      "subject": "agent:pi",
      "readable_scopes": [
        {"Type": "personal", "ID": ""},
        {"Type": "project", "ID": "project-alpha"}
      ],
      "writable_scopes": [
        {"Type": "project", "ID": "project-alpha"}
      ]
    }
  ]
}
```

Scope JSON 字段当前遵循 Go 导出字段名 `Type` / `ID`。注册表应由受信任的本机管理员创建，并设置为仅服务账户可读写。

## 安全限制

- SHA-256 在这里用于 Token 查找，不代表注册表签名或来源认证；注册表文件权限是信任边界。
- Token 必须由安全随机数生成器产生，原始 Token 仅在创建时交付给 Agent；本阶段尚未提供凭据签发/轮换 CLI。
- 文件权限检查不能替代操作系统账户隔离、磁盘加密或备份保护。
- 不信任 loopback、Host、Origin、X-Forwarded-* 或自定义 Agent Header 作为身份依据。
- 生产启动配置尚未接入此 Authorizer；未完成凭据签发与配置集成前，不得暴露 Core HTTP API。

## 测试范围

覆盖有效身份与 Scope 映射、精确 Scope 匹配、缺失/未知/格式错误 Token、文件权限、符号链接、无效注册表版本、重复 Token 摘要及无效授权集合。
