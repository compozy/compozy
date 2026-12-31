package providerusage

import (
	"context"
	"time"

	"github.com/jonboulle/clockwork"
)

type flightBudget struct {
	clock    clockwork.Clock
	deadline time.Time
}

type flightBudgetKey struct{}

func withFlightBudget(ctx context.Context, clock clockwork.Clock, timeout time.Duration) context.Context {
	if clock == nil || timeout <= 0 {
		return ctx
	}
	return context.WithValue(ctx, flightBudgetKey{}, flightBudget{
		clock:    clock,
		deadline: clock.Now().Add(timeout),
	})
}

// withOptionalLookupBudget bounds an optional enrichment call to half of the
// remaining owning flight (or context) budget so a stalled enrichment cannot
// exhaust the flight before already-collected summary windows are published.
func withOptionalLookupBudget(ctx context.Context) (context.Context, context.CancelFunc) {
	if budget, ok := ctx.Value(flightBudgetKey{}).(flightBudget); ok && budget.clock != nil {
		remaining := budget.deadline.Sub(budget.clock.Now())
		if remaining < 2 {
			child, cancel := context.WithCancel(ctx)
			cancel()
			return child, cancel
		}
		child, cancel := context.WithCancel(ctx)
		timer := budget.clock.AfterFunc(remaining/2, cancel)
		return child, func() {
			timer.Stop()
			cancel()
		}
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return ctx, func() {}
	}
	remaining := time.Until(deadline)
	if remaining < 2 {
		child, cancel := context.WithCancel(ctx)
		cancel()
		return child, cancel
	}
	return context.WithTimeout(ctx, remaining/2)
}

func (s *Manager) runFlight(ctx context.Context, profile, id string, state *targetState, f *flight) {
	defer s.wg.Done()
	defer func() { s.mu.Lock(); defer s.mu.Unlock(); s.finishFlightLocked(profile, state, f) }()
	timeout := 30 * time.Second
	if family := s.targetFamily(state); family == codexProviderID ||
		family == claudeProviderID ||
		family == ProviderProxyCollectorID {
		timeout = 60 * time.Second
	}
	defer f.cancel()
	ctx = withFlightBudget(ctx, s.options.Clock, timeout)
	deadline := s.options.Clock.AfterFunc(timeout, f.cancel)
	defer deadline.Stop()
	intent := f.intent
	for ctx.Err() == nil {
		outcome, retry := s.collectOnce(ctx, profile, id, state, f, intent)
		if retry {
			continue
		}
		s.mu.Lock()
		rerun := false
		if f.sourceChanged {
			f.sourceChanged = false
			state.lastSuccess = time.Time{}
			if a := s.accounts[state.accountKey]; a != nil {
				a.success = nil
			}
			rerun = true
		} else if intent == IntentBackground && f.explicit && explicitRecovery(state.target.Collector(), outcome) {
			// A retried flight may now collect through another family after a target change.
			intent = IntentExplicit
			f.intent = IntentExplicit
			rerun = true
		}
		if !rerun {
			s.finishFlightLocked(profile, state, f)
		}
		s.mu.Unlock()
		if !rerun {
			return
		}
	}
}

func (s *Manager) targetFamily(state *targetState) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return state.target.Collector()
}

func explicitRecovery(family string, e *UsageError) bool {
	if e == nil {
		return false
	}
	switch e.Code {
	case ErrorCodeAuthMissing:
		return family == claudeProviderID
	case ErrorCodeKeychainConsentRequired,
		ErrorCodeKeychainDenied,
		ErrorCodeKeychainReadTimeout,
		ErrorCodeKeychainTokenExpired,
		ErrorCodeAuthExpired,
		ErrorCodeProviderRateLimited:
		return true
	default:
		return false
	}
}

