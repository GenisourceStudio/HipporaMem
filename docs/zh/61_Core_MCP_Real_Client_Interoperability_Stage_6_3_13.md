# Core MCP Real Client Interoperability — Stage 6.3.13

## 验收目标

使用独立的真实 MCP Client 进程连接 `hippora-core-mcp`，验证标准 stdio Transport、Initialize 握手、工具发现和核心记忆读写调用。此阶段采用官方 MCP Inspector CLI 作为协议客户端，不以 Go Fake Client 或手写 JSON-RPC 测试替代客户端互操作。

## 自动化端到端验收

`scripts/test-core-mcp-inspector.sh` 在临时目录中完成以下工作：

1. 创建权限受限的 Agent Credential Registry，并签发仅具备 Personal Scope 读写权限的临时凭证。
2. 写入独立临时 Core 配置并构建 `hippora-core-mcp` 可执行文件。
3. 由 MCP Inspector CLI 启动服务子进程，通过真实 stdio Transport 完成 Initialize，校验服务端名称和协商协议版本。
4. 通过 `tools/list` 验证 Create / Get / Recall 工具发现。
5. 通过独立客户端连接依次调用 Create Memory、Get Memory、Recall，校验创建结果可被读取。
6. 每次调用均由 Inspector 新建连接并关闭服务子进程；测试数据和凭证只存在于临时目录。

CI 固定使用 `@modelcontextprotocol/inspector@2.18.0`，Node.js 使用受支持的 24.22.1 版本。该验收不依赖真实 LLM API Key。

## Pi 手动接入验证

Pi 内置 MCP 支持可通过 stdio 启动该服务。示例配置（将二进制路径替换为本机实际路径）：

```json
{
  "mcpServers": {
    "hippora-core": {
      "command": "/absolute/path/to/hippora-core-mcp",
      "args": ["--config", "/absolute/path/to/config.yaml"],
      "env": {
        "HIPPORA_AGENT_TOKEN": "${HIPPORA_AGENT_TOKEN}"
      }
    }
  }
}
```

将 `HIPPORA_AGENT_TOKEN` 设置为 Credential Registry 中签发的 Agent Token，启动 Pi 后执行 `/mcp` 检查连接和工具发现。此步骤属于本机手动验收；CI 的可重复互操作门禁由 MCP Inspector 完成。

## 验收边界

本阶段证明独立 MCP Client 与 Core MCP 的协议互操作、工具发现及记忆读写链路，不代表已使用真实 LLM 完成自主 Agent 推理，也不代表已在用户本机的 Pi 环境执行手动验收。资源/提示词能力仍不在 Core MCP 当前支持范围内。
