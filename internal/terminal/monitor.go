package terminal

import "context"

// PollMonitor samples the same retained output and exit state as Wait. The source
// computer owns the deadline. A running terminal needs no screen rendering.
func (m *Service) PollMonitor(ctx context.Context, profileID string, id ID, pattern string) (*WaitResult, error) {
	if err := requestContextError(ctx, "monitor"); err != nil {
		return nil, err
	}
	workspace, found := m.TerminalWorkspace(profileID, id)
	if !found {
		return nil, ErrNotFound
	}
	target, err := m.lookup(terminalKey{workspaceID: workspace, profileID: profileID, id: id})
	if err != nil {
		return nil, err
	}
	target.mu.RLock()
	exit, ended := cloneExit(target.exit), target.readerEnded
	target.mu.RUnlock()
	if exit != nil {
		select {
		case <-target.done:
			return target.waitExitResult(ctx, exit)
		default:
			return &WaitResult{Reason: terminalWaitStillRunning}, nil
		}
	}
	if pattern != "" {
		_, matcher, err := prepareWaitCondition(WaitCondition{Until: terminalWaitMatch, Pattern: pattern})
		if err != nil {
			return nil, err
		}
		if newMatchScanner(matcher).matches(target.ring) {
			return target.waitStateResult(ctx, terminalWaitMatch)
		}
		if ended {
			return target.waitStateResult(ctx, "stalled")
		}
	}
	return &WaitResult{Reason: terminalWaitStillRunning}, nil
}
