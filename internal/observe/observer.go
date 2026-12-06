package observe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	taskpkg "github.com/compozy/compozy/internal/task"
	"github.com/compozy/compozy/internal/version"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// Registry is the narrowed global persistence surface consumed by observe/.
type Registry interface {
	store.SessionFailureSummaryReader
	PermissionDailyRollups(context.Context, store.PermissionRollupQuery) ([]store.PermissionDailyRollup, error)
	PermissionEntries(context.Context, store.PermissionEntriesQuery) ([]store.PermissionLogEntry, error)
	RegisterSession(ctx context.Context, session *store.SessionInfo) error
	ListSessions(ctx context.Context, query store.SessionListQuery) ([]store.SessionInfo, error)
	ReconcileSessions(ctx context.Context, sessions []store.SessionInfo) (store.ReconcileResult, error)
	WriteEventSummary(ctx context.Context, summary store.EventSummary) error
	ListEventSummaries(ctx context.Context, query store.EventSummaryQuery) ([]store.EventSummary, error)
	EventSummaryHeadSequence(ctx context.Context) (int64, error)
	RecordTokenUsage(ctx context.Context, stats store.TokenStatsUpdate, daily store.TokenUsageDailyUpdate) error
	ListTokenStats(ctx context.Context, query store.TokenStatsQuery) ([]store.TokenStats, error)
	WritePermissionLog(ctx context.Context, entry store.PermissionLogEntry) error
	ListPermissionLog(ctx context.Context, query store.PermissionLogQuery) ([]store.PermissionLogEntry, error)

	ListTasks(ctx context.Context, query taskpkg.Query) ([]taskpkg.Summary, error)
	CountDependencies(ctx context.Context, taskID string) (int, error)
	ListTaskRuns(ctx context.Context, query taskpkg.RunQuery) ([]taskpkg.Run, error)
	ListTaskEvents(ctx context.Context, query taskpkg.EventQuery) ([]taskpkg.Event, error)
	ListTaskTriageStates(ctx context.Context, actor taskpkg.ActorIdentity) ([]taskpkg.TriageState, error)
	Path() string
	Close(ctx context.Context) error
}

// SessionSource reports the currently active in-memory sessions.
type SessionSource interface {
	List() []*session.Info
}

// VersionSource returns the current daemon build metadata.
type VersionSource func() version.Info

// HookCatalogSource provides resolved hook catalog views from the live runtime.
type HookCatalogSource interface {
	Catalog(filter hookspkg.CatalogFilter) ([]hookspkg.CatalogEntry, error)
}

// HookRunStore is the session-scoped storage surface used for hook run audits.
type HookRunStore interface {
	RecordHookRun(context.Context, hookspkg.HookRunRecord) error
	QueryHookRuns(context.Context, store.HookRunQuery) ([]hookspkg.HookRunRecord, error)
	Close(context.Context) error
}

// HookStoreOpener opens the per-session store for the exact immutable owner.
// Implementations must forward both owner fields unchanged.
type HookStoreOpener func(ctx context.Context, owner store.SessionDBOwner, path string) (HookRunStore, error)

// Option customizes Observer construction.
type Option func(*Observer)

type observedSession struct {
	profileID            string
	agentName            string
	provider             string
	model                string
	authMode             compozyconfig.ProviderAuthMode
	suppressCostEstimate bool
	workspaceID          string
	permissionMode       string
	runtimeRevision      int64
	agentCatalogRevision int64
	parentSessionID      string
	rootSessionID        string
	spawnDepth           int
}

// TaskHealthConfig controls task-run stuck detection in the read-side health view.
type TaskHealthConfig struct {
	ClaimedStuckAfter  time.Duration
	StartingStuckAfter time.Duration
	RunningStuckAfter  time.Duration
}

// TaskDashboardConfig controls task dashboard freshness/backlog thresholds and active-run list size.
type TaskDashboardConfig struct {
	ActiveRunLimit   int
	BacklogWarnAfter time.Duration
	StaleAfter       time.Duration
}

// AgentProbeTargetSource resolves the currently configured ACP-compatible
// agent/provider commands that should be checked in observe health.
type AgentProbeTargetSource func(ctx context.Context) ([]acp.ProbeTarget, error)

type taskDashboardConfig struct {
	activeRunLimit   int
	backlogWarnAfter time.Duration
	staleAfter       time.Duration
}

