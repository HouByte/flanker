package portal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type portalPromptInput struct {
	PortalName        string
	PortalDescription string
	UserPrompt        string
	HasProjectDir     bool
	Now               time.Time
}

type portalPromptFrame struct {
	parentActive bool
	condition    bool
}

func composePortalSystemPrompt(template string, input portalPromptInput) (string, string, error) {
	userPrompt, _, err := NormalizePrompt(input.UserPrompt)
	if err != nil {
		return "", "", err
	}
	fixedKeys := fixedPromptRequirementKeys(template)
	effectiveUserPrompt, userKeys := dedupePromptRequirements(userPrompt, fixedKeys)
	effectiveUserPrompt = strings.TrimSpace(effectiveUserPrompt)
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	zone, _ := now.Zone()
	data := map[string]string{
		"portal_name":        input.PortalName,
		"portal_description": input.PortalDescription,
		"user_prompt":        effectiveUserPrompt,
		"runtime_time":       now.Format("2006-01-02 15:04"),
		"runtime_weekday":    now.Weekday().String(),
		"runtime_zone":       zone,
		"runtime_offset":     now.Format("-07:00"),
	}
	conditions := map[string]bool{
		"has_portal_description": strings.TrimSpace(input.PortalDescription) != "",
		"has_project_dir":        input.HasProjectDir,
		"has_user_prompt":        effectiveUserPrompt != "",
	}
	rendered, err := renderPortalPromptTemplate(template, data, conditions, userKeys)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(rendered))
	return rendered, hex.EncodeToString(sum[:]), nil
}

func renderPortalPromptTemplate(
	template string,
	data map[string]string,
	conditions map[string]bool,
	userKeys map[string]struct{},
) (string, error) {
	template = strings.ReplaceAll(template, "\r\n", "\n")
	template = strings.ReplaceAll(template, "\r", "\n")
	lines := strings.Split(template, "\n")
	rendered := make([]string, 0, len(lines))
	stack := make([]portalPromptFrame, 0, 4)
	active := true
	dedupeBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "{{#if ") && strings.HasSuffix(trimmed, "}}"):
			key := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "{{#if "), "}}"))
			condition, ok := conditions[key]
			if !ok {
				return "", fmt.Errorf("unknown prompt condition %q", key)
			}
			parentActive := active
			stack = append(stack, portalPromptFrame{
				parentActive: parentActive,
				condition:    condition,
			})
			active = parentActive && condition
			continue
		case trimmed == "{{else}}":
			if len(stack) == 0 {
				return "", fmt.Errorf("prompt template has unmatched else")
			}
			top := stack[len(stack)-1]
			active = top.parentActive && !top.condition
			continue
		case trimmed == "{{/if}}":
			if len(stack) == 0 {
				return "", fmt.Errorf("prompt template has unmatched endif")
			}
			top := stack[len(stack)-1]
			active = top.parentActive
			stack = stack[:len(stack)-1]
			continue
		}
		if !active {
			continue
		}
		switch trimmed {
		case "<!-- dedupe:start -->":
			dedupeBlock = true
			continue
		case "<!-- dedupe:end -->":
			dedupeBlock = false
			continue
		case "<!-- fixed:start -->", "<!-- fixed:end -->":
			continue
		}
		if dedupeBlock && len(userKeys) > 0 {
			if key, ok := promptRequirementKey(line); ok {
				if _, duplicate := userKeys[key]; duplicate {
					continue
				}
			}
		}
		expanded, err := substitutePromptVariables(line, data)
		if err != nil {
			return "", err
		}
		rendered = append(rendered, expanded)
	}
	if len(stack) != 0 {
		return "", fmt.Errorf("prompt template has unclosed condition")
	}
	return compactPromptBlankLines(rendered), nil
}

func substitutePromptVariables(line string, data map[string]string) (string, error) {
	var output strings.Builder
	for {
		start := strings.Index(line, "{{")
		if start < 0 {
			output.WriteString(line)
			return output.String(), nil
		}
		output.WriteString(line[:start])
		rest := line[start+2:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			return "", fmt.Errorf("prompt template has an unclosed variable")
		}
		key := strings.TrimSpace(rest[:end])
		value, ok := data[key]
		if !ok {
			return "", fmt.Errorf("unknown prompt variable %q", key)
		}
		output.WriteString(value)
		line = rest[end+2:]
	}
}

func compactPromptBlankLines(lines []string) string {
	compacted := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			if blank || len(compacted) == 0 {
				continue
			}
			blank = true
			compacted = append(compacted, "")
			continue
		}
		blank = false
		compacted = append(compacted, strings.TrimRight(line, " \t"))
	}
	for len(compacted) > 0 && compacted[len(compacted)-1] == "" {
		compacted = compacted[:len(compacted)-1]
	}
	return strings.Join(compacted, "\n")
}

func dedupePromptRequirements(raw string, excluded map[string]struct{}) (string, map[string]struct{}) {
	if strings.TrimSpace(raw) == "" {
		return "", map[string]struct{}{}
	}
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")
	result := make([]string, 0, len(lines))
	keys := make(map[string]struct{})
	inCodeBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCodeBlock = !inCodeBlock
			result = append(result, line)
			continue
		}
		if inCodeBlock {
			result = append(result, line)
			continue
		}
		key, ok := promptRequirementKey(line)
		if !ok {
			result = append(result, line)
			continue
		}
		if _, fixed := excluded[key]; fixed {
			continue
		}
		if _, duplicate := keys[key]; duplicate {
			continue
		}
		keys[key] = struct{}{}
		result = append(result, line)
	}
	return strings.Join(result, "\n"), keys
}

func fixedPromptRequirementKeys(template string) map[string]struct{} {
	template = strings.ReplaceAll(template, "\r\n", "\n")
	template = strings.ReplaceAll(template, "\r", "\n")
	keys := make(map[string]struct{})
	fixed := false
	for _, line := range strings.Split(template, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "<!-- fixed:start -->" {
			fixed = true
			continue
		}
		if trimmed == "<!-- fixed:end -->" {
			fixed = false
			continue
		}
		if !fixed {
			continue
		}
		if key, ok := promptRequirementKey(line); ok {
			keys[key] = struct{}{}
		}
	}
	return keys
}

func promptRequirementKey(line string) (string, bool) {
	value := strings.TrimSpace(line)
	if value == "" || strings.HasPrefix(value, "#") ||
		strings.HasSuffix(value, ":") || strings.HasSuffix(value, "：") {
		return "", false
	}
	value = stripPromptListPrefix(value)
	value = strings.ToLower(strings.Join(strings.Fields(value), " "))
	value = strings.TrimRight(value, ".。;；!！")
	if value == "" {
		return "", false
	}
	return value, true
}

func stripPromptListPrefix(value string) string {
	if len(value) >= 2 && strings.ContainsRune("-*+", rune(value[0])) && value[1] == ' ' {
		return strings.TrimSpace(value[1:])
	}
	index := 0
	for index < len(value) && value[index] >= '0' && value[index] <= '9' {
		index++
	}
	if index > 0 && index+1 < len(value) && (value[index] == '.' || value[index] == ')') && value[index+1] == ' ' {
		return strings.TrimSpace(value[index+1:])
	}
	return value
}
