package browser

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
)

type pageKey struct {
	id          string
	incarnation uint64
}

func (t *liveTab) pageKey() pageKey { return pageKey{t.id, t.incarnation} }

type ProcessKey struct{ ProfileID, BrowserProfile string }

// ProfileLeases owns one lease for each persistent browser profile.
// Incognito contexts do not share a cookie jar or a lease.
type ProfileLeases struct {
	mu       sync.Mutex
	profiles map[ProcessKey]*ProfileLease
}

// leaseLock is a mutex with a wait that can end, because a step in a slow browser holds it for seconds.
type leaseLock chan struct{}

func (l leaseLock) Lock() { l <- struct{}{} }

func (l leaseLock) Unlock() { <-l }

func (l leaseLock) TryLock() bool {
	select {
	case l <- struct{}{}:
		return true
	default:
		return false
	}
}

// LockUntil reports false if done ends the wait. It takes a free lock also after that.
func (l leaseLock) LockUntil(done <-chan struct{}) bool {
	if l.TryLock() {
		return true
	}
	select {
	case l <- struct{}{}:
		return true
	case <-done:
		return false
	}
}

type ProfileLease struct {
	digest          [32]byte
	savedGeneration uint64
	mu              leaseLock
	key             ProcessKey
	generation      uint64
	runtime         RuntimeKind
	tabs            map[pageKey]struct{}
	closing         map[pageKey]<-chan struct{}
	runtimeChanged  chan struct{}
	closeChanged    chan struct{}
	// pages share one jar. Each of them can reach it.
	pages  map[pageKey]CookieJar
	logins *loginJar
	// idle is the headless jar that has no page now, until its file has no imported cookie.
	idle *loginJar
}

func (l *ProfileLease) tabIDsLocked() []string {
	ids := make([]string, 0, len(l.tabs))
	for key := range l.tabs {
		ids = append(ids, key.id)
	}
	slices.Sort(ids)
	return ids
}

func (p *ProfileLeases) For(key ProcessKey, generation uint64) (*ProfileLease, error) {
	if key.ProfileID == "" || key.BrowserProfile == "" || key.BrowserProfile == profileIncognito || generation == 0 {
		return nil, failure(ErrorCodeInvalidRequest, "Select an existing persistent browser profile.")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.profiles == nil {
		p.profiles = make(map[ProcessKey]*ProfileLease)
	}
	if l := p.profiles[key]; l != nil {
		return l, nil
	}
	l := &ProfileLease{
		mu: make(leaseLock, 1), key: key, generation: generation, tabs: make(map[pageKey]struct{}),
	}
	p.profiles[key] = l
	return l, nil
}

func (p *ProfileLeases) lookup(key ProcessKey) *ProfileLease {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.profiles[key]
}

// forget ends the lease of a browser profile that a clear gives a new generation. Each caller of For holds the
// runtime gate, and the clear holds it alone, so no step can get a lease before the purge ends.
func (p *ProfileLeases) forget(key ProcessKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.profiles, key)
}

func (p *ProfileLeases) usesDesktop(key ProcessKey) bool {
	l := p.lookup(key)
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reapFailedClosesLocked()
	return l.runtime == RuntimeDesktop
}

func (l *ProfileLease) State() (RuntimeKind, uint64, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reapFailedClosesLocked()
	return l.runtime, l.generation, l.tabIDsLocked()
}

func (l *ProfileLease) conflict() error {
	return &Error{
		Code:          ErrorCodeProfileRuntimeConflict,
		ActiveRuntime: l.runtime,
		Message: "The browser profile uses " + string(
			l.runtime,
		) + ". Switch the entire profile or select another profile.",
	}
}

// Acquire reserves the tab before launch. Release the reservation if launch fails.
func (l *ProfileLease) Acquire(tab pageKey, requested RuntimeKind, interactiveDesktop bool) (RuntimeKind, error) {
	kind, _, _, err := l.tryAcquire(tab, requested, interactiveDesktop, false)
	return kind, err
}

// A conflict is temporary only while every remaining driver is stopping.
// Register the waiter under the same lock as the decision to avoid a lost wakeup.
func (l *ProfileLease) tryAcquire(
	tab pageKey, requested RuntimeKind, interactiveDesktop, canAdopt bool,
) (kind RuntimeKind, leased bool, wait <-chan struct{}, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	failed := l.reapFailedClosesLocked()
	auto := requested == RuntimeAuto || requested == ""
	if tab.id == "" || tab.incarnation == 0 || !auto && requested != RuntimeDesktop && requested != RuntimeHeadless {
		return "", false, nil, invalidAction()
	}
	// A live sibling can supersede a saved runtime. A retiring driver only reserves
	// its runtime until it stops. Decide and reserve under the same lock.
	adopt := canAdopt && requested != l.runtime && len(l.tabs) > len(l.closing)
	leased = l.runtime != "" && (auto || adopt)
	if leased {
		requested = l.runtime
	} else if auto {
		requested = RuntimeHeadless
		if interactiveDesktop {
			requested = RuntimeDesktop
		}
	}
	if l.runtime != "" && l.runtime != requested {
		if !failed && len(l.closing) == len(l.tabs) && l.runtimeChanged == nil {
			l.runtimeChanged = make(chan struct{})
		}
		return "", false, l.runtimeChanged, l.conflict()
	}
	l.runtime = requested
	l.tabs[tab] = struct{}{}
	l.notifyRuntimeWaitersLocked()
	return requested, leased, nil, nil
}

// A nil channel means the driver is still closing. After a failed close only
// process exit can release this page's reservation.
func (l *ProfileLease) markClosing(tab pageKey, processDone <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.markClosingLocked(tab, processDone)
}

