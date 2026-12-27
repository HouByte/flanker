package translation

import (
	"context"
	"errors"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

// errEmptyText marks a translation request without any text.
var errEmptyText = errors.New("text is required")

// Service submits translation runs and reads the local lexicon.
type Service struct {
	agents  *agent.Service
	lexicon *Lexicon
}

// NewService creates the translation service.
func NewService(agents *agent.Service, lexicon *Lexicon) *Service {
	return &Service{agents: agents, lexicon: lexicon}
}

// Lexicon returns the local high frequency lexicon.
func (s *Service) Lexicon() *Lexicon {
	if s == nil {
		return nil
	}
	return s.lexicon
}

// Translate validates the request and submits one translation agent run.
//
// The service never calls a model directly. The submitted run is executed by
// the agent worker through the built-in translation agent.
func (s *Service) Translate(
	ctx context.Context,
	principal identity.Principal,
	request TranslateRequest,
	requestID string,
) (agent.Run, error) {
	if s == nil || s.agents == nil {
		return agent.Run{}, errors.New("translation service is not configured")
	}
	if err := request.Validate(); err != nil {
		return agent.Run{}, err
	}
	input, err := encodeRequest(request)
	if err != nil {
		return agent.Run{}, err
	}
	return s.agents.Submit(ctx, agent.SubmitRequest{
		AgentKey:  AgentKey,
		Input:     input,
		Initiator: principal.Actor,
		RequestID: requestID,
	})
}

// Lookup returns one exact lexicon entry for a single term.
func (s *Service) Lookup(sourceLang, targetLang, term string) (Entry, bool) {
	if s == nil {
		return Entry{}, false
	}
	return s.lexicon.Lookup(sourceLang, targetLang, term)
}

// LookupRequest describes one local lexicon query.
type LookupRequest struct {
	Term       string `json:"term"`
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
}

// Validate checks that the lookup targets one single term.
func (r LookupRequest) Validate() error {
	if strings.TrimSpace(r.Term) == "" {
		return platform.NewValidation("term", "required", "term is required")
	}
	if strings.ContainsAny(r.Term, " \t\r\n") {
		return platform.NewValidation("term", "invalid", "term must be a single word")
	}
	if err := validateLanguage("source_lang", r.SourceLang, true); err != nil {
		return err
	}
	return validateLanguage("target_lang", r.TargetLang, false)
}

// LookupResult is the outcome of one local lexicon query.
type LookupResult struct {
	Found       bool   `json:"found"`
	Term        string `json:"term"`
	Translation string `json:"translation,omitempty"`
	SourceLang  string `json:"source_lang"`
	TargetLang  string `json:"target_lang"`
	Note        string `json:"note,omitempty"`
}
