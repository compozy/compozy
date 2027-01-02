package providerusage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"sync"
	"time"

	"log/slog"

	"github.com/jonboulle/clockwork"
)

type Manager struct {
	lifecycle sync.Mutex
	closeOnce sync.Once
	closeErr  error
	mu        sync.Mutex
	options   Options
	profiles  map[string]*profileState
	accounts  map[accountKey]*accountState
	root      context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	bootID    string
	enabled   bool
	stopped   bool
	started   bool
	scheduler *scheduleRun
	// resolveSeq orders target resolutions so an older read never overwrites a newer one.
	resolveSeq uint64
}

type profileState struct {
	revision uint64
	// appliedSeq is the resolveSeq of the newest resolution applied to this profile.
	appliedSeq  uint64
	targets     map[string]*targetState
	order       []string
	subscribers map[chan Revision]struct{}
}

type targetState struct {
	readFence     *credentialReadFence
	epoch         uint64
	validationSeq uint64
	target        Target
	snapshot      Snapshot
	identity      CredentialIdentity
	hasIdentity   bool
	lastSuccess   time.Time
	flight        *flight
	// cooldownUntil is the identity cooldown end this target last published.
	cooldownUntil time.Time
	// accountKey is the identity this target last read, set before collecting so a clear can reach
	// an in-flight first collection.
	accountKey accountKey
	// observed is the result that the last log line of this target reported.
	observed collectionResult
}

// collectionResult is the part of a collection that an operator follows in the log.
type collectionResult struct {
	status Status
	code   ErrorCode
}

type flight struct {
	cancel        context.CancelFunc
	done          chan struct{}
	intent        Intent
	explicit      bool
	sourceChanged bool
	maxAge        time.Duration
}

var _ Service = (*Manager)(nil)

