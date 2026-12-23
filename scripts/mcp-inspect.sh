#!/bin/sh
set -eu

url="${FLANKER_MCP_URL:-http://127.0.0.1:8720/flanker/mcp}"
key="${FLANKER_API_KEY:?FLANKER_API_KEY is required}"
mode="${1:-list}"

if [ "$mode" = "list" ]; then
  shift
  exec npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
    --transport http --server-url "$url" \
    --header "X-API-Key: $key" \
    --method tools/list "$@"
fi

if [ "$mode" = "call" ]; then
  tool="${2:?usage: mcp-inspect.sh call <tool-name> [--tool-arg key=value ...]}"
  shift 2
  exec npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
    --transport http --server-url "$url" \
    --header "X-API-Key: $key" \
    --method tools/call --tool-name "$tool" "$@"
fi

echo "usage: FLANKER_API_KEY=... $0 [list | call <tool-name> [--tool-arg key=value ...]]" >&2
exit 2
