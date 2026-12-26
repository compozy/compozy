package daemon

import (
	"context"
	"maps"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	settingspkg "github.com/compozy/compozy/internal/settings"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	defaultSettingsMCPStatusMaxAge = 2 * time.Minute
	mcpStatusRefreshLabel          = "MCP status refresh"
)

type settingsMCPStatusKey struct {
	target         mcpauth.Target
	lens           mcpauth.ConsentScope
	definition     string
	authGeneration uint64
	runtime        mcppkg.RuntimeHealthKey
}

type settingsMCPStatusEntry struct {
	status     settingspkg.MCPServerRuntimeStatus
	observedAt time.Time
	sequence   uint64
}

type settingsMCPStatusRefresh struct {
	cancel context.CancelFunc
}

type settingsMCPStatusCache struct {
	lifetime   context.Context
	group      *ownedWorkerGroup
	refreshing map[settingsMCPStatusKey]*settingsMCPStatusRefresh
	probes     map[uint64]mcpauth.Target
	workers    chan struct{}
	mu         sync.Mutex
	entries    map[settingsMCPStatusKey]settingsMCPStatusEntry
	sequence   uint64
}

var _ settingspkg.MCPRefreshingRuntimeProvider = (*settingsRuntimeSurface)(nil)
var _ settingspkg.MCPCachedRuntimeProvider = (*settingsRuntimeSurface)(nil)

func (cache *settingsMCPStatusCache) start(ctx context.Context) *ownedWorkerGroup {
	lifetime, cancel := context.WithCancel(ctx)
	cache.lifetime = lifetime
	cache.group = newOwnedWorkerGroup(cancel)
	return cache.group
}

// Each live probe has its own sequence. Invalidation retires all outstanding
// sequences for a target without retaining a generation for deleted servers.
func (cache *settingsMCPStatusCache) beginProbe(target mcpauth.Target) (uint64, func()) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.probes == nil {
		cache.probes = make(map[uint64]mcpauth.Target)
	}
	cache.sequence++
	sequence := cache.sequence
	cache.probes[sequence] = target.Normalize()
	return sequence, func() {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		delete(cache.probes, sequence)
	}
}

func (cache *settingsMCPStatusCache) publish(
	ctx context.Context, key settingsMCPStatusKey, observation *settingsMCPStatusEntry, maxAge time.Duration,
) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if _, active := cache.probes[observation.sequence]; !active || ctx.Err() != nil ||
		cache.entries[key].sequence >= observation.sequence {
		return
	}
	if cache.entries == nil {
		cache.entries = make(map[settingsMCPStatusKey]settingsMCPStatusEntry)
	}
	maps.DeleteFunc(cache.entries, func(_ settingsMCPStatusKey, entry settingsMCPStatusEntry) bool {
		return observation.observedAt.Before(entry.observedAt) ||
			observation.observedAt.Sub(entry.observedAt) >= 2*maxAge
	})
	cache.entries[key] = *observation
}