func (l *ProfileLease) markClosingLocked(tab pageKey, processDone <-chan struct{}) {
	if _, ok := l.tabs[tab]; !ok {
		return
	}
	if l.closing == nil {
		l.closing = make(map[pageKey]<-chan struct{})
	}
	l.closing[tab] = processDone
	if processDone != nil {
		l.notifyCloseWaitersLocked()
		// A waiting open must see the conflict instead of waiting for idle process cleanup.
		l.notifyRuntimeWaitersLocked()
	}
}

func (l *ProfileLease) reapFailedClosesLocked() bool {
	pending := false
	for tab, done := range l.closing {
		if done == nil {
			continue
		}
		select {
		case <-done:
			l.releaseLocked(tab)
		default:
			pending = true
		}
	}
	return pending
}

// A compatible page joined the runtime, or the last driver released it.
func (l *ProfileLease) notifyRuntimeWaitersLocked() {
	if l.runtimeChanged != nil {
		close(l.runtimeChanged)
		l.runtimeChanged = nil
	}
}

// A clear can proceed as soon as the detached drivers stop, even if live tabs remain.
func (l *ProfileLease) notifyCloseWaitersLocked() {
	if l.closeChanged != nil {
		close(l.closeChanged)
		l.closeChanged = nil
	}
}

func (p *ProfileLeases) all() []*ProfileLease {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Collect(maps.Values(p.profiles))
}

func (l *ProfileLease) joinLocked(tab pageKey, page CookieJar) {
	if l.pages == nil {
		l.pages = make(map[pageKey]CookieJar)
	}
	l.pages[tab] = page
}

// withPageLocked runs a step on the jar of the lease. A page can stop at any time, so the next page tries the
// same step again. It reports false if no page is open.
func (l *ProfileLease) withPageLocked(step func(CookieJar) error) (bool, error) {
	open := false
	var err error
	for tab, page := range l.pages {
		if _, closing := l.closing[tab]; closing {
			continue
		}
		open = true
		if err = step(page); err == nil {
			return true, nil
		}
	}
	return open, err
}

func (l *ProfileLease) Release(tab pageKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.releaseLocked(tab)
}

func (l *ProfileLease) releaseLocked(tab pageKey) {
	delete(l.tabs, tab)
	delete(l.closing, tab)
	delete(l.pages, tab)
	l.notifyCloseWaitersLocked()
	if len(l.tabs) == 0 {
		l.runtime = ""
		if l.logins != nil {
			// The next first page starts a new lease with the record.
			l.logins.prepared = false
		}
		l.notifyRuntimeWaitersLocked()
	}
}

const runtimeSwitchCleanupTimeout = 10 * time.Second

// RuntimeSwitch stages the entire target profile. Finish runs under the lease
// lock. It publishes the targets on success or discards them and resumes the
// source on failure. The caller retires replaced drivers after SwitchRuntime returns.
type RuntimeSwitch interface {
	Quiesce(ctx context.Context, tabs []string) error
	Source() CookieJar
	Launch(ctx context.Context, target RuntimeKind, tabs []string) error
	Target() CookieJar
	// Navigate loads the target pages. The target jar must be complete before this call.
	Navigate(ctx context.Context) error
	Finish(ctx context.Context, committed bool) error
}

func (l *ProfileLease) SwitchRuntime(
	ctx context.Context,
	tab pageKey,
	req SwitchRuntimeRequest,
	s *runtimeState,
	op RuntimeSwitch,
) (result SwitchRuntimeResult, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	failed := l.reapFailedClosesLocked()
	if _, ok := l.tabs[tab]; !ok {
		return result, failure(ErrorCodeTabNotFound, "The tab does not belong to this browser profile.")
	}
	if req.Runtime != RuntimeDesktop && req.Runtime != RuntimeHeadless {
		return result, invalidAction()
	}
	if req.Runtime == l.runtime {
		return SwitchRuntimeResult{Runtime: l.runtime}, nil
	}
	if failed || len(l.tabs) > 1 && req.Scope != switchProfileScope {
		return result, l.conflict()
	}
	tabs := l.tabIDsLocked()
	// A retiring page still owns its runtime. Wait for its own release.
	if len(slices.Compact(tabs)) != len(tabs) {
		return result, l.conflict()
	}
	committed := false
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), runtimeSwitchCleanupTimeout)
		defer cancel()
		err = errors.Join(err, op.Finish(cleanup, committed))
	}()
	if err := op.Quiesce(ctx, tabs); err != nil {
		return result, err
	}
	old := l.generation
	cookies, err := s.saveSource(ctx, l, op.Source())
	if err != nil {
		return result, err
	}
	if err := op.Launch(ctx, req.Runtime, tabs); err != nil {
		return result, err
	}
	source, target := l.logins, newLoginJar(req.Runtime, op.Target())
	defer func() {
		// The pages of the browser that lost the switch stop after this call. Its jar has no page then.
		for _, j := range []*loginJar{source, target} {
			if j != l.logins && j.headless() && len(j.held) > 0 {
				l.idle = j
			}
		}
	}()
	if cookies, err = s.moveJar(ctx, l, op.Target(), target, cookies); err != nil {
		return result, err
	}
	if err := op.Navigate(ctx); err != nil {
		return result, err
	}
	checkpoint := CookieCheckpoint{Profile: l.key, Generation: old + 1, Runtime: req.Runtime}
	if err := s.cookies.save(ctx, old, checkpoint, cookies); err != nil {
		return result, err
	}
	l.runtime = req.Runtime
	l.generation = old + 1
	target.prepared = true
	l.logins, l.idle = target, nil
	committed = true
	return SwitchRuntimeResult{
		Runtime:      req.Runtime,
		MigratedTabs: tabs,
		Warnings:     []string{"The new runtime does not share localStorage or IndexedDB."},
	}, nil
}
