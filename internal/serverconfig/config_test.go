package serverconfig

import (
	"reflect"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/capability"
)

func lookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoadServerConfig(t *testing.T) {
	t.Parallel()
	cfg, err := Load(lookup(map[string]string{
		ServerAddrEnv:     "127.0.0.1:9000",
		APITokenEnv:       "flanker-test-token",
		APIScopesEnv:      "workspace.todo.read, workspace.todo.write",
		AllowedOriginsEnv: "https://Portal.Example.com, http://localhost:5173",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != "127.0.0.1:9000" || cfg.Token != "flanker-test-token" {
		t.Fatalf("config = %+v", cfg)
	}
	if !reflect.DeepEqual(cfg.Scopes, []capability.Scope{capability.ScopeTodoRead, capability.ScopeTodoWrite}) {
		t.Fatalf("scopes = %v", cfg.Scopes)
	}
	if !reflect.DeepEqual(cfg.AllowedOrigins, []string{"http://localhost:5173", "https://portal.example.com"}) {
		t.Fatalf("origins = %v", cfg.AllowedOrigins)
	}
}

func TestLoadDefaultsScopesAndOriginsButRequiresToken(t *testing.T) {
	t.Parallel()
	if _, err := Load(lookup(map[string]string{})); err == nil || !strings.Contains(err.Error(), APITokenEnv) {
		t.Fatalf("Load() error = %v, want missing token error", err)
	}
	cfg, err := Load(lookup(map[string]string{APITokenEnv: "flanker-test-token"}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != DefaultServerAddr || len(cfg.Scopes) != len(capability.AllScopes()) || len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("default config = %+v", cfg)
	}
}

func TestLoadRejectsUnsafeOriginsAndScopes(t *testing.T) {
	t.Parallel()
	cases := []map[string]string{
		{APITokenEnv: "token", AllowedOriginsEnv: "*"},
		{APITokenEnv: "token", AllowedOriginsEnv: "https://example.com/path"},
		{APITokenEnv: "token", AllowedOriginsEnv: "javascript:alert(1)"},
		{APITokenEnv: "token", APIScopesEnv: "workspace.unknown"},
		{APITokenEnv: "token", ServerAddrEnv: "localhost"},
		{APITokenEnv: "has space"},
	}
	for _, values := range cases {
		if _, err := Load(lookup(values)); err == nil {
			t.Errorf("Load(%v) succeeded, want error", values)
		}
	}
}