// collectOnce publishes only identity-fenced collection results and reports verified authentication outside the lock.
func (s *Manager) collectOnce(
	ctx context.Context,
	profile, id string,
	state *targetState,
	f *flight,
	intent Intent,
) (*UsageError, bool) {
	s.mu.Lock()
	if !s.currentLocked(profile, id, state) {
		s.mu.Unlock()
		return nil, false
	}
	target := state.target
	epoch := state.epoch
	collector := s.options.Collectors[target.Collector()]
	s.mu.Unlock()
	started := s.options.Clock.Now()
	identity, err := collector.Identity(ctx, target, intent)
	s.mu.Lock()
	if !s.currentLocked(profile, id, state) {
		s.mu.Unlock()
		return nil, false
	}
	if state.target.RouteFingerprint != target.RouteFingerprint || state.epoch != epoch {
		s.mu.Unlock()
		return nil, true
	}
	allowed, skippedOutcome, published := s.admitLocked(profile, id, state, f, intent, identity, err, started)
	status := state.snapshot.Status
	s.mu.Unlock()
	if published {
		s.observeCollection(state, profile, id, "", status, intent, started, skippedOutcome)
	}
	if !allowed {
		return skippedOutcome, false
	}
	snapshot, outcome := s.collectAccount(ctx, profile, state, epoch, target, intent, identity, err, f.maxAge)
	if err, recollect := s.resolvePublication(ctx, profile, id, state, epoch, identity, intent, started); err != nil {
		return err, recollect
	}
	// A completed timeout still needs a bounded ownership check before publishing its error.
	fenceCtx, fenceCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer fenceCancel()
	currentTarget, valid := s.fenceTarget(profile, id, state, epoch)
	if !valid {
		return outcome, true
	}

	validated := false
	if identity != (CredentialIdentity{}) {
		mismatch, validationErr := validatePublication(fenceCtx, collector, currentTarget, identity)
		if mismatch {
			s.discardOwnership(profile, id, state)
			return outcome, true
		}
		if validationErr != nil && outcome == nil {
			outcome = AsUsageError(validationErr, target.ProviderName)
		}
		validated = validationErr == nil
	}

	s.mu.Lock()
	if !s.currentLocked(profile, id, state) {
		s.mu.Unlock()
		return outcome, false
	}
	if state.target.RouteFingerprint != target.RouteFingerprint || state.epoch != epoch {
		s.mu.Unlock()
		return outcome, true
	}
	if validated {
		// A newer verified publication fences delayed read evidence, including A-to-B-to-A logins.
		state.validationSeq++
	}
	s.publishLocked(profile, id, state, target, identity, snapshot, outcome)
	status = state.snapshot.Status
	source := snapshotSource(state.snapshot)
	s.mu.Unlock()
	s.observeCollection(state, profile, id, source, status, intent, started, outcome)
	s.notifyAuthentication(ctx, target, outcome == nil && validated)

	return outcome, false
}

func collectionOutcome(ctx context.Context, provider string, err error) *UsageError {
	var outcome *UsageError
	if err != nil {
		outcome = AsUsageError(err, provider)
	}
	if ctx.Err() != nil && outcome == nil {
		outcome = NewUsageError(ErrorCodeProviderUnavailable, provider)
	}
	return outcome
}

func (s *Manager) fenceTarget(profile, id string, state *targetState, epoch uint64) (Target, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.currentLocked(profile, id, state) || state.epoch != epoch {
		return Target{}, false
	}
	return state.target, true
}

func (s *Manager) currentLocked(profile, id string, state *targetState) bool {
	return s.enabled && !s.stopped && s.profiles[profile] != nil && s.profiles[profile].targets[id] == state &&
		state.target.Status == ""
}

func (s *Manager) finishFlightLocked(profile string, state *targetState, f *flight) {
	if state.flight != f {
		return
	}
	state.flight = nil
	if p := s.profiles[profile]; s.enabled && !s.stopped && p != nil {
		s.changedLocked(p)
	}
	close(f.done)
}

func validatePublication(
	ctx context.Context,
	collector Collector,
	target Target,
	identity CredentialIdentity,
) (bool, error) {
	if validator, ok := collector.(PublicationValidator); ok {
		err := validator.ValidateIdentity(ctx, target, identity)
		return err != nil, err
	}
	current, err := collector.Identity(ctx, target, IntentBackground)
	return !identity.Same(current), err
}

func (s *Manager) discardOwnership(profile, id string, state *targetState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.currentLocked(profile, id, state) {
		return
	}
	state.snapshot = initialSnapshot(state.target, s.options.Collectors[state.target.Collector()])
	state.hasIdentity = false
	state.lastSuccess = time.Time{}
	state.cooldownUntil = time.Time{}
	s.changedLocked(s.profileLocked(profile))
}

func (s *Manager) notifyAuthentication(ctx context.Context, target Target, verified bool) {
	if verified && s.options.OnAuthenticated != nil {
		s.options.OnAuthenticated(ctx, target)
	}
}
