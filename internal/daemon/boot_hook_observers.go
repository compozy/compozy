package daemon

import hookspkg "github.com/compozy/compozy/internal/hooks"

func (d *Daemon) initializeHookObservers(
	state *bootState,
) ([]hookspkg.HookDecl, map[string]hookspkg.Executor) {
	state.lifecycleObservers = newSessionLifecycleFanout()
	if state.nativeApps != nil {
		state.lifecycleObservers.Add(nativeAppSessionObserver{apps: state.nativeApps})
	}
	if state.browser != nil {
		observer := browserLifecycleObserver{controls: state.browser.Manager}
		state.lifecycleObservers.Add(observer)
		state.notifier.AddLoopTerminalObserver(observer)
	}
	if state.observer != nil {
		state.lifecycleObservers.Add(state.observer)
	}
	if state.harnessRecorder != nil {
		state.lifecycleObservers.Add(state.harnessRecorder)
	}
	if state.clarify != nil {
		state.lifecycleObservers.Add(state.clarify)
	}
	if state.sessionMonitors != nil {
		state.lifecycleObservers.Add(monitorLifecycleObserver{
			monitors: state.sessionMonitors, restarting: d.restartInProgress,
		})
	}
	if state.terminals != nil {
		state.lifecycleObservers.Add(terminalSessionObserver{
			terminals: state.terminals, logger: state.logger, restarting: d.restartInProgress,
		})
	}
	if state.mcpRemoteSessions != nil {
		state.lifecycleObservers.Add(remoteMCPSessionObserver{sessions: state.mcpRemoteSessions})
	}
	if state.accessConsent != nil {
		state.lifecycleObservers.Add(state.accessConsent)
	}
	state.hookRunObservers = newHookTelemetryFanout()
	state.hookTelemetrySinks = newHookTelemetryFanout()
	if sink, ok := state.observer.(hookspkg.TelemetrySink); ok {
		state.hookTelemetrySinks.Add(sink)
	}
	return daemonNativeHooks(
		state.lifecycleObservers,
		state.runtimeWorkers.autoTitle,
	)
}
