package acpadapter

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"time"

	"github.com/Masterminds/semver/v3"
)

const (
	checkInterval   = 6 * time.Hour
	checkJitter     = 30 * time.Minute
	startDelay      = time.Minute
	maxReleaseReads = 5
)

// Start runs the background checks and the cleanup until Shutdown.
func (m *Manager) Start() error {
	if !m.spawn(m.loop) {
		return errors.New("acpadapter: the manager is stopped")
	}
	return nil
}

func (m *Manager) loop() {
	// Boot already starts many processes. The first pass waits for them.
	timer := time.NewTimer(startDelay + rand.N(2*startDelay)) // #nosec G404 -- start jitter has no security role.
	defer timer.Stop()
	ready := false
	for {
		select {
		case <-m.lifetime.Done():
			return
		case <-timer.C:
			ready = true
		case <-m.wake:
			if !ready {
				continue
			}
		}
		next := checkInterval
		for _, id := range m.order {
			if m.lifetime.Err() != nil {
				return
			}
			next = min(next, m.maintain(m.units[id]))
		}
		timer.Reset(max(next, time.Minute) + rand.N(checkJitter)) // #nosec G404 -- check jitter has no security role.
	}
}

// maintain runs the due work of one adapter and returns the time to its next check.
func (m *Manager) maintain(u *unit) time.Duration {
	if m.configured != nil && !m.configured(u.adapter.ID) {
		return checkInterval
	}
	m.clean(u, false)
	wanted := m.wanted() == u.adapter.ID
	u.mu.Lock()
	active, last := u.rec.Active, u.rec.LastCheckAt
	if u.run != nil || (active == "" && (!wanted || !m.autoUpdate.Load())) {
		// Another operation already owns this adapter, or nobody uses it yet. Without
		// automatic updates, only a session start or the user installs it.
		u.mu.Unlock()
		return checkInterval
	}
	if active == "" {
		op := m.firstInstallLocked(u, backgroundNiceness)
		u.mu.Unlock()
		if op != nil {
			<-op.done
		}
		return checkInterval
	}
	due := !m.now().Before(last.Add(checkInterval))
	_, damaged := u.receipt(active)
	baseline := m.autoUpdate.Load() &&
		len(u.rec.candidates(registryAnswer{}, u.adapter.Baseline, m.now(), releaseMinAge)) > 0
	if !due && damaged == nil && !baseline {
		u.mu.Unlock()
		return last.Add(checkInterval).Sub(m.now())
	}
	op := m.beginLocked(u, damaged != nil, func(ctx context.Context) error {
		if damaged != nil {
			if err := m.install(ctx, u.store, active, backgroundNiceness); err != nil {
				return m.fail(u, active, err)
			}
		}
		var found registryAnswer
		if due {
			var err error
			if found, err = m.refresh(ctx, u); err != nil && !baseline {
				return err
			}
		}
		if !m.autoUpdate.Load() {
			return nil
		}
		return m.advance(ctx, u, found, releaseMinAge)
	})
	u.mu.Unlock()
	if op != nil {
		// The operation already recorded and logged its own failure.
		<-op.done
	}
	m.clean(u, false)
	return checkInterval
}

// refresh reads the registry and records the newest usable release.
func (m *Manager) refresh(ctx context.Context, u *unit) (registryAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	found, err := m.npm.releases(ctx, u.adapter.Package)
	available := ""
	if err == nil {
		u.mu.Lock()
		rec := u.rec.clone()
		u.mu.Unlock()
		// A rollback holds back the automatic update, not the information.
		rec.Rejected = ""
		available, err = m.newest(ctx, u, rec, found, 0, false)
	}
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrRegistry, err)
	}
	if m.lifetime.Err() != nil {
		return registryAnswer{}, errors.Join(err, m.lifetime.Err())
	}
	writeErr := m.updateRecord(u, func(r *record) {
		r.LastCheckAt = m.now().UTC()
		if err != nil {
			r.LastError = &Failure{Message: failureMessage(err), At: r.LastCheckAt}
			return
		}
		r.Available, r.Latest = available, found.latest
		if r.LastError != nil && r.LastError.Version == "" {
			r.LastError = nil
		}
	})
	if err != nil {
		m.logger.Warn("acpadapter: check for updates failed", "adapter", u.adapter.ID, "error", err)
	}
	return found, errors.Join(err, writeErr)
}

// newest considers at most maxReleaseReads candidates. npm can impose a
// longer minimum age than the daemon. A policy refusal leaves no defect.
func (m *Manager) newest(
	ctx context.Context, u *unit, rec record, found registryAnswer, minAge time.Duration, install bool,
) (string, error) {
	for i, version := range rec.candidates(found, u.adapter.Baseline, m.now(), minAge) {
		if i >= maxReleaseReads {
			break
		}
		if version != u.adapter.Baseline {
			deprecated, err := m.npm.deprecated(ctx, u.adapter.Package, version)
			if isReleaseAgeRefusal(err) || deprecated {
				continue
			}
			if err != nil {
				return "", err
			}
		}
		if install {
			if _, err := u.receipt(version); err != nil {
				err = m.install(ctx, u.store, version, backgroundNiceness)
				if isReleaseAgeRefusal(err) {
					continue
				}
				return version, err
			}
		}
		return version, nil
	}
	return "", nil
}

