package provider

import (
	"context"
	"net/http"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

// Option configures provider operations.
type Option func(*Service)

// WithCatalogLister overrides the remote catalog reader.
func WithCatalogLister(lister CatalogLister) Option {
	return func(service *Service) {
		service.catalog = lister
	}
}

// WithVerifier overrides the runtime compatibility verifier.
func WithVerifier(verifier Verifier) Option {
	return func(service *Service) {
		service.verifier = verifier
	}
}

// WithHTTPClient overrides the HTTP client used by the default catalog lister.
func WithHTTPClient(client *http.Client) Option {
	return func(service *Service) {
		service.httpClient = client
		service.catalog = NewHTTPCatalogLister(client)
	}
}

// Service implements catalog sync and explicit binding verification.
type Service struct {
	repo       model.Repository
	resolver   *einoruntime.Resolver
	factory    *einoruntime.Factory
	catalog    CatalogLister
	verifier   Verifier
	httpClient *http.Client
	ids        platform.Generator
	clock      platform.Clock
}

// NewService wires a provider service over the shared model repository and secret store.
func NewService(
	repo model.Repository,
	secrets secret.Store,
	ids platform.Generator,
	clock platform.Clock,
	options ...Option,
) *Service {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if clock == nil {
		clock = platform.SystemClock{}
	}
	factory := einoruntime.NewFactory(repo)
	service := &Service{
		repo:       repo,
		resolver:   einoruntime.NewResolver(repo, secrets),
		factory:    factory,
		catalog:    NewHTTPCatalogLister(nil),
		verifier:   NewEinoVerifier(factory),
		httpClient: &http.Client{Timeout: 30 * time.Second},
		ids:        ids,
		clock:      clock,
	}
	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	return service
}

// RuntimeFactory returns the shared Eino runtime factory.
func (s *Service) RuntimeFactory() *einoruntime.Factory {
	if s == nil {
		return nil
	}
	return s.factory
}

// ChatModelForSlot resolves a usage slot and returns a ready runtime instance.
func (s *Service) ChatModelForSlot(ctx context.Context, slot model.SlotKey) (einomodel.ToolCallingChatModel, error) {
	if s == nil || s.resolver == nil || s.factory == nil {
		return nil, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	target, err := s.resolver.ResolveSlot(ctx, slot)
	if err != nil {
		return nil, err
	}
	return s.factory.ChatModel(ctx, target)
}

// ChatModelForBinding resolves a verified binding and returns a runtime instance.
func (s *Service) ChatModelForBinding(ctx context.Context, bindingID platform.ID) (einomodel.ToolCallingChatModel, error) {
	if s == nil || s.resolver == nil || s.factory == nil {
		return nil, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	target, err := s.resolver.ResolveBinding(ctx, bindingID)
	if err != nil {
		return nil, err
	}
	return s.factory.ChatModel(ctx, target)
}

// ResolveSlotTarget resolves a usage slot into a runtime target.
func (s *Service) ResolveSlotTarget(ctx context.Context, slotKey model.SlotKey) (einoruntime.Target, error) {
	if s == nil || s.resolver == nil {
		return einoruntime.Target{}, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	return s.resolver.ResolveSlot(ctx, slotKey)
}

// ResolveBindingTarget resolves one model binding into a runtime target.
func (s *Service) ResolveBindingTarget(ctx context.Context, bindingID platform.ID) (einoruntime.Target, error) {
	if s == nil || s.resolver == nil {
		return einoruntime.Target{}, platform.NewValidation("model_runtime", "unconfigured", "model runtime is not configured")
	}
	return s.resolver.ResolveBinding(ctx, bindingID)
}

// SyncCatalog fetches and caches the remote catalog for one connection.
func (s *Service) SyncCatalog(ctx context.Context, connectionID platform.ID, upstreamFormat string) (model.ProviderCatalogCache, error) {
	if s == nil || s.repo == nil {
		return model.ProviderCatalogCache{}, platform.NewValidation("provider", "unconfigured", "provider service is required")
	}
	if s.catalog == nil {
		return model.ProviderCatalogCache{}, platform.NewValidation("provider", "unavailable", "catalog lister is not configured")
	}
	target, err := s.resolver.ResolveConnection(ctx, connectionID, upstreamFormat)
	if err != nil {
		return model.ProviderCatalogCache{}, err
	}
	models, err := s.catalog.ListModels(ctx, target)
	if err != nil {
		return model.ProviderCatalogCache{}, err
	}
	cache := model.ProviderCatalogCache{
		ConnectionID: connectionID,
		Models:       normalizeRemoteModels(target.ProviderKey, models),
		SyncedAt:     platform.NormalizeTime(s.clock.Now()),
		Revision:     platform.InitialRevision,
	}
	return s.repo.SaveProviderCatalogCache(ctx, model.SaveProviderCatalogCacheParams{Cache: cache})
}

// VerifyBinding records one complete verification run and updates both records.
func (s *Service) VerifyBinding(
	ctx context.Context,
	connectionID, bindingID platform.ID,
) (model.VerificationOutcome, error) {
	if s == nil || s.repo == nil {
		return model.VerificationOutcome{}, platform.NewValidation("provider", "unconfigured", "provider service is required")
	}
	connection, err := s.repo.GetConnection(ctx, connectionID)
	if err != nil {
		return model.VerificationOutcome{}, err
	}
	binding, err := s.repo.GetBinding(ctx, bindingID)
	if err != nil {
		return model.VerificationOutcome{}, err
	}
	if binding.ConnectionID != connectionID {
		return model.VerificationOutcome{}, platform.NewValidation("model_binding_id", "mismatch", "model_binding_id does not belong to the connection")
	}
	if !connection.Enabled {
		return model.VerificationOutcome{}, platform.NewValidation("connection_id", "connection_disabled", "connection is disabled")
	}
	if s.ids == nil {
		return model.VerificationOutcome{}, platform.NewValidation("id", "unavailable", "verification ID generator is required")
	}
	runID, err := s.ids.NewID()
	if err != nil {
		return model.VerificationOutcome{}, platform.NewValidation("id", "unavailable", "verification run ID could not be generated")
	}

	startedAt := platform.NormalizeTime(s.clock.Now())
	connectionExpected := connection.Revision
	bindingExpected := binding.Revision
	connection.VerifyStatus = model.VerifyStatusVerifying
	connection.LastErrorCode = nil
	connection.UpdatedAt = startedAt
	connection.Revision = connection.Revision.Next()
	binding.VerifyStatus = model.VerifyStatusVerifying
	binding.UpdatedAt = startedAt
	binding.Revision = binding.Revision.Next()

	connection, binding, err = s.repo.UpdateVerificationState(ctx, model.UpdateVerificationStateParams{
		ConnectionID:               connectionID,
		BindingID:                  bindingID,
		ExpectedConnectionRevision: connectionExpected,
		ExpectedBindingRevision:    bindingExpected,
		Connection:                 connection,
		Binding:                    binding,
	})
	if err != nil {
		return model.VerificationOutcome{}, err
	}

	result := s.verify(ctx, connection, binding)
	if metadata, ok := catalog.LookupModelMetadata(connection.ProviderKey, binding.RemoteModelID); ok {
		if metadata.ContextWindow > 0 {
			binding.ContextWindow = metadata.ContextWindow
		}
		if metadata.MaxOutputTokens > 0 {
			binding.MaxOutputTokens = metadata.MaxOutputTokens
		}
		binding.SupportsVision = metadata.SupportsVision
		if len(metadata.Capabilities) > 0 {
			binding.Capabilities = append([]string(nil), metadata.Capabilities...)
		}
	}
	finishedAt := platform.NormalizeTime(s.clock.Now())

	connectionExpected = connection.Revision
	bindingExpected = binding.Revision
	connection.VerifyStatus = result.Status
	connection.LastVerifiedAt = &finishedAt
	connection.LastErrorCode = result.ErrorCode
	connection.UpdatedAt = finishedAt
	connection.Revision = connection.Revision.Next()
	binding.VerifyStatus = result.Status
	binding.LastVerifiedAt = &finishedAt
	binding.SupportsTools = result.SupportsTools
	binding.SupportsStream = result.SupportsStream
	binding.UpdatedAt = finishedAt
	binding.Revision = binding.Revision.Next()
	if result.ResolvedBaseURL != "" {
		resolved := result.ResolvedBaseURL
		binding.ResolvedBaseURL = &resolved
	}

	bindingIDCopy := bindingID
	run := model.VerificationRun{
		ID:             runID,
		ConnectionID:   connectionID,
		BindingID:      &bindingIDCopy,
		UpstreamFormat: model.EffectiveUpstreamFormat(binding),
		Status:         result.Status,
		ErrorCode:      result.ErrorCode,
		LatencyMs:      result.LatencyMs,
		Checks:         result.Checks,
		CheckedAt:      finishedAt,
		Revision:       platform.InitialRevision,
	}
	recorded, err := s.repo.CompleteVerification(ctx, model.CompleteVerificationParams{
		ConnectionID:               connectionID,
		BindingID:                  bindingID,
		ExpectedConnectionRevision: connectionExpected,
		ExpectedBindingRevision:    bindingExpected,
		Connection:                 connection,
		Binding:                    binding,
		Run:                        run,
	})
	if err != nil {
		return model.VerificationOutcome{}, err
	}
	return model.VerificationOutcome{Connection: connection, Binding: binding, Run: recorded}, nil
}

func (s *Service) verify(
	ctx context.Context,
	connection model.Connection,
	binding model.Binding,
) model.VerificationResult {
	format := model.EffectiveUpstreamFormat(binding)
	if !model.RuntimeFormatSupported(format) {
		code := einoruntime.ErrorCodeFormatUnsupported
		if format == catalog.FormatResponses {
			code = einoruntime.ErrorCodeResponsesUnsupported
		}
		return syntheticFailure(model.VerifyStatusUnsupported, code)
	}
	if s.verifier == nil {
		return syntheticFailure(model.VerifyStatusFailed, "verifier_unavailable")
	}
	target, err := s.resolver.ResolveCandidateBinding(ctx, binding.ID)
	if err != nil {
		info := einoruntime.ClassifyError(err)
		return syntheticFailure(info.VerifyStatus(), info.Code)
	}
	result, err := s.verifier.Verify(ctx, target)
	if err != nil {
		info := einoruntime.ClassifyError(err)
		return syntheticFailure(info.VerifyStatus(), info.Code)
	}
	if result.ResolvedBaseURL == "" {
		result.ResolvedBaseURL = target.BaseURL
	}
	return result
}

func syntheticFailure(status model.VerifyStatus, code string) model.VerificationResult {
	if code == "" {
		code = einoruntime.ErrorCodeUpstreamError
	}
	checks := make([]model.VerificationCheck, 0, 3)
	for _, stage := range []string{"connectivity", "stream", "tool_call"} {
		stageCode := code
		checks = append(checks, model.VerificationCheck{
			Stage:     stage,
			Status:    status,
			ErrorCode: &stageCode,
		})
	}
	return model.VerificationResult{
		Status:    status,
		ErrorCode: &code,
		Checks:    checks,
	}
}

var _ model.CatalogSyncer = (*Service)(nil)
var _ model.BindingVerifier = (*Service)(nil)
