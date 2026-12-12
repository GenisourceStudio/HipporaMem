# Stage 6.3.33 — 本机 Pi Workspace Bootstrap 与 Ollama 向量初始化

## 目标

为单机开发者提供一条明确、可审计的本地 Pi Session → Domain Policy → LLM Extraction → Core Memory → Ollama Vector 路径，解决新版 Core 数据库尚未初始化、而 Stage 6.3.32 ANN 评测需要现有 Core Memory 与持久化向量的问题。

本阶段新增 `cmd/hippora-bootstrap`。默认动作是只读 `audit`；只有显式使用 `-action sync` 才会调用 LLM 并写入 Core。CLI 不读取旧版 Runtime 数据库，不做旧数据迁移，也不替换旧版 `cmd/hippora`。

## 三种动作

### 1. audit（默认，只读）

```bash
go run ./cmd/hippora-bootstrap \
  -action audit \
  -workspace "$(pwd -P)" \
  -pi-session-dir "$HOME/.pi/agent/sessions"
```

- 必须显式指定一个或多个绝对 Workspace 路径；只发现 Pi Session Header 中 `cwd` 与 allowlist 精确匹配的 Session。
- 只执行 Discovery / Read / Normalize；不打开 Core SQLite、不创建 Checkpoint、不调用 LLM / Ollama、不发起网络请求、不修改 Pi JSONL。
- 只输出聚合 Session / Record / Event 类型计数，不输出 Session ID、源文件路径或消息正文。
- Workspace 匹配使用清理后的绝对路径，不做模糊前缀匹配。若没有发现 Session，检查参数是否与 Pi Session Header 的实际 `cwd` 一致。

### 2. sync（显式写入）

```bash
export HIPPORA_GATEWAY_TOKEN="由本机安全注入的 FlowRig / LLM Gateway Token"

go run ./cmd/hippora-bootstrap \
  -action sync \
  -workspace "$(pwd -P)" \
  -project-id hipporamem \
  -db "$HOME/.hippora/core.db" \
  -pi-session-dir "$HOME/.pi/agent/sessions" \
  -llm-base-url http://127.0.0.1:3425 \
  -llm-model auto/hy4flash-free \
  -embedding-base-url http://127.0.0.1:11434 \
  -embedding-model nomic-embed-text
```

- Sync 在打开数据库前先执行同样的只读 Workspace Audit；没有匹配 Session 或 Token 环境变量为空时，不创建数据库。
- Core SQLite、Checkpoint Store、Consolidation Plan Store 和 SQLite Vector Index 共用指定的 Core DB 文件，但各自拥有独立表 / Migration 命名空间。
- 仅注册 Project Development Policy，并为每个显式 Workspace 创建精确路由；所有选中 Workspace 映射到命令指定的同一 Project Scope。不会默认扫描其他 Workspace，也不会启用 Companion fallback。
- Sync 按 Pi Adapter 批次大小反复运行，直到所有选中 Session 没有剩余 Record；达到 `-max-rounds` 上限时停止并提示可从 Checkpoint 安全续跑。
- Agent 原始 JSONL / RawRecord / SessionEvent 正文不写入 Core；LLM 抽取请求会把选中 Workspace 中符合 Policy 的事件内容发送到配置的 LLM Gateway。执行前应确认 Workspace 与 Gateway。
- Memory 写入完成后执行 `RebuildVectorIndex`，持久化使用指定 Ollama Model Manifest ID 的向量。Ollama 必须已启动，模型必须可用。
- 默认 DB 路径为 `~/.hippora/core.db`，与旧版 `~/.hippora/hippora.db` 分离；不要将 `data/hippora.db` 作为 Core DB。

Sync 支持显式参数：
- `-batch-size`：每个 Session 每轮读取的最大 Record 数，默认 128。
- `-max-rounds`：最大追赶轮数，默认 100。
- `-llm-token-env`：Token 环境变量名称，默认 `HIPPORA_GATEWAY_TOKEN`。Token 值不接受命令行参数。
- `-llm-timeout` / `-embedding-timeout`：默认各 60s。

### 3. status（只读）

```bash
go run ./cmd/hippora-bootstrap \
  -action status \
  -db "$HOME/.hippora/core.db"
```

只读检查 Core Schema 版本、Memory 总数 / 可检索数量、按 Scope 统计，以及各 Ollama Model ID 的当前持久化向量数量。不创建数据库、不运行 Migration、不读取 Memory 正文。

## 本机操作顺序

1. 在目标项目仓库目录运行 `audit`，确认发现的 Session / Record 数符合预期。
2. 确认 Ollama 已启动并能提供指定 Embedding 模型；确认 FlowRig / LLM Gateway 与 Token 环境变量可用。
3. 显式运行 `sync`。首次运行会创建独立的 `~/.hippora/core.db`；中断后重新执行会从 per-record Checkpoint 继续。
4. 运行 `status`，确认 Project Scope 下有 Memory，并且对应 Ollama Model ID 下存在当前向量。
5. 基于这些真实 Memory ID 构建 human-curated Retrieval JSONL，再运行 Stage 6.3.32 的 `cmd/eval-vector-ann`。

如果 `status` 显示向量数为 0，不应直接运行 ANN 评测；先检查 Ollama 可用性、模型 Manifest ID、Memory 状态及 Sync / Vector rebuild 输出。

## 实现与验证边界

- Pi Adapter 新增可选 exact Workspace allowlist；不配置 allowlist 时既有行为不变。
- Bootstrap Config 将 Workspace allowlist、Pi batch size 和单条记录大小上限传递给 Pi Adapter。
- CLI 测试覆盖 Workspace 隔离、只读 Audit 不泄露正文 / Session ID、缺少 Token 时不会创建数据库。
- CI 不调用真实 FlowRig / LLM Gateway 或 Ollama；真实抽取质量、目标 Mac 的 Embedding 延迟和 ANN 指标仍需用户本机实测。
- 本阶段不修改 `data/hippora.db`，不复制旧版 Memory，不自动启动或关闭旧版 Runtime。
