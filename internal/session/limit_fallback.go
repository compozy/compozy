package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

type limitRoutes struct {
	policy  compozyconfig.SessionProviderFallbackConfig
	digest  string
	routes  []FallbackRoute
	enabled func(string) bool
	admit   func(RuntimeSelection) bool
}

// Resolve the active workspace and agent for each decision. Never retain launch secrets in the queue.
func (m *Manager) currentLimitRoutes(ctx context.Context, meta *store.SessionMeta) (limitRoutes, error) {
	workspace, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		return limitRoutes{}, err
	}
	cfg := &workspace.Config
	def, err := resolveWorkspaceSessionAgentDefinition(
		meta.AgentName,
		Type(meta.SessionType),
		&workspace,
		m.agentResolver,
	)
	if err != nil {
		return limitRoutes{}, err
	}
	routes := fallbackRoutesForAgent(cfg, def)
	raw, err := json.Marshal(routes)
	if err != nil {
		return limitRoutes{}, fmt.Errorf("session: encode fallback routes: %w", err)
	}
	return limitRoutes{
		policy: cfg.Session.ProviderFallback, routes: routes, digest: fmt.Sprintf("%x", sha256.Sum256(raw)),
		enabled: func(provider string) bool { return !cfg.IsProviderDisabled(provider) },
		admit: func(next RuntimeSelection) bool {
			return m.validateRuntimeModelAtAdmission(ctx, nil, next, meta) == nil &&
				m.refuseWiderRuntimePermissions(meta, &workspace, next) == nil
		},
	}, nil
}

func (m *Manager) planLimitFallback(
	ctx context.Context, target *Session, key quotaGateKey, pool ProviderPoolState, now time.Time,
	input *quotaTurnInputSnapshot,
) *store.SessionLimitFallback {
	if input != nil && input.modelOverride {
		return nil
	}
	if target == nil || target.isInternalRole() || target.userStopRequested() {
		return nil
	}
	meta := target.Meta()
	if meta.SessionType == string(SessionTypeSystem) || meta.SessionType == string(SessionTypeTriage) ||
		meta.SessionType == string(SessionTypeCoordinator) {
		return nil
	}
	selected, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	if selected != nil && selected.Model != "" {
		return nil
	}
	list, err := m.currentLimitRoutes(ctx, &meta)
	if err != nil {
		return nil
	}
	episode := meta.LimitFallback.Clone()
	if !list.acceptsLimit(pool, now, episode != nil) {
		return nil
	}
	reset := time.Time{}
	if pool.ReopensAt != nil {
		reset = pool.ReopensAt.UTC()
	}
	if episode == nil {
		original := effectiveRuntimeFromMeta(&meta)
		original.Provider, original.Model = key.provider, key.model
		episode = &store.SessionLimitFallback{
			OriginalRoute: store.CloneSessionAcceptedRoute(meta.AcceptedRoute),
			Original:      storeSessionRuntimeSelection(original), Reason: InputHeldProviderLimit,
			Revision: revision, Until: reset, ReturnState: "timed",
		}
		if reset.IsZero() {
			episode.ReturnState = unknownValue
		}
	}
	refused := store.SessionLimitedRoute{
		Provider: key.provider,
		Model:    key.model,
		Reset:    reset,
		Proxy:    key.routeID != "",
	}
	episode.Tried = slices.DeleteFunc(episode.Tried, func(r store.SessionLimitedRoute) bool {
		return r.Provider == key.provider && r.Model == key.model
	})
	episode.Tried = append(episode.Tried, refused)
	m.selectLimitRoute(&list, episode, meta.ProfileID, now)
	return episode
}

func (l *limitRoutes) acceptsLimit(pool ProviderPoolState, now time.Time, continuing bool) bool {
	if !l.policy.OnLimit || len(l.routes) == 0 || pool.AccountsAvailable > 0 || !pool.ResumeSessions {
		return false
	}
	if pool.Status != ProviderPoolWaiting && pool.Status != ProviderPoolNoAccount {
		return false
	}
	if pool.ReopensAt == nil || pool.ReopensAt.IsZero() {
		return pool.Status == ProviderPoolNoAccount
	}
	return continuing || pool.ReopensAt.Sub(now) >= l.policy.MinWait
}

func (m *Manager) selectLimitRoute(
	list *limitRoutes, episode *store.SessionLimitFallback, profile string, now time.Time,
) {
	episode.Digest = list.digest
	episode.Selected = nil
	episode.Index = 0
	episode.NextSelectionAt = time.Time{}
	if episode.Original == nil {
		return
	}
	original := runtimeSelectionFromSessionStore(episode.Original)
	if list.enabled(original.Provider) && m.limitRouteAvailable(episode, original, profile, now) {
		episode.Selected = store.CloneSessionRuntimeSelection(episode.Original)
		return
	}
	if !list.policy.OnLimit {
		return
	}
	for i, route := range list.routes {
		next, err := canonicalRuntimeSelection(route.selection())
		if err != nil || !list.enabled(next.Provider) || !m.limitRouteAvailable(episode, next, profile, now) ||
			!list.admit(*next) {
			continue
		}
		episode.Selected = storeSessionRuntimeSelection(next)
		episode.Index = i + 1
		episode.NextSelectionAt = time.Time{}
		return
	}
}

func (m *Manager) limitRouteAvailable(
	episode *store.SessionLimitFallback, next *RuntimeSelection, profile string, now time.Time,
) bool {
	pool, routed := m.lookupProviderPool(next.Provider, next.Model)
	if routed && (pool.Status != ProviderPoolOpen || !pool.ResumeSessions) {
		if pool.ReopensAt != nil {
			noteNextSelection(episode, *pool.ReopensAt, now)
		}
		return false
	}
	for _, tried := range episode.Tried {
		if tried.Provider != next.Provider || tried.Model != next.Model {
			continue
		}
		if tried.Proxy && routed {
			continue
		}
		if tried.Reset.IsZero() || tried.Reset.After(now) {
			noteNextSelection(episode, tried.Reset, now)
			return false
		}
	}
	if !routed {
		limits := &m.providerLimits
		limits.mu.Lock()
		defer limits.mu.Unlock()
		for key, limit := range limits.routes {
			if key.profileID == profile && key.provider == next.Provider && key.model == next.Model &&
				key.proxyRoute == "" && limit.until.After(now) {
				noteNextSelection(episode, limit.until, now)
				return false
			}
		}
	}
	return true
}

func noteNextSelection(episode *store.SessionLimitFallback, reset, now time.Time) {
	if reset.After(now) && (episode.NextSelectionAt.IsZero() || reset.Before(episode.NextSelectionAt)) {
		episode.NextSelectionAt = reset.UTC()
	}
}

func (m *Manager) setLimitWaitRoute(wait *store.SessionInputQuotaWait, episode *store.SessionLimitFallback) {
	wait.LimitFallback = episode
	if episode == nil || episode.Selected == nil {
		return
	}
	wait.Provider = episode.Selected.Provider
	wait.Model = episode.Selected.Model
	pool, _ := m.lookupProviderPool(wait.Provider, wait.Model)
	wait.RouteID = pool.RouteID
}

func limitSelectionPending(wait *store.SessionInputQuotaWait) bool {
	return wait != nil && wait.LimitFallback != nil && wait.LimitFallback.Selected == nil
}
