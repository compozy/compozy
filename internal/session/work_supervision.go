package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/events"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

var errSupervisionActivityResumed = errors.New("session: activity resumed before inactivity stop")

// The counter and supervision receipts both live for the lifetime of the daemon.
// A batch can capture a cutoff before the store selects its first row.
var supervisionOccurrence atomic.Uint64

func supervisionAlerts(state *SupervisionState) []SignalSourceState {
	var alerts []SignalSourceState
	if state != nil {
		// Inspect sorts the sources by kind, reference and state.
		for _, source := range state.Sources {
			switch source.State {
			case signalSourceUnknown, signalSourceAttention, signalSourceStale:
				alerts = append(alerts, source)
			}
		}
	}
	return alerts
}

// raisesSupervisionAlert ignores recovered sources and changed error details.
func raisesSupervisionAlert(previous, alerts []SignalSourceState) bool {
	return slices.ContainsFunc(alerts, func(alert SignalSourceState) bool {
		return !slices.ContainsFunc(previous, func(old SignalSourceState) bool {
			return old.Kind == alert.Kind && old.Ref == alert.Ref && old.State == alert.State
		})
	})
}

func (s *Session) installSupervisionLocked(state *SupervisionState) []SignalSourceState {
	previous := s.supervisionState
	alerts := supervisionAlerts(state)
	switch {
	case len(alerts) == 0:
		s.supervisionReportedSources = nil
	case previous != nil && previous.generation != 0 && !raisesSupervisionAlert(supervisionAlerts(previous), alerts):
		state.generation = previous.generation
		state.acknowledged = previous.acknowledged
	default:
		state.generation = supervisionOccurrence.Add(1)
	}
	s.supervisionState = state
	return alerts
}

// Supervise inspects live sessions; the daemon owns its joined periodic cadence.
func (m *Manager) Supervise(ctx context.Context, now time.Time) error {
	m.supervisionMu.Lock()
	defer m.supervisionMu.Unlock()
	type supervisionTarget struct {
		session *Session
		depth   int
	}
	m.mu.RLock()
	targets := make([]supervisionTarget, 0, len(m.sessions))
	for _, target := range m.sessions {
		targets = append(targets, supervisionTarget{session: target})
	}
	m.mu.RUnlock()

	// A parent's work signals use its children's snapshots. Refresh the children first.
	for i := range targets {
		entry := &targets[i]
		entry.session.mu.RLock()
		if lineage := entry.session.Lineage; lineage != nil {
			entry.depth = lineage.SpawnDepth
		}
		entry.session.mu.RUnlock()
	}
	slices.SortFunc(targets, func(a, b supervisionTarget) int { return cmp.Compare(b.depth, a.depth) })

	var errs []error
	for _, entry := range targets {
		if err := ctx.Err(); err != nil {
			return errors.Join(errors.Join(errs...), err)
		}
		target := entry.session
		target.mu.RLock()
		active := target.State == StateActive && target.replacedBySessionID == ""
		target.mu.RUnlock()
		if !active {
			continue
		}
		if err := m.superviseSession(ctx, target, now.UTC()); err != nil {
			errs = append(errs, fmt.Errorf("supervise session %s: %w", target.ID, err))
		}
	}
	m.retryChildSettleWakes(ctx)
	m.retryDeferredSpawnWakes(ctx)
	return errors.Join(errs...)
}

