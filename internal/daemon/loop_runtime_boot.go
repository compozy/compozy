package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

var _ loopCoordinatorExecutor = (*looppkg.CoordinatorExecutor)(nil)

// bootLoopRuntime installs the Loop execution service, coordinator executor, observers, and
// runs pre-activation boot recovery after durable session stop replay has completed.
func (d *Daemon) bootLoopRuntime(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil || state.registry == nil || state.sessions == nil {
		return nil
	}
	store, ok := loopRuntimeStoreForBoot(state)
	if !ok {
		return nil
	}
	coordinatorRunner, loopJudges, err := newBootLoopCoordinatorRuntime(store, state, d.homePaths)
	if err != nil {
		return fmt.Errorf("daemon: create Loop coordinator runner: %w", err)
	}
	executions, err := newBootLoopExecutionService(state, store, d.now, &d.admission)
	if err != nil {
		return err
	}
	if err := bootSubprocessHealthEscalator(state, store, executions, d.now); err != nil {
		return err
	}
	installSupervisedWorkRecovery(state, executions)
	loopActions, coordinatorBackstop, err := installLoopExecutionRuntime(
		ctx,
		state,
		store,
		executions,
		coordinatorRunner,
		d.now,
		d.admission.CheckSignIn,
	)
	if err != nil {
		return err
	}
	if loopActions != nil && cleanup != nil {
		cleanup.add(loopActions.shutdown)
	}
	state.loops = &loopRuntime{
		executions:          executions,
		store:               store,
		actions:             loopActions,
		coordinatorBackstop: coordinatorBackstop,
		judges:              loopJudges,
	}
	state.deps.Executions = executions
	if exporter, ok := state.registry.(TaskArchiveExporter); ok {
		state.deps.TaskArchive = exporter
	}
	if err := startLoopReconciliation(ctx, state, state.registry, cleanup, d.readyCh); err != nil {
		return err
	}
	return recoverBootLoopExecutions(ctx, state, executions, store, d.now)
}

func loopRuntimeStoreForBoot(state *bootState) (loopRuntimeStore, bool) {
	store, ok := state.registry.(loopRuntimeStore)
	if !ok && state.logger != nil {
		state.logger.Warn("daemon: Loop runtime skipped because registry does not implement execution store")
	}
	return store, ok
}

func installLoopExecutionRuntime(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	executions *execution.Service,
	coordinatorRunner *looppkg.CoordinatorRunner,
	now func() time.Time,
	signInCheck func() error,
) (*loopActionRuntime, *loopCoordinatorBootGate, error) {
	if coordinatorRunner == nil {
		return nil, nil, nil
	}
	coordinators, err := newBootLoopCoordinatorExecutor(ctx, state, store, coordinatorRunner, executions, now)
	if err != nil {
		return nil, nil, err
	}
	coordinatorWait := &loopCoordinatorWait{logger: state.logger}
	coordinatorBackstop := newLoopCoordinatorBootGate(
		loopMaintenanceSource{
			coordinators:           coordinators,
			executions:             executions,
			store:                  store,
			coordinatorWait:        coordinatorWait,
			coordinatorConcurrency: loopCoordinatorConcurrency,
		},
	)
	coordinatorBackstop.signIn = signInCheck
	coordinatorBackstop.wait = coordinatorWait
	if err := installLoopObservers(ctx, state, store, coordinatorRunner, coordinatorBackstop, now); err != nil {
		return nil, nil, err
	}
	loopActions, err := installLoopActionRuntime(state, store, coordinatorRunner, now, executions)
	if err != nil {
		return nil, nil, err
	}
	return loopActions, coordinatorBackstop, nil
}

func installLoopObservers(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	waits parkedEventWaitMatcher,
	backstop loopCoordinatorBackstopRunner,
	now func() time.Time,
) error {
	if err := installLoopNativeHookObserver(state, store, backstop, now); err != nil {
		return err
	}
	return installLoopWatchEventsObserver(ctx, state, store, waits, backstop, now)
}

func newBootLoopExecutionService(
	state *bootState,
	store loopRuntimeStore,
	now func() time.Time,
	workAdmission admission.Checker,
) (*execution.Service, error) {
	options := []execution.Option{
		execution.WithStore(store),
		execution.WithCoordinatorConcurrency(loopCoordinatorConcurrency),
		execution.WithLogger(state.logger),
		execution.WithActionResultMaxBytes(state.cfg.Tools.DefaultMaxResultBytes),
		execution.WithWorkspaceActiveRunCap(state.cfg.Loops.ActiveExecutionLimit()),
		execution.WithWorkAdmissionChecker(workAdmission),
	}
	if state.sessions != nil {
		options = append(options, execution.WithSessionStopper(executionSessionStopper{sessions: state.sessions}))
	}
	if state.notifier != nil {
		options = append(options, execution.WithHookDispatcher(state.notifier))
	}
	if now != nil {
		options = append(options, execution.WithClock(now))
	}
	executions, err := execution.NewService(options...)
	if err != nil {
		return nil, fmt.Errorf("daemon: create execution service: %w", err)
	}
	if signals, ok := store.(interface {
		SetLoopReservationCommitSignal(func(context.Context, *execution.Execution))
	}); ok && state.notifier != nil {
		daemonActor, actorErr := actorpkg.DeriveDaemonContext("loop-reservation", "loop.execution.enqueued")
		if actorErr != nil {
			return nil, actorErr
		}
		signals.SetLoopReservationCommitSignal(func(ctx context.Context, exec *execution.Execution) {
			principal := daemonActor
			principal.Origin = exec.Origin
			executions.NotifyEnqueued(ctx, exec, principal)
		})
	}
	return executions, nil
}