func NewService(options Options) *Manager {
	if options.Clock == nil {
		options.Clock = clockwork.NewRealClock()
	}
	if options.RefreshInterval == 0 {
		options.RefreshInterval = 5 * time.Minute
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	options.Collectors = maps.Clone(options.Collectors)
	root, cancel := context.WithCancel(context.Background())
	var id [16]byte
	rand.Read(id[:])
	return &Manager{
		options:  options,
		profiles: make(map[string]*profileState),
		accounts: make(map[accountKey]*accountState),
		root:     root,
		cancel:   cancel,
		bootID:   "b_" + hex.EncodeToString(id[:]),
		enabled:  !options.Disabled,
	}
}

func (s *Manager) BootID() string { return s.bootID }

func (s *Manager) profileLocked(id string) *profileState {
	p := s.profiles[id]
	if p == nil {
		p = &profileState{targets: make(map[string]*targetState), subscribers: make(map[chan Revision]struct{})}
		s.profiles[id] = p
	}
	return p
}

func (s *Manager) resolveTargets(ctx context.Context, profile string, owner *targetState) ([]*flight, error) {
	if s.options.Resolver == nil {
		return nil, nil
	}
	s.mu.Lock()
	if owner != nil && !s.currentLocked(profile, owner.target.ProviderID, owner) {
		s.mu.Unlock()
		return nil, nil
	}
	previous := s.profiles[profile]
	s.resolveSeq++
	seq := s.resolveSeq
	s.mu.Unlock()
	targets, err := s.options.Resolver.Targets(ctx, profile)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled || s.stopped || (previous != nil && s.profiles[profile] != previous) {
		return nil, nil
	}
	p := s.profileLocked(profile)
	// A resolution that started before an already applied one read older config,
	// so applying it would restore targets a later reconcile removed or disabled.
	if seq < p.appliedSeq {
		return nil, nil
	}
	p.appliedSeq = seq
	return s.applyTargetsLocked(p, profile, targets), nil
}

// applyTargetsLocked replaces a profile's targets, canceling flights for removed or failed routes.
func (s *Manager) applyTargetsLocked(p *profileState, profile string, targets []Target) []*flight {
	var canceled []*flight
	var replacements []string
	seen := make(map[string]bool, len(targets))
	order := make([]string, 0, len(targets))
	changed := false
	for _, target := range targets {
		seen[target.ProviderID] = true
		order = append(order, target.ProviderID)
		state := p.targets[target.ProviderID]
		if state == nil {
			state = &targetState{}
			p.targets[target.ProviderID] = state
		}
		if targetChanged(state.target, target) {
			if s.shouldCollectTargetLocked(state.target) {
				replacements = append(replacements, target.ProviderID)
			}
			state.epoch++
			state.snapshot = initialSnapshot(target, s.options.Collectors[target.Collector()])
			state.hasIdentity = false
			state.readFence = nil
			state.lastSuccess = time.Time{}
			state.cooldownUntil = time.Time{}
			state.accountKey = ""
			changed = true
		}
		if target.Status != "" && state.flight != nil {
			state.flight.cancel()
			canceled = append(canceled, state.flight)
		}
		state.target = target
	}
	for id := range p.targets {
		if !seen[id] {
			removed := p.targets[id].target
			if cache, ok := s.options.Collectors[removed.Collector()].(TargetCredentialCache); ok {
				cache.ForgetTarget(removed)
			}
			if f := p.targets[id].flight; f != nil {
				f.cancel()
				canceled = append(canceled, f)
			}
			delete(p.targets, id)
			changed = true
		}
	}
	if !slices.Equal(p.order, order) {
		changed = true
	}
	p.order = order
	if changed {
		s.changedLocked(p)
	}
	s.admitFlightsLocked(p, replacements, RefreshRequest{ProfileID: profile, Intent: IntentBackground})
	return canceled
}

// New targets share startup jitter, but join an active scheduler without waiting an interval.
func (s *Manager) shouldCollectTargetLocked(previous Target) bool {
	return previous.ProviderID != "" || (s.scheduler != nil && !s.scheduler.initial)
}

func targetChanged(previous, current Target) bool {
	return previous.ProviderID == "" || previous.Collector() != current.Collector() ||
		previous.RouteFingerprint != current.RouteFingerprint ||
		previous.Status != current.Status || usageErrorKey(previous.Error) != usageErrorKey(current.Error) ||
		!maps.Equal(previous.Route.BoundSecrets, current.Route.BoundSecrets)
}

// usageErrorKey lets a resolver error whose message changes, such as a new selector key, replace the
// published snapshot even when the status stays the same.
func usageErrorKey(err *UsageError) string {
	if err == nil {
		return ""
	}
	return string(err.Code) + "\x00" + err.Message
}

func initialSnapshot(t Target, collector Collector) Snapshot {
	result := Snapshot{
		ProviderID:   t.ProviderID,
		ProviderName: t.ProviderName,
		Status:       t.Status,
		Error:        t.Error,
		Windows:      []Window{},
		Balances:     []Balance{},
		SpendCaps:    []SpendCap{},
	}
	if result.Status == "" {
		result.Status = StatusRefreshing
		if collector == nil {
			result.Status = StatusUnsupported
			result.Error = NewUsageError(ErrorCodeNoCollector, t.ProviderName)
		}
	}
	return result
}

func (s *Manager) Envelope(ctx context.Context, profile string) (Envelope, error) {
	if err := s.resolve(ctx, profile); err != nil {
		return Envelope{}, err
	}
	verified := s.fenceRead(ctx, profile)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.envelopeLocked(profile, verified), nil
}

func (s *Manager) envelopeLocked(profile string, verified map[*Account]bool) Envelope {
	p := s.profiles[profile]
	now := s.options.Clock.Now()
	result := Envelope{
		KeychainSupported: KeychainSupported(),
		ProfileID:         profile,
		Revision:          0,
		GeneratedAt:       now,
		Enabled:           s.enabled,
		Targets:           []Snapshot{},
	}
	if p != nil {
		result.Revision = p.revision
	}
	if !s.enabled || p == nil {
		return result
	}
	for _, id := range p.order {
		row := p.targets[id]
		if row.snapshot.Status == StatusOK && row.snapshot.MeasuredAt != nil &&
			now.Sub(*row.snapshot.MeasuredAt) > 3*s.options.RefreshInterval {
			row.snapshot.Status = StatusStale
			s.changedLocked(p)
		}
		snapshot := cloneSnapshot(row.snapshot)
		snapshot.AccountVerified = snapshot.Status == StatusOK && verified[row.snapshot.Account]
		snapshot.Refreshing = row.flight != nil && row.target.Status == ""
		if collector := row.target.Collector(); collector != snapshot.ProviderID &&
			collector != ProviderProxyCollectorID {
			snapshot.CollectorID = collector
		}
		result.Targets = append(result.Targets, snapshot)
	}
	result.Revision = p.revision
	result.Tray = SelectTray(result.Targets)
	return result
}

func (s *Manager) changedLocked(p *profileState) {
	p.revision++
	for ch := range p.subscribers {
		select {
		case <-ch:
		default:
		}
		ch <- Revision{Revision: p.revision, BootID: s.bootID}
	}
}

func (s *Manager) Subscribe(profile string) (<-chan Revision, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.profileLocked(profile)
	ch := make(chan Revision, 1)
	p.subscribers[ch] = struct{}{}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if _, subscribed := p.subscribers[ch]; subscribed {
				delete(p.subscribers, ch)
				close(ch)
			}
		})
	}
}

