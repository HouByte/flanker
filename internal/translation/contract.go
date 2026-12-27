// Package translation owns the translation domain: input validation, the local
// high frequency lexicon, and the thin adapter that submits translation runs
// to the built-in translation agent.
//
// The package never calls a model provider, Eino, or the model factory. Its
// only model path is the built-in translation agent run it submits.
package translation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/HouByte/flanker/internal/platform"
)

// Capability names of the translation domain.
const (
	// CapabilityTranslate submits one translation run to the built-in agent.
	CapabilityTranslate = "translation.translate"
	// CapabilityLexiconLookup reads one entry from the local lexicon.
	CapabilityLexiconLookup = "translation.lexicon.lookup"
)

const (
	// MaxSegmentLength bounds the text of one segment.
	MaxSegmentLength = 4000
	// MaxSegments bounds the number of segments of one request.
	MaxSegments = 32
	// MaxTotalTextLength bounds the total text of one request.
	MaxTotalTextLength = 20000
)

// Supported phonetic modes.
const (
	PhoneticNone   = "none"
	PhoneticSource = "source"
	PhoneticTarget = "target"
	PhoneticBoth   = "both"
)

// Supported preservation modes.
const (
	PreserveMarkdown = "markdown"
	PreserveCode     = "code"
	PreservePlain    = "plain"
)

// SourceLangAuto requests automatic source language detection.
const SourceLangAuto = "auto"

var languageCodePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{2,8})*$`)

// Segment is one translatable fragment.
type Segment struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// GlossaryEntry is one caller supplied term mapping.
type GlossaryEntry struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// TranslateRequest is the domain input of one translation.
type TranslateRequest struct {
	Segments   []Segment       `json:"segments"`
	SourceLang string          `json:"source_lang"`
	TargetLang string          `json:"target_lang"`
	Domain     string          `json:"domain,omitempty"`
	Glossary   []GlossaryEntry `json:"glossary,omitempty"`
	Phonetic   string          `json:"phonetic,omitempty"`
	Preserve   []string        `json:"preserve,omitempty"`
}

// SegmentResult is one translated fragment of the agent output.
type SegmentResult struct {
	ID             string    `json:"id"`
	SourceText     string    `json:"source_text"`
	TranslatedText string    `json:"translated_text"`
	TargetPhonetic *Phonetic `json:"target_phonetic,omitempty"`
}

// Phonetic is the optional phonetic transcription of a translated segment.
type Phonetic struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// TranslationResult is the structured output of the built-in translation agent.
type TranslationResult struct {
	SourceLang string          `json:"source_lang"`
	TargetLang string          `json:"target_lang"`
	Segments   []SegmentResult `json:"segments"`
}

// Validate checks the translation input and returns the first violation.
func (r TranslateRequest) Validate() error {
	if len(r.Segments) == 0 {
		return platform.NewValidation("segments", "required", "at least one segment is required")
	}
	if len(r.Segments) > MaxSegments {
		return platform.NewValidation("segments", "too_many", fmt.Sprintf("at most %d segments are allowed", MaxSegments))
	}
	seen := make(map[string]struct{}, len(r.Segments))
	total := 0
	for index, segment := range r.Segments {
		if strings.TrimSpace(segment.ID) == "" {
			return platform.NewValidation("segments", "invalid_id", "segment id is required")
		}
		if _, exists := seen[segment.ID]; exists {
			return platform.NewValidation("segments", "duplicate_id", "segment ids must be unique")
		}
		seen[segment.ID] = struct{}{}
		if len(segment.Text) > MaxSegmentLength {
			return platform.NewValidation("segments", "too_long", fmt.Sprintf("segment %d exceeds the maximum length", index))
		}
		total += len([]rune(segment.Text))
	}
	if total > MaxTotalTextLength {
		return platform.NewValidation("segments", "too_long", "the request text exceeds the maximum length")
	}
	if err := validateLanguage("source_lang", r.SourceLang, true); err != nil {
		return err
	}
	if err := validateLanguage("target_lang", r.TargetLang, false); err != nil {
		return err
	}
	if r.Phonetic != "" {
		switch r.Phonetic {
		case PhoneticNone, PhoneticSource, PhoneticTarget, PhoneticBoth:
		default:
			return platform.NewValidation("phonetic", "invalid", "phonetic mode is not supported")
		}
	}
	for _, mode := range r.Preserve {
		switch mode {
		case PreserveMarkdown, PreserveCode, PreservePlain:
		default:
			return platform.NewValidation("preserve", "invalid", "preserve mode is not supported")
		}
	}
	for _, entry := range r.Glossary {
		if strings.TrimSpace(entry.Source) == "" || strings.TrimSpace(entry.Target) == "" {
			return platform.NewValidation("glossary", "invalid", "glossary entries require a source and a target")
		}
	}
	return nil
}

// translatableSegments returns the segments that are sent to the model.
func (r TranslateRequest) translatableSegments() []Segment {
	segments := make([]Segment, 0, len(r.Segments))
	for _, segment := range r.Segments {
		if strings.TrimSpace(segment.Text) == "" {
			continue
		}
		segments = append(segments, segment)
	}
	return segments
}

func validateLanguage(field, value string, allowAuto bool) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return platform.NewValidation(field, "required", "language code is required")
	}
	if allowAuto && strings.EqualFold(trimmed, SourceLangAuto) {
		return nil
	}
	if !languageCodePattern.MatchString(trimmed) {
		return platform.NewValidation(field, "invalid", "language code is not supported")
	}
	return nil
}

// decodeRequest decodes one translation request payload.
func decodeRequest(raw json.RawMessage) (TranslateRequest, error) {
	var request TranslateRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return TranslateRequest{}, platform.NewValidation("body", "invalid", "request body is not valid JSON")
	}
	return request, nil
}
