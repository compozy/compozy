package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/loop/dsl"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
)

// startLoopMonitorWaits re-arms daemon-native monitor waits after boot. The runner
// observes external work itself, so a waiting cell costs no agent or Goal turn.
func startLoopMonitorWaits(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
	ready <-chan struct{},
) error {
	if state == nil || state.registry == nil {
		return nil
	}
	store, ok := state.registry.(monitorWaitStore)
	if !ok {
		return nil
	}
	waiters := map[string]MonitorWaiter{
		dsl.MonitorKindTerminal: terminalMonitorWaiter{
			manager: func() terminalpkg.Manager {
				if state.terminals == nil {
					return nil
				}
				return state.terminals
			},
		},
		dsl.MonitorKindTimer: timerMonitorWaiter{},
		dsl.MonitorKindSession: sessionMonitorWaiter{
			targets: func() monitorpkg.SessionTargets {
				if state.sessions == nil {
					return nil
				}
				return monitorSessionTargets{sessions: func() any { return state.sessions }}
			},
		},
		dsl.MonitorKindPullRequest: pullRequestMonitorWaiter{
			reader: func() monitorPullRequestReader {
				if state.monitorPullRequests == nil {
					return nil
				}
				return loopMonitorPullRequests{source: func() *sessionMonitorPullRequests {
					return state.monitorPullRequests
				}}
			},
		},
	}
	runner, err := newMonitorWaitRunner(
		store, waiters, loopCoordinatorRunActivator{state: state}, defaultMonitorWaitCaps(), nil,
		state.logger,
	)
	if err != nil {
		return fmt.Errorf("daemon: create monitor wait runner: %w", err)
	}
	if err := runner.Start(ctx, ready); err != nil {
		return fmt.Errorf("daemon: start monitor wait runner: %w", err)
	}
	if cleanup != nil {
		cleanup.add(func(cleanupCtx context.Context) error {
			return runner.Shutdown(cleanupCtx)
		})
	}
	state.runtimeWorkers.monitorWaits = runner
	return nil
}
