# Core MCP stdio 优雅关闭与取消传播 — Stage 6.3.18

## 验收目标

让独立 Core MCP 进程在收到操作系统终止信号时能够停止 stdio 服务、解除阻塞读取并执行 Runtime 清理；不把信号关闭伪装成普通传输故障。

## 信号与 Context 生命周期

- 进程入口通过 `signal.NotifyContext` 监听 `os.Interrupt` 与 `SIGTERM`。
- 同一个 Context 贯穿 Core Runtime 打开和 MCP Serve；取消会阻止后续请求读取，并继续传递给正在执行的 Core API 调用。
- stdio 输入实现 `io.Closer` 时，Serve 为一次待处理的 stdin 读取建立独立读取结果通道，并同时等待 Context 取消；取消时 Serve 可以立即返回，不依赖底层 `Read` 是否可中断。若输入实现 `io.Closer`，Serve 还会尝试关闭输入端，以便尽可能结束读取 goroutine。
- Context 取消会优先终止 Serve 的等待；独立的 stdout 写入错误、协议错误和其他传输错误仍然返回。
- Serve 退出后仍由既有 defer 关闭 Core Runtime；信号不会绕过清理逻辑，也不会向 MCP stdout 写入诊断内容。

## 取消边界

- Core MCP 当前按顺序处理请求，不在后台并发执行多个工具调用；正在执行的调用接收同一个 Context。
- 对于无法被关闭中断的底层 Reader，正在阻塞的读取 goroutine 可能一直等待到底层 Read 返回；Core MCP 进程在 Serve 返回并完成 Runtime 清理后退出，由进程生命周期回收该 goroutine。嵌入式调用方应提供可关闭的输入 Reader。
- 本阶段验证的是进程级 Interrupt/SIGTERM 关闭，不代表实现 MCP `notifications/cancelled` 的并发请求取消语义、进程守护或自动重启。

## 自动化验收

1. 使用阻塞且可关闭的 stdin，验证取消能够关闭输入并在限定时间内结束 Serve。
2. 启动真实测试子进程，保持 stdin 管道打开并发送 SIGTERM；验证进程以成功状态退出，而不是被信号直接终止。
3. 验证无在途请求时关闭过程不向 stdout 写入额外协议数据，并且 Core 数据库在进程退出后可重新打开。
4. 保留既有 EOF、截断输入、输出写入失败和 Runtime defer 清理测试。

该测试不声称覆盖所有操作系统信号模型；SIGTERM 子进程验收在 CI 的 Unix runner 上执行。
