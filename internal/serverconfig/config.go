package serverconfig

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
)

const (
	// ServerAddrEnv configures the standalone HTTP listen address.
	ServerAddrEnv = "FLANKER_SERVER_ADDR"
	// APITokenEnv provides the standalone server bearer token.
	APITokenEnv = "FLANKER_API_TOKEN"
	// APIScopesEnv limits the token's server-owned workspace scopes.
	APIScopesEnv = "FLANKER_API_SCOPES"
	// AllowedOriginsEnv lists exact browser origins allowed by CORS.
	AllowedOriginsEnv = "FLANKER_ALLOWED_ORIGINS"
	// DefaultServerAddr binds the standalone API to the local loopback interface.
	DefaultServerAddr = "127.0.0.1:8720"
)

// Config contains standalone HTTP server settings.
type Config struct {
	Addr           string
	Token          string
	Scopes         []capability.Scope
	AllowedOrigins []string
}

// Load resolves standalone server configuration from environment lookups.
func Load(lookup func(string) (string, bool)) (Config, error) {
	if lookup == nil {
		return Config{}, errors.New("environment lookup is required")
	}
	addr, err := resolveAddr(lookup)
	if err != nil {
		return Config{}, err
	}
	token, err := resolveToken(lookup)
	if err != nil {
		return Config{}, err
	}
	scopes, err := resolveScopes(lookup)
	if err != nil {
		return Config{}, err
	}
	origins, err := resolveOrigins(lookup)
	if err != nil {
		return Config{}, err
	}
	return Config{Addr: addr, Token: token, Scopes: scopes, AllowedOrigins: origins}, nil
}

func resolveAddr(lookup func(string) (string, bool)) (string, error) {
	raw, ok := lookup(ServerAddrEnv)
	if !ok {
		return DefaultServerAddr, nil
	}
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", fmt.Errorf("%s must not be empty", ServerAddrEnv)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("%s must use host:port syntax", ServerAddrEnv)
	}
	parsedPort, err := strconv.Atoi(port)
	if err != nil || parsedPort < 1 || parsedPort > 65535 {
		return "", fmt.Errorf("%s port must be between 1 and 65535", ServerAddrEnv)
	}
	if host == "" {
		return "", fmt.Errorf("%s must include a host", ServerAddrEnv)
	}
	return net.JoinHostPort(host, strconv.Itoa(parsedPort)), nil
}

func resolveToken(lookup func(string) (string, bool)) (string, error) {
	token, ok := lookup(APITokenEnv)
	if !ok || token == "" {
		return "", fmt.Errorf("%s is required", APITokenEnv)
	}
	if len(token) > 512 {
		return "", fmt.Errorf("%s must be at most 512 characters", APITokenEnv)
	}
	for _, r := range token {
		if r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("%s must contain printable non-whitespace ASCII only", APITokenEnv)
		}
	}
	return token, nil
}

func resolveScopes(lookup func(string) (string, bool)) ([]capability.Scope, error) {
	raw, ok := lookup(APIScopesEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return capability.AllScopes(), nil
	}
	scopes, err := auth.ParseScopes(raw)
	if err != nil {
		return nil, fmt.Errorf("%s contains an unsupported scope", APIScopesEnv)
	}
	return scopes, nil
}

func resolveOrigins(lookup func(string) (string, bool)) ([]string, error) {
	raw, ok := lookup(AllowedOriginsEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	seen := make(map[string]struct{})
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		origin, err := normalizeOrigin(part)
		if err != nil {
			return nil, fmt.Errorf("%s contains an invalid origin", AllowedOriginsEnv)
		}
		if _, exists := seen[origin]; exists {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	return origins, nil
}

func normalizeOrigin(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "*") {
		return "", errors.New("origin is empty or contains a wildcard")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.Host == "" {
		return "", errors.New("origin must include a scheme, host, and optional port")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("origin scheme must be http or https")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("origin must not include a path")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("origin must not include a query or fragment")
	}
	parsed.Path = ""
	return parsed.Scheme + "://" + strings.ToLower(parsed.Host), nil
}