func (m *Manager) superviseSession(ctx context.Context, target *Session, now time.Time) error {
	target.supervisionInspectMu.Lock()
	target.mu.RLock()
	progress := target.supervisionProgressAt
	target.mu.RUnlock()
	policy := m.supervision.QuietPolicy()
	state := m.workSignals.Inspect(ctx, target.ID, now)
	quotaWait, _, quotaWaitErr := m.QuotaWaitForSession(ctx, target.ID)
	target.mu.Lock()
	if target.State != StateActive || target.replacedBySessionID != "" || target.supervisionProgressAt != progress {
		target.mu.Unlock()
		target.supervisionInspectMu.Unlock()
		return nil
	}
	before := target.infoLocked()
	previous := CloneSupervisionState(target.supervisionState)
	prevQuotaWait := target.quotaWait.Clone()
	if quotaWaitErr == nil {
		target.quotaWait = quotaWait.Clone()
	}
	state.QuietWarning = previous.QuietWarning
	turnInFlight := target.turnAwaitsAgentLocked()
	updateSupervisionQuietStateLocked(target, state, policy, now, turnInFlight)
	release := idleRuntimeReleaseDueLocked(target, state, m.supervision.IdleReleaseAfter, now)
	alerts := target.installSupervisionLocked(state)
	changed := !supervisionStateEqual(previous, state) || !quotaWaitInfoEqual(prevQuotaWait, target.quotaWait)
	attentionChanged := len(alerts) > 0 && !slices.Equal(target.supervisionReportedSources, alerts)
	warning := state.QuietWarning != nil && !target.supervisionWarningRecordedAt.Equal(state.QuietWarning.WarnedAt)
	stop := !target.supervisionStopAt.IsZero() && !now.Before(target.supervisionStopAt)
	target.mu.Unlock()
	if reclassified := m.retryEarlyStopClassification(ctx, target); reclassified || changed {
		after := target.Info()
		if !reclassified && supervisionTurnProgress(before, after) {
			change := sessionCatalogEventFromInfo(CatalogEventUpserted, after)
			change.TurnProgress = true
			m.publishSessionCatalogEvent(change)
		} else {
			m.publishLifecycleAttentionTransitionWake(ctx, before, after, settledTurn{})
		}
	}
	m.flushEarlyStopRetry(ctx, target)
	target.supervisionInspectMu.Unlock()
	m.checkSilentQuotaTurn(ctx, target, state, now)
	return m.applySupervisionOutcomes(ctx, target, state, alerts, attentionChanged, warning, stop, release, progress)
}

func (m *Manager) applySupervisionOutcomes(
	ctx context.Context,
	target *Session,
	state *SupervisionState,
	alerts []SignalSourceState,
	attentionChanged bool,
	warning bool,
	stop bool,
	release bool,
	progress time.Time,
) error {
	if attentionChanged {
		if err := m.recordSupervisionEvent(ctx, target, events.SessionSupervisionSourceError, state); err != nil {
			return err
		}
		target.mu.Lock()
		if current := target.supervisionState; current != nil && current.generation == state.generation {
			target.supervisionReportedSources = alerts
		}
		target.mu.Unlock()
	}
	if warning {
		if err := m.recordSupervisionEvent(ctx, target, events.SessionSupervisionWarning, state); err != nil {
			return err
		}
		target.mu.Lock()
		target.supervisionWarningRecordedAt = state.QuietWarning.WarnedAt
		target.mu.Unlock()
	}
	if stop {
		err := m.RequestStopWithCause(ctx, target.ID, CauseInactivity, "inactivity")
		if errors.Is(err, errSupervisionActivityResumed) {
			return nil
		}
		return err
	}
	if release {
		return m.releaseIdleRuntime(ctx, target, progress)
	}
	return nil
}

