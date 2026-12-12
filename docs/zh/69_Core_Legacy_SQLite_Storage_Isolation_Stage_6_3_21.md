# Core / Legacy SQLite 存储隔离启动保护 — Stage 6.3.21

## 背景

Stage 6.3.20 已规定旧 Runtime 与新 Core Runtime 必须使用不同的 SQLite 文件。但此前这只是迁移文档约束，Runtime 启动时没有检查 `storage.db_path` 与 `core_server.db_path` 是否指向同一文件。

如果两者误配置为同一个旧数据库，Core SQLite Adapter 可能尝试初始化新 Core Schema。虽然 Adapter 会拒绝识别到的 Prototype Schema，但配置层仍应在打开数据库之前 fail closed。

## 实现

新增 `config.ValidateCoreDatabaseIsolation(legacyDBPath, coreDBPath)`，并在 `hippora-core-mcp` 和 `hippora-core` 打开 Credential Registry / Core Storage 之前调用。

校验覆盖：

- 相同路径及 `.` / `..` 规范化别名。
- 相对路径与绝对路径指向同一文件。
- 符号链接目录或文件别名，包括目标数据库尚未创建的情况。
- 已存在文件的硬链接（基于 `os.SameFile`）。
- SQLite `file:` URI 与普通文件路径别名；支持 URI 路径百分号解码。
- `:memory:` 与 `mode=memory` 数据库不属于持久化共享文件，不触发误报。

检查不创建、打开或修改任何 SQLite 文件。路径解析遇到非 NotExist 错误时会 fail closed。

## 启动顺序

Core MCP / HTTP 的启动顺序现在包括：

1. 加载配置并校验 Core Runtime 显式启用及必需字段。
2. 规范化旧 `storage.db_path` 与新 `core_server.db_path`，拒绝同一文件别名。
3. MCP 再检查 `HIPPORA_AGENT_TOKEN`；HTTP / MCP 加载并校验 Credential Registry。
4. 只有上述校验成功后才打开 Core SQLite。
5. 启动对应 HTTP 或 MCP Transport。

当检测到路径冲突时，MCP stdout 保持为空；不会创建 Core 数据库文件，也不会对旧数据库运行 Core Migration。

## 测试

- Config 单元测试覆盖相同路径、规范化路径、SQLite URI、符号链接、硬链接、独立文件和内存数据库。
- Core MCP Runtime 集成测试验证存储冲突在打开 Core SQLite 之前被拒绝。
- 两个 Core Runtime 入口（HTTP / MCP）都调用同一隔离校验函数。
- 完整 Go CI（含 race detector / vet）及 Core MCP Interoperability 仍是提交 SHA 级别的最终验收标准。

## 边界

这是一项启动前的路径身份校验，不是对运行期间外部替换文件 / 符号链接的文件系统锁。数据库文件与其父目录应由本地用户保护，避免 Runtime 启动后被其他进程替换路径目标。旧数据不迁移、不删除。
