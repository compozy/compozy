package headless

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrProcessLimitReached = errors.New("browser_process_limit_reached")

type Profile struct {
	ProfileID, WorkspaceID, BrowserProfile string
	Ephemeral                              bool
}

type Config struct {
	EventCapacity       int
	RenderDensity       int
	LaunchConfig        func() LaunchConfig
	Installer           *Installer
	ProfileRoot         string
	MaxBrowserProcesses int
	IdleBrowserTimeout  time.Duration
	DisableSandbox      bool
}

type Pool struct {
	cfg       Config
	mu        sync.Mutex
	processes map[Profile]*process
	starting  map[Profile]chan struct{}
	// A profile stays here until its old Chromium has left the profile folder.
	stopping      map[Profile]chan struct{}
	launch        func(context.Context, string, string, bool, int) (*process, error)
	closed        bool
	ownsInstaller bool
}

var _ io.Closer = (*Pool)(nil)

func NewPool(cfg Config) *Pool {
	own := cfg.Installer == nil
	if own {
		cfg.Installer = NewInstaller("", "")
	}
	if cfg.MaxBrowserProcesses <= 0 {
		cfg.MaxBrowserProcesses = 8
	}
	if cfg.IdleBrowserTimeout <= 0 {
		cfg.IdleBrowserTimeout = 5 * time.Minute
	}
	return &Pool{
		cfg:           cfg,
		ownsInstaller: own,
		processes:     make(map[Profile]*process),
		starting:      make(map[Profile]chan struct{}),
		stopping:      make(map[Profile]chan struct{}),
		launch:        cfg.launch,
	}
}

func (p Profile) key() Profile {
	if p.Ephemeral || p.BrowserProfile == "incognito" {
		return Profile{Ephemeral: true}
	}
	if p.BrowserProfile == "" {
		p.BrowserProfile = "default"
	}
	p.WorkspaceID = ""
	return p
}

// ProfileDir encodes each component separately to avoid path traversal and case collisions.
func (p *Pool) ProfileDir(profile Profile) string {
	if profile.BrowserProfile == "" {
		profile.BrowserProfile = "default"
	}
	part := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	return filepath.Join(
		p.cfg.ProfileRoot,
		part(profile.ProfileID),
		part(profile.BrowserProfile),
	)
}

// ReconcileSingletonLocks visits only the two levels that identify managed profiles.
// The daemon can call this at boot. Each launch repeats the check for its profile.
// A folder that it cannot read does not stop the check of the others: the result joins those errors.
func (p *Pool) ReconcileSingletonLocks(ctx context.Context) error {
	root := p.cfg.ProfileRoot
	if !filepath.IsAbs(root) {
		return errors.New("expected an absolute Chromium profile root")
	}
	var skipped error
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				skipped = errors.Join(skipped, err)
			}
			return nil
		}
		if path == root || !entry.IsDir() {
			return nil
		}
		if len(entry.Name()) != sha256.Size*2 {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if strings.Count(rel, string(filepath.Separator)) < 1 {
			return nil
		}
		if err := CleanSingletonLock(path); err != nil {
			skipped = errors.Join(skipped, err)
		}
		return filepath.SkipDir
	})
	return errors.Join(err, skipped)
}

func (p *Pool) Open(ctx context.Context, profile Profile) (*Driver, error) {
	if profile.ProfileID == "" || !filepath.IsAbs(p.cfg.ProfileRoot) {
		return nil, errors.New("missing Chromium profile scope or absolute profile root")
	}
	key := profile.key()
	cfg := p.launchConfig()
	path, err := cfg.Installer.Ensure(ctx)
	if err != nil {
		return nil, err
	}
	proc, err := p.acquire(ctx, key, path, cfg)
	if err != nil {
		return nil, err
	}
	driver, err := openDriver(ctx, proc, key.Ephemeral)
	if err != nil {
		return nil, errors.Join(err, p.release(key, proc, true))
	}
	driver.eventCapacity = p.cfg.EventCapacity
	driver.release = func() error { return p.release(key, proc, false) }
	return driver, nil
}

func (p *Pool) acquire(ctx context.Context, key Profile, path string, cfg LaunchConfig) (*process, error) {
	for {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return nil, os.ErrClosed
		}
		if err := ctx.Err(); err != nil {
			p.mu.Unlock()
			return nil, err
		}
		if done := cmp.Or(p.starting[key], p.stopping[key]); done != nil {
			p.mu.Unlock()
			if err := waitFor(ctx, done); err != nil {
				return nil, err
			}
			continue
		}
		if proc := p.processes[key]; proc != nil {
			select {
			case <-proc.client.Done():
				stop := p.retire(key, proc)
				p.mu.Unlock()
				if err := stop(); err != nil {
					return nil, err
				}
				continue
			default:
				proc.refs++
				p.mu.Unlock()
				return proc, nil
			}
		}
		if used, leaving := p.slots(); !key.Ephemeral && used >= cfg.MaxBrowserProcesses {
			p.mu.Unlock()
			if leaving == nil {
				return nil, ErrProcessLimitReached
			}
			if err := waitFor(ctx, leaving); err != nil {
				return nil, err
			}
			continue
		}
		done := make(chan struct{})
		p.starting[key] = done
		p.mu.Unlock()

		proc, err := p.start(ctx, key, path, cfg.DisableSandbox, cfg.RenderDensity)
		p.mu.Lock()
		delete(p.starting, key)
		if err == nil && !p.closed {
			p.processes[key] = proc
			proc.refs = 1
		} else if err == nil {
			err = os.ErrClosed
		}
		p.mu.Unlock()
		if err != nil && proc != nil {
			err = errors.Join(err, proc.stop())
			proc = nil
		}
		close(done)
		return proc, err
	}
}

