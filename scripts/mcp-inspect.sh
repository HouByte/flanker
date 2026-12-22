#!/bin/sh
set -eu

url="${FLANKER_MCP_URL:-http://127.0.0.1:8720/flanker/mcp}"
token="${FLANKER_API_TOKEN:?FLANKER_API_TOKEN is required}"
mode="${1:-list}"

if [ "$mode" = "list" ]; then
  shift
  exec npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
    --transport http --server-url "$url" \
    --header "Authorization: Bearer $token" \
    --method tools/list "$@"
fi

if [ "$mode" = "call" ]; then
  tool="${2:?usage: mcp-inspect.sh call <tool-name> [--tool-arg key=value ...]}"
  shift 2
  exec npx --yes @modelcontextprotocol/inspector@2.20.0 --cli \
    --transport http --server-url "$url" \
    --header "Authorization: Bearer $token" \
    --method tools/call --tool-name "$tool" "$@"
fi

echo "usage: FLANKER_API_TOKEN=... $0 [list | call <tool-name> [--tool-arg key=value ...]]" >&2
exit 2
