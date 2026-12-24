package mcpserver

import (
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
)

const (
	mcpClientActorPrefix = "mcp_client:"
	maxMCPClientLabelLen = 32
)

func mcpActorID(grant auth.Grant, clientInfo *mcp.Implementation) string {
	return buildMCPActorID(grant.Fingerprint(), mcpClientLabel(clientInfo))
}

func buildMCPActorID(fingerprint, label string) string {
	if label == "" {
		return mcpClientActorPrefix + fingerprint
	}
	return mcpClientActorPrefix + label + ":" + fingerprint
}

func mcpClientLabel(info *mcp.Implementation) string {
	if info == nil {
		return ""
	}
	identity := strings.ToLower(strings.TrimSpace(info.Name + " " + info.Title))
	switch {
	case strings.Contains(identity, "claude") && strings.Contains(identity, "code"):
		return "Claude Code"
	case strings.Contains(identity, "claude"):
		return "Claude"
	case strings.Contains(identity, "codex"):
		return "Codex"
	case strings.Contains(identity, "cursor"):
		return "Cursor"
	case strings.Contains(identity, "windsurf"):
		return "Windsurf"
	}
	label := strings.TrimSpace(info.Title)
	if label == "" {
		label = strings.TrimSpace(info.Name)
	}
	return sanitizeMCPClientLabel(label)
}

func sanitizeMCPClientLabel(raw string) string {
	var builder strings.Builder
	previousSpace := false
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) {
			r = ' '
		}
		if unicode.IsSpace(r) {
			if builder.Len() == 0 || previousSpace {
				continue
			}
			previousSpace = true
			r = ' '
		} else {
			previousSpace = false
		}
		if count >= maxMCPClientLabelLen {
			break
		}
		builder.WriteRune(r)
		count++
	}
	return strings.TrimSpace(builder.String())
}
