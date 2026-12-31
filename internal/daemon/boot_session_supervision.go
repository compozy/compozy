package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/retention"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolruntime"
)

type heartbeatWakeSweeper interface {
	SweepHeartbeatWakeEvents(context.Context, time.Time, int) (int64, error)
}

// finishedProcessSweepLimit keeps each delete short while a long history drains over many sweeps.
const finishedProcessSweepLimit = 256

type finishedProcessSweeper interface {
	SweepFinishedProcessRecords(context.Context, time.Time, int) (int64, error)
}

// sweepSupervisionHistory deletes one bounded batch of each history that session supervision owns.
func sweepSupervisionHistory(ctx context.Context, state *bootState, now time.Time) error {
	var wakeErr, previewErr, processErr error
	if sweeper, ok := state.registry.(heartbeatWakeSweeper); ok {
		_, wakeErr = sweeper.SweepHeartbeatWakeEvents(ctx, now, 1000)
	}
	if provider, ok := state.registry.(instanceRepositoryProvider); ok && provider.Instances() != nil {
		previewErr = provider.Instances().SweepExpiredCheckPreviews(ctx, now, 1000)
	}
	if sweeper, ok := state.registry.(finishedProcessSweeper); ok {
		cutoff := now.Add(-toolruntime.FinishedRecordRetention)
		_, processErr = sweeper.SweepFinishedProcessRecords(ctx, cutoff, finishedProcessSweepLimit)
	}
	var messageErr error
	if sweeper, ok := state.registry.(interface {
		DeleteOldSessionMessageReceipts(context.Context, time.Time) (int64, error)
	}); ok {
		_, messageErr = sweeper.DeleteOldSessionMessageReceipts(ctx, now.Add(-store.SessionMessageRetention))
	}
	return errors.Join(wakeErr, previewErr, processErr, messageErr)
}

func (d *Daemon) prepareBootSessionWorkSources(ctx context.Context, state *bootState) error {
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	if normalizer, ok := state.registry.(interface {
		BackfillLoopWaitAdmissionDeadlines(context.Context, int) (int, error)
	}); ok {
		for {
			count, err := normalizer.BackfillLoopWaitAdmissionDeadlines(ctx, 100)
			if err != nil {
				return fmt.Errorf("daemon: normalize persisted wait deadlines: %w", err)
			}
			if count < 100 {
				break
			}
		}
	}
	sources := sessionWorkSources{state: state, manager: manager, now: d.now}
	manager.ConfigureSpawnWakeCoverage(sources.creatorMonitorCovers)
	manager.SetWorkSignalSources(
		session.WorkSignalSource{
			Kind:   session.WorkSignalHeldInput,
			Source: session.SignalSourceFunc(sources.heldInputs),
		},
		session.WorkSignalSource{
			Kind:   session.WorkSignalProviderQuota,
			Source: session.SignalSourceFunc(manager.QuotaWorkSignals),
		},
		session.WorkSignalSource{Kind: session.WorkSignalToolRunning, Source: session.SignalSourceFunc(sources.tools)},
		session.WorkSignalSource{
			Kind:   session.WorkSignalActiveChild,
			Source: session.SignalSourceFunc(sources.children),
		},
		session.WorkSignalSource{Kind: session.WorkSignalTaskLease, Source: session.SignalSourceFunc(sources.leases)},
		session.WorkSignalSource{Kind: session.WorkSignalLoopRun, Source: session.SignalSourceFunc(sources.loops)},
		session.WorkSignalSource{
			Kind:   session.WorkSignalScheduledWait,
			Source: session.SignalSourceFunc(sources.waits),
		},
		session.WorkSignalSource{
			Kind:   session.WorkSignalAwaitingReply,
			Source: session.SignalSourceFunc(sources.replies),
		},
		session.WorkSignalSource{
			Kind: session.WorkSignalActiveMonitor, Source: session.SignalSourceFunc(sources.monitors),
		},
	)
	return nil
}

