package core

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/agent/worker"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/explore"
	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/portal"
	"github.com/HouByte/flanker/internal/reminder"
	"github.com/HouByte/flanker/internal/secret"
	"github.com/HouByte/flanker/internal/storage/sqlite"
	"github.com/HouByte/flanker/internal/todo"
	"github.com/HouByte/flanker/internal/translation"
	"github.com/HouByte/flanker/prompts"
)

const (
	// DefaultEventMergeWindow bounds how long Todo events are coalesced before UI emission.
	DefaultEventMergeWindow = 40 * time.Millisecond
	// DefaultReminderInterval is the default scheduler scan cadence.
	DefaultReminderInterval = time.Second
	// DefaultOutboxPollInterval is the fallback dispatching cadence.
	DefaultOutboxPollInterval = 100 * time.Millisecond
	// DefaultOutboxBatchSize is the number of pending events read per poll.
	DefaultOutboxBatchSize = 100
	// DefaultReminderBatchSize is the number of due occurrences drained per scan.
	DefaultReminderBatchSize = 100
)

type lifecycleState uint8

const (
	lifecycleNew lifecycleState = iota
	lifecycleStarting
	lifecycleRunning
	lifecycleStopping
	lifecycleStopped
)

// Options overrides core clocks, event timing, and authorization behavior.
type Options struct {
	Clock                platform.Clock
	IDs                  platform.Generator
	Logger               *slog.Logger
	Scopes               gateway.ScopeResolver
	EventMergeWindow     time.Duration
	OutboxPollInterval   time.Duration
	OutboxBatchSize      int
	ReminderInterval     time.Duration
	ReminderBatchSize    int
	ExtraDefinitions     []capability.Definition
	Secrets              secret.Store
	ModelProviderOptions []provider.Option
}

// Core owns the local database, capability gateway, event dispatcher, and reminder scheduler.
type Core struct {
	db                  *sqlite.DB
	principal           identity.Principal
	gateway             *gateway.Gateway
	outbox              *sqlite.OutboxStore
	merger              *eventstream.Merger
	scanner             *reminder.Scanner
	logger              *slog.Logger
	clock               platform.Clock
	modelProvider       *provider.Service
	agentService        *agent.Service
	portalService       *portal.Service
	portalVisitorSecret []byte
	agentWorker         *worker.Worker

	pollInterval     time.Duration
	outboxBatchSize  int
	reminderInterval time.Duration

	startupHook func(context.Context) error

	lifecycleMu sync.Mutex
	state       lifecycleState
	stopDone    chan struct{}
	stopErr     error
	cancel      context.CancelFunc
	wg          sync.WaitGroup
}

