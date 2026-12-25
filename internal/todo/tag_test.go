package todo

import (
	"errors"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/platform"
)

func TestNormalizeTagName(t *testing.T) {
	tests := []struct {
		raw  string
		name string
		key  string
	}{
		{raw: "  #  Work   Items  ", name: "Work Items", key: "work items"},
		{raw: "＃ＷＯＲＫ", name: "WORK", key: "work"},
		{raw: "Straße", name: "Straße", key: "strasse"},
		{raw: "##桌面 项目", name: "桌面 项目", key: "桌面 项目"},
	}
	for _, tt := range tests {
		name, key, err := NormalizeTagName(tt.raw)
		if err != nil {
			t.Fatalf("NormalizeTagName(%q) error = %v", tt.raw, err)
		}
		if name != tt.name || key != tt.key {
			t.Fatalf("NormalizeTagName(%q) = %q/%q, want %q/%q", tt.raw, name, key, tt.name, tt.key)
		}
	}

	if _, _, err := NormalizeTagName(strings.Repeat("x", MaxTagNameRunes)); err != nil {
		t.Fatalf("NormalizeTagName(max length) error = %v", err)
	}
	for _, raw := range []string{"", " # ", strings.Repeat("x", MaxTagNameRunes+1), string([]byte{0xff}), "a\x00b"} {
		if _, _, err := NormalizeTagName(raw); err == nil || !errors.Is(err, platform.ErrValidation) {
			t.Fatalf("NormalizeTagName(%q) error = %v, want validation error", raw, err)
		}
	}
}

func TestParseQuickCreate(t *testing.T) {
	result, err := ParseQuickCreate("  写周报   #工作  #Urgent, #工作  ")
	if err != nil {
		t.Fatalf("ParseQuickCreate() error = %v", err)
	}
	if result.Title != "写周报" {
		t.Fatalf("Title = %q, want 写周报", result.Title)
	}
	if len(result.Tags) != 2 {
		t.Fatalf("Tags = %+v, want 2 deduplicated tags", result.Tags)
	}
	if result.Tags[0].Name != "工作" || result.Tags[0].NormalizedKey != "工作" {
		t.Fatalf("first tag = %+v", result.Tags[0])
	}
	if result.Tags[1].Name != "Urgent" || result.Tags[1].NormalizedKey != "urgent" {
		t.Fatalf("second tag = %+v", result.Tags[1])
	}

	fullwidth, err := ParseQuickCreate("Ｐｌａｎ ｔａｓｋｓ ＃Ｄａｉｌｙ")
	if err != nil {
		t.Fatalf("ParseQuickCreate() fullwidth error = %v", err)
	}
	if fullwidth.Title != "Ｐｌａｎ ｔａｓｋｓ" {
		t.Fatalf("Title = %q, want fullwidth non-tag text preserved", fullwidth.Title)
	}
	if len(fullwidth.Tags) != 1 || fullwidth.Tags[0].Name != "Daily" {
		t.Fatalf("Tags = %+v, want Daily", fullwidth.Tags)
	}

	if _, err := ParseQuickCreate("#one #two"); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("ParseQuickCreate() empty title error = %v, want validation error", err)
	}
	if _, err := ParseQuickCreate("   "); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("ParseQuickCreate() whitespace error = %v, want validation error", err)
	}
}

func TestNormalizeSearchTerms(t *testing.T) {
	terms, err := NormalizeSearchTerms("  Dashboard   桌面管理 ")
	if err != nil {
		t.Fatalf("NormalizeSearchTerms() error = %v", err)
	}
	if len(terms) != 2 || terms[0] != "dashboard" || terms[1] != "桌面管理" {
		t.Fatalf("terms = %#v", terms)
	}
}

func TestParseTagNameCategoriesAndColors(t *testing.T) {
	parsed, err := ParseTagName(" 里程碑 :: v48 ")
	if err != nil {
		t.Fatalf("ParseTagName(category) error = %v", err)
	}
	if parsed.Name != "里程碑::v48" || parsed.NormalizedKey != "里程碑::v48" ||
		parsed.CategoryName != "里程碑" || parsed.CategoryKey != "里程碑" || parsed.Value != "v48" {
		t.Fatalf("ParseTagName(category) = %+v", parsed)
	}
	for _, raw := range []string{"a::", "::b", "a::b::c"} {
		if _, err := ParseTagName(raw); !errors.Is(err, platform.ErrValidation) {
			t.Fatalf("ParseTagName(%q) error = %v, want validation error", raw, err)
		}
	}
	color, err := RandomTagColor()
	if err != nil {
		t.Fatalf("RandomTagColor() error = %v", err)
	}
	if _, err := NormalizeTagColor(color); err != nil {
		t.Fatalf("NormalizeTagColor(%q) error = %v", color, err)
	}
	if normalized, err := NormalizeTagColor("#b85c75"); err != nil || normalized != "#B85C75" {
		t.Fatalf("NormalizeTagColor(lowercase) = %q, %v", normalized, err)
	}
	if _, err := NormalizeTagColor("#12345"); err == nil {
		t.Fatal("NormalizeTagColor(short) should fail")
	}
}
