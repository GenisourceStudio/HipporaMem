# Core MCP 凭据运行时刷新与撤销语义 — Stage 6.3.23

## 目标

让长驻 Core MCP 进程在 Credential Registry 发生变化时自动刷新授权快照，使轮换与撤销不再依赖重启旧进程才能失效，同时保持 Agent Token 的进程级注入边界。

## 运行时模型

Core MCP 有两个独立状态：

1. **进程 Token**：`HIPPORA_AGENT_TOKEN` 在进程启动时读取，并固定为该 MCP 进程代表的 Agent 身份。不会从 Registry 反向推导，也不会在运行时自动替换。
2. **授权快照**：Registry 中所有 Subject 的 Token Digest 和 Scope Grants，通过 `ReloadingFileAuthorizer` 周期性加载，并以原子指针切换不可变快照。

MCP 每次工具调用都会使用当前进程 Token 查询 Authorizer，因此授权快照刷新后，旧 Token 会被即时地按新 Registry 重新判定。

## 刷新规则

- 进程启动时先严格加载并验证一次 Registry；加载失败时 Runtime 不启动。
- Runtime 运行期间每 **1 秒**刷新一次 Registry。
- 轮换 / 撤销写入成功后，旧 Token 最迟在下一次成功或失败的刷新周期中失效（正常文件系统条件下最长约 1 秒）。
- 其他未变更 Agent 的 Token 和 Scope Grant 在新快照中继续有效。
- 如果 Registry 丢失、权限不安全、JSON 无效或超过大小限制，当前授权快照立即清空，所有认证请求 fail closed。
- Registry 恢复为有效状态后，下一次刷新自动恢复授权；不需要重启 MCP 进程。
- 重复相同刷新错误会合并日志；从错误恢复时记录一次恢复日志。

## 轮换后的客户端行为

**Registry 热刷新不等于进程 Token 热替换。**

当 Agent Token 被轮换：

1. Registry 立即写入新 Token Digest，旧 Token 将在 MCP 下一次刷新后失效。
2. 当前 MCP 进程仍持有启动时的旧 `HIPPORA_AGENT_TOKEN`，因此会被拒绝调用。
3. 宿主需要将新 Token 注入该 Agent 的进程环境，并重启该 Agent 的 MCP 子进程。
4. 新进程加载新 Token 与最新 Registry 后即可恢复服务。

因此轮换操作具有“旧 Token 快速失效、新 Token 需要重启接入”的明确语义。

撤销某个 Subject 时，该 Subject 运行中的 MCP 进程在下一轮刷新后失去访问能力；其他 Subject 的独立进程不受影响。仍在途的单次工具调用不会被中断；撤销生效边界是下一次授权检查。

## 实现与测试

- 新增 `ReloadingFileAuthorizer`，用 `atomic.Pointer` 原子替换不可变授权快照。
- `Refresh()` 读取失败会清空旧快照，避免错误时继续使用过期权限。
- `Run(ctx, interval, onState)` 管理周期刷新，受 MCP Runtime Context 控制；退出时自动停止。
- 测试覆盖 Token 轮换、撤销、其他 Agent 保持有效、刷新失败 fail closed、Registry 恢复、后台周期刷新、错误日志合并和 Context 取消。
- Stage 6.3.19 的真实 Pi CLI / SDK 集成与 Stage 6.3.16 凭据生命周期子进程测试继续作为回归门槛。

## 明确不支持的行为

- 不热替换当前进程的 `HIPPORA_AGENT_TOKEN`。
- 不中断已通过授权、正在执行的工具调用。
- 不提供跨文件系统的强一致性撤销保证；刷新间隔内仍可能有最多约 1 秒的授权延迟。
- Core HTTP Runtime 在本阶段仍使用进程启动时加载的 FileAuthorizer 快照；本阶段刷新机制只接入 Core MCP stdio Runtime。
