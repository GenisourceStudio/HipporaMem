# Pi Session 本机只读审计工具（Stage 6.3.25）

本工具用于在用户自己的 Mac 上验证真实 Pi Session 文件的发现、增量读取和事件解析。它只调用 Pi Adapter，不启动 Core、SQLite、Checkpoint Store 或 LLM，不发送网络请求，也不输出 Session ID、文件路径或会话正文。

## 运行

在 HipporaMem 仓库根目录执行：

```bash
go run ./cmd/hippora-pi-audit
```

默认读取 `~/.pi/agent/sessions`。也可以显式指定目录：

```bash
go run ./cmd/hippora-pi-audit --session-dir "$HOME/.pi/agent/sessions" --batch-size 128
```

## 验收内容

- 递归发现 JSONL Session 文件并解析 Session Header。
- 按字节 Cursor 分批读取完整 JSONL 行，验证跨批次增量读取。
- 调用 Pi Adapter Normalizer 解析受支持的消息事件。
- 输出 Session、RawRecord、Normalized Event 和 Event Type 的聚合数量。
- 错误详情不打印，避免泄露本机路径或会话数据。

工具不会创建数据库或 Checkpoint，不修改源文件，不输出原始消息、Session ID、Workspace Path 或绝对路径。运行期间请勿让其他进程同时重写 Session 文件。

## 结果边界

审计通过仅代表真实本机 Pi 文件发现、读取和解析通过；不代表 LLM 抽取、Domain Policy、Core 写入或 Retrieval 已完成真实数据联调。后续完整链路验收需要单独配置本地 LLM 和明确的 Policy 路由。合成 Fixture CI 仍然保留，真实会话内容不得上传 GitHub。
