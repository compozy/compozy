package headless

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
	LaunchConfig        func() LaunchConfig
	Installer           *Installer
	ProfileRoot         string
	MaxBrowserProcesses int
	IdleBrowserTimeout  time.Duration
	DisableSandbox      bool
}

type Pool struct {
	cfg           Config
	mu            sync.Mutex
	processes     map[Profile]*process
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
	return &Pool{cfg: cfg, ownsInstaller: own, processes: make(map[Profile]*process)}
}

func (p Profile) key() Profile {
	if p.Ephemeral || p.BrowserProfile == "incognito" {
		return Profile{Ephemeral: true}
	}
	if p.BrowserProfile == "" {
		p.BrowserProfile = "default"
	}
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
		part(profile.WorkspaceID),
		part(profile.BrowserProfile),
	)
}

// ReconcileSingletonLocks visits only the three levels that identify managed profiles.
// The daemon can call this at boot. Each launch repeats the check for its profile.
func (p *Pool) ReconcileSingletonLocks(ctx context.Context) error {
	root := p.cfg.ProfileRoot
	if !filepath.IsAbs(root) {
		return errors.New("expected an absolute Chromium profile root")
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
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
		if strings.Count(rel, string(filepath.Separator)) < 2 {
			return nil
		}
		if err := CleanSingletonLock(path); err != nil {
			return err
		}
		return filepath.SkipDir
	})
}

func (p *Pool) Open(ctx context.Context, profile Profile) (*Driver, error) {
	if profile.ProfileID == "" || profile.WorkspaceID == "" || !filepath.IsAbs(p.cfg.ProfileRoot) {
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
	driver.release = func() error { return p.release(key, proc, false) }
	return driver, nil
}

func (p *Pool) acquire(ctx context.Context, key Profile, path string, cfg LaunchConfig) (*process, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, os.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if proc := p.processes[key]; proc != nil {
		select {
		case <-proc.client.Done():
			delete(p.processes, key)
			if err := proc.stop(); err != nil {
				return nil, err
			}
		default:
			proc.refs++
			return proc, nil
		}
	}
	dir := p.ProfileDir(key)
	if key.Ephemeral {
		temp, err := os.MkdirTemp("", "compozy-chromium-")
		if err != nil {
			return nil, err
		}
		dir = temp
	} else {
		count := len(p.processes)
		if p.processes[Profile{Ephemeral: true}] != nil {
			count--
		}
		if count >= cfg.MaxBrowserProcesses {
			return nil, ErrProcessLimitReached
		}
	}
	proc, err := launch(ctx, path, dir, cfg.DisableSandbox)
	if err != nil {
		if key.Ephemeral {
			err = errors.Join(err, os.RemoveAll(dir))
		}
		return nil, err
	}
	if key.Ephemeral {
		proc.temp = dir
	}
	p.processes[key] = proc
	proc.refs = 1
	return proc, nil
}

func (p *Pool) release(key Profile, proc *process, failed bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.processes[key] != proc {
		return nil
	}
	proc.refs--
	if proc.refs == 0 {
		if key.Ephemeral || failed {
			delete(p.processes, key)
			return proc.stop()
		}
		proc.idle = time.Now()
	}
	return nil
}

// CloseIdleProcess lets the daemon reaper close a profile only if its last tab has left.
func (p *Pool) CloseIdleProcess(profile Profile) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := profile.key()
	if proc := p.processes[key]; proc != nil && proc.refs == 0 {
		delete(p.processes, key)
		return proc.stop()
	}
	return nil
}

func (p *Pool) ReapIdle(now time.Time) error {
	idleTimeout := p.launchConfig().IdleBrowserTimeout
	p.mu.Lock()
	defer p.mu.Unlock()
	var err error
	for key, proc := range p.processes {
		if proc.refs == 0 && now.Sub(proc.idle) >= idleTimeout {
			delete(p.processes, key)
			err = errors.Join(err, proc.stop())
		}
	}
	return err
}

func (p *Pool) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	var err error
	if p.ownsInstaller {
		err = p.cfg.Installer.Close()
	}
	for key, proc := range p.processes {
		delete(p.processes, key)
		err = errors.Join(err, proc.stop())
	}
	return err
}
