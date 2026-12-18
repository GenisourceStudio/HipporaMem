# Hippora

[中文文档](README.md)

Hippora is **Personal Memory Infrastructure** for local AI agents. It runs on an individual's computer and provides one shared long-term memory space for multiple local agents, while preserving project and agent-private boundaries.

> Hippora is a provisional project name. See the [product baseline](docs/en/00_Product_Baseline.md) for the current product boundary.

## Product model

- **One local user, one personal memory space, one local SQLite database.**
- Multiple AI agents connect through the HTTP API or MCP.
- Personal / Global memories are shared across connected agents by default.
- Project memories are visible within the same Project context.
- Agent-private memories are visible only to the designated agent.
- AgentID is provenance and requester context. It is not memory ownership or an authenticated identity.
- Local HTTP and MCP processes using the same database share memories, sources, events, jobs, and persistent vector embeddings.

The current open-source edition is single-machine and single-user. It does not include account management, organizations, tenants, subscription billing, or a hosted SaaS control plane.

## Feature status

**The Memory Foundation technical validation is complete. The project is now hardening the single-machine open-source edition.**

- [x] Modular Go application structure
- [x] Personal memory domain model and SQLite Storage Adapter
- [x] Personal / Project / Agent-private visibility scopes
- [x] Cross-agent sharing of personal global memories
- [x] Event ingestion, asynchronous memory formation, idempotency, retries, and background workers
- [x] FTS5 search, short-CJK fallback, vector retrieval, and hybrid retrieval
- [x] Persistent SQLite vector index shared across HTTP and MCP processes
- [x] Memory deduplication, conflict handling, versioning, and lifecycle management
- [x] Entity / Relation support and entity retrieval
- [x] HTTP API and MCP Server
- [x] Memory Inspector CLI
- [x] SQLite backup, verification, and restore
- [x] Go tests, race detection, and go vet in GitHub Actions

## Prerequisites

- Go: install a toolchain compatible with the version declared in go.mod.
- SQLite: provided through the Go SQLite driver; no separate SQLite CLI installation is required.
- LLM gateway: automatic extraction and summarization require an Anthropic Messages-compatible endpoint. The example configuration points to a local Flowrig gateway. Without an available LLM gateway, explicit memory CRUD and keyword retrieval still work, but asynchronous extraction jobs cannot complete.
- Embeddings: the default lexvec provider is built in and requires no external service. You can optionally configure local Ollama with nomic-embed-text.
- Conversation summarization is optional and disabled by default (`summary.enabled: false`). When enabled, HTTP and MCP ingestion append turns to the same SQLite summary queue; a running trigger atomically consumes ready batches and creates summary jobs.

## Quick start

From a terminal:

```bash
git clone https://github.com/GenisourceStudio/HipporaMem.git
cd HipporaMem

go version

mkdir -p ~/.hippora
cp config.example.yaml ~/.hippora/config.yaml
```

Edit ~/.hippora/config.yaml for your environment:

- gateway.base_url: Flowrig or another Anthropic Messages-compatible endpoint.
- gateway.token: access token for that gateway. You can also set HIPPORA_GATEWAY_TOKEN; the environment variable takes precedence over the YAML value.
- gateway.model: a model ID available through the gateway.
- storage.db_path: defaults to ./hippora.db, resolved relative to the configuration file. HTTP and MCP processes using this configuration file open the same database.
- embedding.provider: code default is lexvec; the example config (config.example.yaml) is preset to ollama + bge-m3 (the RET-005 hybrid model, 0.9633 Recall@10 with the cross-encoder reranker).
- core_server.vector_enabled / core_server.reranker.enabled: the example config sets them true; before enabling run cmd/core-vector-rebuild -model bge-m3 to build vectors and start python3 scripts/reranker_service.py --port 8765. Set them false to opt out.

Without a custom configuration file, Hippora stores its database at ~/.hippora/hippora.db. The data directory is created automatically. Relative database paths in a custom config are resolved against the config file's directory, not the process working directory. The default gateway URL is http://127.0.0.1:3425, but no gateway token is assumed; provide one in YAML or through HIPPORA_GATEWAY_TOKEN.

## Build

```bash
mkdir -p bin

go build -o bin/hippora ./cmd/hippora
go build -o bin/hippora-mcp ./cmd/hippora-mcp
go build -o bin/hippora-admin ./cmd/hippora-admin
go build -o bin/hippora-inspector ./cmd/hippora-inspector
```

## Run the HTTP service

```bash
./bin/hippora --config ~/.hippora/config.yaml
```

The default listener is 127.0.0.1:8787.

Multiple local agents can use the same HTTP service. Do not expose the service directly to a LAN or the public internet by changing the listener to 0.0.0.0; the current edition does not provide remote-access authentication.

Health check:

```bash
curl http://127.0.0.1:8787/health
```

## Connect an MCP agent

The MCP server uses stdio. MCP client configuration varies by Agent application. The following is a common mcpServers shape; replace the executable and config paths with absolute paths on your computer:

