package browser

import (
	"context"
	"errors"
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

type ProfileLease struct {
	digest          [32]byte
	savedGeneration uint64
	mu              sync.Mutex
	key             ProcessKey
	generation      uint64
	runtime         RuntimeKind
	tabs            map[pageKey]struct{}
	closing         map[pageKey]<-chan struct{}
	runtimeChanged  chan struct{}
	closeChanged    chan struct{}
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
	l := &ProfileLease{key: key, generation: generation, tabs: make(map[pageKey]struct{})}
	p.profiles[key] = l
	return l, nil
}

func (p *ProfileLeases) lookup(key ProcessKey) *ProfileLease {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.profiles[key]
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
	kind, _, err := l.tryAcquire(tab, requested, interactiveDesktop)
	return kind, err
}

// A conflict is temporary only while every remaining driver is stopping.
// Register the waiter under the same lock as the decision to avoid a lost wakeup.
func (l *ProfileLease) tryAcquire(
	tab pageKey, requested RuntimeKind, interactiveDesktop bool,
) (RuntimeKind, <-chan struct{}, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	failed := l.reapFailedClosesLocked()
	if requested == RuntimeAuto || requested == "" {
		requested = l.runtime
		if requested == "" {
			requested = RuntimeHeadless
			if interactiveDesktop {
				requested = RuntimeDesktop
			}
		}
	}
	if tab.id == "" || tab.incarnation == 0 || requested != RuntimeDesktop && requested != RuntimeHeadless {
		return "", nil, invalidAction()
	}
	if l.runtime != "" && l.runtime != requested {
		if !failed && len(l.closing) == len(l.tabs) && l.runtimeChanged == nil {
			l.runtimeChanged = make(chan struct{})
		}
		return "", l.runtimeChanged, l.conflict()
	}
	l.runtime = requested
	l.tabs[tab] = struct{}{}
	l.notifyRuntimeWaitersLocked()
	return requested, nil, nil
}

// A nil channel means the driver is still closing. After a failed close only
// process exit can release this page's reservation.
func (l *ProfileLease) markClosing(tab pageKey, processDone <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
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

func (l *ProfileLease) Release(tab pageKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.releaseLocked(tab)
}

func (l *ProfileLease) releaseLocked(tab pageKey) {
	delete(l.tabs, tab)
	delete(l.closing, tab)
	l.notifyCloseWaitersLocked()
	if len(l.tabs) == 0 {
		l.runtime = ""
		l.notifyRuntimeWaitersLocked()
	}
}

const runtimeSwitchCleanupTimeout = 10 * time.Second

// RuntimeSwitch stages the entire target profile. Finish runs under the lease
// lock. It publishes the targets on success or discards them and resumes the
// source on failure. The caller retires replaced drivers after SwitchRuntime returns.
type RuntimeSwitch interface {
	Quiesce(ctx context.Context, tabs []string) error
	ExportCookies(ctx context.Context) ([]Cookie, error)
	Launch(ctx context.Context, target RuntimeKind, tabs []string) error
	ClearTargetCookies(ctx context.Context) error
	ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error)
	Finish(ctx context.Context, committed bool) error
}

func (l *ProfileLease) SwitchRuntime(
	ctx context.Context,
	tab pageKey,
	req SwitchRuntimeRequest,
	s CookieSync,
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
	cookies, err := op.ExportCookies(ctx)
	if err != nil {
		return result, err
	}
	cookies = liveCookies(cookies, time.Now())
	old := l.generation
	// A failed switch can still replace the source checkpoint.
	l.savedGeneration = 0
	if err := s.Save(ctx, l.key, old, old, cookies); err != nil {
		return result, err
	}
	if err := op.Launch(ctx, req.Runtime, tabs); err != nil {
		return result, err
	}
	if err := op.ClearTargetCookies(ctx); err != nil {
		return result, err
	}
	report, err := op.ImportCookies(ctx, cookies)
	if err != nil {
		return result, err
	}
	if report.SkippedCount > 0 {
		return result, failure(ErrorCodeProfileRuntimeConflict, "The new driver could not import all browser cookies.")
	}
	checkpoint := CookieCheckpoint{Profile: l.key, Generation: old + 1, Runtime: req.Runtime}
	if err := s.save(ctx, old, checkpoint, cookies); err != nil {
		return result, err
	}
	l.runtime = req.Runtime
	l.generation = old + 1
	committed = true
	return SwitchRuntimeResult{
		Runtime:      req.Runtime,
		MigratedTabs: tabs,
		Warnings:     []string{"The new runtime does not share localStorage or IndexedDB."},
	}, nil
}
