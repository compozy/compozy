package extensionpkg

import (
	"context"

	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// WithHostAPIProfileReader injects profile identity lookup for owner-aware Host API payloads.
func WithHostAPIProfileReader(reader hostAPIProfileReader) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.profiles = reader
	}
}

// WithHostAPICapabilityChecker injects the capability checker used for Host API authorization.
func WithHostAPICapabilityChecker(checker *CapabilityChecker) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.capChecker = checker
	}
}

// WithHostAPIAutomationManager injects the automation manager used for automation Host API methods.
func WithHostAPIAutomationManager(manager HostAPIAutomationManager) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.automation = manager
	}
}

// WithHostAPILoopExecutions injects the scoped execution reader.
func WithHostAPILoopExecutions(reader execution.Reader) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.loopExecutions = reader
	}
}

// WithHostAPILoopRunReader injects workspace-scoped loop usage reads.
func WithHostAPILoopRunReader(reader hostAPILoopRunReader) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.loopRuns = reader
	}
}

// WithHostAPIAutomationGetter injects a lazy automation lookup used when the runtime boots after extensions.
func WithHostAPIAutomationGetter(getter func() HostAPIAutomationManager) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.automationGetter = getter
	}
}

// WithHostAPIWorkspaceResolver injects workspace resolution for workspace-scoped Host API methods.
func WithHostAPIWorkspaceResolver(resolver workspacepkg.RuntimeResolver) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.workspaces = resolver
	}
}

// WithHostAPIResourceStore injects the canonical raw resource store used by
// the extension resource Host API methods.
func WithHostAPIResourceStore(store resources.RawStore) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.resourceStore = store
	}
}

// WithHostAPIResourceCodecRegistry injects resource codecs used to validate
// and canonicalize snapshot specs before persistence.
func WithHostAPIResourceCodecRegistry(registry *resources.CodecRegistry) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.resourceCodecs = registry
	}
}

// WithHostAPIResourceTrigger injects the reconcile trigger used after
// successful snapshot writes.
func WithHostAPIResourceTrigger(
	trigger func(context.Context, resources.ResourceKind, resources.ReconcileReason) error,
) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.resourceTrigger = trigger
	}
}

// WithHostAPISoulAuthoring injects managed SOUL.md read and mutation support.
func WithHostAPISoulAuthoring(service hostAPISoulAuthoringService) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.soulAuthoring = service
	}
}

// WithHostAPISoulRefresher injects managed session Soul refresh support.
func WithHostAPISoulRefresher(refresher hostAPISoulRefresher) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.soulRefresher = refresher
	}
}

// WithHostAPIHeartbeatAuthoring injects managed HEARTBEAT.md mutation support.
func WithHostAPIHeartbeatAuthoring(service hostAPIHeartbeatAuthoringService) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.heartbeatAuthor = service
	}
}

// WithHostAPIHeartbeatStatus injects managed Heartbeat status support.
func WithHostAPIHeartbeatStatus(service hostAPIHeartbeatStatusService) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.heartbeatStatus = service
	}
}

// WithHostAPIHeartbeatWake injects managed Heartbeat wake support.
func WithHostAPIHeartbeatWake(service hostAPIHeartbeatWakeService) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.heartbeatWake = service
	}
}

// WithHostAPISessionHealth injects metadata-only session health reads.
func WithHostAPISessionHealth(reader hostAPISessionHealthReader) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.sessionHealth = reader
	}
}

// WithHostAPIHeartbeatWakeEvents injects retained wake audit reads.
func WithHostAPIHeartbeatWakeEvents(reader hostAPIHeartbeatWakeEventReader) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.wakeEvents = reader
	}
}

// WithHostAPIRateLimit overrides the per-extension Host API token bucket settings.
func WithHostAPIRateLimit(limit int, burst int) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.rateLimit = limit
		handler.rateBurst = burst
	}
}

// WithHostAPIBucketMaintenance overrides the idle lifetime and sweep cadence.
func WithHostAPIBucketMaintenance(idle, sweep time.Duration) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.rateMaintenance = hostAPIRateMaintenance{idle: idle, sweep: sweep}.resolved()
	}
}

// WithHostAPIWorkspaceRateScopes gives named extensions a separate Host API budget
// for each registered workspace and profile they serve.
func WithHostAPIWorkspaceRateScopes(names ...string) HostAPIOption {
	return func(handler *HostAPIHandler) {
		if handler.workspaceRateScopes == nil {
			handler.workspaceRateScopes = make(map[string]struct{}, len(names))
		}
		for _, name := range names {
			handler.workspaceRateScopes[name] = struct{}{}
		}
	}
}

// WithHostAPINow overrides the handler clock, mainly for tests.
func WithHostAPINow(now func() time.Time) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.now = now
	}
}

// WithHostAPIVerdictRuntimePolicy injects the composition-root policy gate that
// validates a verdict's requested runtime against the agent and workspace rules.
func WithHostAPIVerdictRuntimePolicy(
	policy func(context.Context, *session.CreateOpts, string) error,
) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.verdictPolicy = policy
	}
}

// NewHostAPIHandler constructs a Host API handler with sensible defaults.
func NewHostAPIHandler(
	sessions hostAPISessionManager,
	observer hostAPIObserver,
	skillsRegistry hostAPISkillsRegistry,
	opts ...HostAPIOption,
) *HostAPIHandler {
	handler := newHostAPIHandlerDefaults(sessions, observer, skillsRegistry)

	for _, opt := range opts {
		if opt != nil {
			opt(handler)
		}
	}

	normalizeHostAPIHandlerDefaults(handler)
	handler.limiter = newHostAPIRateLimiter(handler.rateLimit, handler.rateBurst, handler.now)
	handler.viewLimiter = newHostAPIRateLimiter(
		defaultViewHostAPIRateLimit,
		defaultViewHostAPIBurst,
		handler.now,
	)
	handler.limiter.maintenance = handler.rateMaintenance.resolved()
	handler.viewLimiter.maintenance = handler.rateMaintenance.resolved()
	handler.methods = hostAPIMethodHandlers(handler)

	return handler
}

func newHostAPIHandlerDefaults(
	sessions hostAPISessionManager,
	observer hostAPIObserver,
	skillsRegistry hostAPISkillsRegistry,
) *HostAPIHandler {
	return &HostAPIHandler{
		sessions:   sessions,
		observer:   observer,
		skills:     skillsRegistry,
		capChecker: &CapabilityChecker{},
		rateLimit:  defaultHostAPIRateLimit,
		rateBurst:  defaultHostAPIBurst,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
}

func normalizeHostAPIHandlerDefaults(handler *HostAPIHandler) {
	if handler == nil {
		return
	}
	if handler.archiveCleanupTimeout <= 0 {
		handler.archiveCleanupTimeout = 2 * time.Minute
	}
	if handler.now == nil {
		handler.now = func() time.Time {
			return time.Now().UTC()
		}
	}
	if handler.capChecker == nil {
		handler.capChecker = &CapabilityChecker{}
	}
}
