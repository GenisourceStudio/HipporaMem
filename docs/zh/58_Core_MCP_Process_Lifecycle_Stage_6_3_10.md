# Core MCP Process Lifecycle Contract — Stage 6.3.10

## 进程入口

- 将入口流程收敛到可测试的 `run(args, stdin, stdout, stderr)`；只有 `main` 负责以非零状态退出。
- 参数解析、配置校验、凭据加载和运行时启动按顺序执行；缺少 Agent token 时不得打开 Core 数据库。
- MCP 协议输出只写入 stdout；启动日志写入 stderr。

## 正常关闭与错误关闭

- stdin 在消息边界正常 EOF 时，Serve 正常返回，入口随后关闭 Core runtime。
- 截断的 stdio 消息属于传输错误，入口返回错误；无论 Serve 成功或失败，都必须释放 Core runtime。
- runtime.Close 的错误不能被静默丢弃；若 Serve 已失败，则同时保留两类错误。

## 自动化验证

命令入口测试使用临时配置、临时 SQLite 数据库和临时凭据注册表，覆盖正常 EOF、截断输入后的资源清理，以及缺少 token 时拒绝启动。测试验证进程运行函数的返回契约，不声称执行了外部 Agent 或 MCP Inspector 互操作测试。