func (d *Daemon) bootSessionSupervision(
	ctx context.Context, state *bootState, cleanup *bootCleanup, childWakeRecovery <-chan func(context.Context),
) error {
	if state.sessionWatchGate != nil {
		defer close(state.sessionWatchGate)
	}
	manager, ok := state.sessions.(*session.Manager)
	if !ok {
		return nil
	}
	// Session watches read each target's work signals, which exist only after a supervision pass.
	if err := manager.Supervise(ctx, d.now()); err != nil {
		state.logger.Error("session supervision failed", "error", err)
	}
	interval := toolruntime.SweepInterval
	supervision := &state.currentConfig().Session.Supervision
	for _, bound := range []time.Duration{
		supervision.ActivityHeartbeatInterval,
		supervision.QuietAfter,
		supervision.StopGrace,
	} {
		if bound > 0 && bound < interval {
			interval = bound
		}
	}
	retentionCadence := func(retention time.Duration) time.Duration {
		cadence := time.Minute
		if retention > 0 && retention/4 < cadence {
			cadence = retention / 4
		}
		return cadence
	}
	lastRetentionSweep := time.Time{}
	ready := d.readyCh
	worker := retention.NewPeriodicWorker("session supervision", func(ctx context.Context) error {
		if !runReadyChildWakeRecovery(ctx, ready, childWakeRecovery) {
			return nil
		}
		var registryErr error
		if state.processRegistry != nil {
			registryErr = state.processRegistry.Reconcile(ctx)
		}
		now := d.currentTime()
		supervisionErr := manager.Supervise(ctx, now)
		var sweepErr, triageErr error
		retentionWindow := state.currentConfig().Agents.Heartbeat.WakeEventRetention
		if lastRetentionSweep.IsZero() || now.Sub(lastRetentionSweep) >= retentionCadence(retentionWindow) {
			sweepErr = sweepSupervisionHistory(ctx, state, now)
			triageErr = manager.SweepTriageSessions(ctx, now.Add(-retentionWindow))
			if sweepErr == nil && triageErr == nil {
				lastRetentionSweep = now
			}
		}
		return errors.Join(registryErr, supervisionErr, sweepErr, triageErr)
	}, interval, func(err error) { state.logger.Error("session supervision failed", "error", err) })
	if startErr := worker.Start(ctx); startErr != nil {
		return fmt.Errorf("daemon: start session supervision: %w", startErr)
	}
	cleanup.add(worker.Shutdown)
	state.runtimeWorkers.supervision = worker
	checkpoints := retention.NewPeriodicWorker(
		"session checkpoint retention",
		manager.CheckpointGC,
		time.Hour,
		func(err error) { state.logger.Error("session checkpoint retention failed", "error", err) },
	)
	if err := checkpoints.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start session checkpoint retention: %w", err)
	}
	cleanup.add(checkpoints.Shutdown)
	state.runtimeWorkers.checkpoints = checkpoints

	replacementStops := retention.NewPeriodicWorker("replacement stop settlement", func(ctx context.Context) error {
		return errors.Join(manager.SweepReplacementStops(ctx, d.currentTime()), manager.SweepUnverifiedStops(ctx))
	}, interval, func(err error) { state.logger.Error("replacement stop settlement failed", "error", err) })
	if err := replacementStops.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start replacement stop settlement: %w", err)
	}
	cleanup.add(replacementStops.Shutdown)
	state.runtimeWorkers.replacementStops = replacementStops
	return d.bootInstanceMaintenance(ctx, state, cleanup, interval)
}

// The same supervisor owns the historical pass and the regular wake retries.
func runReadyChildWakeRecovery(ctx context.Context, ready <-chan struct{}, recovery <-chan func(context.Context)) bool {
	select {
	case <-ready:
	case <-ctx.Done():
		return false
	}
	select {
	case recoverChildWakes := <-recovery:
		recoverChildWakes(ctx)
	default:
	}
	return ctx.Err() == nil
}

func (d *Daemon) bootInstanceMaintenance(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
	interval time.Duration,
) error {
	lastAuditSweep := time.Time{}
	lastReportSweep := time.Time{}
	worker := retention.NewPeriodicWorker("instance maintenance", func(ctx context.Context) error {
		budgetErr := state.retryMonthlyBudget(ctx, d.currentTime())
		var reconcileErr error
		if state.agentInstances != nil && d.admission.CheckSignIn() == nil {
			reconcileErr = state.agentInstances.Service.Reconcile(ctx)
			state.notifyApprovalWake()
			reconcileErr = errors.Join(reconcileErr, state.recoverActRuns(ctx))
		}
		now := d.currentTime()
		var retentionErr error
		backfilled, caseErr := maintainCases(ctx, state, now)
		reportRetention := state.currentConfig().Agents.Heartbeat.WakeEventRetention
		reportCadence := time.Minute
		if reportRetention > 0 && reportRetention/4 < reportCadence {
			reportCadence = reportRetention / 4
		}
		if backfilled && (lastReportSweep.IsZero() || now.Sub(lastReportSweep) >= reportCadence) {
			if provider, ok := state.registry.(instanceReportRepositoryProvider); ok {
				_, retentionErr = provider.InstanceReports().
					SweepTerminalReports(ctx, now, reportRetention, 1000)
				if retentionErr == nil {
					lastReportSweep = now
				}
			}
		}
		var auditErr error
		if provider, ok := state.registry.(instanceRepositoryProvider); ok && provider.Instances() != nil {
			if now.Sub(lastAuditSweep) >= 24*time.Hour {
				auditErr = provider.Instances().
					SweepCheckInToolCalls(ctx, now.Add(-state.currentConfig().Agents.AlwaysOn.CheckInAuditRetention))
				if auditErr == nil {
					lastAuditSweep = now
				}
			}
		}
		var reportErr error
		if backfilled {
			reportErr = sweepInstanceReports(ctx, state)
		}
		return errors.Join(budgetErr, reconcileErr, reportErr, retentionErr, auditErr, caseErr)
	}, interval, func(err error) { state.logger.Error("instance maintenance failed", "error", err) })
	if err := worker.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start instance maintenance: %w", err)
	}
	cleanup.add(worker.Shutdown)
	state.runtimeWorkers.instanceMaintenance = worker
	return nil
}

func (d *Daemon) currentTime() time.Time {
	if d != nil && d.now != nil {
		return d.now()
	}
	return time.Now()
}
