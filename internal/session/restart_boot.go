package session

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
)

// WithRestartMaxAge overrides the 24-hour automatic continuation window.
func WithRestartMaxAge(age time.Duration) Option {
	return func(m *Manager) {
		if age > 0 {
			m.restartMaxAge = age
		}
	}
}

// Boot sets this policy before repair. A delayed recovery still uses the boot time.
type restartBootPolicy struct {
	processes      *sessionprocess.Service
	id             string
	at             time.Time
	crashAt        time.Time
	paused         bool
	stoppedThrough time.Time
}

func (m *Manager) SetRestartLedger(id string, crashAt time.Time) {
	m.restartBoot.id, m.restartBoot.crashAt = id, crashAt
}

func (m *Manager) SetRestartPolicy(at, stoppedThrough time.Time, paused bool) {
	m.restartBoot = restartBootPolicy{at: at, paused: paused, stoppedThrough: stoppedThrough}
}

// The operator stop covers prior interruptions even if the next boot also crashes.
func (p restartBootPolicy) stopped(at time.Time) bool {
	return !p.stoppedThrough.IsZero() && !at.IsZero() && !at.After(p.stoppedThrough)
}

type restartLedger interface {
	MarkRestartReady(context.Context, string, time.Time) error
	TouchRestart(context.Context, string, time.Time) error
	SettleRestart(context.Context, string, time.Time) error
}

// StartRestartMaintenance runs only after the daemon has published readiness.
func (m *Manager) StartRestartMaintenance() {
	repo, ok := m.interruptions().(restartLedger)
	id := m.restartBoot.id
	if !ok || id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.restartMaintenanceCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(m.lifecycleCtx)
	done := make(chan struct{})
	m.restartMaintenanceCancel, m.restartMaintenanceDone = cancel, done
	go func() {
		defer close(done)
		if err := repo.MarkRestartReady(ctx, id, m.now()); err != nil {
			m.logger.WarnContext(ctx, "session: record daemon readiness", "error", err)
		}
		// The upgrade can read many old sessions. It must not delay question deadlines.
		expiryDone := make(chan struct{})
		go func() {
			defer close(expiryDone)
			m.watchRestartQuestions(ctx)
		}()
		defer func() { <-expiryDone }()
		if err := m.RunInterruptionUpgrade(ctx); err != nil && ctx.Err() == nil {
			m.logger.WarnContext(ctx, "session: check upgraded interruptions", "error", err)
		}
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			if err := repo.SettleRestart(ctx, id, m.now()); err != nil && ctx.Err() == nil {
				m.logger.WarnContext(ctx, "session: settle restart", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case at := <-ticker.C:
				if err := repo.TouchRestart(ctx, id, at); err != nil && ctx.Err() == nil {
					m.logger.WarnContext(ctx, "session: record restart heartbeat", "error", err)
				}
			}
		}
	}()
}

// The upgrade has replaced the unchecked row. Keep its turn until admission opens.
// Check the gate under the same lock as the handoff so an undrain cannot miss it.
func (m *Manager) deferRestartUpgrade(meta *store.SessionMeta, turn string) bool {
	gate, ok := m.workAdmission.(*admission.Gate)
	if !ok {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if gate.State() != admission.StateDraining {
		return false
	}
	if m.deferredRestartUpgrades == nil {
		m.deferredRestartUpgrades = make(map[string]*restartJob)
	}
	id := meta.ID
	m.deferredRestartUpgrades[id] = &restartJob{
		info: sessionInfoFromMeta(meta),
		run: func(ctx context.Context, attempt *restartAttempt) error {
			if m.daemonShuttingDown() {
				return ErrDaemonShuttingDown
			}
			if gate.State() == admission.StateDraining {
				return errRestartDeferred
			}
			resumed, err := m.resumeInterruptedAttempt(ctx, id, turn, attempt)
			if err != nil && !errors.Is(err, ErrRestartContinuationSkipped) && ctx.Err() == nil {
				m.warnRestartFailure(ctx, id, err)
			}
			if resumed {
				return nil
			}
			return err
		},
	}
	return true
}

func (m *Manager) resumeDeferredRestartUpgrades() {
	m.mu.Lock()
	deferred := m.deferredRestartUpgrades
	m.deferredRestartUpgrades = nil
	m.mu.Unlock()
	if len(deferred) == 0 {
		return
	}
	m.startTrackedPromptTask(func() {
		ctx := m.resumeLifecycle.retryCtx
		jobs := restartJobs(slices.Collect(maps.Values(deferred)))
		if jobs.run(ctx) == nil && len(jobs) > 0 {
			jobs.retry(ctx, defaultSubagentRecoveryRetryDelay)
		}
	})
}

func (m *Manager) stopRestartMaintenance(ctx context.Context) error {
	m.mu.Lock()
	cancel, done := m.restartMaintenanceCancel, m.restartMaintenanceDone
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
