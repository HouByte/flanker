package translation

import (
	"context"
	"errors"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/identity"
)

// Mode selects the translation path of the facade.
type Mode string

const (
	// ModeAuto routes a single word to the local lexicon first and falls back
	// to the translation agent. Sentences always go to the translation agent.
	ModeAuto Mode = "auto"
	// ModeForceAgent always creates a translation agent run. It is the explicit
	// second translation of a term that the local lexicon already resolved.
	ModeForceAgent Mode = "agent"
)

// OutcomeSource names the path that produced a translation outcome.
type OutcomeSource string

const (
	// OutcomeLexicon means the local lexicon answered without a model call.
	OutcomeLexicon OutcomeSource = "lexicon"
	// OutcomeAgent means a translation agent run was created.
	OutcomeAgent OutcomeSource = "agent"
)

// FacadeRequest is one translation request of the facade.
type FacadeRequest struct {
	Text       string
	SourceLang string
	TargetLang string
	Domain     string
	Mode       Mode
}

// Outcome is the result of one facade translation.
type Outcome struct {
	Source OutcomeSource
	Entry  *Entry
	Run    *agent.Run
}

// Facade routes one input to the local lexicon or to the translation agent.
type Facade struct {
	service *Service
	lexicon *Lexicon
}

// NewFacade creates the translation facade.
func NewFacade(service *Service, lexicon *Lexicon) *Facade {
	return &Facade{service: service, lexicon: lexicon}
}

// Translate resolves one request according to the routing rules.
//
// A single word that the lexicon knows is answered locally without a model
// call. A single word that the lexicon does not know and every sentence are
// translated by the built-in translation agent.
func (f *Facade) Translate(
	ctx context.Context,
	principal identity.Principal,
	request FacadeRequest,
) (Outcome, error) {
	if f == nil || f.service == nil {
		return Outcome{}, errors.New("translation facade is not configured")
	}
	text := strings.TrimSpace(request.Text)
	if text == "" {
		return Outcome{}, errEmptyText
	}
	if request.Mode == ModeForceAgent {
		run, err := f.service.Translate(ctx, principal, TranslateRequest{
			Segments:   []Segment{{ID: "s1", Text: text}},
			SourceLang: request.SourceLang,
			TargetLang: request.TargetLang,
			Domain:     request.Domain,
		}, "")
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{Source: OutcomeAgent, Run: &run}, nil
	}
	if isSingleTerm(text) {
		if entry, ok := f.lexicon.Lookup(request.SourceLang, request.TargetLang, text); ok {
			return Outcome{Source: OutcomeLexicon, Entry: &entry}, nil
		}
	}
	run, err := f.service.Translate(ctx, principal, TranslateRequest{
		Segments:   []Segment{{ID: "s1", Text: text}},
		SourceLang: request.SourceLang,
		TargetLang: request.TargetLang,
		Domain:     request.Domain,
	}, "")
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Source: OutcomeAgent, Run: &run}, nil
}

// isSingleTerm reports whether the text is one word without whitespace.
func isSingleTerm(text string) bool {
	return !strings.ContainsAny(text, " \t\r\n")
}
