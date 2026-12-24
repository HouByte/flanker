package mcpserver

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPClientLabel(t *testing.T) {
	tests := []struct {
		name string
		info *mcp.Implementation
		want string
	}{
		{name: "missing", info: nil, want: ""},
		{name: "codex", info: &mcp.Implementation{Name: "codex-mcp-client", Title: "Codex"}, want: "Codex"},
		{name: "claude code", info: &mcp.Implementation{Name: "claude-code", Title: "Claude Code"}, want: "Claude Code"},
		{name: "claude", info: &mcp.Implementation{Name: "claude-ai", Version: "1.0"}, want: "Claude"},
		{name: "cursor", info: &mcp.Implementation{Name: "cursor-mcp-client"}, want: "Cursor"},
		{name: "custom title", info: &mcp.Implementation{Name: "custom-client", Title: "  My   Client\t"}, want: "My Client"},
		{name: "sanitized fallback", info: &mcp.Implementation{Name: " custom\nclient ", Version: "1.0"}, want: "custom client"},
		{
			name: "truncated",
			info: &mcp.Implementation{Name: strings.Repeat("x", 80)},
			want: strings.Repeat("x", maxMCPClientLabelLen),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := mcpClientLabel(test.info); got != test.want {
				t.Fatalf("mcpClientLabel() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestBuildMCPActorID(t *testing.T) {
	fingerprint := strings.Repeat("a", 64)
	if got := buildMCPActorID(fingerprint, "Codex"); got != "mcp_client:Codex:"+fingerprint {
		t.Fatalf("buildMCPActorID() = %q", got)
	}
	if got := buildMCPActorID(fingerprint, ""); got != "mcp_client:"+fingerprint {
		t.Fatalf("buildMCPActorID() without label = %q", got)
	}
}
