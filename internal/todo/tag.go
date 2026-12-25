package todo

import (
	"crypto/rand"
	"math/big"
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
	// MaxTagNameRunes is the maximum normalized display length of one tag.
	MaxTagNameRunes   = 24
	maxTitleRunes     = 255
	maxShortTextRunes = 500
	maxSourceIDRunes  = 128
)

// TagColorPalette contains the muted default colors used for new tags.
var TagColorPalette = []string{
	"#3F7FD9",
	"#338FA3",
	"#2F8C86",
	"#4F8B5E",
	"#7B8845",
	"#B27A24",
	"#BF6A3D",
	"#B85C75",
}

// ParseTagName applies NFKC, trims, removes leading #, parses an optional
// category prefix, collapses spaces, and returns the normalized tag parts.
func ParseTagName(raw string) (ParsedTag, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return ParsedTag{}, platform.NewValidation("tag", "invalid_text", "tag name must be valid UTF-8 without NUL")
	}

	name := norm.NFKC.String(raw)
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, "#")
	if strings.Count(name, "::") > 1 {
		return ParsedTag{}, platform.NewValidation("tag", "format", "category tags use exactly one :: separator")
	}

	if strings.Contains(name, "::") {
		parts := strings.SplitN(name, "::", 2)
		category := strings.Join(strings.Fields(parts[0]), " ")
		value := strings.Join(strings.Fields(parts[1]), " ")
		if category == "" || value == "" {
			return ParsedTag{}, platform.NewValidation("tag", "format", "category and value must both be non-empty")
		}
		name = category + "::" + value
		if utf8.RuneCountInString(name) > MaxTagNameRunes {
			return ParsedTag{}, platform.NewValidation("tag", "too_long", "tag name must be at most 24 characters")
		}
		key := cases.Fold().String(name)
		if utf8.RuneCountInString(key) > MaxTagNameRunes {
			return ParsedTag{}, platform.NewValidation("tag", "too_long", "normalized tag key must be at most 24 characters")
		}
		return ParsedTag{
			Name:          name,
			NormalizedKey: key,
			CategoryName:  category,
			CategoryKey:   cases.Fold().String(category),
			Value:         value,
		}, nil
	}

	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return ParsedTag{}, platform.NewValidation("tag", "empty", "tag name is required")
	}
	if utf8.RuneCountInString(name) > MaxTagNameRunes {
		return ParsedTag{}, platform.NewValidation("tag", "too_long", "tag name must be at most 24 characters")
	}
	key := cases.Fold().String(name)
	if utf8.RuneCountInString(key) > MaxTagNameRunes {
		return ParsedTag{}, platform.NewValidation("tag", "too_long", "normalized tag key must be at most 24 characters")
	}
	return ParsedTag{Name: name, NormalizedKey: key, Value: name}, nil
}

// NormalizeTagName returns the canonical display name and uniqueness key.
func NormalizeTagName(raw string) (string, string, error) {
	parsed, err := ParseTagName(raw)
	if err != nil {
		return "", "", err
	}
	return parsed.Name, parsed.NormalizedKey, nil
}

// NormalizeTagColor validates and normalizes a #RRGGBB tag color.
func NormalizeTagColor(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if len(value) != 7 || value[0] != '#' {
		return "", platform.NewValidation("color", "invalid", "tag color must use #RRGGBB")
	}
	for _, ch := range value[1:] {
		if (ch < '0' || ch > '9') && (ch < 'A' || ch > 'F') {
			return "", platform.NewValidation("color", "invalid", "tag color must use #RRGGBB")
		}
	}
	return value, nil
}

// RandomTagColor chooses a muted default color for a new tag.
func RandomTagColor() (string, error) {
	index, err := rand.Int(rand.Reader, big.NewInt(int64(len(TagColorPalette))))
	if err != nil {
		return "", err
	}
	return TagColorPalette[index.Int64()], nil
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
		if parsed, ok, err := parseHashtagToken(token); err != nil {
			return QuickCreateResult{}, err
		} else if ok {
			if _, exists := seen[parsed.NormalizedKey]; !exists {
				seen[parsed.NormalizedKey] = struct{}{}
				tags = append(tags, parsed)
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

func parseHashtagToken(token string) (ParsedTag, bool, error) {
	normalizedToken := norm.NFKC.String(token)
	if !strings.HasPrefix(normalizedToken, "#") {
		return ParsedTag{}, false, nil
	}

	candidate := strings.TrimRight(normalizedToken, ",.;:!?，。；：！？、)）]】")
	candidate = strings.TrimLeft(candidate, "#")
	if candidate == "" {
		return ParsedTag{}, false, nil
	}
	parsed, err := ParseTagName(candidate)
	if err != nil {
		return ParsedTag{}, false, err
	}
	return parsed, true, nil
}

func normalizeTagNames(names []string) ([]ParsedTag, error) {
	if len(names) == 0 {
		return nil, nil
	}
	tags := make([]ParsedTag, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		parsed, err := ParseTagName(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[parsed.NormalizedKey]; exists {
			continue
		}
		seen[parsed.NormalizedKey] = struct{}{}
		tags = append(tags, parsed)
	}
	return tags, nil
}
