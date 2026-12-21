#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

REGISTRY_DIR="$TMP_DIR/private"
PI_AGENT_DIR="$TMP_DIR/pi-agent"
PI_INSTALL="$TMP_DIR/pi-install"
mkdir -m 700 "$REGISTRY_DIR" "$PI_AGENT_DIR" "$PI_INSTALL"
REGISTRY="$REGISTRY_DIR/agents.json"
CONFIG="$TMP_DIR/config.yaml"
SERVER="$TMP_DIR/hippora-core-mcp"

TOKEN="$(cd "$ROOT" && go run ./cmd/hippora/credentials create \
  --registry "$REGISTRY" \
  --subject "pi-sdk-ci-agent" \
  --read-scope personal \
  --write-scope personal)"
SURVIVOR_TOKEN="$(cd "$ROOT" && go run ./cmd/hippora/credentials create \
  --registry "$REGISTRY" \
  --subject "pi-sdk-ci-survivor" \
  --read-scope personal \
  --write-scope personal)"

cat > "$CONFIG" <<EOF
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "$TMP_DIR/core.db"
  credential_registry: "$REGISTRY"
EOF
chmod 600 "$CONFIG"
(cd "$ROOT" && go build -o "$SERVER" ./cmd/hippora/core-mcp)

# Install a pinned, published Pi CLI/SDK into an isolated temporary directory.
npm install --prefix "$PI_INSTALL" --no-audit --no-fund \
  "@earendil-works/pi-coding-agent@1.9.0"
PI_BIN="$PI_INSTALL/node_modules/.bin/pi"
test -x "$PI_BIN"

jq -n --arg command "$SERVER" --arg config "$CONFIG" '
  {
    mcpServers: {
      "hippora-core": {
        command: $command,
        args: ["--config", $config],
        env: { HIPPORA_AGENT_TOKEN: "${HIPPORA_AGENT_TOKEN}" },
        exposure: "direct",
        timeout: 30
      }
    }
  }
' > "$PI_AGENT_DIR/mcp.json"
chmod 600 "$PI_AGENT_DIR/mcp.json"

export PI_CODING_AGENT_DIR="$PI_AGENT_DIR"
export PI_OFFLINE=1
export NO_COLOR=1

# Exercise Pi's own config loader, stdio transport, Initialize, and tools/list.
HIPPORA_AGENT_TOKEN="$TOKEN" "$PI_BIN" mcp list --json > "$TMP_DIR/pi-mcp-list.json"
jq -e '
  .errors == [] and
  (.servers | length) == 1 and
  .servers[0].name == "hippora-core" and
  .servers[0].state == "connected" and
  (.servers[0].tools | sort) == ([
    "hippora_core_recall",
    "hippora_core_ingest_event",
    "hippora_core_create_memory",
    "hippora_core_get_memory",
    "hippora_core_update_memory",
    "hippora_core_archive_memory",
    "hippora_core_restore_memory",
    "hippora_core_delete_memory"
  ] | sort)
' "$TMP_DIR/pi-mcp-list.json" >/dev/null || {
  echo "Pi CLI MCP discovery did not match the expected Core server/tool contract:" >&2
  jq . "$TMP_DIR/pi-mcp-list.json" >&2
  exit 1
}

cat > "$PI_INSTALL/pi-mcp-sdk-test.mjs" <<'EOF'
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { StdioTransport } from "@earendil-works/pi-mcp";
import {
  createAgentSession,
  createMcpExtension,
  DefaultResourceLoader,
  getAgentDir,
  SessionManager,
  SettingsManager,
} from "@earendil-works/pi-coding-agent";

const cwd = process.cwd();
const mode = process.argv[2] ?? "crud";
const serverToolNames = [
  "hippora_core_recall",
  "hippora_core_ingest_event",
  "hippora_core_create_memory",
  "hippora_core_get_memory",
  "hippora_core_update_memory",
  "hippora_core_archive_memory",
  "hippora_core_restore_memory",
  "hippora_core_delete_memory",
];
const expectedPiNames = serverToolNames.map((name) => `mcp__hippora_core__${name}`);

