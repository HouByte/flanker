package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

const maxCatalogResponseBytes = 4 << 20

// CatalogLister reads a provider's remote model directory.
type CatalogLister interface {
	ListModels(ctx context.Context, target einoruntime.ConnectionTarget) ([]model.RemoteModel, error)
}

// HTTPCatalogLister reads model catalogs from native provider HTTP endpoints.
type HTTPCatalogLister struct {
	client *http.Client
}

// NewHTTPCatalogLister returns a catalog lister with a bounded HTTP timeout.
func NewHTTPCatalogLister(client *http.Client) *HTTPCatalogLister {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPCatalogLister{client: client}
}

// ListModels reads and normalizes the remote catalog for one connection format.
func (l *HTTPCatalogLister) ListModels(ctx context.Context, target einoruntime.ConnectionTarget) ([]model.RemoteModel, error) {
	if l == nil || l.client == nil {
		return nil, platform.NewValidation("provider", "unconfigured", "catalog HTTP client is required")
	}
	endpoint, err := catalogEndpoint(target)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, platform.NewValidation("endpoint_url", "invalid", "catalog URL is invalid")
	}
	applyCatalogAuth(request, target)
	for name, value := range target.ExtraHeaders {
		request.Header.Set(name, value)
	}
	request.Header.Set("Accept", "application/json")

	response, err := l.client.Do(request)
	if err != nil {
		info := einoruntime.ClassifyError(err)
		return nil, catalogValidation(info.Code, info.Retryable)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		info := einoruntime.ClassifyError(&httpStatusError{StatusCode: response.StatusCode})
		return nil, catalogValidation(info.Code, info.Retryable)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCatalogResponseBytes+1))
	if err != nil {
		return nil, catalogValidation(einoruntime.ErrorCodeUpstreamError, true)
	}
	if len(body) > maxCatalogResponseBytes {
		return nil, platform.NewValidation("provider", "catalog_too_large", "provider catalog response is too large")
	}
	models, err := decodeCatalog(target.Format, body)
	if err != nil {
		return nil, platform.NewValidation("provider", "catalog_invalid", "provider catalog response could not be decoded")
	}
	return normalizeRemoteModels(target.ProviderKey, models), nil
}

func catalogEndpoint(target einoruntime.ConnectionTarget) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		return "", platform.NewValidation("endpoint_url", "required", "endpoint_url is required")
	}
	switch target.Format {
	case catalog.FormatChat:
		return base + "/models", nil
	case catalog.FormatAnthropic:
		return base + "/v1/models", nil
	case catalog.FormatGemini:
		return base + "/v1beta/models", nil
	case catalog.FormatOllama:
		return base + "/api/tags", nil
	case catalog.FormatResponses:
		return "", platform.NewValidation("upstream_format", "responses_unsupported", "Responses catalogs are not supported")
	default:
		return "", platform.NewValidation("upstream_format", "unsupported", "upstream format is not supported")
	}
}

func applyCatalogAuth(request *http.Request, target einoruntime.ConnectionTarget) {
	if target.Credential == "" {
		return
	}
	switch target.AuthType {
	case model.AuthTypeBearer:
		request.Header.Set("Authorization", "Bearer "+target.Credential)
	case model.AuthTypeXAPIKey:
		request.Header.Set("x-api-key", target.Credential)
		if target.Format == catalog.FormatAnthropic {
			request.Header.Set("anthropic-version", "2023-06-01")
		}
	case model.AuthTypeAPIKey:
		request.Header.Set("x-goog-api-key", target.Credential)
	}
}