func (s *settingsRuntimeSurface) MCPServerRuntimeStatus(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (settingspkg.MCPServerRuntimeStatus, error) {
	sequence, finish := s.mcpStatusCache.beginProbe(target)
	defer finish()
	key, keyErr := s.mcpStatusKey(ctx, target, server)
	status, err := s.probeMCPServerRuntimeStatus(ctx, target, server)
	if status.FailureClass == "" {
		status.FailureClass = mcpFailureClass(toolspkg.ReasonCode(status.Reason), server.EffectiveTransport())
	}
	if err == nil && ctx.Err() == nil && keyErr == nil && status.Probe != settingspkg.MCPServerProbeSkipped {
		if current, currentErr := s.mcpStatusKey(ctx, target, server); currentErr == nil && current == key {
			s.mcpStatusCache.publish(ctx, key, &settingsMCPStatusEntry{
				status: status, observedAt: s.mcpStatusNow(), sequence: sequence,
			}, s.mcpStatusMaxAgeOrDefault())
		}
	}
	return status, err
}

func (s *settingsRuntimeSurface) MCPServerCachedRuntimeStatus(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (settingspkg.MCPServerRuntimeStatus, error) {
	unknown := settingspkg.MCPServerRuntimeStatus{
		Configured: true,
		State:      settingspkg.MCPServerRuntimeStateUnknown,
		Probe:      settingspkg.MCPServerProbeSkipped,
		Reason:     "not_observed",
	}
	if err := ctx.Err(); err != nil {
		return unknown, err
	}
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		unknown.State, unknown.Reason = mcpWaitingApproval, mcpWaitingApproval
		return unknown, nil
	}
	deadKey, tracked, err := s.settingsMCPDeadEntityKey(ctx, target, server.EffectiveRuntimeName())
	if err != nil {
		return unknown, err
	}
	if tracked && s.deadEntities != nil {
		dead, err := s.deadEntities.Status(ctx, deadKey)
		if err != nil {
			return unknown, err
		}
		if dead.Dead {
			return deadMCPRuntimeStatus(dead.Reason, dead.ReasonCode, server.EffectiveTransport()), nil
		}
	}
	if err := server.Validate("mcp_server"); err != nil {
		status := runtimeStatusFromMCPProbeError(err)
		status.State = settingspkg.MCPServerRuntimeStateConfigError
		status.Probe, status.Reason = settingspkg.MCPServerProbeSkipped, "config_error"
		return status, nil
	}
	if mcpauth.OAuthCapable(server) {
		auth, err := s.MCPAuthStatus(ctx, target, server)
		if err != nil {
			return unknown, err
		}
		if state, ok := runtimeStateFromMCPAuthStatus(auth); ok {
			unknown.State = state
			unknown.Reason = runtimeReasonFromMCPAuthState(state)
			unknown.FailureClass = mcpFailureAuth
			unknown.Diagnostic = diagnostics.Redact(auth.Diagnostic)
			return unknown, nil
		}
	}
	key, err := s.mcpStatusKey(ctx, target, server)
	if err != nil {
		return unknown, err
	}
	if status, failed := s.mcpRuntimeFailureStatus(key, server.EffectiveTransport()); failed {
		return status, nil
	}

	now := s.mcpStatusNow()
	entry, found := s.mcpStatusCache.lookup(key)
	if !found {
		return unknown, nil
	}
	if now.Before(entry.observedAt) || now.Sub(entry.observedAt) >= s.mcpStatusMaxAgeOrDefault() {
		unknown.Reason = "stale"
		return unknown, nil
	}
	// Authorization is never cached; a change while reading invalidates the observation.
	current, err := s.mcpStatusKey(ctx, target, server)
	if err != nil {
		return unknown, err
	}
	if current != key {
		return unknown, nil
	}
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		unknown.State, unknown.Reason = mcpWaitingApproval, mcpWaitingApproval
		return unknown, nil
	}
	entry.status.ObservedAt = &entry.observedAt
	return entry.status, nil
}

func (cache *settingsMCPStatusCache) lookup(key settingsMCPStatusKey) (settingsMCPStatusEntry, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	entry, found := cache.entries[key]
	return entry, found
}

func (s *settingsRuntimeSurface) mcpStatusNow() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *settingsRuntimeSurface) mcpStatusMaxAgeOrDefault() time.Duration {
	if s.mcpStatusMaxAge > 0 {
		return s.mcpStatusMaxAge
	}
	return defaultSettingsMCPStatusMaxAge
}

func (s *settingsRuntimeSurface) mcpStatusKey(
	ctx context.Context,
	target mcpauth.Target,
	server compozyconfig.MCPServer,
) (settingsMCPStatusKey, error) {
	key := settingsMCPStatusKey{target: target.Normalize(), lens: mcpauth.ConsentScopeFromContext(ctx)}
	var err error
	key.definition, err = compozyconfig.MCPDefinitionDigest(server, s.digestKey)
	if err != nil {
		return key, err
	}
	if s.mcpAuthGeneration != nil {
		key.authGeneration, err = s.mcpAuthGeneration.Revision(target)
		if err != nil {
			return key, err
		}
	}
	if s.mcpHealthKey != nil {
		key.runtime, err = s.mcpHealthKey(ctx, target)
	}
	return key, err
}

func (s *settingsRuntimeSurface) mcpRuntimeFailureStatus(
	key settingsMCPStatusKey, transport compozyconfig.MCPServerTransport,
) (settingspkg.MCPServerRuntimeStatus, bool) {
	if s.mcpHealthRegistry == nil {
		return settingspkg.MCPServerRuntimeStatus{}, false
	}
	failures := s.mcpHealthRegistry.Entries(
		key.runtime.InstanceName, key.runtime.WorkspaceID, key.runtime.BundleGeneration,
	)
	for _, failure := range failures {
		if failure.Key.ServerName == key.runtime.ServerName && failure.Key.ResourceID == key.runtime.ResourceID {
			reason := failure.Reason
			if reason == "" {
				reason = toolspkg.ReasonMCPUnreachable
			}
			return settingspkg.MCPServerRuntimeStatus{
				Configured: true, State: settingspkg.MCPServerRuntimeStateRuntimeUnavailable,
				Probe: settingspkg.MCPServerProbeSkipped, Reason: "mcp_unreachable",
				FailureClass: mcpFailureClass(reason, transport),
				Diagnostic:   diagnostics.Redact(failure.Message),
			}, true
		}
	}
	return settingspkg.MCPServerRuntimeStatus{}, false
}

