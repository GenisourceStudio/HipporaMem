#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

REGISTRY_DIR="$TMP_DIR/private"
mkdir -m 700 "$REGISTRY_DIR"
REGISTRY="$REGISTRY_DIR/agents.json"
CONFIG="$TMP_DIR/config.yaml"
SERVER="$TMP_DIR/hippora-core-mcp"

TOKEN="$(cd "$ROOT" && go run ./cmd/hippora-credentials create \
  --registry "$REGISTRY" \
  --subject "mcp-inspector-ci" \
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

(cd "$ROOT" && go build -o "$SERVER" ./cmd/hippora-core-mcp)

inspector() {
  local method="$1"
  shift
  # For Inspector CLI v2, put the stdio target first. The separator then
  # ends the target command and starts Inspector-specific options.
  npx --yes @modelcontextprotocol/inspector@2.18.0 \
    --cli "$SERVER" --config "$CONFIG" -- \
    --quiet --format json --protocol-era legacy \
    --method "$method" \
    -e "HIPPORA_AGENT_TOKEN=$TOKEN" \
    "$@"
}

# Each invocation is a real MCP Inspector client process using stdio.
inspector initialize > "$TMP_DIR/initialize.json"
jq -e '.result.serverInfo.name == "hippora-core" and .result.protocolVersion == "2024-11-05"' \
  "$TMP_DIR/initialize.json" >/dev/null || { echo "Inspector initialize response:" >&2; cat "$TMP_DIR/initialize.json" >&2; exit 1; }

inspector tools/list > "$TMP_DIR/tools.json"
jq -e '[.result.tools[].name] | index("hippora_core_create_memory") != null and index("hippora_core_get_memory") != null and index("hippora_core_recall") != null' \
  "$TMP_DIR/tools.json" >/dev/null || { echo "Inspector tools/list response:" >&2; cat "$TMP_DIR/tools.json" >&2; exit 1; }

inspector tools/call \
  --tool-name hippora_core_create_memory \
  --tool-args-json '{"type":"fact","content":"MCP Inspector end-to-end integration memory","scope":{"type":"personal"},"importance":0.7,"confidence":1,"idempotency_key":"inspector-ci-create-1"}' \
  > "$TMP_DIR/create.json"

MEMORY_ID="$(jq -r '.result.content[]? | select(.type == "text") | .text' "$TMP_DIR/create.json" \
  | jq -r '.. | objects | .ID? // empty' | head -n 1)"
test -n "$MEMORY_ID" || { echo "Could not extract memory ID from create response:" >&2; cat "$TMP_DIR/create.json" >&2; exit 1; }

inspector tools/call \
  --tool-name hippora_core_get_memory \
  --tool-args-json "$(jq -cn --arg id "$MEMORY_ID" '{memory_id:$id}')" \
  > "$TMP_DIR/get.json"
jq -e --arg id "$MEMORY_ID" \
  '[.result.content[]? | select(.type == "text") | .text | fromjson | .. | objects | select(.ID? == $id)] | length > 0' \
  "$TMP_DIR/get.json" >/dev/null || { echo "Inspector get response:" >&2; cat "$TMP_DIR/get.json" >&2; exit 1; }

inspector tools/call \
  --tool-name hippora_core_recall \
  --tool-args-json '{"query":"MCP Inspector end-to-end integration memory","top_k":5}' \
  > "$TMP_DIR/recall.json"
jq -e '.result.content | length > 0 and (. | all(.[]; .type == "text"))' \
  "$TMP_DIR/recall.json" >/dev/null || { echo "Inspector recall response:" >&2; cat "$TMP_DIR/recall.json" >&2; exit 1; }

echo "Core MCP Inspector interoperability passed: initialize, tools/list, create, get, recall."
