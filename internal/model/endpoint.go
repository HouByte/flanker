package model

import (
	"net/url"
	"strings"

	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
)

// EffectiveUpstreamFormat returns the binding's selected chat protocol.
func EffectiveUpstreamFormat(binding Binding) string {
	if binding.UpstreamFormat != nil && strings.TrimSpace(*binding.UpstreamFormat) != "" {
		return strings.TrimSpace(*binding.UpstreamFormat)
	}
	if binding.RecommendedFormat != nil && strings.TrimSpace(*binding.RecommendedFormat) != "" {
		return strings.TrimSpace(*binding.RecommendedFormat)
	}
	if len(binding.NativeFormats) == 1 {
		return binding.NativeFormats[0]
	}
	return catalog.FormatChat
}

// RuntimeFormatSupported reports whether the classic Eino chat path supports the format.
func RuntimeFormatSupported(format string) bool {
	switch format {
	case catalog.FormatChat, catalog.FormatAnthropic, catalog.FormatGemini, catalog.FormatOllama:
		return true
	default:
		return false
	}
}

// ResolveAuthType converts an automatic auth policy into its concrete format-specific value.
func ResolveAuthType(requested AuthType, format string) (AuthType, error) {
	if requested == "" {
		requested = AuthTypeAuto
	}
	if !requested.Valid() {
		return "", platform.NewValidation("auth_type", "unsupported", "auth_type is not supported")
	}
	if requested != AuthTypeAuto {
		return requested, nil
	}
	switch format {
	case catalog.FormatChat, catalog.FormatResponses:
		return AuthTypeBearer, nil
	case catalog.FormatAnthropic:
		return AuthTypeXAPIKey, nil
	case catalog.FormatGemini:
		return AuthTypeAPIKey, nil
	case catalog.FormatOllama:
		return AuthTypeNone, nil
	default:
		return AuthTypeNone, nil
	}
}

// NormalizeBaseURL returns the URL base expected by the selected Eino component.
func NormalizeBaseURL(providerKey, format, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", platform.NewValidation("endpoint_url", "required", "endpoint_url is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", platform.NewValidation("endpoint_url", "invalid", "endpoint_url must be an absolute http or https URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", platform.NewValidation("endpoint_url", "invalid", "endpoint_url cannot contain credentials, query parameters, or a fragment")
	}
	pathValue := strings.TrimRight(parsed.Path, "/")
	switch format {
	case catalog.FormatChat:
		pathValue = trimPathSuffix(pathValue, "/chat/completions")
		if strings.EqualFold(providerKey, "ollama") && !strings.HasSuffix(pathValue, "/v1") {
			pathValue += "/v1"
		}
	case catalog.FormatResponses:
		pathValue = trimPathSuffix(pathValue, "/responses")
	case catalog.FormatAnthropic:
		pathValue = trimPathSuffix(pathValue, "/messages")
		pathValue = trimPathSuffix(pathValue, "/v1")
	case catalog.FormatGemini:
		pathValue = trimPathSuffix(pathValue, "/v1beta")
		pathValue = trimPathSuffix(pathValue, "/v1")
	case catalog.FormatOllama:
		pathValue = trimPathSuffix(pathValue, "/api/chat")
		pathValue = trimPathSuffix(pathValue, "/api/tags")
		pathValue = trimPathSuffix(pathValue, "/v1")
	default:
		return "", platform.NewValidation("upstream_format", "unsupported", "upstream format is not supported")
	}
	pathValue = strings.TrimRight(pathValue, "/")
	parsed.Path = pathValue
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func trimPathSuffix(value, suffix string) string {
	if strings.HasSuffix(strings.ToLower(value), strings.ToLower(suffix)) {
		return value[:len(value)-len(suffix)]
	}
	return value
}