// InvalidateMCPServerRuntimeStatus retires observations and probes for this source
// across listing profiles. Enablement and consent do not change its definition digest.
func (s *settingsRuntimeSurface) InvalidateMCPServerRuntimeStatus(target mcpauth.Target) {
	target = target.Normalize()
	cache := &s.mcpStatusCache
	cache.mu.Lock()
	defer cache.mu.Unlock()
	maps.DeleteFunc(cache.probes, func(_ uint64, probe mcpauth.Target) bool {
		return probe == target
	})
	maps.DeleteFunc(cache.entries, func(key settingsMCPStatusKey, _ settingsMCPStatusEntry) bool {
		return key.target == target
	})
	for key, refresh := range cache.refreshing {
		if key.target == target {
			refresh.cancel()
			delete(cache.refreshing, key)
		}
	}
}

// MCPServerRefreshingRuntimeStatus returns immediately. Passive status consumers use the cached reader alone.
func (s *settingsRuntimeSurface) MCPServerRefreshingRuntimeStatus(
	ctx context.Context, target mcpauth.Target, server compozyconfig.MCPServer, probe func(context.Context),
) (settingspkg.MCPServerRuntimeStatus, error) {
	status, err := s.MCPServerCachedRuntimeStatus(ctx, target, server)
	if err != nil || status.State != settingspkg.MCPServerRuntimeStateUnknown ||
		(status.Reason != "stale" && status.Reason != "not_observed") {
		return status, err
	}
	key, err := s.mcpStatusKey(ctx, target, server)
	if err != nil {
		return status, err
	}
	// Never reuse an observation after a change of credentials, profile, runtime, or definition.
	if err := s.requireMCPConsent(ctx, target, server); err != nil {
		status.State, status.Reason = mcpWaitingApproval, mcpWaitingApproval
		return status, nil
	}
	cache := &s.mcpStatusCache
	now := s.mcpStatusNow()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if entry, ok := cache.entries[key]; ok && !now.Before(entry.observedAt) {
		age := now.Sub(entry.observedAt)
		if age < 2*s.mcpStatusMaxAgeOrDefault() {
			status = entry.status
			status.ObservedAt = &entry.observedAt
		}
		if age < s.mcpStatusMaxAgeOrDefault() {
			return status, nil
		}
	}
	if cache.lifetime == nil || cache.lifetime.Err() != nil {
		return status, nil
	}
	if cache.refreshing == nil {
		cache.refreshing = make(map[settingsMCPStatusKey]*settingsMCPStatusRefresh)
		cache.workers = make(chan struct{}, settingspkg.MaxConcurrentMCPRuntimeProbes)
	}
	if _, exists := cache.refreshing[key]; exists {
		status.Checking = true
		return status, nil
	}
	complete, ok := cache.group.Begin()
	if !ok {
		return status, nil
	}
	status.Checking = true
	lifetime, cancel := context.WithCancel(cache.lifetime)
	refresh := &settingsMCPStatusRefresh{cancel: cancel}
	cache.refreshing[key] = refresh
	go func() {
		defer complete()
		s.refreshMCPStatus(lifetime, key, server, probe, refresh)
	}()
	return status, nil
}

func (s *settingsRuntimeSurface) refreshMCPStatus(
	lifetime context.Context, key settingsMCPStatusKey, server compozyconfig.MCPServer,
	probe func(context.Context), refresh *settingsMCPStatusRefresh,
) {
	cache := &s.mcpStatusCache
	defer func() {
		refresh.cancel()
		cache.mu.Lock()
		if cache.refreshing[key] == refresh {
			delete(cache.refreshing, key)
		}
		cache.mu.Unlock()
	}()
	select {
	case cache.workers <- struct{}{}:
		defer func() { <-cache.workers }()
	case <-lifetime.Done():
		return
	}
	// The probe executor owns the configured timeout. Keep the parent context
	// active so that a timed-out discovery can record its failure.
	ctx := mcpauth.WithConsentScope(lifetime, key.lens)
	// Shutdown can release a slot before cancellation reaches each queued child.
	if cache.lifetime.Err() != nil || ctx.Err() != nil || s.requireMCPConsent(ctx, key.target, server) != nil {
		return
	}
	if current, err := s.mcpStatusKey(ctx, key.target, server); err == nil && current == key && ctx.Err() == nil {
		probe(ctx)
	}
}
