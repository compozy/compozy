package session

// WaitingOnFor derives the wait category after higher-priority attention has been considered.
func WaitingOnFor(signals []WorkSignal) WaitingOn {
	var reason WaitingOn
	for _, signal := range signals {
		switch signal.Kind {
		case WorkSignalProviderQuota:
			return WaitingOnProviderQuota
		case WorkSignalActiveChild,
			WorkSignalAwaitingReply,
			WorkSignalLoopRun,
			WorkSignalTaskLease,
			WorkSignalHeldInput:
			reason = WaitingOnSessions
		case WorkSignalActiveMonitor, WorkSignalScheduledWait:
			if reason == "" {
				reason = WaitingOnMonitor
			}
		}
	}
	return reason
}

func waitingFromInfo(info *Info) bool {
	if info == nil {
		return false
	}
	if info.QuotaWait.IsActiveWait() {
		return true
	}
	return info.Supervision != nil && WaitingOnFor(info.Supervision.WorkSignals) != ""
}
