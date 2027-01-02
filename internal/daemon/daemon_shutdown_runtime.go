package daemon

import (
	"context"
	"fmt"
	"sync"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// shutdownRuntimeWorkers stops workers and sessions in parallel after a bounded prelude.
// It joins the in-flight MCP renewal before storage closes. A worker waiting on a prompt can
// exit when its session stops. The session manager refuses new starts once shutdown begins.
func (d *Daemon) shutdownRuntimeWorkers(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	var capture sync.WaitGroup
	if targets.terminals != nil {
		reason := terminalpkg.SystemStopped
		if d.restartInProgress() {
			reason = terminalpkg.DaemonRestarted
		}
		capture.Go(func() { targets.terminals.CaptureRestart(ctx, reason) })
	}
	d.shutdownPrelude(ctx, targets, errs)
	capture.Wait()
	if targets.sessionMonitors != nil {
		captureCtx, cancel := context.WithTimeout(ctx, shutdownPreludeWait(ctx))
		appendWrappedError(errs, "daemon: capture monitor owners", targets.sessionMonitors.CaptureOwners(captureCtx))
		cancel()
	}
	// The workers budget starts after the prelude, so neither side begins on a context it spent.
	workersCtx, cancel := context.WithTimeout(ctx, shutdownWorkersBudget)
	defer cancel()

	// Each side records its own errors, which are merged after all workers have joined.
	var workerErrs, sessionErrs []error
	var renewalErr error
	var teardown sync.WaitGroup
	if renewal := targets.runtimeWorkers.mcpAuthRenewal; renewal != nil {
		teardown.Go(func() {
			d.timeConcurrentShutdownStep(ctx, "finish_mcp_renewal", func() {
				renewalCtx, cancel := context.WithTimeout(ctx, shutdownMCPAuthRenewalBudget)
				defer cancel()
				renewalErr = stopOwnedWorker(renewalCtx, mcpAuthRenewalLabel, renewal)
			})
		})
	}
	teardown.Go(func() {
		d.timeConcurrentShutdownStep(ctx, "stop_workers", func() {
			d.shutdownBackgroundWorkers(workersCtx, targets, &workerErrs)
		})
	})
	teardown.Go(func() {
		d.timeConcurrentShutdownStep(ctx, "stop_sessions", func() {
			d.shutdownRuntimeSessions(ctx, targets, &sessionErrs)
		})
	})
	teardown.Wait()
	*errs = append(*errs, workerErrs...)
	*errs = append(*errs, sessionErrs...)
	appendWrappedError(errs, "daemon: stop MCP OAuth renewal", renewalErr)
}

// shutdownPrelude runs the serial steps that must finish before any session stops. Each step owns a
// small allocation of the teardown: a slow workspace-deletion drain or watcher join is abandoned to
// the session stop that follows instead of spending the time the workers and the sessions need.
func (d *Daemon) shutdownPrelude(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	d.timeConcurrentShutdownStep(ctx, "drain_workspace_deletions", func() {
		drainCtx, cancel := context.WithTimeout(ctx, shutdownPreludeWait(ctx))
		defer cancel()
		drainWorkspaceDeletions(drainCtx, targets, errs)
	})
	// Resource watchers stop before any session does: a refresh must not race a stopping session.
	// Their allocation is taken after the drain, so a drain that spent its own cannot starve them.
	watchersCtx, cancel := context.WithTimeout(ctx, shutdownPreludeWait(ctx))
	defer cancel()
	stopResourceWatchers(watchersCtx, targets, errs)
}

// shutdownSessionDependencies closes what an in-flight tool call or a stopping session still uses.
// It runs only after every session has stopped, so those calls are not failed by the teardown itself.
// The runtimes close together: a stdio MCP child that ignores its closed stdin can spend the whole
// budget, and the terminals still need theirs to store their exits before the database closes.
func (d *Daemon) shutdownSessionDependencies(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	var mcpErr, remoteMCPErr, browserErr, terminalErr, bridgeErr error
	var closing sync.WaitGroup
	if targets.stdioMCP != nil {
		closing.Go(func() {
			d.timeConcurrentShutdownStep(ctx, "close_stdio_mcp", func() { mcpErr = targets.stdioMCP.Close(ctx) })
		})
	}
	if targets.mcpRemoteSessions != nil {
		closing.Go(func() {
			d.timeConcurrentShutdownStep(
				ctx, "close_remote_mcp", func() { remoteMCPErr = targets.mcpRemoteSessions.Close(ctx) },
			)
		})
	}
	if targets.browser != nil {
		closing.Go(func() {
			d.timeConcurrentShutdownStep(ctx, "close_browser", func() { browserErr = targets.browser.shutdown(ctx) })
		})
	}
	// A routed turn streams through the local bridge until its session stops.
	if targets.agyBridge != nil {
		closing.Go(func() {
			d.timeConcurrentShutdownStep(
				ctx, "close_provider_proxy_bridge", func() { bridgeErr = targets.agyBridge.Close(ctx) },
			)
		})
	}
	if targets.terminals != nil || targets.runtimeWorkers.credentials != nil {
		closing.Go(func() {
			d.timeConcurrentShutdownStep(
				ctx,
				"close_terminals",
				func() {
					terminalErr = shutdownTerminalCredentials(
						ctx,
						targets.terminals,
						targets.runtimeWorkers.credentials,
					)
				},
			)
		})
	}
	closing.Wait()
	if targets.mcpSavedCatalogs != nil {
		appendWrappedError(errs, "daemon: close saved MCP catalogs", targets.mcpSavedCatalogs.Close(ctx))
	}
	if closeSources := targets.runtimeWorkers.closeCredentialSources; closeSources != nil {
		closeSources()
	}
	appendWrappedError(errs, "daemon: close stdio MCP sessions", mcpErr)
	appendWrappedError(errs, "daemon: close remote MCP sessions", remoteMCPErr)
	appendWrappedError(errs, "daemon: shutdown browser runtime", browserErr)
	appendWrappedError(errs, "daemon: shutdown terminal runtime", terminalErr)
	appendWrappedError(errs, "daemon: close provider proxy bridge", bridgeErr)
}

// stopResourceWatchers stops the skills and loops watchers; both are a cancel and a short join.
func stopResourceWatchers(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	// Both are signaled before either is joined, so one slow join cannot leave the other running.
	if targets.skillsCancel != nil {
		targets.skillsCancel()
	}
	if targets.loopsCancel != nil {
		targets.loopsCancel()
	}
	appendWrappedError(
		errs,
		"daemon: stop skills watcher",
		stopSkillsWatcher(ctx, targets.skillsCancel, targets.skillsDone),
	)
	appendWrappedError(
		errs,
		"daemon: stop loops watcher",
		stopLoopWatcher(ctx, targets.loopsCancel, targets.loopsDone),
	)
}

func (d *Daemon) shutdownBackgroundWorkers(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	workers := workerShutdown{ctx: ctx}
	if targets.worktrees != nil {
		workers.group.Go(targets.worktrees.Close)
	}
	if targets.backgroundUpdates != nil {
		workers.run("daemon: shutdown background updates", targets.backgroundUpdates.Shutdown)
	}
	if targets.providerUsage != nil {
		workers.run("daemon: shutdown provider usage", targets.providerUsage.Shutdown)
	}
	if targets.providerAdapters != nil {
		workers.run("daemon: shutdown provider adapters", targets.providerAdapters.Shutdown)
	}
	if targets.modelCatalog != nil {
		workers.run("daemon: shutdown model catalog", targets.modelCatalog.Shutdown)
	}
	if targets.voiceModels != nil {
		workers.run("daemon: stop on-device dictation model download", targets.voiceModels.Close)
	}
	workers.run("daemon: stop loop effect relay", func(ctx context.Context) error {
		return stopLoopEffectRelay(ctx, targets.effectRelayCancel, targets.effectRelayDone)
	})
	workers.run("daemon: stop Goal session outbox relay", func(ctx context.Context) error {
		return stopGoalSessionOutboxRelay(ctx, targets.goalOutboxCancel, targets.goalOutboxDone)
	})
	if targets.resourceReconcile != nil {
		workers.run("daemon: close resource reconcile driver", targets.resourceReconcile.Close)
	}
	workers.group.Go(func() { stopExtensionsAndComponents(ctx, targets, &workers) })
	if targets.automation != nil {
		workers.run("daemon: shutdown automation", targets.automation.Shutdown)
	}
	if targets.retention != nil {
		workers.run("daemon: shutdown observability retention", targets.retention.ShutdownRetention)
	}
	if targets.overviewCounts != nil {
		workers.run("daemon: shutdown overview counts", targets.overviewCounts.ShutdownOverviewCounts)
	}
	if targets.spawnReaper != nil {
		workers.run("daemon: shutdown spawn reaper", targets.spawnReaper.shutdown)
	}
	if targets.loops != nil {
		workers.run("daemon: shutdown Loop runtime", targets.loops.shutdown)
	}
	if targets.sessionProcesses != nil {
		workers.group.Go(targets.sessionProcesses.Shutdown)
	}
	if targets.sessionMonitors != nil {
		workers.run("daemon: shutdown session monitors", targets.sessionMonitors.Shutdown)
	}
	if targets.sessionWakeBridge != nil {
		workers.run("daemon: shutdown session wake bridge", targets.sessionWakeBridge.shutdown)
	}
	targets.runtimeWorkers.stop(&workers)
	workers.wait(errs)
}

func stopExtensionsAndComponents(ctx context.Context, targets *shutdownTargets, workers *workerShutdown) {
	if targets.transcriptComponents != nil {
		// In-flight component renders still call the extension runtime.
		drain, cancel := context.WithTimeout(ctx, shutdownPreludeWait(ctx))
		workers.record("daemon: drain component renders", targets.transcriptComponents.Shutdown(drain))
		cancel()
	}
	if targets.extensions != nil {
		workers.record("daemon: stop extensions", targets.extensions.Stop(ctx))
	}
}

type workerShutdown struct {
	ctx   context.Context
	group sync.WaitGroup
	mu    sync.Mutex
	errs  []error
}

func (s *workerShutdown) run(label string, stop func(context.Context) error) {
	s.group.Go(func() {
		s.record(label, stop(s.ctx))
	})
}

func (s *workerShutdown) record(label string, err error) {
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		appendWrappedError(&s.errs, label, err)
	}
}