func newBootLoopCoordinatorExecutor(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	runner looppkg.CoordinatorPlanner,
	executions *execution.Service,
	now func() time.Time,
) (*looppkg.CoordinatorExecutor, error) {
	plans, ok := store.(interface {
		looppkg.CoordinatorPlanStore
		GetLoopRunByID(context.Context, looppkg.RunID) (looppkg.Run, error)
	})
	if !ok {
		return nil, errors.New("daemon: Loop runtime requires coordinator plan storage")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	options := []looppkg.CoordinatorExecutorOption{
		looppkg.WithCoordinatorExecutionClock(now),
		looppkg.WithCoordinatorExecutionPublication(
			loopCoordinatorPublication{store: plans, notifier: state.notifier, now: now},
		),
		looppkg.WithCoordinatorExecutionEffects(
			loopParentClosePostCommit{state: state},
			newLoopRetryTimerArmer(ctx, store, state.logger, now),
		),
	}
	return looppkg.NewCoordinatorExecutor(executions, plans, runner, looppkg.NewStoreFinalizer(), options...)
}

func installLoopActionRuntime(
	state *bootState,
	store loopRuntimeStore,
	coordinatorRunner *looppkg.CoordinatorRunner,
	now func() time.Time,
	executions loopActionExecutionService,
) (*loopActionRuntime, error) {
	if coordinatorRunner == nil {
		return nil, nil
	}
	loopActions, err := newLoopActionRuntime(
		store,
		coordinatorRunner,
		state.sessions,
		state.logger,
		now,
		executions,
	)
	if err != nil {
		return nil, fmt.Errorf("daemon: create loop action runtime: %w", err)
	}
	return loopActions, nil
}

func installLoopNativeHookObserver(
	state *bootState,
	store loopRuntimeStore,
	backstop loopCoordinatorBackstopRunner,
	now func() time.Time,
) error {
	if state == nil || state.notifier == nil {
		return nil
	}
	loopStore, ok := store.(loopHookCoordinatorStore)
	if !ok {
		if state.logger != nil {
			state.logger.Warn("daemon: loop native hook observer skipped because store lacks loop callbacks")
		}
		return nil
	}
	observer, err := newLoopNativeHookObserver(loopStore, state.notifier, backstop, now)
	if err != nil {
		return err
	}
	state.notifier.AddLoopStartedObserver(observer)
	state.notifier.AddLoopExecutionTerminalObserver(observer)
	state.notifier.AddLoopTerminalObserver(observer)
	return nil
}

func installLoopWatchEventsObserver(
	ctx context.Context,
	state *bootState,
	store loopRuntimeStore,
	waits parkedEventWaitMatcher,
	backstop loopCoordinatorBackstopRunner,
	now func() time.Time,
) error {
	if state == nil || state.notifier == nil {
		return nil
	}
	watchStore, ok := store.(loopWatchEventsStore)
	if !ok {
		if state.logger != nil {
			state.logger.Warn("daemon: loop watch-events observer skipped because store lacks watch callbacks")
		}
		return nil
	}
	observer, err := newLoopWatchEventsObserver(watchStore, waits, backstop, now)
	if err != nil {
		return err
	}
	if err := observer.Hydrate(ctx); err != nil {
		return err
	}
	state.notifier.AddLoopExecutionTerminalObserver(observer)
	state.notifier.AddLoopTerminalObserver(observer)
	state.notifier.AddLoopNodeTerminalObserver(observer)
	state.notifier.AddAutomationRunWatchObserver(observer)
	state.notifier.AddEventRecordWatchObserver(observer)
	state.loopEventWaits = observer
	return nil
}

func startBootLoopCoordinators(ctx context.Context, state *bootState) error {
	if state == nil || state.loops == nil || state.loops.coordinatorBackstop == nil {
		return nil
	}
	principal, err := actorpkg.DeriveDaemonContext("boot-recovery", "daemon.boot")
	if err != nil {
		return fmt.Errorf("daemon: derive loop coordinator boot actor: %w", err)
	}
	state.loops.coordinatorBackstop.Activate()
	started, err := state.loops.coordinatorBackstop.RunLoopCoordinatorBackstop(
		ctx,
		time.Now().UTC(),
		principal,
	)
	if err != nil {
		if errors.Is(err, looppkg.ErrDefinitionNotFound) {
			state.logger.Warn(
				"daemon: loop coordinator boot start deferred until loop definitions are reconciled",
				"error",
				err,
			)
			return nil
		}
		return fmt.Errorf("daemon: start loop coordinators on boot: %w", err)
	}
	if started > 0 {
		state.logger.Info("daemon: loop coordinator boot start complete", "started_runs", started)
	}
	return nil
}
