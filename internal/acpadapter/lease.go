package acpadapter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// Request selects a version for one start.
type Request struct {
	// NodeVersion is the runtime of this start. An empty value skips the engine check.
	NodeVersion string
	// Avoid excludes a version that just failed in this start.
	Avoid string
}

// Lease protects the files of one version while a process can load them. A nil
// Lease belongs to a process that no managed version started.
type Lease struct {
	Version string
	Entry   string

	manager *Manager
	unit    *unit
	mu      sync.Mutex
	pid     int
	closed  bool
}

// Acquire selects a version and protects it under one lock. It waits only when no
// verified version is installed. The install continues when the caller leaves.
func (m *Manager) Acquire(ctx context.Context, id string, req Request) (*Lease, error) {
	u := m.units[id]
	if u == nil {
		return nil, ErrUnavailable
	}
	for {
		u.mu.Lock()
		if lease := m.selectLocked(u, req); lease != nil {
			u.mu.Unlock()
			return lease, nil
		}
		if req.Avoid != "" {
			u.mu.Unlock()
			return nil, ErrUnavailable
		}
		op := u.run
		if op == nil {
			op = m.firstInstallLocked(u, 0)
		}
		u.mu.Unlock()
		if op == nil {
			return nil, ErrUnavailable
		}
		err := op.wait(ctx)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A failed registry check says nothing about an install.
		if err != nil && op.installing {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
	}
}

func (m *Manager) selectLocked(u *unit, req Request) *Lease {
	var fallback, blockedFallback *receipt
	consider := func(r receipt) *Lease {
		if supportsNode(r.NodeEngine, req.NodeVersion) {
			return m.leaseLocked(u, r)
		}
		if fallback == nil {
			fallback = &r
		}
		return nil
	}
	for _, version := range []string{u.rec.Active, u.rec.Previous} {
		if version == "" || version == req.Avoid {
			continue
		}
		r, err := u.receipt(version)
		if err != nil {
			u.stale = true
			m.poke()
			continue
		}
		if _, blocked := u.rec.Blocked[version]; blocked {
			if preferBlockedReceipt(blockedFallback, r, req.NodeVersion) {
				blockedFallback = &r
			}
			continue
		}
		if lease := consider(r); lease != nil {
			return lease
		}
	}
	installed, err := u.installed()
	if err != nil {
		m.logger.Warn("acpadapter: list installed versions", "adapter", u.adapter.ID, "error", err)
	}
	for _, r := range installed {
		_, blocked := u.rec.Blocked[r.Version]
		// Only an activated version passed a handshake or a real start.
		if blocked || r.Version == req.Avoid || r.Version == u.rec.Rejected || newer(r.Version, u.rec.Active) {
			continue
		}
		if lease := consider(r); lease != nil {
			return lease
		}
	}
	if fallback == nil {
		fallback = blockedFallback
	}
	if fallback != nil {
		return m.leaseLocked(u, *fallback)
	}
	return nil
}

func preferBlockedReceipt(previous *receipt, candidate receipt, node string) bool {
	return previous == nil || (!supportsNode(previous.NodeEngine, node) && supportsNode(candidate.NodeEngine, node))
}

func (m *Manager) leaseLocked(u *unit, r receipt) *Lease {
	u.leases[r.Version]++
	return &Lease{Version: r.Version, Entry: u.entryPath(r), manager: m, unit: u}
}

func (m *Manager) firstInstallLocked(u *unit, niceness int) *operation {
	if m.now().Before(u.retryAt) {
		return nil
	}
	version := u.rec.Active
	if version == "" {
		version = u.adapter.Baseline
	}
	return m.beginLocked(u, true, func(ctx context.Context) error {
		started := time.Now()
		if err := m.install(ctx, u.store, version, niceness); err != nil {
			u.mu.Lock()
			u.retryAt = m.now().Add(firstInstallBackoff)
			u.mu.Unlock()
			return m.fail(u, version, err)
		}
		m.logger.Info("acpadapter: installed", "adapter", u.adapter.ID, "version", version,
			"duration_ms", time.Since(started).Milliseconds())
		return m.updateRecord(u, func(r *record) {
			r.Active, r.LastError = version, nil
		})
	})
}

// Bind records the process that uses the version, for a later daemon.
func (l *Lease) Bind(pid int) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || pid <= 0 {
		return nil
	}
	l.pid = pid
	return l.unit.writeLease(l.Version, pid)
}

// Release ends the protection after the process exits. It is safe to repeat.
func (l *Lease) Release() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	u := l.unit
	if l.pid > 0 {
		if err := os.Remove(u.leasePath(l.pid)); err != nil && !errors.Is(err, os.ErrNotExist) {
			l.manager.logger.Warn("acpadapter: remove lease", "adapter", u.adapter.ID, "error", err)
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.leases[l.Version]--; u.leases[l.Version] > 0 {
		return
	}
	delete(u.leases, l.Version)
	if l.Version != u.rec.Active && l.Version != u.rec.Previous {
		u.stale = true
		l.manager.poke()
	}
}

// Block records proof that a version is broken: it failed to initialize, and
// another version then initialized in the same environment.
func (l *Lease) Block(replacement string, cause error) error {
	m, u := l.manager, l.unit
	m.logger.Warn("acpadapter: blocked an adapter version", "adapter", u.adapter.ID, "version", l.Version,
		"replacement", replacement, "error", cause)
	return m.updateRecord(u, func(r *record) {
		r.block(l.Version, cause, m.now())
		if r.Active == l.Version {
			r.Active = replacement
			if r.Previous == replacement {
				r.Previous = ""
			}
		}
	})
}

func (r *record) block(version string, cause error, now time.Time) {
	if r.Blocked == nil {
		r.Blocked = make(map[string]Failure)
	}
	failure := Failure{Version: version, Message: failureMessage(cause), At: now.UTC()}
	r.Blocked[version] = failure
	r.LastError = &failure
	if r.Available == version {
		r.Available = ""
	}
}