// Open configures SQLite, applies migrations, bootstraps the local owner, and builds the core.
func Open(ctx context.Context, cfg config.Config, options Options) (*Core, error) {
	if err := cfg.EnsureDataDir(); err != nil {
		return nil, err
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if options.IDs == nil {
		options.IDs = platform.NewULIDGenerator()
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if goruntime.GOOS == "windows" {
		options.Logger.Warn("Windows storage protection relies on the user-profile ACL; keep the data directory and backups in a user-private folder")
	}
	if options.Scopes == nil {
		options.Scopes = gateway.LocalScopeResolver{}
	}
	if options.EventMergeWindow <= 0 {
		options.EventMergeWindow = DefaultEventMergeWindow
	}
	if options.OutboxPollInterval <= 0 {
		options.OutboxPollInterval = DefaultOutboxPollInterval
	}
	if options.OutboxBatchSize <= 0 {
		options.OutboxBatchSize = DefaultOutboxBatchSize
	}
	if options.ReminderInterval <= 0 {
		options.ReminderInterval = DefaultReminderInterval
	}
	if options.ReminderBatchSize <= 0 {
		options.ReminderBatchSize = DefaultReminderBatchSize
	}

	dbPath := filepath.Join(cfg.DataDir, "flanker.db")
	recovery, err := sqlite.RecoverPendingRestore(ctx, dbPath)
	if err != nil {
		return nil, fault.Wrap(err, "recover interrupted database restore")
	}
	if recovery.Recovered {
		options.Logger.Warn("recovered interrupted database restore",
			"restored_old", recovery.RestoredOld,
			"kept_existing", recovery.KeptExisting,
			"removed_partial", recovery.RemovedPartial,
			"journal", filepath.Base(recovery.JournalPath))
	}
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return nil, fault.Wrap(err, "open local database")
	}
	if err := sqlite.Migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "migrate local database")
	}
	visitorSecret, err := portal.LoadOrCreateVisitorSecret(filepath.Join(cfg.DataDir, "portal-visitor.key"))
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "load portal visitor secret")
	}

	bootstrapper := identity.NewBootstrapper(sqlite.NewIdentityStore(db), options.IDs, options.Clock)
	principal, err := bootstrapper.Run(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "bootstrap local principal")
	}

	todoStore := sqlite.NewTodoStore(db, options.IDs)
	tagStore := sqlite.NewTagStore(db)
	outboxStore := sqlite.NewOutboxStore(db)
	reminderStore := sqlite.NewReminderStore(db, options.IDs)
	gatewayStore := sqlite.NewGatewayStore(db)
	modelStore := sqlite.NewModelStore(db, options.IDs)

	todoService := todo.NewService(todoStore, options.IDs, options.Clock)
	tagService := todo.NewTagService(tagStore, options.IDs, options.Clock)
	linkService := todo.NewLinkService(todoStore, todoStore, options.IDs, options.Clock)
	statusLabelService := todo.NewStatusLabelService(todoStore, options.IDs, options.Clock)
	secrets := options.Secrets
	if secrets == nil {
		secrets = secret.NewKeyringStore()
	}
	modelProvider := provider.NewService(modelStore, secrets, options.IDs, options.Clock, options.ModelProviderOptions...)
	modelService := model.NewService(modelStore, secrets, options.IDs, options.Clock, model.WithProviderOperations(modelProvider, modelProvider))
	promptRegistry, err := prompt.Load(prompts.FS(), "agents")
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "load built-in prompt assets")
	}
	translationBundle, ok := promptRegistry.ActiveBundle(translation.AgentKey)
	if !ok {
		_ = db.Close()
		return nil, errors.New("the translation prompt bundle is missing")
	}
	translationDefinition, err := translation.Definition(translationBundle)
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build translation agent definition")
	}
	exploreBundle, ok := promptRegistry.ActiveBundle(explore.AgentKey)
	if !ok {
		_ = db.Close()
		return nil, errors.New("the explore prompt bundle is missing")
	}
	exploreDefinition, err := explore.Definition(exploreBundle)
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build explore agent definition")
	}
	portalBundle, ok := promptRegistry.ActiveBundle(portal.RuntimeAgentKey)
	if !ok {
		_ = db.Close()
		return nil, errors.New("the portal prompt bundle is missing")
	}
	portalDefinition, err := portal.RuntimeDefinition(portalBundle)
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build portal agent definition")
	}
	mindctxBinary, err := explore.ResolveMindctxBinary(os.Getenv(explore.MindctxBinaryEnv))
	if err != nil {
		options.Logger.Warn("mindctx is unavailable; explore will return a tool error", "error", err)
	}
	mindctxSource := explore.NewMindctxSource(
		mindctxBinary,
		options.Logger,
		explore.WithMindctxStateRoot(filepath.Join(cfg.DataDir, "mindctx")),
	)
	modelRuntimeResolver := runtime.NewProviderModelResolver(modelProvider)
	exploreRunner := explore.NewRuntimeRunner(modelRuntimeResolver, mindctxSource, exploreDefinition, options.Logger)
	agentRegistry, err := agent.NewRegistry(translationDefinition, portalDefinition)
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build agent registry")
	}
	agentStore := sqlite.NewAgentStore(db, options.IDs)
	agentService := agent.NewService(agentStore, agentRegistry, options.IDs, options.Clock)
	portalStore := sqlite.NewPortalStore(db)
	portalService := portal.NewService(portalStore, agentService, portal.NewRateLimiter(options.Clock), options.IDs, options.Clock, promptRegistry)
	lexicon, err := translation.DefaultLexicon()
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "load translation lexicon")
	}
	translationService := translation.NewService(agentService, lexicon)

	definitions := todo.CapabilityDefinitions(todoService, tagService, linkService, statusLabelService)
	definitions = append(definitions, model.CapabilityDefinitions(modelService)...)
	definitions = append(definitions, agent.CapabilityDefinitions(agentService)...)
	definitions = append(definitions, translation.CapabilityDefinitions(translationService)...)
	definitions = append(definitions, portal.CapabilityDefinitions(portalService)...)
	definitions = append(definitions, explore.CapabilityDefinitions(exploreRunner)...)
	definitions = append(definitions, options.ExtraDefinitions...)
	capsGateway, err := gateway.New(definitions, gatewayStore, gateway.Options{
		Clock:  options.Clock,
		IDs:    options.IDs,
		Scopes: options.Scopes,
		Events: outboxStore,
		Logger: options.Logger,
	})
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build capability gateway")
	}
	executor := runtime.NewEinoExecutor(
		modelRuntimeResolver,
		runtime.NewGatewayToolBridge(capsGateway.Registry(), capsGateway),
		options.Logger,
	)
	agentWorker, err := worker.New(worker.Options{
		Agents:      agentService,
		Executor:    executor,
		Definitions: portalService,
		Principal:   localPrincipalResolver{principal: principal},
		Scopes:      options.Scopes,
		Clock:       options.Clock,
		IDs:         options.IDs,
		Logger:      options.Logger,
	})
	if err != nil {
		_ = db.Close()
		return nil, fault.Wrap(err, "build agent worker")
	}

	return &Core{
		db:                  db,
		principal:           principal,
		gateway:             capsGateway,
		outbox:              outboxStore,
		merger:              eventstream.NewMerger(options.EventMergeWindow),
		scanner:             reminder.NewScanner(reminderStore, options.Clock, options.ReminderBatchSize),
		logger:              options.Logger,
		clock:               options.Clock,
		modelProvider:       modelProvider,
		agentService:        agentService,
		portalService:       portalService,
		portalVisitorSecret: append([]byte(nil), visitorSecret...),
		agentWorker:         agentWorker,
		pollInterval:        options.OutboxPollInterval,
		outboxBatchSize:     options.OutboxBatchSize,
		reminderInterval:    options.ReminderInterval,
	}, nil
}