function findValue(value, key) {
  if (Array.isArray(value)) {
    for (const item of value) {
      const found = findValue(item, key);
      if (found !== undefined) return found;
    }
    return undefined;
  }
  if (value && typeof value === "object") {
    for (const [candidate, nested] of Object.entries(value)) {
      if (candidate.toLowerCase() === key.toLowerCase() && nested !== null && nested !== undefined) {
        return nested;
      }
      const found = findValue(nested, key);
      if (found !== undefined) return found;
    }
  }
  return undefined;
}

function resultText(result) {
  const blocks = result?.structuredContent?.content ?? result?.content ?? [];
  return blocks.filter((block) => block?.type === "text").map((block) => block.text).join("\n");
}

async function openPiSession() {
  const transports = [];
  const resourceLoader = new DefaultResourceLoader({
    cwd,
    agentDir: getAgentDir(),
    extensionFactories: [
      createMcpExtension({
        // Capture the actual Pi stdio transports so this standalone SDK test can
        // close their child processes explicitly; AgentSession.dispose() alone
        // does not emit the host-driven session_shutdown event.
        createTransport: (entry, sessionCwd) => {
          const config = entry.config;
          const env = Object.fromEntries(
            Object.entries(config.env ?? {}).map(([name, value]) => [
              name,
              value.replace(/\$\{([^}]+)\}/g, (_match, variable) => process.env[variable] ?? ""),
            ]),
          );
          const transport = new StdioTransport({
            command: config.command,
            args: config.args,
            cwd: resolve(sessionCwd, config.cwd ?? "."),
            env,
            stderr: "pipe",
          });
          transports.push(transport);
          return transport;
        },
      }),
    ],
  });
  await resourceLoader.reload();

  const { session } = await createAgentSession({
    cwd,
    resourceLoader,
    settingsManager: SettingsManager.create(cwd),
    sessionManager: SessionManager.inMemory(),
  });

  try {
    await session.bindExtensions({});
    const deadline = Date.now() + 20_000;
    let available = [];
    while (Date.now() < deadline) {
      available = session.getAllTools().map((tool) => tool.name);
      if (expectedPiNames.every((name) => available.includes(name))) break;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    assert.deepEqual(
      expectedPiNames.filter((name) => !available.includes(name)),
      [],
      `Pi SDK did not register all seven Core MCP tools; registered: ${available.join(", ")}`,
    );
    assert.deepEqual(
      expectedPiNames.filter((name) => !session.getCallableToolNames().includes(name)),
      [],
      "Core MCP direct-exposure tools are not callable in the Pi SDK session",
    );
    return {
      session,
      async close() {
        try {
          await Promise.all(transports.map((transport) => transport.close()));
        } finally {
          session.dispose();
        }
      },
    };
  } catch (error) {
    try {
      await Promise.all(transports.map((transport) => transport.close()));
    } finally {
      session.dispose();
    }
    throw error;
  }
}

