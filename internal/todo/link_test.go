package todo

import (
	"strings"
	"testing"
)

func TestNormalizeAddLinkInputAcceptsWebsiteURLs(t *testing.T) {
	longPath := strings.Repeat("a", 300)
	input := AddLinkInput{
		Relation:   "related",
		TargetType: "url",
		TargetID:   "HTTPS://Example.com/path?q=1#" + longPath,
	}
	normalized, err := normalizeAddLinkInput(input)
	if err != nil {
		t.Fatalf("normalizeAddLinkInput(): %v", err)
	}
	if normalized.TargetType != "url" || !strings.HasPrefix(normalized.TargetID, "https://Example.com/path?q=1#") {
		t.Fatalf("normalized URL link = %+v", normalized)
	}
}

func TestNormalizeAddLinkInputRejectsUnsafeWebsiteURLs(t *testing.T) {
	tests := []string{
		"javascript:alert(1)",
		"file:///tmp/todo",
		"ftp://example.com/file",
		"https://user:secret@example.com",
		"example.com/no-scheme",
		"https://example.com/" + strings.Repeat("a", maxURLTargetRunes),
	}
	for _, target := range tests {
		target := target
		t.Run(target[:min(len(target), 24)], func(t *testing.T) {
			_, err := normalizeAddLinkInput(AddLinkInput{
				Relation: "related", TargetType: "url", TargetID: target,
			})
			if err == nil {
				t.Fatalf("normalizeAddLinkInput(%q) accepted unsafe URL", target)
			}
		})
	}
}

func TestNormalizeAddLinkInputKeepsGenericTargetIDLimit(t *testing.T) {
	_, err := normalizeAddLinkInput(AddLinkInput{
		Relation: "related", TargetType: "knowledge_document", TargetID: strings.Repeat("x", maxTargetIDRunes+1),
	})
	if err == nil {
		t.Fatal("generic target_id over limit was accepted")
	}
}
