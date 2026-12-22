package todo

import (
	"strings"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/platform"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	// DefaultTagSearchLimit is used when tag search omits a limit.
	DefaultTagSearchLimit = 50
	// MaxTagSearchLimit is the largest accepted tag search limit.
	MaxTagSearchLimit = 200
	maxTagRunes       = 100
	maxTitleRunes     = 255
	maxShortTextRunes = 500
	maxSourceIDRunes  = 128
)

// NormalizeTagName applies NFKC, trims, removes leading #, collapses spaces,
// and returns the display name and case-folded key.
func NormalizeTagName(raw string) (string, string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", "", platform.NewValidation("tag", "invalid_text", "tag name must be valid UTF-8 without NUL")
	}

	name := norm.NFKC.String(raw)
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, "#")
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", "", platform.NewValidation("tag", "empty", "tag name is required")
	}
	if utf8.RuneCountInString(name) > maxTagRunes {
		return "", "", platform.NewValidation("tag", "too_long", "tag name must be at most 100 characters")
	}

	key := cases.Fold().String(name)
	if utf8.RuneCountInString(key) > maxTagRunes {
		return "", "", platform.NewValidation("tag", "too_long", "normalized tag key must be at most 100 characters")
	}
	return name, key, nil
}

// NormalizeTagKey returns only the normalized uniqueness key for raw.
func NormalizeTagKey(raw string) (string, error) {
	_, key, err := NormalizeTagName(raw)
	return key, err
}

// SearchText applies the deterministic normalization used by the FTS projection.
func SearchText(value string) string {
	value = norm.NFKC.String(value)
	value = cases.Fold().String(value)
	return strings.Join(strings.Fields(value), " ")
}

// NormalizeSearchTerms splits a search query into folded substring terms.
func NormalizeSearchTerms(query string) ([]string, error) {
	if !utf8.ValidString(query) || strings.ContainsRune(query, 0) {
		return nil, platform.NewValidation("q", "invalid_text", "search query must be valid UTF-8 without NUL")
	}
	normalized := SearchText(query)
	if normalized == "" {
		return nil, nil
	}
	return strings.Fields(normalized), nil
}

// ParseQuickCreate extracts #tags from text and leaves a trimmed title.
func ParseQuickCreate(text string) (QuickCreateResult, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return QuickCreateResult{}, platform.NewValidation("text", "invalid_text", "quick-create text must be valid UTF-8 without NUL")
	}

	titleTokens := make([]string, 0)
	tags := make([]ParsedTag, 0)
	seen := make(map[string]struct{})

	for _, token := range strings.Fields(text) {
		if name, key, ok, err := parseHashtagToken(token); err != nil {
			return QuickCreateResult{}, err
		} else if ok {
			if _, exists := seen[key]; !exists {
				seen[key] = struct{}{}
				tags = append(tags, ParsedTag{Name: name, NormalizedKey: key})
			}
			continue
		}
		titleTokens = append(titleTokens, token)
	}

	title := strings.Join(titleTokens, " ")
	if title == "" {
		return QuickCreateResult{}, platform.NewValidation("title", "empty", "quick-create text must contain a title")
	}
	if utf8.RuneCountInString(title) > maxTitleRunes {
		return QuickCreateResult{}, platform.NewValidation("title", "too_long", "title must be at most 255 characters")
	}
	return QuickCreateResult{Title: title, Tags: tags}, nil
}

func parseHashtagToken(token string) (string, string, bool, error) {
	normalizedToken := norm.NFKC.String(token)
	if !strings.HasPrefix(normalizedToken, "#") {
		return "", "", false, nil
	}

	candidate := strings.TrimRight(normalizedToken, ",.;:!?，。；：！？、)）]】")
	candidate = strings.TrimLeft(candidate, "#")
	if candidate == "" {
		return "", "", false, nil
	}
	name, key, err := NormalizeTagName(candidate)
	if err != nil {
		return "", "", false, err
	}
	return name, key, true, nil
}

func normalizeTagNames(names []string) ([]ParsedTag, error) {
	if len(names) == 0 {
		return nil, nil
	}
	tags := make([]ParsedTag, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name, key, err := NormalizeTagName(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		tags = append(tags, ParsedTag{Name: name, NormalizedKey: key})
	}
	return tags, nil
}
