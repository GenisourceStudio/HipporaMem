# Core MCP Capability Boundary — Stage 6.3.6

## 能力声明

Core MCP 当前只实现 MCP Tools 能力，因此 initialize 响应只声明 `tools`。当前不声明 Resources、Prompts、Logging、Completions 或其他可选能力；避免客户端误以为这些接口已可用。

## 未支持的方法

`resources/list`、`resources/read`、`prompts/list` 等未实现方法统一返回 JSON-RPC `-32601`（method not found）。不通过空列表伪装成已支持能力，也不提供未经授权的隐式资源访问路径。

## 测试边界

新增协议级测试验证：
- initialize 只公布 tools capability；
- resources/list、resources/read、prompts/list 返回 method-not-found；
- 既有 tools/list 与 tools/call 路径不变。

## 后续演进

Resources / Prompts 应在明确资源 URI、读取授权、数据脱敏和生命周期语义后独立设计；在此之前保持未声明、未实现。测试使用 fake Core API，不代表真实 MCP Client 联调完成。PR #29 保持开放，不自动合并。