// advance installs, verifies, and activates the newest candidate.
func (m *Manager) advance(ctx context.Context, u *unit, found registryAnswer, minAge time.Duration) error {
	u.mu.Lock()
	rec := u.rec.clone()
	if minAge == 0 {
		// A user who asks for an update ends the hold of an earlier rollback.
		rec.Rejected = ""
	}
	u.mu.Unlock()
	target, err := m.newest(ctx, u, rec, found, minAge, true)
	if err != nil {
		if _, defect := errors.AsType[*defectError](err); defect {
			return m.rejectAttempt(u, target, err, false)
		}
		return m.fail(u, target, err)
	}
	if target == "" {
		return nil
	}
	if err := m.verifyHandshake(ctx, u, target); err != nil {
		// The host or the configuration can also cause this failure. Only a pass of
		// the active version in the same environment proves that the target is broken.
		if ctx.Err() != nil || m.verifyHandshake(ctx, u, rec.Active) != nil {
			return m.fail(u, target, err)
		}
		return m.rejectAttempt(u, target, err, true)
	}
	m.logger.Info("acpadapter: activated", "adapter", u.adapter.ID, "version", target, "previous", rec.Active)
	return m.updateRecord(u, func(r *record) { r.activate(target) })
}

func (m *Manager) rejectAttempt(u *unit, version string, cause error, proved bool) error {
	if m.lifetime.Err() != nil {
		return cause
	}
	return errors.Join(m.fail(u, version, cause), m.updateRecord(u, func(r *record) {
		if r.Attempts == nil {
			r.Attempts = make(map[string]int)
		}
		r.Attempts[version]++
		if proved && r.Attempts[version] >= maxAttempts {
			r.block(version, cause, m.now())
		}
	}))
}

func (r *record) activate(version string) {
	r.Previous, r.Active, r.Rejected, r.LastError = r.Active, version, "", nil
	if !newer(r.Available, version) {
		r.Available = ""
	}
	// Older failures cannot select a version again.
	keep := func(candidate string) bool { return newer(candidate, version) }
	maps.DeleteFunc(r.Attempts, func(v string, _ int) bool { return !keep(v) })
	maps.DeleteFunc(r.Blocked, func(v string, _ Failure) bool { return !keep(v) })
}

func (r record) clone() record {
	r.Blocked, r.Attempts = maps.Clone(r.Blocked), maps.Clone(r.Attempts)
	return r
}

// Check reads the registry now. It installs nothing.
func (m *Manager) Check(ctx context.Context, id string) error {
	u := m.units[id]
	if u == nil {
		return ErrUnavailable
	}
	u.mu.Lock()
	if u.run != nil {
		u.mu.Unlock()
		return ErrBusy
	}
	op := m.beginLocked(u, false, func(ctx context.Context) error {
		_, err := m.refresh(ctx, u)
		return err
	})
	u.mu.Unlock()
	if op == nil {
		return ErrUnavailable
	}
	return op.wait(ctx)
}

// Update starts an install of the newest usable release and returns at once.
// Status reports the result.
func (m *Manager) Update(id string) error {
	u := m.units[id]
	if u == nil {
		return ErrUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.run != nil {
		return ErrBusy
	}
	if u.rec.Active == "" {
		u.retryAt = time.Time{}
		if m.firstInstallLocked(u, 0) == nil {
			return ErrUnavailable
		}
		return nil
	}
	op := m.beginLocked(u, true, func(ctx context.Context) error {
		found, err := m.refresh(ctx, u)
		if err != nil {
			return err
		}
		defer m.clean(u, true)
		return m.advance(ctx, u, found, 0)
	})
	if op == nil {
		return ErrUnavailable
	}
	return nil
}

// Rollback activates the previous version for new sessions. The rejected version
// does not return until the user updates or a newer release is eligible.
func (m *Manager) Rollback(id string) error {
	u := m.units[id]
	if u == nil {
		return ErrUnavailable
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.run != nil {
		return ErrBusy
	}
	if u.rec.Previous == "" {
		return ErrNoPrevious
	}
	if _, err := u.receipt(u.rec.Previous); err != nil {
		return fmt.Errorf("%w: %w", ErrNoPrevious, err)
	}
	next := u.rec.clone()
	next.Rejected, next.Active, next.Previous, next.LastError = next.Active, next.Previous, "", nil
	if next.Available == "" {
		next.Available = next.Rejected
	}
	if err := u.writeRecord(next); err != nil {
		return err
	}
	m.logger.Info("acpadapter: rolled back", "adapter", u.adapter.ID, "version", next.Active, "rejected", next.Rejected)
	u.rec, u.stale = next, true
	m.poke()
	return nil
}

// clean deletes the versions that no start can select and no process uses. An
// operation can hold a version that is not active yet, so only its own cleanup
// can run beside it.
func (m *Manager) clean(u *unit, owner bool) {
	u.mu.Lock()
	if !u.stale || (u.run != nil && !owner) {
		u.mu.Unlock()
		return
	}
	trash, err := u.detachUnusedLocked()
	u.stale = err != nil
	u.mu.Unlock()
	for _, dir := range trash {
		err = errors.Join(err, os.RemoveAll(dir))
	}
	if err != nil {
		m.logger.Warn("acpadapter: clean adapter versions", "adapter", u.adapter.ID, "error", err)
	}
}

func (u *unit) detachUnusedLocked() ([]string, error) {
	entries, err := os.ReadDir(u.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	live, err := u.liveLeases()
	if err != nil {
		return nil, err
	}
	var trash []string
	for _, entry := range entries {
		version := entry.Name()
		if _, err := semver.StrictNewVersion(version); err != nil || !entry.IsDir() {
			continue
		}
		if version == u.rec.Active || version == u.rec.Previous || u.leases[version] > 0 || live[version] {
			continue
		}
		dir, err := u.detach(version)
		if err != nil {
			return trash, err
		}
		trash = append(trash, dir)
	}
	return trash, nil
}