// AgentService exposes the agent service used by the translation capabilities.
func (c *Core) AgentService() *agent.Service {
	if c == nil {
		return nil
	}
	return c.agentService
}

// PortalService exposes the Portal domain service for transport tests and wiring.
func (c *Core) PortalService() *portal.Service {
	if c == nil {
		return nil
	}
	return c.portalService
}

// PortalVisitorSecret returns a copy of the stable anonymous visitor HMAC key.
func (c *Core) PortalVisitorSecret() []byte {
	if c == nil {
		return nil
	}
	return append([]byte(nil), c.portalVisitorSecret...)
}

// ModelRuntime exposes the internal model runtime bridge for Agent integration.
func (c *Core) ModelRuntime() *provider.Service {
	if c == nil {
		return nil
	}
	return c.modelProvider
}

// Start rebuilds reminders and launches the outbox dispatcher and reminder loop.
func (c *Core) Start(ctx context.Context, sink eventstream.Sink) error {
	if c == nil {
		return errors.New("core is nil")
	}
	if sink == nil {
		return errors.New("event sink is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.lifecycleMu.Lock()
	switch c.state {
	case lifecycleNew:
	case lifecycleRunning:
		c.lifecycleMu.Unlock()
		return errors.New("core is already started")
	case lifecycleStarting:
		c.lifecycleMu.Unlock()
		return errors.New("core is already starting")
	case lifecycleStopping:
		c.lifecycleMu.Unlock()
		return errors.New("core is stopping")
	case lifecycleStopped:
		c.lifecycleMu.Unlock()
		return errors.New("core is stopped")
	default:
		c.lifecycleMu.Unlock()
		return errors.New("core lifecycle state is invalid")
	}
	workerCtx, cancel := context.WithCancel(ctx)
	c.state = lifecycleStarting
	c.cancel = cancel
	c.wg.Add(1)
	c.lifecycleMu.Unlock()
	defer c.wg.Done()

	startFailed := func(err error) error {
		c.lifecycleMu.Lock()
		if c.state == lifecycleStarting {
			c.state = lifecycleNew
			c.cancel = nil
		}
		c.lifecycleMu.Unlock()
		cancel()
		return err
	}

	if c.startupHook != nil {
		if err := c.startupHook(workerCtx); err != nil {
			return startFailed(fault.Wrap(err, "run startup hook"))
		}
	}
	if err := workerCtx.Err(); err != nil {
		return startFailed(fault.Wrap(err, "start core"))
	}

	dispatcher, err := eventstream.NewDispatcher(c.outbox, c.merger, sink, eventstream.DispatchConfig{
		PollInterval: c.pollInterval,
		BatchSize:    c.outboxBatchSize,
		Clock:        c.clock,
		Logger:       c.logger,
	})
	if err != nil {
		return startFailed(err)
	}
	scheduler := reminder.NewScheduler(c.scanner, dispatcher, c.reminderInterval, c.logger)
	if err := scheduler.Startup(workerCtx); err != nil {
		return startFailed(fault.Wrap(err, "start reminder scheduler"))
	}

	c.lifecycleMu.Lock()
	if c.state != lifecycleStarting {
		state := c.state
		c.lifecycleMu.Unlock()
		cancel()
		if state == lifecycleStopping || state == lifecycleStopped {
			return errors.New("core is stopping")
		}
		return errors.New("core lifecycle state changed during startup")
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := dispatcher.Run(workerCtx); err != nil && workerCtx.Err() == nil {
			c.logger.Error("outbox dispatcher stopped", "error", err)
		}
	}()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := scheduler.Loop(workerCtx); err != nil && workerCtx.Err() == nil {
			c.logger.Error("reminder scheduler stopped", "error", err)
		}
	}()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		if err := c.agentWorker.Run(workerCtx); err != nil && workerCtx.Err() == nil {
			c.logger.Error("agent worker stopped", "error", err)
		}
	}()
	c.state = lifecycleRunning
	c.lifecycleMu.Unlock()
	return nil
}