func waitFor(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// slots counts the processes of the named profiles. The private browser has its own process and no slot. The
// channel closes when a process that stops now gives its slot back. The caller holds p.mu.
func (p *Pool) slots() (int, <-chan struct{}) {
	private := Profile{Ephemeral: true}
	used := len(p.processes) + len(p.starting) + len(p.stopping)
	// The private browser can be in only one of the three states.
	if p.processes[private] != nil || p.starting[private] != nil || p.stopping[private] != nil {
		used--
	}
	for key, done := range p.stopping {
		if key != private {
			return used, done
		}
	}
	return used, nil
}

// retire removes a process from the pool. The caller holds p.mu, releases it, and then calls the returned
// function. A Chromium that does not obey needs seconds to stop, and the other profiles must not wait for it.
func (p *Pool) retire(key Profile, proc *process) func() error {
	done := make(chan struct{})
	delete(p.processes, key)
	p.stopping[key] = done
	return func() error {
		err := proc.stop()
		p.mu.Lock()
		delete(p.stopping, key)
		p.mu.Unlock()
		close(done)
		return err
	}
}

func stopAll(stops []func() error) error {
	errs := make([]error, len(stops))
	var group sync.WaitGroup
	for i, stop := range stops {
		group.Go(func() { errs[i] = stop() })
	}
	group.Wait()
	return errors.Join(errs...)
}

func (p *Pool) start(
	ctx context.Context,
	key Profile,
	path string,
	disableSandbox bool,
	density int,
) (*process, error) {
	dir := p.ProfileDir(key)
	if key.Ephemeral {
		temp, err := os.MkdirTemp("", privateDirPrefix+strconv.Itoa(os.Getpid())+"-")
		if err != nil {
			return nil, err
		}
		dir = temp
	}
	proc, err := p.launch(ctx, path, dir, disableSandbox, density)
	if err != nil {
		if key.Ephemeral {
			err = errors.Join(err, os.RemoveAll(dir))
		}
		return nil, err
	}
	if key.Ephemeral {
		proc.temp = dir
	}
	return proc, nil
}

func (p *Pool) release(key Profile, proc *process, failed bool) error {
	p.mu.Lock()
	if p.processes[key] != proc {
		p.mu.Unlock()
		return nil
	}
	proc.refs--
	// An open jar can hold the last reference, so each page that leaves sets the idle time.
	proc.idle = time.Now()
	if proc.refs != 0 || !key.Ephemeral && !failed {
		p.mu.Unlock()
		return nil
	}
	stop := p.retire(key, proc)
	p.mu.Unlock()
	return stop()
}

// OpenJar returns the cookie store of a browser that runs without a page. It never starts a browser. The
// browser cannot stop before the caller releases the jar.
func (p *Pool) OpenJar(profile Profile) (*Jar, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	proc := p.processes[profile.key()]
	if proc == nil || p.closed {
		return nil, false
	}
	select {
	case <-proc.client.Done():
		return nil, false
	default:
	}
	proc.refs++
	return &Jar{proc: proc, release: func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		proc.refs--
	}}, true
}

// CloseIdleProcess lets the daemon reaper close a profile only if its last tab has left. The caller can delete
// the profile folder next, so a stop that another caller started ends first.
func (p *Pool) CloseIdleProcess(profile Profile) error {
	key := profile.key()
	p.mu.Lock()
	for done := p.stopping[key]; done != nil; done = p.stopping[key] {
		p.mu.Unlock()
		<-done
		p.mu.Lock()
	}
	proc := p.processes[key]
	if proc == nil || proc.refs != 0 {
		p.mu.Unlock()
		return nil
	}
	stop := p.retire(key, proc)
	p.mu.Unlock()
	return stop()
}

func (p *Pool) ReapIdle(now time.Time) error {
	idleTimeout := p.launchConfig().IdleBrowserTimeout
	var stops []func() error
	p.mu.Lock()
	for key, proc := range p.processes {
		if proc.refs == 0 && now.Sub(proc.idle) >= idleTimeout {
			stops = append(stops, p.retire(key, proc))
		}
	}
	p.mu.Unlock()
	return stopAll(stops)
}

func (p *Pool) Close() error {
	p.mu.Lock()
	p.closed = true
	starting := slices.Collect(maps.Values(p.starting))
	p.mu.Unlock()
	for _, done := range starting {
		<-done
	}
	var stops []func() error
	p.mu.Lock()
	leaving := slices.Collect(maps.Values(p.stopping))
	for key, proc := range p.processes {
		stops = append(stops, p.retire(key, proc))
	}
	p.mu.Unlock()
	var err error
	if p.ownsInstaller {
		err = p.cfg.Installer.Close()
	}
	err = errors.Join(err, stopAll(stops))
	for _, done := range leaving {
		<-done
	}
	return err
}