// Observer implements session.Notifier and exposes query/health helpers for global observability.
type Observer struct {
	mu sync.RWMutex
	// Serializes a completed-turn receipt attempt (and its failure marker)
	// with the last durable autonomous admission decision. An admission that
	// wins this fence is already in flight when a later Done is observed.
	budgetAdmissionMu sync.RWMutex
	// A failed live receipt write must be reconciled before the next covered
	// provider turn, even when the daemon stays alive. Guarded by mu.
	dailyBudgetDirtyGeneration      uint64
	dailyBudgetReconciledGeneration uint64

	registry            Registry
	autonomyEvents      AutonomyEventSource
	homePaths           compozyconfig.HomePaths
	sessionSource       SessionSource
	resolveProviderAuth ProviderAuthModeResolver
	agentResolver       session.AgentResolver
	costCatalog         CostCatalog
	workspaceResolver   workspacepkg.RuntimeResolver
	now                 func() time.Time
	startedAt           time.Time
	logger              *slog.Logger
	versionSource       VersionSource
	sessions            map[string]observedSession
	recoverySkipped     map[string]struct{}
	hookCatalogSource   HookCatalogSource
	openHookStore       HookStoreOpener
	taskHealthConfig    TaskHealthConfig
	taskDashboardConfig taskDashboardConfig
	retention           RetentionConfig
	retentionHealth     RetentionHealth
	retentionRun        *retentionRun
	retentionMu         sync.RWMutex
	agentProbeSource    AgentProbeTargetSource
	agentProbeTimeout   time.Duration
	eventMetrics        EventMetrics
	toolCalls           toolCallDedup
}

var _ session.Notifier = (*Observer)(nil)
var _ session.AgentEventNotifier = (*Observer)(nil)

// WithRegistry injects the global registry implementation used by observe/.
func WithRegistry(registry Registry) Option {
	return func(observer *Observer) {
		observer.registry = registry
	}
}

// WithHomePaths overrides the Compozy home layout used by observe/.
func WithHomePaths(homePaths compozyconfig.HomePaths) Option {
	return func(observer *Observer) {
		observer.homePaths = homePaths
	}
}

// WithSessionSource injects the active session source used for health metrics.
func WithSessionSource(source SessionSource) Option {
	return func(observer *Observer) {
		observer.sessionSource = source
	}
}

// WithAgentResolver injects the daemon-authoritative agent catalog used by
// provider-auth snapshot resolution.
func WithAgentResolver(resolver session.AgentResolver) Option {
	return func(observer *Observer) {
		observer.agentResolver = resolver
	}
}

// WithWorkspaceResolver injects workspace resolution for config lookups that
// need a filesystem root.
func WithWorkspaceResolver(resolver workspacepkg.RuntimeResolver) Option {
	return func(observer *Observer) {
		observer.workspaceResolver = resolver
	}
}

// WithAutonomyEventSource supplies the daemon-owned autonomy event reader so
// observe/autonomy reuses the workspace pool instead of opening its own handle.
func WithAutonomyEventSource(source AutonomyEventSource) Option {
	return func(observer *Observer) {
		observer.autonomyEvents = source
	}
}

// WithLogger injects the logger used for best-effort observer failures.
func WithLogger(logger *slog.Logger) Option {
	return func(observer *Observer) {
		observer.logger = logger
	}
}

// WithNow overrides the observer clock, mainly for tests.
func WithNow(now func() time.Time) Option {
	return func(observer *Observer) {
		observer.now = now
	}
}

// WithStartTime overrides the recorded daemon start time.
func WithStartTime(startedAt time.Time) Option {
	return func(observer *Observer) {
		observer.startedAt = startedAt
	}
}

// WithVersionSource overrides the build metadata source.
func WithVersionSource(source VersionSource) Option {
	return func(observer *Observer) {
		observer.versionSource = source
	}
}

// WithHookCatalogSource injects the runtime hook catalog source used by hook introspection.
func WithHookCatalogSource(source HookCatalogSource) Option {
	return func(observer *Observer) {
		observer.hookCatalogSource = source
	}
}

// WithHookStoreOpener overrides the per-session hook run store opener, mainly for tests.
func WithHookStoreOpener(opener HookStoreOpener) Option {
	return func(observer *Observer) {
		observer.openHookStore = opener
	}
}

// WithTaskHealthConfig overrides the task-run stuck thresholds used by the
// observer health view.
func WithTaskHealthConfig(cfg TaskHealthConfig) Option {
	return func(observer *Observer) {
		observer.taskHealthConfig = cfg
	}
}

