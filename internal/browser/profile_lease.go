package browser

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
)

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
	tabs            map[string]struct{}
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
	l := &ProfileLease{key: key, generation: generation, tabs: make(map[string]struct{})}
	p.profiles[key] = l
	return l, nil
}

func (l *ProfileLease) State() (RuntimeKind, uint64, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.runtime, l.generation, slices.Sorted(maps.Keys(l.tabs))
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
func (l *ProfileLease) Acquire(tab string, requested RuntimeKind, interactiveDesktop bool) (RuntimeKind, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if requested == RuntimeAuto || requested == "" {
		requested = l.runtime
		if requested == "" {
			requested = RuntimeHeadless
			if interactiveDesktop {
				requested = RuntimeDesktop
			}
		}
	}
	if tab == "" || requested != RuntimeDesktop && requested != RuntimeHeadless {
		return "", invalidAction()
	}
	if l.runtime != "" && l.runtime != requested {
		return "", l.conflict()
	}
	l.runtime = requested
	l.tabs[tab] = struct{}{}
	return requested, nil
}

func (l *ProfileLease) Release(tab string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.tabs, tab)
	if len(l.tabs) == 0 {
		l.runtime = ""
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
	tab string,
	req SwitchRuntimeRequest,
	s CookieSync,
	op RuntimeSwitch,
) (result SwitchRuntimeResult, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.tabs[tab]; !ok {
		return result, failure(ErrorCodeTabNotFound, "The tab does not belong to this browser profile.")
	}
	if req.Runtime != RuntimeDesktop && req.Runtime != RuntimeHeadless {
		return result, invalidAction()
	}
	if req.Runtime == l.runtime {
		return SwitchRuntimeResult{Runtime: l.runtime}, nil
	}
	if len(l.tabs) > 1 && req.Scope != switchProfileScope {
		return result, l.conflict()
	}
	tabs := slices.Sorted(maps.Keys(l.tabs))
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
