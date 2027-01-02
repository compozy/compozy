package automation

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Start synchronizes TOML definitions into persistence, loads effective
// automation state, and starts the runtime scheduler and trigger engine.
func (m *Manager) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("automation: manager start context is required")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running {
		return nil
	}
	if err := m.ensureShutdownCompleteLocked(); err != nil {
		return err
	}

	if err := m.reconcileRuns(ctx); err != nil {
		return fmt.Errorf("automation: reconcile unfinished runs: %w", err)
	}

	pending, err := m.pendingEvents(ctx)
	if err != nil {
		return err
	}
	syncStats, err := m.syncConfigDefinitions(ctx)
	if err != nil {
		return fmt.Errorf("automation: sync config definitions: %w", err)
	}
	if err := m.recoverAcceptedSuggestionsLocked(ctx); err != nil {
		return err
	}

	jobs, triggers, err := m.loadStartupDefinitionsLocked(ctx)
	if err != nil {
		return err
	}

	if err := m.recoverLinkedJobs(ctx, jobs); err != nil {
		return err
	}
	scheduler, triggerEngine, err := m.buildRuntimes(ctx)
	if err != nil {
		return err
	}
	runtimeCtx, runtimeCancel := context.WithCancel(context.WithoutCancel(ctx))

	workers := &sync.WaitGroup{}
	triggerEngine.events = &eventAdmission{
		ctx: runtimeCtx, workers: workers, engine: triggerEngine, dispatcher: m.dispatcher,
		queues: make(map[string]*triggerQueue),
	}
	if err := m.startRuntimes(ctx, scheduler, triggerEngine, jobs, triggers); err != nil {
		return errors.Join(err, m.shutdownStartupRuntime(ctx, runtimeCancel, scheduler, triggerEngine))
	}

	m.running = true
	m.runtimeCtx = runtimeCtx
	m.runtimeCancel = runtimeCancel
	m.ownedRuns = workers
	m.scheduler = scheduler
	m.triggers = triggerEngine
	m.lastSync = syncStats
	if m.dispatcher.checks != nil {
		workers.Go(func() { m.runTemplates(runtimeCtx, triggerEngine) })
	}
	for _, run := range pending {
		triggerEngine.events.start(runtimeCtx, run)
	}

	m.logger.Info(
		"automation.manager.started",
		"jobs_synced", syncStats.JobsSynced,
		"triggers_synced", syncStats.TriggersSynced,
		"jobs_removed", syncStats.JobsRemoved,
		"triggers_removed", syncStats.TriggersRemoved,
		"jobs_loaded", len(jobs),
		"triggers_loaded", len(triggers),
	)
	return nil
}

func (m *Manager) startRuntimes(
	ctx context.Context, scheduler *Scheduler, triggerEngine *TriggerEngine, jobs []Job, triggers []Trigger,
) error {
	if err := m.loadSchedulerRegistrations(ctx, jobs, scheduler); err != nil {
		return fmt.Errorf("automation: register scheduler jobs: %w", err)
	}
	if err := m.loadTriggerRegistrations(triggers, triggerEngine); err != nil {
		return fmt.Errorf("automation: register trigger definitions: %w", err)
	}
	if err := triggerEngine.Start(ctx); err != nil {
		return fmt.Errorf("automation: start trigger engine: %w", err)
	}
	if err := scheduler.Start(ctx); err != nil {
		return fmt.Errorf("automation: start scheduler: %w", err)
	}
	return nil
}

// Shutdown stops trigger ingestion, cancels in-flight work, and shuts down the
// runtime scheduler.
func (m *Manager) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("automation: manager shutdown context is required")
	}

	m.mu.Lock()
	if !m.running {
		done := m.shutdownDone
		m.mu.Unlock()
		return waitForOwnedRuns(ctx, done)
	}
	done := make(chan struct{})
	m.shutdownDone = done

	cancel := m.runtimeCancel
	ownedRuns := m.ownedRuns
	scheduler := m.scheduler
	triggerEngine := m.triggers
	m.running = false
	m.runtimeCtx = nil
	m.runtimeCancel = nil
	m.scheduler = nil
	m.triggers = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	var errs []error
	if triggerEngine != nil {
		if err := triggerEngine.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if scheduler != nil {
		if err := scheduler.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	go func() {
		ownedRuns.Wait()
		close(done)
	}()
	if err := waitForOwnedRuns(ctx, done); err != nil {
		errs = append(errs, err)
	}

	m.logger.Info("automation.manager.shutdown")
	return errors.Join(errs...)
}

func waitForOwnedRuns(ctx context.Context, done <-chan struct{}) error {
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	default:
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) ensureShutdownCompleteLocked() error {
	if m.shutdownDone == nil {
		return nil
	}
	select {
	case <-m.shutdownDone:
		return nil
	default:
		return fmt.Errorf("%w: shutdown is still in progress", ErrManagerNotRunning)
	}
}
