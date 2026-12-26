package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

func TestHTTPCatalogListerReadsFourNativeFormats(t *testing.T) {
	tests := []struct {
		name        string
		format      string
		baseSuffix  string
		requestPath string
		authType    model.AuthType
		authHeader  string
		body        string
		wantID      string
	}{
		{
			name:        "chat completions",
			format:      catalog.FormatChat,
			baseSuffix:  "/v1",
			requestPath: "/v1/models",
			authType:    model.AuthTypeBearer,
			authHeader:  "Authorization",
			body:        `{"object":"list","data":[{"id":"model-chat","owned_by":"test"}]}`,
			wantID:      "model-chat",
		},
		{
			name:        "anthropic messages",
			format:      catalog.FormatAnthropic,
			baseSuffix:  "/anthropic",
			requestPath: "/anthropic/v1/models",
			authType:    model.AuthTypeXAPIKey,
			authHeader:  "x-api-key",
			body:        `{"data":[{"id":"model-anthropic","display_name":"Anthropic Model"}]}`,
			wantID:      "model-anthropic",
		},
		{
			name:        "gemini native",
			format:      catalog.FormatGemini,
			baseSuffix:  "",
			requestPath: "/v1beta/models",
			authType:    model.AuthTypeAPIKey,
			authHeader:  "x-goog-api-key",
			body:        `{"models":[{"name":"models/gemini-test","displayName":"Gemini Test"}]}`,
			wantID:      "gemini-test",
		},
		{
			name:        "ollama native",
			format:      catalog.FormatOllama,
			baseSuffix:  "",
			requestPath: "/api/tags",
			authType:    model.AuthTypeNone,
			authHeader:  "",
			body:        `{"models":[{"name":"qwen:test","model":"qwen:test","details":{"family":"qwen"}}]}`,
			wantID:      "qwen:test",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != test.requestPath {
					t.Errorf("request path = %q, want %q", request.URL.Path, test.requestPath)
				}
				if test.authHeader != "" && request.Header.Get(test.authHeader) == "" {
					t.Errorf("missing auth header %s", test.authHeader)
				}
				if request.Header.Get("X-OpenCode-Session") != "session-1" {
					t.Errorf("missing extra header, got %q", request.Header.Get("X-OpenCode-Session"))
				}
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(test.body))
			}))
			defer server.Close()

			lister := NewHTTPCatalogLister(server.Client())
			models, err := lister.ListModels(context.Background(), einoruntime.ConnectionTarget{
				ProviderKey:  "custom",
				Format:       test.format,
				BaseURL:      server.URL + test.baseSuffix,
				Credential:   "test-key",
				AuthType:     test.authType,
				ExtraHeaders: map[string]string{"X-OpenCode-Session": "session-1"},
			})
			if err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			if len(models) != 1 || models[0].ID != test.wantID {
				t.Fatalf("models = %+v, want %s", models, test.wantID)
			}
		})
	}
}

func TestHTTPCatalogListerClassifiesFailures(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		wantCode  string
		timeout   bool
		retryable bool
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, wantCode: einoruntime.ErrorCodeUnauthorized},
		{name: "rate limited", status: http.StatusTooManyRequests, wantCode: einoruntime.ErrorCodeRateLimited, retryable: true},
		{name: "server", status: http.StatusBadGateway, wantCode: einoruntime.ErrorCodeUpstreamError, retryable: true},
		{name: "not found", status: http.StatusNotFound, wantCode: "endpoint_not_found"},
		{name: "timeout", status: http.StatusOK, wantCode: einoruntime.ErrorCodeTimeout, timeout: true, retryable: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if test.timeout {
					time.Sleep(50 * time.Millisecond)
				}
				writer.WriteHeader(test.status)
				_, _ = writer.Write([]byte(`{}`))
			}))
			defer server.Close()
			ctx := context.Background()
			if test.timeout {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 10*time.Millisecond)
				defer cancel()
			}
			lister := NewHTTPCatalogLister(server.Client())
			_, err := lister.ListModels(ctx, einoruntime.ConnectionTarget{
				Format:  catalog.FormatChat,
				BaseURL: server.URL,
			})
			if err == nil {
				t.Fatal("ListModels() error = nil, want failure")
			}
			var validation *platform.ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if validation.Code != test.wantCode {
				t.Fatalf("validation code = %q, want %q (%v)", validation.Code, test.wantCode, err)
			}
		})
	}
}

func TestDecodeCatalogNormalizesAndDeduplicates(t *testing.T) {
	raw := []byte(`{"data":[{"id":"model-b","owned_by":"x"},{"id":"model-a","display_name":"Model A"},{"id":"model-a","display_name":"Duplicate"}]}`)
	models := normalizeRemoteModels("custom", mustDecodeCatalog(t, catalog.FormatChat, raw))
	if len(models) != 2 || models[0].ID != "model-a" || models[1].ID != "model-b" {
		t.Fatalf("models = %+v", models)
	}
	if !strings.EqualFold(models[0].Name, "Model A") {
		t.Fatalf("display name = %q", models[0].Name)
	}
}

func mustDecodeCatalog(t *testing.T, format string, raw []byte) []model.RemoteModel {
	t.Helper()
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("test fixture JSON invalid: %v", err)
	}
	models, err := decodeCatalog(format, raw)
	if err != nil {
		t.Fatalf("decodeCatalog() error = %v", err)
	}
	return models
}

func TestNormalizeRemoteModelsUsesLocalMetadataAndFallback(t *testing.T) {
	models := normalizeRemoteModels("minimax", []model.RemoteModel{
		{ID: "MiniMax-M2.1", Name: "MiniMax M2.1"},
		{ID: "MiniMax-M3.1-Flash", Name: "MiniMax M3.1 Flash"},
		{ID: "MiniMax-Future", Name: "MiniMax Future"},
	})
	if len(models) != 2 {
		t.Fatalf("models = %+v, want unavailable MiniMax-M2.1 filtered", models)
	}
	if models[0].ID != "MiniMax-Future" || models[1].ID != "MiniMax-M3.1-Flash" {
		t.Fatalf("normalized order = %+v", models)
	}
	for _, item := range models {
		if !item.Available || !item.SupportsTools || !item.SupportsStream || !item.SupportsVision {
			t.Fatalf("model metadata = %+v, want verified capability baseline", item)
		}
	}
	if models[0].ContextWindow != 1_000_000 || models[0].MaxOutputTokens != 256_000 {
		t.Fatalf("future fallback = %+v, want newest MiniMax metadata", models[0])
	}
	if models[1].MaxOutputTokens != 512_000 {
		t.Fatalf("MiniMax-M3.1-Flash metadata = %+v", models[1])
	}

	unknownCustom := normalizeRemoteModels("custom", []model.RemoteModel{{ID: "future-custom", Name: "Future Custom"}})
	if len(unknownCustom) != 1 || !unknownCustom[0].Available || unknownCustom[0].SupportsVision {
		t.Fatalf("unknown custom model = %+v, want no MiniMax-specific capability assumptions", unknownCustom)
	}
}