// WithTaskDashboardConfig overrides the dashboard thresholds and active-run
// list sizing used by the observer task dashboard view.
func WithTaskDashboardConfig(cfg TaskDashboardConfig) Option {
	return func(observer *Observer) {
		observer.taskDashboardConfig = normalizeTaskDashboardConfig(observer.taskDashboardConfig, cfg)
	}
}

// WithObservabilityConfig applies observability settings that affect observer-owned background work.
func WithObservabilityConfig(cfg compozyconfig.ObservabilityConfig) Option {
	return func(observer *Observer) {
		observer.retention = RetentionConfigFromObservability(cfg)
	}
}

// WithRetentionConfig overrides retention behavior, mainly for tests.
func WithRetentionConfig(cfg RetentionConfig) Option {
	return func(observer *Observer) {
		observer.retention = cfg
	}
}

// WithAgentProbeSource injects the downstream ACP command source used by health.
func WithAgentProbeSource(source AgentProbeTargetSource, timeout time.Duration) Option {
	return func(observer *Observer) {
		observer.agentProbeSource = source
		observer.agentProbeTimeout = timeout
	}
}

func defaultTaskDashboardConfig() taskDashboardConfig {
	return taskDashboardConfig{
		activeRunLimit:   4,
		backlogWarnAfter: 10 * time.Minute,
		staleAfter:       2 * time.Minute,
	}
}

func normalizeTaskDashboardConfig(base taskDashboardConfig, cfg TaskDashboardConfig) taskDashboardConfig {
	normalized := base
	if normalized.activeRunLimit <= 0 {
		normalized = defaultTaskDashboardConfig()
	}
	if cfg.ActiveRunLimit > 0 {
		normalized.activeRunLimit = cfg.ActiveRunLimit
	}
	if cfg.BacklogWarnAfter > 0 {
		normalized.backlogWarnAfter = cfg.BacklogWarnAfter
	}
	if cfg.StaleAfter > 0 {
		normalized.staleAfter = cfg.StaleAfter
	}
	return normalized
}

// New constructs an Observer and opens the global Compozy database when needed.
func New(ctx context.Context, opts ...Option) (*Observer, error) {
	if ctx == nil {
		return nil, errors.New("observe: context is required")
	}

	homePaths, err := compozyconfig.ResolveHomePaths()
	if err != nil {
		return nil, fmt.Errorf("observe: resolve home paths: %w", err)
	}

	observer := &Observer{
		homePaths: homePaths,
		now: func() time.Time {
			return time.Now().UTC()
		},
		logger:        slog.Default(),
		versionSource: version.Current,
		sessions:      make(map[string]observedSession),
		taskHealthConfig: TaskHealthConfig{
			ClaimedStuckAfter:  5 * time.Minute,
			StartingStuckAfter: 5 * time.Minute,
			RunningStuckAfter:  30 * time.Minute,
		},
		taskDashboardConfig: defaultTaskDashboardConfig(),
	}

	for _, opt := range opts {
		if opt != nil {
			opt(observer)
		}
	}

	if observer.now == nil {
		observer.now = func() time.Time {
			return time.Now().UTC()
		}
	}
	if observer.startedAt.IsZero() {
		observer.startedAt = observer.now()
	}
	if observer.logger == nil {
		observer.logger = slog.Default()
	}
	if observer.versionSource == nil {
		observer.versionSource = version.Current
	}
	if observer.sessions == nil {
		observer.sessions = make(map[string]observedSession)
	}
	if observer.eventMetrics == nil {
		observer.eventMetrics = noopEventMetrics{}
	}
	if observer.resolveProviderAuth == nil {
		observer.resolveProviderAuth = defaultProviderAuthModeResolver(
			observer.homePaths,
			observer.workspaceResolver,
			observer.agentResolver,
		)
	}
	if observer.openHookStore == nil {
		observer.openHookStore = func(ctx context.Context, owner store.SessionDBOwner, path string) (HookRunStore, error) {
			return sessiondb.OpenSessionDB(ctx, owner, path)
		}
	}
	observer.retention = normalizeRetentionConfig(observer.retention)
	observer.setRetentionHealth(observer.initialRetentionHealth())

	if observer.registry == nil {
		if err := compozyconfig.EnsureHomeLayout(observer.homePaths); err != nil {
			return nil, fmt.Errorf("observe: ensure home layout: %w", err)
		}

		registry, err := globaldb.OpenGlobalDB(ctx, observer.homePaths.DatabaseFile)
		if err != nil {
			return nil, fmt.Errorf("observe: open global database: %w", err)
		}
		observer.registry = registry
	}

	return observer, nil
}
