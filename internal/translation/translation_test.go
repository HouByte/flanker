package translation_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/translation"
)

type fakeRepository struct {
	runs []agent.Run
}

func (r *fakeRepository) CreateRun(_ context.Context, run agent.Run, _ outbox.Event) (agent.Run, error) {
	r.runs = append(r.runs, run)
	return run, nil
}

func (r *fakeRepository) GetRun(context.Context, platform.ID) (agent.Run, error) {
	return agent.Run{}, platform.ErrNotFound
}

func (r *fakeRepository) ListRunsBySession(_ context.Context, sessionID platform.ID) ([]agent.Run, error) {
	runs := make([]agent.Run, 0)
	for _, run := range r.runs {
		if run.SessionID != nil && *run.SessionID == sessionID {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

func (r *fakeRepository) ClaimRun(context.Context, string, time.Time) (agent.Run, bool, error) {
	return agent.Run{}, false, nil
}

func (r *fakeRepository) CompleteRun(context.Context, agent.CompleteRunParams) (agent.Run, error) {
	return agent.Run{}, nil
}

func (r *fakeRepository) AppendStep(_ context.Context, step agent.Step) (agent.Step, error) {
	return step, nil
}

func (r *fakeRepository) ListSteps(context.Context, platform.ID) ([]agent.Step, error) {
	return nil, nil
}

func (r *fakeRepository) FailStaleRuns(context.Context, time.Time, time.Time) (int64, error) {
	return 0, nil
}

func (r *fakeRepository) UsageForRun(context.Context, platform.ID) (agent.Usage, error) {
	return agent.Usage{}, nil
}

func newTestService(t *testing.T) (*translation.Service, *fakeRepository, identity.Principal) {
	t.Helper()
	definition := agent.Definition{
		Key:           translation.AgentKey,
		Version:       1,
		Kind:          agent.KindBuiltin,
		Description:   "translation agent",
		SystemPrompt:  "system prompt",
		OutputSchema:  json.RawMessage(`{"type":"object"}`),
		PromptDigest:  "digest",
		ModelPolicy:   agent.ModelPolicy{Slot: "quick"},
		MaxIterations: 4,
		Timeout:       time.Minute,
	}
	registry, err := agent.NewRegistry(definition)
	if err != nil {
		t.Fatalf("agent.NewRegistry() error = %v", err)
	}
	repo := &fakeRepository{}
	service := agent.NewService(repo, registry, platform.NewULIDGenerator(), platform.SystemClock{})
	lexicon, err := translation.DefaultLexicon()
	if err != nil {
		t.Fatalf("DefaultLexicon() error = %v", err)
	}
	principal := identity.Principal{
		Actor: identity.Actor{Type: identity.ActorUser, ID: "user-1"},
	}
	principal.User.ID = platform.ID("01J0000000000000000000000B")
	return translation.NewService(service, lexicon), repo, principal
}

func TestTranslateRequestValidation(t *testing.T) {
	valid := translation.TranslateRequest{
		Segments:   []translation.Segment{{ID: "s1", Text: "Install the driver."}},
		SourceLang: "auto",
		TargetLang: "zh-Hans",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	duplicate := valid
	duplicate.Segments = []translation.Segment{{ID: "s1", Text: "a"}, {ID: "s1", Text: "b"}}
	if err := duplicate.Validate(); err == nil {
		t.Fatal("Validate() must reject duplicate segment ids")
	}

	missingTarget := valid
	missingTarget.TargetLang = ""
	if err := missingTarget.Validate(); err == nil {
		t.Fatal("Validate() must reject a missing target language")
	}

	badPhonetic := valid
	badPhonetic.Phonetic = "karaoke"
	if err := badPhonetic.Validate(); err == nil {
		t.Fatal("Validate() must reject an unsupported phonetic mode")
	}

	badPreserve := valid
	badPreserve.Preserve = []string{"binary"}
	if err := badPreserve.Validate(); err == nil {
		t.Fatal("Validate() must reject an unsupported preserve mode")
	}

	noSegments := valid
	noSegments.Segments = nil
	if err := noSegments.Validate(); err == nil {
		t.Fatal("Validate() must reject a request without segments")
	}
}

func TestLexiconLookupOnlyAcceptsSingleTerms(t *testing.T) {
	service, repo, _ := newTestService(t)
	entry, found := service.Lookup("en", "zh-Hans", "driver")
	if !found {
		t.Fatal("driver must be part of the high frequency lexicon")
	}
	if entry.Translation == "" {
		t.Fatal("lexicon entry must carry a translation")
	}
	if len(repo.runs) != 0 {
		t.Fatal("a lexicon lookup must not create a run")
	}

	request := translation.LookupRequest{Term: "install the driver", SourceLang: "en", TargetLang: "zh-Hans"}
	if err := request.Validate(); err == nil {
		t.Fatal("LookupRequest.Validate() must reject a sentence")
	}

	_, found = service.Lookup("en", "zh-Hans", "uncommon-term")
	if found {
		t.Fatal("an unknown term must not be found")
	}
}

func TestLexiconEmbedsHighFrequencyWords(t *testing.T) {
	service, repo, _ := newTestService(t)

	entry, found := service.Lookup("en", "zh-Hans", "apple")
	if !found {
		t.Fatal("apple must be part of the embedded high frequency lexicon")
	}
	if !strings.Contains(entry.Translation, "苹果") {
		t.Fatalf("apple translation = %q, want a Chinese gloss", entry.Translation)
	}
	if len(repo.runs) != 0 {
		t.Fatal("a high frequency lexicon hit must not create a run")
	}

	reverse, found := service.Lookup("zh-Hans", "en", "苹果")
	if !found || reverse.Translation != "apple" {
		t.Fatalf("苹果 lookup = %+v (found %v), want apple", reverse, found)
	}

	curated, found := service.Lookup("en", "zh-Hans", "driver")
	if !found || curated.Translation != "驱动程序" {
		t.Fatalf("driver lookup = %+v (found %v), want the curated computing term", curated, found)
	}

	if size := service.Lexicon().Size(); size < 8000 {
		t.Fatalf("lexicon size = %d, want the embedded high frequency dictionary", size)
	}
}

func TestFacadeAnswersKnownWordsLocally(t *testing.T) {
	service, repo, principal := newTestService(t)
	facade := translation.NewFacade(service, service.Lexicon())

	outcome, err := facade.Translate(context.Background(), principal, translation.FacadeRequest{
		Text:       "driver",
		SourceLang: "en",
		TargetLang: "zh-Hans",
	})
	if err != nil {
		t.Fatalf("Translate() error = %v", err)
	}
	if outcome.Source != translation.OutcomeLexicon {
		t.Fatalf("outcome = %q, want the local lexicon", outcome.Source)
	}
	if outcome.Entry == nil || outcome.Entry.Translation == "" {
		t.Fatal("a local hit must return the lexicon entry")
	}
	if len(repo.runs) != 0 {
		t.Fatal("a local lexicon hit must not create a run")
	}
}

func TestFacadeRoutesUnknownWordsToTheAgent(t *testing.T) {
	service, repo, principal := newTestService(t)
	facade := translation.NewFacade(service, service.Lexicon())

	outcome, err := facade.Translate(context.Background(), principal, translation.FacadeRequest{
		Text:       "quixotic",
		SourceLang: "en",
		TargetLang: "zh-Hans",
	})
	if err != nil {
		t.Fatalf("Translate() error = %v", err)
	}
	if outcome.Source != translation.OutcomeAgent {
		t.Fatalf("outcome = %q, want the translation agent", outcome.Source)
	}
	if len(repo.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(repo.runs))
	}
	if repo.runs[0].AgentKey != translation.AgentKey {
		t.Fatalf("agent key = %q, want %q", repo.runs[0].AgentKey, translation.AgentKey)
	}
}

func TestFacadeRoutesSentencesToTheAgent(t *testing.T) {
	service, repo, principal := newTestService(t)
	facade := translation.NewFacade(service, service.Lexicon())

	outcome, err := facade.Translate(context.Background(), principal, translation.FacadeRequest{
		Text:       "cache the driver",
		SourceLang: "en",
		TargetLang: "zh-Hans",
	})
	if err != nil {
		t.Fatalf("Translate() error = %v", err)
	}
	if outcome.Source != translation.OutcomeAgent {
		t.Fatalf("outcome = %q, want the translation agent", outcome.Source)
	}
	if outcome.Entry != nil {
		t.Fatal("a sentence must not be answered with concatenated lexicon entries")
	}
	if len(repo.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(repo.runs))
	}
}

func TestFacadeForcesASecondAgentRunAfterALocalHit(t *testing.T) {
	service, repo, principal := newTestService(t)
	facade := translation.NewFacade(service, service.Lexicon())

	local, err := facade.Translate(context.Background(), principal, translation.FacadeRequest{
		Text:       "driver",
		SourceLang: "en",
		TargetLang: "zh-Hans",
	})
	if err != nil {
		t.Fatalf("Translate(local) error = %v", err)
	}
	if local.Source != translation.OutcomeLexicon {
		t.Fatalf("outcome = %q, want the local lexicon", local.Source)
	}
	if len(repo.runs) != 0 {
		t.Fatal("a local lexicon hit must not create a run")
	}

	second, err := facade.Translate(context.Background(), principal, translation.FacadeRequest{
		Text:       "driver",
		SourceLang: "en",
		TargetLang: "zh-Hans",
		Mode:       translation.ModeForceAgent,
	})
	if err != nil {
		t.Fatalf("Translate(second) error = %v", err)
	}
	if second.Source != translation.OutcomeAgent {
		t.Fatalf("outcome = %q, want the translation agent", second.Source)
	}
	if len(repo.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(repo.runs))
	}
}

func TestTranslationOutputValidatorChecksSegmentCoverage(t *testing.T) {
	request := translation.TranslateRequest{
		Segments:   []translation.Segment{{ID: "s1", Text: "Install the driver."}},
		SourceLang: "auto",
		TargetLang: "zh-Hans",
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	ctx := agent.WithRunInput(context.Background(), input)

	valid := json.RawMessage(`{"source_lang":"en","target_lang":"zh-Hans","segments":[{"id":"s1","source_text":"Install the driver.","translated_text":"安装驱动程序。"}]}`)
	if err := translation.ValidateOutput(ctx, valid); err != nil {
		t.Fatalf("ValidateOutput() error = %v", err)
	}

	missing := json.RawMessage(`{"source_lang":"en","target_lang":"zh-Hans","segments":[]}`)
	if err := translation.ValidateOutput(ctx, missing); err == nil {
		t.Fatal("ValidateOutput() must reject a missing segment result")
	}

	empty := json.RawMessage(`{"source_lang":"en","target_lang":"zh-Hans","segments":[{"id":"s1","source_text":"Install the driver.","translated_text":"  "}]}`)
	if err := translation.ValidateOutput(ctx, empty); err == nil {
		t.Fatal("ValidateOutput() must reject an empty translation")
	}

	unknown := json.RawMessage(`{"source_lang":"en","target_lang":"zh-Hans","segments":[{"id":"s9","source_text":"x","translated_text":"y"}]}`)
	if err := translation.ValidateOutput(ctx, unknown); err == nil {
		t.Fatal("ValidateOutput() must reject an unknown segment id")
	}
}
