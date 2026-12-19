# Core MCP Subprocess Boundary Contract — Stage 6.3.11

## 验证目标

Stage 6.3.10 覆盖可测试的 `run()` 生命周期。本阶段进一步通过 Go test 子进程重新执行入口，验证真实操作系统标准流和退出码边界。

## 标准流隔离

- stdout 只能包含 MCP JSON-RPC 行响应，不得混入启动日志或错误诊断。
- stderr 承载启动日志与启动失败诊断。
- initialize 请求与 initialized 通知后发送 ping，子进程应输出两条合法 JSON-RPC 响应；通知本身不产生响应。
- 子进程测试入口在真实 `main()` 返回后直接以零状态退出，避免 Go testing 框架额外向 stdout 写入 `PASS`，污染 MCP 协议流。

## 退出码

- 正常 EOF 时子进程以零状态退出。
- 缺少 Agent token 时子进程以非零状态退出，并在 stderr 输出诊断；stdout 保持为空。

## 范围限制

测试通过当前 Go 测试二进制启动子进程并调用真实 `main()`，覆盖标准流与进程退出契约；不等同于独立发布二进制安装测试，也不声称完成真实 Agent / MCP Inspector 联调。