// Principal returns the bootstrapped local owner principal.
func (c *Core) Principal() identity.Principal {
	if c == nil {
		return identity.Principal{}
	}
	return c.principal
}

// Gateway returns the shared capability gateway.
func (c *Core) Gateway() *gateway.Gateway {
	if c == nil {
		return nil
	}
	return c.gateway
}

// InvokeJSON executes one raw JSON capability request with the local principal.
func (c *Core) InvokeJSON(ctx context.Context, raw []byte, fallbackRequestID string) gateway.Envelope {
	if c == nil || c.gateway == nil {
		return gateway.Envelope{RequestID: fallbackRequestID, Error: &gateway.Error{Code: gateway.CodeInternal, Message: "local core is unavailable"}}
	}
	return c.gateway.InvokeJSON(ctx, c.principal, raw, fallbackRequestID)
}

// InvokeAuthorized executes one request with server-owned scopes from an authenticated transport.
func (c *Core) InvokeAuthorized(
	ctx context.Context,
	principal identity.Principal,
	scopes []capability.Scope,
	req gateway.Request,
) gateway.Envelope {
	if c == nil || c.gateway == nil {
		return gateway.Envelope{RequestID: req.RequestID, Error: &gateway.Error{Code: gateway.CodeInternal, Message: "local core is unavailable"}}
	}
	return c.gateway.InvokeAuthorized(ctx, principal, scopes, req)
}

// EventLog returns the durable outbox reader used by streaming transports.
func (c *Core) EventLog() eventstream.EventLog {
	if c == nil {
		return nil
	}
	return c.outbox
}

// Shutdown stops workers and closes the local database.
func (c *Core) Shutdown(ctx context.Context) error {
	if c == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	c.lifecycleMu.Lock()
	switch c.state {
	case lifecycleStopping, lifecycleStopped:
		done := c.stopDone
		c.lifecycleMu.Unlock()
		return c.waitForStop(ctx, done)
	case lifecycleNew:
		c.state = lifecycleStopping
		done := c.launchFinalizerLocked(nil)
		c.lifecycleMu.Unlock()
		return c.waitForStop(ctx, done)
	case lifecycleRunning, lifecycleStarting:
		c.state = lifecycleStopping
		cancel := c.cancel
		c.cancel = nil
		done := c.launchFinalizerLocked(cancel)
		c.lifecycleMu.Unlock()
		return c.waitForStop(ctx, done)
	default:
		c.lifecycleMu.Unlock()
		return errors.New("core lifecycle state is invalid")
	}
}

func (c *Core) launchFinalizerLocked(cancel context.CancelFunc) chan struct{} {
	done := make(chan struct{})
	c.stopDone = done
	go func() {
		if cancel != nil {
			cancel()
		}
		c.wg.Wait()
		err := c.db.Close()
		c.lifecycleMu.Lock()
		c.stopErr = err
		c.state = lifecycleStopped
		close(done)
		c.lifecycleMu.Unlock()
	}()
	return done
}

func (c *Core) waitForStop(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
	default:
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.lifecycleMu.Lock()
	defer c.lifecycleMu.Unlock()
	return c.stopErr
}