async function invoke(session, toolName, args, expectError = false) {
  const piName = `mcp__hippora_core__${toolName}`;
  const definition = session.getToolDefinition(piName);
  assert.ok(definition, `Pi SDK tool definition missing: ${piName}`);
  assert.equal(typeof definition.execute, "function", `Pi SDK tool is not executable: ${piName}`);

  // Invoke the actual Pi MCP extension ToolDefinition; it uses Pi's StdioTransport,
  // McpClient, schema adapter, and Core MCP child process, not a fake client.
  const result = await definition.execute(
    `stage-6.3.19-${toolName}-${Date.now()}`,
    args,
    new AbortController().signal,
    undefined,
    undefined,
  );
  const isError = Boolean(result?.isError || result?.structuredContent?.isError);
  const text = resultText(result);
  assert.equal(isError, expectError, `${toolName} error state mismatch; output: ${text}`);

  if (expectError) {
    assert.match(text, /authentication failed|forbidden|scope|not found|write/i);
    return text;
  }
  assert.ok(text.length > 0, `${toolName} returned no text content`);
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

async function verifyCrud(session) {
  const original = "Pi SDK MCP end-to-end memory before update";
  const updated = "Pi SDK MCP end-to-end memory after update";

  const created = await invoke(session, "hippora_core_create_memory", {
    type: "fact",
    content: original,
    scope: { type: "personal" },
    importance: 0.7,
    confidence: 1,
    idempotency_key: "pi-sdk-ci-create-1",
  });
  const memoryId = findValue(created, "ID") ?? findValue(created, "memory_id");
  assert.ok(typeof memoryId === "string" && memoryId.length > 0, "Pi create did not return a memory ID");

  const fetched = await invoke(session, "hippora_core_get_memory", { memory_id: memoryId });
  assert.ok(JSON.stringify(fetched).includes(original), "Pi get did not return the created memory");

  const recalled = await invoke(session, "hippora_core_recall", { query: original, top_k: 5 });
  assert.ok(JSON.stringify(recalled).includes(original), "Pi recall did not find the created memory");

  await invoke(session, "hippora_core_create_memory", {
    type: "fact",
    content: "This write must be rejected by the personal-only credential",
    scope: { type: "project", id: "pi-sdk-forbidden-project" },
    importance: 0.5,
    confidence: 1,
    idempotency_key: "pi-sdk-ci-forbidden-create",
  }, true);

  await invoke(session, "hippora_core_update_memory", {
    memory_id: memoryId,
    content: updated,
    idempotency_key: "pi-sdk-ci-update-1",
  });
  const updatedMemory = await invoke(session, "hippora_core_get_memory", { memory_id: memoryId });
  assert.ok(JSON.stringify(updatedMemory).includes(updated), "Pi update was not persisted");

  await invoke(session, "hippora_core_archive_memory", {
    memory_id: memoryId,
    idempotency_key: "pi-sdk-ci-archive-1",
  });
  await invoke(session, "hippora_core_restore_memory", {
    memory_id: memoryId,
    idempotency_key: "pi-sdk-ci-restore-1",
  });
  await invoke(session, "hippora_core_delete_memory", {
    memory_id: memoryId,
    idempotency_key: "pi-sdk-ci-delete-1",
  });
  await invoke(session, "hippora_core_get_memory", { memory_id: memoryId }, true);
}

const piSession = await openPiSession();
try {
  const session = piSession.session;
  if (mode === "crud") {
    await verifyCrud(session);
    console.log("Pi SDK Core MCP CRUD, recall, and Scope authorization passed.");
  } else if (mode === "reject") {
    await invoke(session, "hippora_core_recall", { query: "credential lifecycle" }, true);
    console.log("Pi SDK rejected the rotated/revoked credential.");
  } else if (mode === "accept") {
    await invoke(session, "hippora_core_recall", { query: "credential lifecycle", top_k: 1 });
    console.log("Pi SDK accepted the active credential.");
  } else {
    throw new Error(`Unknown test mode: ${mode}`);
  }
} finally {
  await piSession.close();
}
EOF

cd "$ROOT"
HIPPORA_AGENT_TOKEN="$TOKEN" node "$PI_INSTALL/pi-mcp-sdk-test.mjs" crud

# Rotation and revocation are checked through fresh Pi Sessions. FileAuthorizer
# snapshots the registry at process start, so every mode opens a new server process.
ROTATED_TOKEN="$(go run ./cmd/hippora/credentials rotate \
  --registry "$REGISTRY" \
  --subject "pi-sdk-ci-agent")"

HIPPORA_AGENT_TOKEN="$TOKEN" node "$PI_INSTALL/pi-mcp-sdk-test.mjs" reject
HIPPORA_AGENT_TOKEN="$ROTATED_TOKEN" node "$PI_INSTALL/pi-mcp-sdk-test.mjs" accept

go run ./cmd/hippora/credentials revoke \
  --registry "$REGISTRY" \
  --subject "pi-sdk-ci-agent"

HIPPORA_AGENT_TOKEN="$ROTATED_TOKEN" node "$PI_INSTALL/pi-mcp-sdk-test.mjs" reject
HIPPORA_AGENT_TOKEN="$SURVIVOR_TOKEN" node "$PI_INSTALL/pi-mcp-sdk-test.mjs" accept

echo "Pi CLI and SDK integration passed: discovery, seven tools, Scope denial, credential rotation/revocation."
