package portal

import (
	"errors"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/platform"
)

func TestSlugAndPromptValidation(t *testing.T) {
	err := ValidateSlug("产品答疑")
	var validation *platform.ValidationError
	if !errors.As(err, &validation) || !strings.Contains(validation.Message, "路径不支持中文") {
		t.Fatalf("Chinese slug error = %v, want explicit Chinese path rejection", err)
	}
	if err := ValidateSlug("Qa"); err == nil {
		t.Fatal("uppercase slug unexpectedly passed validation")
	}
	if err := ValidateSlug("qa-agent-2"); err != nil {
		t.Fatalf("valid slug rejected: %v", err)
	}

	prompt := strings.Repeat("规则\n", 21) + "规则"
	if _, _, err := NormalizePrompt(prompt); err == nil {
		t.Fatal("22-line prompt unexpectedly passed validation")
	}
	normalized, digest, err := NormalizePrompt(strings.Repeat("规则\n", 20) + "规则")
	if err != nil {
		t.Fatalf("21-line prompt rejected: %v", err)
	}
	if strings.Contains(normalized, "\r") || len(digest) != 64 {
		t.Fatalf("normalized prompt/digest = %q / %q", normalized, digest)
	}
	if _, again, _ := NormalizePrompt(strings.ReplaceAll(normalized, "\n", "\r\n")); again != digest {
		t.Fatalf("CRLF normalization changed digest: %q != %q", again, digest)
	}
	empty, emptyDigest, err := NormalizePrompt("  \r\n  ")
	if err != nil || empty != "" || emptyDigest != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("empty prompt = %q / %q / %v", empty, emptyDigest, err)
	}
}

func TestPublicationCollectionsAndVisibilityValidation(t *testing.T) {
	links, err := NormalizeQuickLinks([]QuickLink{{Name: " 状态页 ", URL: " https://status.example.com "}})
	if err != nil {
		t.Fatalf("NormalizeQuickLinks() error = %v", err)
	}
	if len(links) != 1 || links[0].Name != "状态页" || links[0].URL != "https://status.example.com" {
		t.Fatalf("normalized links = %+v", links)
	}
	if _, err := NormalizeQuickLinks([]QuickLink{{Name: "bad", URL: "javascript:alert(1)"}}); err == nil {
		t.Fatal("javascript quick link unexpectedly passed validation")
	}
	for _, effort := range []string{"low", "medium", "high"} {
		if _, err := ValidateReasoningEffort(effort); err != nil {
			t.Fatalf("reasoning effort %q rejected: %v", effort, err)
		}
	}
	if _, err := ValidateReasoningEffort("extreme"); err == nil {
		t.Fatal("unknown reasoning effort unexpectedly passed validation")
	}
	if _, err := ValidateVisibility("private"); err == nil {
		t.Fatal("unknown visibility unexpectedly passed validation")
	}
}
