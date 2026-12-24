# Core / Legacy SQLite Storage Isolation Guard — Stage 6.3.21

## Context

Stage 6.3.20 requires the legacy runtime and the new Core runtime to use different SQLite files. Previously, this was only a migration-document constraint: runtime startup did not check whether `storage.db_path` and `core_server.db_path` resolved to the same file.

If both were accidentally configured to the same legacy database, the Core SQLite adapter could attempt to initialize the new Core schema. Although the adapter rejects recognized prototype schemas, the configuration layer should fail closed before opening any database.

## Implementation

A shared `config.ValidateCoreDatabaseIsolation(legacyDBPath, coreDBPath)` helper is now called by `hippora-core-mcp` and `hippora-core` before opening the Credential Registry / Core Storage.

The check covers:

- Identical paths and lexical aliases containing `.` / `..`.
- Relative and absolute paths resolving to the same file.
- Symlinked directory or file aliases, including paths whose database file has not yet been created.
- Hard links to an existing file, using `os.SameFile`.
- SQLite `file:` URI aliases of ordinary filesystem paths, including percent-decoded URI paths.
- `:memory:` and `mode=memory` databases, which are not persistent shared files and therefore do not trigger a false positive.

The check does not create, open, or modify any SQLite file. Path-resolution errors other than NotExist fail closed.

## Startup Order

Core MCP / HTTP startup now follows this sequence:

1. Load configuration and validate explicit Core Runtime enablement and required fields.
2. Canonicalize legacy `storage.db_path` and new `core_server.db_path`; reject aliases to the same file.
3. MCP then checks `HIPPORA_AGENT_TOKEN`; HTTP / MCP load and validate the Credential Registry.
4. Open Core SQLite only after the checks succeed.
5. Start the HTTP or MCP transport.

On a path conflict, MCP stdout remains empty, no Core database file is created, and no Core migration is run against the legacy database.

## Tests

- Config unit tests cover identical paths, normalized paths, SQLite URI aliases, symlinks, hard links, independent files, and in-memory databases.
- A Core MCP runtime integration test verifies that a storage conflict is rejected before Core SQLite is opened.
- Both Core Runtime entry points (HTTP / MCP) call the shared isolation guard.
- Complete Go CI (including race detector / vet) and Core MCP Interoperability remain the final commit-SHA acceptance gates.

## Boundary

This is a startup-time path-identity check, not a filesystem lock against external file / symlink replacement while the process is running. Local users should protect the database file and its parent directories from path-target replacement after startup. Legacy data is neither migrated nor deleted.