func (s *workerShutdown) owned(label, name string, worker *ownedWorkerGroup) {
	if worker != nil {
		s.run(label, func(ctx context.Context) error { return stopOwnedWorker(ctx, name, worker) })
	}
}

func (s *workerShutdown) wait(errs *[]error) {
	s.group.Wait()
	*errs = append(*errs, s.errs...)
}

type replyWatchQuiescer interface {
	QuiesceReplyWatches(context.Context) error
}

func (d *Daemon) shutdownRuntimeSessions(ctx context.Context, targets *shutdownTargets, errs *[]error) {
	// Reply watches close first: a target that settles while sessions stop must not resume a sender
	// being stopped; its fired watch is delivered by the next boot's recovery.
	if quiescer, ok := targets.sessions.(replyWatchQuiescer); ok {
		watchCtx, cancel := context.WithTimeout(ctx, shutdownPreludeWait(ctx))
		err := quiescer.QuiesceReplyWatches(watchCtx)
		cancel()
		if err != nil {
			targets.sessionShutdownIncomplete = true
			*errs = append(*errs, fmt.Errorf("daemon: quiesce reply watches: %w", err))
		}
	}
	// A target stopped by this shutdown says nothing about its work, so session monitors stop
	// evaluating first; they stay active and the next boot re-evaluates them.
	if targets.sessionMonitors != nil {
		targets.sessionMonitors.QuiesceSessionWatches()
	}
	// A session stopped by this shutdown reads as interrupted, which would let a loop wait settle on
	// shutdown rather than on its work; stop the monitor wait watchers before sessions stop.
	if targets.runtimeWorkers.monitorWaits != nil {
		appendWrappedError(
			errs,
			"daemon: shutdown monitor waits",
			targets.runtimeWorkers.monitorWaits.Shutdown(ctx),
		)
	}
	if err := d.stopSessions(ctx, targets.sessions); err != nil {
		targets.sessionShutdownIncomplete = true
		*errs = append(*errs, err)
	}
	// A tool error can make a live provider finish the interrupted turn.
	if targets.clarify != nil {
		appendWrappedError(errs, "daemon: close clarification broker", targets.clarify.Close(ctx))
	}
	// Each stop marks its session, and the indexer reads through the pool that the manager closes.
	if targets.sessionSearch != nil {
		searchCtx, cancel := context.WithTimeout(ctx, shutdownSessionSearchBudget)
		appendWrappedError(errs, "daemon: stop session search", targets.sessionSearch.Close(searchCtx))
		cancel()
	}

	if err := d.shutdownSessionManager(ctx, targets.sessions); err != nil {
		targets.sessionShutdownIncomplete = true
		*errs = append(*errs, err)
	}
	// The observer holds the last text of a live stream, so it stores that text while the database is open.
	if targets.eventSummaries != nil {
		appendWrappedError(
			errs,
			"daemon: store held event summaries",
			targets.eventSummaries.ShutdownEventSummaries(ctx),
		)
	}
}