func (s *Manager) Refresh(ctx context.Context, req RefreshRequest) (Envelope, error) {
	if req.Wait < 0 || req.Wait > 30*time.Second || req.MaxAge < 0 ||
		(req.Intent != "" && req.Intent != IntentBackground && req.Intent != IntentExplicit) {
		return Envelope{}, NewUsageError(ErrorCodeInvalidRequest, "")
	}
	if err := s.resolve(ctx, req.ProfileID); err != nil {
		return Envelope{}, err
	}
	flights, err := s.startRefresh(req)
	if err != nil {
		return Envelope{}, err
	}

	if req.Wait == 0 {
		return s.cached(req.ProfileID), nil
	}
	timer := s.options.Clock.NewTimer(req.Wait)
	defer timer.Stop()
	for _, f := range flights {
		select {
		case <-f.done:
		case <-ctx.Done():
			return s.cached(req.ProfileID), ctx.Err()
		case <-timer.Chan():
			return s.cached(req.ProfileID), nil
		}
	}
	return s.cached(req.ProfileID), nil
}

func (s *Manager) cached(profile string) Envelope {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.envelopeLocked(profile, nil)
}

func (s *Manager) admitFlightsLocked(p *profileState, ids []string, req RefreshRequest) []*flight {
	flights := make([]*flight, 0, len(ids))
	for _, id := range ids {
		state := p.targets[id]
		if state.target.Status != "" || s.options.Collectors[state.target.Collector()] == nil {
			continue
		}
		f := state.flight
		if f == nil {
			intent := req.Intent
			if intent == "" {
				intent = IntentBackground
			}
			ctx, cancel := context.WithCancel(s.root)
			f = &flight{
				cancel: cancel,
				done:   make(chan struct{}),
				intent: intent,
				maxAge: max(req.MaxAge, 30*time.Second),
			}
			state.flight = f
			s.wg.Add(1)
			go s.runFlight(ctx, req.ProfileID, id, state, f)
			s.changedLocked(p)
		} else if req.Intent == IntentExplicit && f.intent == IntentBackground {
			f.explicit = true
		}
		flights = append(flights, f)
	}
	return flights
}

func (s *Manager) startRefresh(req RefreshRequest) ([]*flight, error) {
	s.mu.Lock()
	if !s.enabled || s.stopped {
		s.mu.Unlock()
		return nil, NewUsageError(ErrorCodeProviderUsageDisabled, "")
	}
	p := s.profileLocked(req.ProfileID)
	ids := req.ProviderIDs
	if len(ids) == 0 {
		ids = p.order
	}
	for _, id := range ids {
		if p.targets[id] == nil {
			s.mu.Unlock()
			return nil, NewUsageError(ErrorCodeProviderNotFound, id)
		}
	}
	flights := s.admitFlightsLocked(p, ids, req)
	s.mu.Unlock()
	return flights, nil
}