```json
{
  "mcpServers": {
    "hippora": {
      "command": "/absolute/path/to/HipporaMem/bin/hippora-mcp",
      "args": [
        "--config",
        "/absolute/path/to/.hippora/config.yaml"
      ]
    }
  }
}
```

Each Agent's MCP client may launch its own Hippora MCP process. When all processes use the same config file, they share the same SQLite memory, event queue, and persistent vector index. The MCP process starts a background Worker to consume memory-formation jobs.

## HTTP API examples

Submit an event (a configured LLM gateway is required for background extraction):

```bash
curl -X POST http://127.0.0.1:8787/api/v1/events \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: event-001" \
  -d '{
    "event_type": "conversation.completed",
    "scope": {"agent_id": "agent-a", "project_id": "project-1"},
    "source": {"source_type": "conversation", "source_ref": "session/001"},
    "content": {"text": "The user confirmed that Hippora uses SQLite and shares personal memories across agents."}
  }'
```

Create, read, update, and delete memories:

```bash
# Create
curl -X POST http://127.0.0.1:8787/api/v1/memories \
  -H "Content-Type: application/json" \
  -d '{"scope":{"agent_id":"agent-a","project_id":"project-1"},"content":"The project uses Go.","cognitive_type":"semantic","content_category":"project_fact"}'

# Get: provide requester context for Project / Agent-private memories
curl "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=agent-a&project_id=project-1"

# Update: the request body must include scope
curl -X PATCH http://127.0.0.1:8787/api/v1/memories/{id} \
  -H "Content-Type: application/json" \
  -d '{"scope":{"agent_id":"agent-a","project_id":"project-1"},"content":"The project uses Go 1.27."}'

# Delete: pass requester context as query parameters
curl -X DELETE "http://127.0.0.1:8787/api/v1/memories/{id}?agent_id=agent-a&project_id=project-1"
```

Search:

```bash
curl -X POST http://127.0.0.1:8787/api/v1/memories/search \
  -H "Content-Type: application/json" \
  -d '{"query":"Which language does the project use?","scope":{"agent_id":"agent-b","project_id":"project-1"}}'
```

Agent B can retrieve Agent A's Personal / Global memories and memories from the same Project context. Agent-private memories remain restricted by AgentID.

## Data management

```bash
# Create a backup (defaults to ./backups)
./bin/hippora-admin --config ~/.hippora/config.yaml backup

# Verify a backup
./bin/hippora-admin --config ~/.hippora/config.yaml verify <backup.db>

# Restore a backup (stop all Hippora HTTP / MCP processes first)
./bin/hippora-admin --config ~/.hippora/config.yaml restore <backup.db>

# Browse / inspect / edit / delete memories
./bin/hippora-inspector --config ~/.hippora/config.yaml list
./bin/hippora-inspector --config ~/.hippora/config.yaml show <memory-id>
```

The current version does not migrate data from earlier prototype database schemas. When upgrading from an incompatible prototype, back up any data you need to retain and initialize a database using the current version. Do not point the current version at an old prototype database.

## Security boundary

- The HTTP service listens on the loopback interface by default.
- There is no user-account system or remote API authentication in the current edition.
- AgentID is caller-supplied local request context, not a password or trusted identity credential; another process on the same computer can spoof it.
- Scope rules provide logical visibility boundaries for normal Agent integrations. They are not a security sandbox against malicious local processes.
- Do not commit a SQLite database containing personal memories, or its backups, to Git.

## Tests

```bash
go test ./...
go test -race ./...
go vet ./...
```

## Documentation

## Breaking Refactor

This repository is entering a Breaking Refactor. The target architecture and execution plan are documented here:

- [Breaking Refactor Architecture](docs/en/15_Breaking_Refactor_Architecture.md)
- [Breaking Refactor Execution Plan](docs/en/16_Breaking_Refactor_Execution_Plan.md)
- [Memory Consolidation Stage 5.1](docs/en/16_Memory_Consolidation_Stage_5_1.md)
- [Repository Audit & Module Disposition](docs/en/20_Repository_Audit_And_Module_Disposition.md)
- [重构总体架构（中文）](docs/zh/15_Breaking_Refactor_Architecture.md)
- [重构执行计划（中文）](docs/zh/16_Breaking_Refactor_Execution_Plan.md)
- [Memory Consolidation Stage 5.1（中文）](docs/zh/16_Memory_Consolidation_Stage_5_1.md)

This commit establishes the architecture and execution baseline; it does not claim that production code has already been refactored.

- [Product baseline](docs/en/00_Product_Baseline.md)
- [Product strategy](docs/en/01_Product_Strategy.md)
- [PRD](docs/en/02_PRD.md)
- [System architecture](docs/en/10_System_Architecture.md)
- [API design](docs/en/13_API_Design.md)
- [Security and privacy](docs/en/14_Security_And_Privacy.md)

## License

This project is licensed under the [Apache License 2.0](LICENSE) (SPDX identifier: `Apache-2.0`). Use, modification, and redistribution are subject to the terms and conditions of the license.
