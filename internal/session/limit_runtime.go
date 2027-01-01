package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

var errLimitRouteChanged = errors.New("session: the reserve model list changed")

type limitChange struct {
	episode   *store.SessionLimitFallback
	returning bool
}

// Admission fills missing runtime fields. Keep the original model intent before that step.
func (req *promptRequest) setPromptRuntime(runtime *RuntimeSelection, snapshot bool) {
	req.runtime = cloneRuntimeSelection(runtime)
	req.modelOverride = runtime != nil && runtime.Model != ""
	req.runtimeSnapshot = snapshot && runtime != nil
}

// Composer and queue snapshots include the default route even without a user selection.
func (req *promptRequest) resolveModelIntent(current *store.SessionLimitFallback, provider, model string) {
	if wait := req.quotaWaitValue(); wait != nil {
		req.modelOverride = wait.ModelOverride
		return
	}
	if !req.runtimeSnapshot {
		return
	}
	req.runtimeSnapshot = false
	next := req.runtime
	if next == nil || next.Model == "" {
		req.modelOverride = false
		return
	}
	if current == nil {
		req.modelOverride = next.Provider != provider || next.Model != model
		return
	}
	matches := func(route *store.SessionRuntimeSelection) bool {
		return route != nil && next.Provider == route.Provider && next.Model == route.Model
	}
	req.modelOverride = !matches(current.Original) && !matches(current.Selected)
}

func (m *Manager) prepareTurnSlot(
	ctx context.Context, s *Session, req *promptRequest, proc *AgentProcess,
) (*AgentProcess, error) {
	s.mu.RLock()
	current := s.limitFallback.Clone()
	revision := s.RuntimeSelectionRevision
	provider, model := s.Provider, s.Model
	s.mu.RUnlock()
	req.resolveModelIntent(current, provider, model)
	synthetic := req.meta.Synthetic
	if req.modelOverride || ManagedRunID(ctx) != "" ||
		(synthetic != nil && quotaSyntheticExcludedOwner(synthetic.Kind)) {
		return m.prepareReservedPromptSlot(ctx, s, req.runtime, proc)
	}
	var change *limitChange
	if wait := req.quotaWaitValue(); wait != nil && wait.LimitFallback != nil {
		next := wait.LimitFallback
		switch {
		case revision != next.Revision:
			req.runtime = s.selectedRuntimeSnapshot()
		case next.Index > 0 && next.Selected != nil:
			req.runtime = runtimeSelectionFromSessionStore(next.Selected)
			if current == nil || current.Selected == nil ||
				!runtimeSelectionsEqual(*req.runtime, *runtimeSelectionFromSessionStore(current.Selected)) {
				change = &limitChange{episode: next}
			}
		default:
			req.runtime = runtimeSelectionFromSessionStore(next.Original)
			if current != nil {
				change = &limitChange{episode: current, returning: true}
			}
		}
	} else if current != nil && req.quotaWaitValue() == nil {
		if m.originalRouteReady(current) {
			req.runtime = runtimeSelectionFromSessionStore(current.Original)
			change = &limitChange{episode: current, returning: true}
		} else {
			req.runtime = runtimeSelectionFromSessionStore(current.Selected)
		}
	}
	if change == nil {
		return m.prepareReservedPromptSlot(ctx, s, req.runtime, proc)
	}
	bound, err := m.switchLimitRuntime(ctx, s, change, proc)
	if err != nil {
		return nil, &promptRuntimeError{cause: refuseProviderStart(s, req.runtime, err)}
	}
	m.markLimitChange(ctx, s, req.turnID, change)
	return bound, nil
}

func (m *Manager) originalRouteReady(episode *store.SessionLimitFallback) bool {
	if episode.Original == nil {
		return false
	}
	if !episode.Until.IsZero() {
		return !episode.Until.After(m.now())
	}
	pool, routed := m.lookupProviderPool(episode.Original.Provider, episode.Original.Model)
	return routed && pool.Status == ProviderPoolOpen
}