// updateSupervisionQuietStateLocked advances only the currently observed quiet episode.
// Quiet is a hung-turn watchdog: a session that is not waiting on the agent (idle, or
// blocked on the operator's answer) never accrues silence. The caller holds target.mu
// across observation validation and publication decisions.
func updateSupervisionQuietStateLocked(
	target *Session, state *SupervisionState, policy compozyconfig.QuietPolicy, now time.Time, turnInFlight bool,
) {
	unknown := supervisionSourceUnknown(state)
	switch {
	case !turnInFlight || slices.ContainsFunc(state.WorkSignals, func(signal WorkSignal) bool {
		return signal.Kind != WorkSignalHeldInput && signal.Kind != WorkSignalAgentProgress
	}) || (policy.WarningAfter == 0 && policy.StopAfterQuiet == 0):
		target.supervisionQuietSince = time.Time{}
		state.QuietWarning = nil
	case unknown:
		// Do not accrue unobserved silence; a recovered source starts a new episode.
		target.supervisionQuietSince = time.Time{}
		state.QuietWarning = nil
	default:
		if target.supervisionQuietSince.IsZero() {
			target.supervisionQuietSince = now
		}
		// Agent progress is a timestamped sample. Its freshness must not add time to the quiet window.
		if target.supervisionProgressAt.After(target.supervisionQuietSince) {
			target.supervisionQuietSince = target.supervisionProgressAt
		}
		if policy.WarningAfter > 0 && state.QuietWarning == nil &&
			now.Sub(target.supervisionQuietSince) >= policy.WarningAfter {
			state.QuietWarning = &QuietWarning{QuietSince: target.supervisionQuietSince, WarnedAt: now}
			if policy.StopGrace > 0 {
				at := now.Add(policy.StopGrace)
				state.QuietWarning.StopAt = &at
			}
		}
	}
	target.supervisionStopAt = time.Time{}
	if !target.supervisionQuietSince.IsZero() {
		if policy.StopAfterQuiet > 0 {
			target.supervisionStopAt = target.supervisionQuietSince.Add(policy.StopAfterQuiet)
			if state.QuietWarning != nil {
				at := target.supervisionStopAt
				state.QuietWarning.StopAt = &at
			}
		} else if state.QuietWarning != nil && state.QuietWarning.StopAt != nil {
			target.supervisionStopAt = *state.QuietWarning.StopAt
		}
	}
}

func supervisionSourceUnknown(state *SupervisionState) bool {
	return slices.ContainsFunc(
		state.Sources,
		func(source SignalSourceState) bool { return source.State == signalSourceUnknown },
	)
}

// The first inspection fills absent sources. Later inspections renew the progress timestamp.
// Both changes affect only the running row when no other signal or warning enters or leaves.
func supervisionTurnProgress(before, after *Info) bool {
	if before.State != StateActive || after.State != StateActive ||
		BadgeForInfo(before) != BadgeRunning || BadgeForInfo(after) != BadgeRunning ||
		before.ActiveTurnID == "" || before.ActiveTurnID != after.ActiveTurnID ||
		!sessionAttentionProjectionEqual(attentionProjectionFromInfo(before), attentionProjectionFromInfo(after)) {
		return false
	}
	for _, state := range []*SupervisionState{before.Supervision, after.Supervision} {
		if state == nil || state.QuietWarning != nil || supervisionNeedsAttention(state) {
			return false
		}
		for _, signal := range state.WorkSignals {
			if signal.Kind != WorkSignalAgentProgress {
				return false
			}
		}
	}
	return len(after.Supervision.WorkSignals) > 0
}

func supervisionStateEqual(a, b *SupervisionState) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if !slices.EqualFunc(a.WorkSignals, b.WorkSignals, workSignalEqual) || !slices.Equal(a.Sources, b.Sources) {
		return false
	}
	return quietWarningEqual(a.QuietWarning, b.QuietWarning)
}

func workSignalEqual(a, b WorkSignal) bool {
	return a.HeldReason == b.HeldReason &&
		a.HeldInstanceID == b.HeldInstanceID &&
		a.Kind == b.Kind &&
		a.Since.Equal(b.Since) &&
		a.Ref == b.Ref &&
		a.ValidUntil.Equal(b.ValidUntil) &&
		a.StaleAttention == b.StaleAttention &&
		a.OutsideRuntime == b.OutsideRuntime &&
		a.AttentionReason == b.AttentionReason &&
		quotaWaitInfoEqual(a.QuotaWait, b.QuotaWait)
}

func quietWarningEqual(a, b *QuietWarning) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if !a.QuietSince.Equal(b.QuietSince) || !a.WarnedAt.Equal(b.WarnedAt) {
		return false
	}
	if (a.StopAt == nil) != (b.StopAt == nil) {
		return false
	}
	return a.StopAt == nil || a.StopAt.Equal(*b.StopAt)
}