func decodeCatalog(format string, body []byte) ([]model.RemoteModel, error) {
	if format == catalog.FormatOllama {
		var payload struct {
			Models []struct {
				Name    string `json:"name"`
				Model   string `json:"model"`
				Details struct {
					Family string `json:"family"`
				} `json:"details"`
			} `json:"models"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		items := make([]model.RemoteModel, 0, len(payload.Models))
		for _, item := range payload.Models {
			id := strings.TrimSpace(item.Model)
			if id == "" {
				id = strings.TrimSpace(item.Name)
			}
			name := strings.TrimSpace(item.Name)
			if name == "" {
				name = id
			}
			items = append(items, model.RemoteModel{ID: id, Name: name, Family: item.Details.Family})
		}
		return items, nil
	}

	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Name        string `json:"name"`
			OwnedBy     string `json:"owned_by"`
		} `json:"data"`
		Models []struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
			Name        string `json:"name"`
			OwnedBy     string `json:"owned_by"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	items := make([]model.RemoteModel, 0, len(payload.Data)+len(payload.Models))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = strings.TrimSpace(item.Name)
		}
		items = append(items, model.RemoteModel{
			ID:      id,
			Name:    firstNonEmpty(item.DisplayName, item.Name, id),
			OwnedBy: strings.TrimSpace(item.OwnedBy),
		})
	}
	for _, item := range payload.Models {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = strings.TrimSpace(item.Name)
		}
		if format == catalog.FormatGemini {
			id = strings.TrimPrefix(id, "models/")
		}
		items = append(items, model.RemoteModel{
			ID:      id,
			Name:    firstNonEmpty(item.DisplayName, id),
			OwnedBy: strings.TrimSpace(item.OwnedBy),
		})
	}
	return items, nil
}

func normalizeRemoteModels(providerKey string, items []model.RemoteModel) []model.RemoteModel {
	byID := make(map[string]model.RemoteModel, len(items))
	for _, item := range items {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" {
			continue
		}
		if metadata, ok := catalog.LookupModelMetadata(providerKey, item.ID); ok {
			if !metadata.Available {
				continue
			}
			item.Capabilities = append([]string(nil), metadata.Capabilities...)
			item.Available = true
			item.SupportsTools = metadata.SupportsTools
			item.SupportsStream = metadata.SupportsStream
			item.SupportsVision = metadata.SupportsVision
			item.ContextWindow = metadata.ContextWindow
			item.MaxOutputTokens = metadata.MaxOutputTokens
		} else if known, ok := catalog.FindModel(providerKey, item.ID); ok {
			if !known.Available {
				continue
			}
			item.Capabilities = append([]string(nil), known.Capabilities...)
			item.Available = true
			item.SupportsTools = known.SupportsTools
			item.SupportsStream = known.SupportsStream
			item.SupportsVision = known.SupportsVision
			item.ContextWindow = known.ContextWindow
			item.MaxOutputTokens = known.MaxOutputTokens
		} else {
			item.Available = true
			item.Capabilities = []string{}
		}
		item.Name = firstNonEmpty(item.Name, item.ID)
		item.OwnedBy = strings.TrimSpace(item.OwnedBy)
		item.Family = strings.TrimSpace(item.Family)
		if _, exists := byID[item.ID]; !exists {
			byID[item.ID] = item
		}
	}
	result := make([]model.RemoteModel, 0, len(byID))
	for _, item := range byID {
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func catalogValidation(code string, retryable bool) error {
	message := map[string]string{
		einoruntime.ErrorCodeUnauthorized:  "模型目录鉴权失败，请检查 API Key 与鉴权方式",
		einoruntime.ErrorCodeUnreachable:   "无法连接模型服务，请检查 API 地址与网络",
		einoruntime.ErrorCodeTimeout:       "模型目录请求超时",
		einoruntime.ErrorCodeRateLimited:   "模型服务限流或额度不足，请稍后重试",
		einoruntime.ErrorCodeModelNotFound: "模型目录接口不存在",
	}[code]
	if message == "" {
		if retryable {
			message = "模型服务暂时不可用，请稍后重试"
		} else {
			message = fmt.Sprintf("模型目录读取失败（%s）", code)
		}
	}
	return platform.NewValidation("provider", code, message)
}

type httpStatusError struct {
	StatusCode int
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("upstream status code: %d", e.StatusCode)
}