func (m *Manager) switchLimitRuntime(
	ctx context.Context, s *Session, change *limitChange, proc *AgentProcess,
) (*AgentProcess, error) {
	if err := s.lockRuntimeApply(ctx); err != nil {
		return nil, fmt.Errorf("session: wait for runtime configuration: %w", err)
	}
	defer s.unlockRuntimeApply()
	snapshot := s.runtimeBindingSnapshot()
	if proc != snapshot.process || s.stopWasRequested() {
		return nil, ErrSessionNotActive
	}
	meta := s.Meta()
	_, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	episode := change.episode
	if revision != episode.Revision {
		return nil, ErrRuntimeSelectionConflict
	}
	index := 0
	route := FallbackRoute{}
	next := runtimeSelectionFromSessionStore(episode.Original)
	if change.returning && episode.OriginalRoute != nil && episode.OriginalRoute.Attempt > 0 {
		route, index = m.originalLimitRoute(ctx, &meta, episode.OriginalRoute)
	} else if !change.returning {
		list, err := m.currentLimitRoutes(ctx, &meta)
		if err != nil {
			return nil, err
		}
		index = episode.Index
		if list.digest != episode.Digest || index < 1 || index > len(list.routes) {
			return nil, errLimitRouteChanged
		}
		route = list.routes[index-1]
		next = runtimeSelectionFromSessionStore(episode.Selected)
		if next == nil || !list.enabled(next.Provider) || !list.admit(*next) {
			return nil, ErrInvalidRuntimeOverride
		}
	}
	plan, err := m.preparePromptRuntimePlanForRoute(ctx, s, *next, route.Command, route.SessionEnv)
	if err != nil {
		return nil, err
	}
	if err := m.validateExplicitStartModel(ctx, &plan.runtime, &plan.spec); err != nil {
		return nil, err
	}
	if snapshot.runtimeRelease != nil {
		if err := m.waitRuntimeRelease(ctx, s, snapshot.runtimeRelease); err != nil {
			return nil, err
		}
	}
	plan.replayHistory = true
	plan.attempt, plan.spec.fallbackAttempt = index, index
	plan.limitChange = change
	return m.replacePromptRuntime(ctx, s, &snapshot, plan)
}

// An earlier startup fallback can bind the original model to a different account.
// Resolve its fingerprint again instead of saving a launch command in the episode.
func (m *Manager) originalLimitRoute(
	ctx context.Context, meta *store.SessionMeta, record *store.SessionAcceptedRoute,
) (FallbackRoute, int) {
	workspace, err := m.resolveResumeWorkspace(ctx, meta)
	if err != nil {
		return FallbackRoute{}, 0
	}
	def, err := resolveWorkspaceSessionAgentDefinition(
		meta.AgentName,
		Type(meta.SessionType),
		&workspace,
		m.agentResolver,
	)
	if err != nil {
		return FallbackRoute{}, 0
	}
	spec, err := sessionStartSpecFromMeta(meta, &workspace, workspace.RootDir)
	if err != nil {
		return FallbackRoute{}, 0
	}
	for i, route := range fallbackRoutesForAgent(&workspace.Config, def) {
		if m.fallbackRouteMatchesAcceptedRoute(ctx, &spec, def, route, record) {
			return route, i + 1
		}
	}
	return FallbackRoute{}, 0
}

// Commit the episode and the accepted binding in the same metadata write.
func (s *Session) commitPromptBinding(
	candidate *AgentProcess, plan *promptRuntimePlan, strategy RuntimeTransitionStrategy, now time.Time,
) (*AgentProcess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if change := plan.limitChange; change != nil {
		if s.RuntimeSelectionRevision != change.episode.Revision {
			return nil, ErrRuntimeSelectionConflict
		}
		if s.State != StateActive || s.stopCause == CauseUserRequested {
			return nil, ErrSessionNotActive
		}
		s.limitFallback = change.episode.Clone()
		if change.returning {
			s.limitFallback = nil
		}
	}
	return s.completeRuntimeTransitionLocked(candidate, plan.selection, strategy, now), nil
}

func (m *Manager) markLimitChange(ctx context.Context, s *Session, turn string, change *limitChange) {
	e := change.episode
	from, to := e.Original, e.Selected
	reason := InputHeldProviderLimit
	summary := fmt.Sprintf("%s reached its limit. This conversation continues on %s/%s.",
		from.Provider, to.Provider, to.Model)
	if change.returning {
		from, to = to, from
		reason = "provider_limit_return"
		summary = fmt.Sprintf("The conversation returned to %s/%s after the provider limit.", to.Provider, to.Model)
	}
	evidence := map[string]any{
		"reason": reason, "provider": to.Provider, "model": to.Model,
		"from_provider": from.Provider, "from_model": from.Model, "return_state": e.ReturnState,
		"at": m.now().UTC().Format(time.RFC3339Nano),
	}
	if !e.Until.IsZero() {
		evidence["until"] = e.Until.UTC().Format(time.RFC3339Nano)
	}
	m.emitTranscriptMarker(ctx, s, turn, transcript.MarkerRuntimeChanged, summary, evidence)
}
