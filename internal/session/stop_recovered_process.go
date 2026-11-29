package session

import (
	"context"
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
)

const recoveredStopPollInterval = 100 * time.Millisecond

func (m *Manager) recoveredTerminationTarget(meta *store.SessionMeta) (*AgentProcess, terminationTarget) {
	proc := NewAgentProcess(AgentProcessOptions{Done: make(chan struct{})})
	if meta.Liveness != nil {
		proc.PID = meta.Liveness.SubprocessPID
		if meta.Liveness.SubprocessStartedAt != nil {
			proc.StartedAt = *meta.Liveness.SubprocessStartedAt
		}
	}
	group := recoveredACPGroup{meta: meta, home: m.homePaths.HomeDir}
	verify := func(ctx context.Context, proc *AgentProcess) (bool, error) {
		_, exited, err := inspectRecoveredLauncher(proc)
		if !exited || err != nil {
			return exited, err
		}
		members, err := group.orphans(ctx)
		return err == nil && len(members) == 0, err
	}
	signal := func(ctx context.Context, proc *AgentProcess, sig syscall.Signal) error {
		launcher, exited, err := inspectRecoveredLauncher(proc)
		if err != nil {
			return err
		}
		if !exited {
			if launcher.PID > 0 && launcher.PGID != proc.PID {
				return procutil.SignalScannedGroupMembers(ctx, []procutil.ScannedProcess{launcher}, sig)
			}
			return procutil.SignalProcessGroupID(proc.PID, sig)
		}
		members, err := group.orphans(ctx)
		if err != nil || len(members) == 0 {
			return err
		}
		return procutil.SignalScannedGroupMembers(ctx, members, sig)
	}
	return proc, terminationTarget{
		cooperative:       func(context.Context, *AgentProcess) error { return nil },
		forced:            recoveredProcessSignal(syscall.SIGTERM, verify, signal),
		kill:              recoveredProcessSignal(syscall.SIGKILL, verify, signal),
		verifyExitContext: verify,
	}
}

func inspectRecoveredLauncher(proc *AgentProcess) (procutil.ScannedProcess, bool, error) {
	if !scansRecoveredACPGroup() || proc.PID <= 1 || proc.StartedAt.IsZero() {
		exited, err := procutil.VerifyProcessExit(proc.PID, proc.StartedAt)
		return procutil.ScannedProcess{}, exited, err
	}
	current, err := procutil.InspectProcess(proc.PID)
	if errors.Is(err, procutil.ErrProcessIdentityGone) {
		return current, true, nil
	}
	if err != nil {
		return current, false, err
	}
	return current, current.Zombie || !procutil.MatchesObservedStartTime(current.StartedAt, proc.StartedAt), nil
}

func scansRecoveredACPGroup() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin"
}

type recoveredACPGroup struct {
	meta *store.SessionMeta
	home string
}

func (m *Manager) retainUnverifiedACPStop(ctx context.Context, before, after *store.SessionMeta) {
	if after.State != string(StateStopped) || before.State == string(StateStopped) {
		return
	}
	group := recoveredACPGroup{meta: before, home: m.homePaths.HomeDir}
	members, err := group.orphans(ctx)
	if err == nil && len(members) == 0 {
		return
	}
	if before.State == string(StateStopping) && before.StopVerificationFailed {
		*after = *before
		return
	}
	after.State = string(StateStopping)
	after.StopVerificationFailed = true
}

func (g recoveredACPGroup) owns(p procutil.ScannedProcess) bool {
	liveness := g.meta.Liveness
	if liveness == nil || liveness.SubprocessPID <= 1 || liveness.SubprocessStartedAt == nil ||
		liveness.SubprocessStartedAt.IsZero() || p.PID <= 1 || p.PID == os.Getpid() || p.Zombie ||
		p.PID == p.PGID || p.PGID != liveness.SubprocessPID || p.StartedAt.IsZero() {
		return false
	}
	// Separate process groups hold terminal and background work that can survive a session stop.
	return g.home != "" && p.Home == g.home && p.SessionID == g.meta.ID &&
		g.meta.ProfileID != "" && p.Profile == g.meta.ProfileID &&
		g.meta.WorkspaceID != "" && p.Workspace == g.meta.WorkspaceID &&
		(!p.StartedAt.Before(*liveness.SubprocessStartedAt) ||
			procutil.MatchesObservedStartTime(p.StartedAt, *liveness.SubprocessStartedAt))
}

func (g recoveredACPGroup) orphans(ctx context.Context) ([]procutil.ScannedProcess, error) {
	liveness := g.meta.Liveness
	if !scansRecoveredACPGroup() || liveness == nil || liveness.SubprocessPID <= 1 ||
		liveness.SubprocessStartedAt == nil || liveness.SubprocessStartedAt.IsZero() {
		return nil, nil
	}
	pgid := liveness.SubprocessPID
	current, err := procutil.InspectProcess(pgid)
	if err == nil && !current.Zombie {
		return nil, nil
	}
	if err != nil && !errors.Is(err, procutil.ErrProcessIdentityGone) {
		return nil, err
	}
	rows, err := procutil.ScanProcessGroup(ctx, pgid)
	if err != nil {
		return nil, err
	}
	var members []procutil.ScannedProcess
	for _, p := range rows {
		if p.PID == pgid && !p.Zombie {
			return nil, nil
		}
		if g.owns(p) {
			members = append(members, p)
		}
	}
	return members, nil
}

func recoveredProcessSignal(
	signal syscall.Signal, verify func(context.Context, *AgentProcess) (bool, error),
	signalProcesses func(context.Context, *AgentProcess, syscall.Signal) error,
) func(context.Context, *AgentProcess) error {
	return func(ctx context.Context, proc *AgentProcess) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		exited, err := verify(ctx, proc)
		if err != nil || exited {
			return err
		}
		if err := signalProcesses(ctx, proc, signal); err != nil {
			return err
		}
		ticker := time.NewTicker(recoveredStopPollInterval)
		defer ticker.Stop()
		for {
			exited, err := verify(ctx, proc)
			if err != nil || exited {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	}
}
