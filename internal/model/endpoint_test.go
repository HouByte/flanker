package model

import (
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/model/catalog"
)

func TestNormalizeBaseURLByUpstreamFormat(t *testing.T) {
	tests := []struct {
		name        string
		providerKey string
		format      string
		input       string
		want        string
	}{
		{
			name:        "chat strips completions and keeps v1",
			providerKey: "minimax",
			format:      catalog.FormatChat,
			input:       "https://api.minimaxi.com/v1/chat/completions",
			want:        "https://api.minimaxi.com/v1",
		},
		{
			name:        "ollama compatible adds v1",
			providerKey: "ollama",
			format:      catalog.FormatChat,
			input:       "http://localhost:11434/",
			want:        "http://localhost:11434/v1",
		},
		{
			name:        "ollama native strips compatible path",
			providerKey: "ollama",
			format:      catalog.FormatOllama,
			input:       "http://localhost:11434/api/chat",
			want:        "http://localhost:11434",
		},
		{
			name:        "anthropic strips sdk-appended path",
			providerKey: "minimax",
			format:      catalog.FormatAnthropic,
			input:       "https://api.minimaxi.com/anthropic/v1/messages",
			want:        "https://api.minimaxi.com/anthropic",
		},
		{
			name:        "gemini strips api version",
			providerKey: "gemini",
			format:      catalog.FormatGemini,
			input:       "https://generativelanguage.googleapis.com/v1beta",
			want:        "https://generativelanguage.googleapis.com",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeBaseURL(test.providerKey, test.format, test.input)
			if err != nil {
				t.Fatalf("NormalizeBaseURL() error = %v", err)
			}
			if got != test.want {
				t.Fatalf("NormalizeBaseURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestNormalizeBaseURLRejectsUnsafeURLs(t *testing.T) {
	for _, input := range []string{
		"",
		"api.example.com/v1",
		"ftp://api.example.com/v1",
		"https://user:pass@api.example.com/v1",
		"https://api.example.com/v1?key=secret",
		"https://api.example.com/v1#fragment",
	} {
		if _, err := NormalizeBaseURL("custom", catalog.FormatChat, input); err == nil {
			t.Fatalf("NormalizeBaseURL(%q) error = nil, want validation failure", input)
		}
	}
}

func TestResolveAuthType(t *testing.T) {
	tests := []struct {
		format string
		want   AuthType
	}{
		{catalog.FormatChat, AuthTypeBearer},
		{catalog.FormatAnthropic, AuthTypeXAPIKey},
		{catalog.FormatGemini, AuthTypeAPIKey},
		{catalog.FormatOllama, AuthTypeNone},
	}
	for _, test := range tests {
		got, err := ResolveAuthType(AuthTypeAuto, test.format)
		if err != nil || got != test.want {
			t.Fatalf("ResolveAuthType(auto, %s) = %q, %v, want %q", test.format, got, err, test.want)
		}
	}
	if got, err := ResolveAuthType(AuthTypeBearer, catalog.FormatAnthropic); err != nil || got != AuthTypeBearer {
		t.Fatalf("explicit auth type was not preserved: %q, %v", got, err)
	}
}

func TestEffectiveVerifyStatusUsesPersistedVerification(t *testing.T) {
	verifiedAt := time.UnixMilli(1000).UTC()
	binding := Binding{VerifyStatus: VerifyStatusVerified, LastVerifiedAt: &verifiedAt}
	connection := Connection{UpdatedAt: verifiedAt.Add(time.Second)}
	if got := EffectiveVerifyStatus(binding, connection); got != VerifyStatusVerified {
		t.Fatalf("EffectiveVerifyStatus() = %q, want verified", got)
	}
	binding.LastVerifiedAt = nil
	if got := EffectiveVerifyStatus(binding, connection); got != VerifyStatusUnverified {
		t.Fatalf("EffectiveVerifyStatus(without timestamp) = %q, want unverified", got)
	}
}

func TestNormalizeExtraHeaders(t *testing.T) {
	headers, err := normalizeExtraHeaders(map[string]string{
		"x-opencode-session": "session-1",
	})
	if err != nil {
		t.Fatalf("normalizeExtraHeaders() error = %v", err)
	}
	if headers["X-Opencode-Session"] != "session-1" {
		t.Fatalf("headers = %+v, want canonical header name", headers)
	}
	for _, input := range []map[string]string{
		{"Authorization": "secret"},
		{"x-api-key": "secret"},
		{"x-test": "line1\nline2"},
		{"bad header": "value"},
	} {
		if _, err := normalizeExtraHeaders(input); err == nil {
			t.Fatalf("normalizeExtraHeaders(%v) error = nil, want validation failure", input)
		}
	}
}
