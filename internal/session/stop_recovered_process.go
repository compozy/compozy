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

func (m *Manager) recoveredTerminationTarget(
	meta *store.SessionMeta,
	orphanOnly bool,
) (*AgentProcess, terminationTarget) {
	proc := NewAgentProcess(AgentProcessOptions{Done: make(chan struct{})})
	if meta.Liveness != nil {
		proc.PID = meta.Liveness.SubprocessPID
		if meta.Liveness.SubprocessStartedAt != nil {
			proc.StartedAt = *meta.Liveness.SubprocessStartedAt
		}
	}
	group := recoveredACPGroup{meta: meta, home: m.homePaths.HomeDir}
	verify := func(ctx context.Context, proc *AgentProcess) (bool, error) {
		if !orphanOnly {
			exited, err := recoveredLauncherExited(proc)
			if !exited || err != nil {
				return exited, err
			}
		}
		members, err := group.orphans(ctx)
		return err == nil && len(members) == 0, err
	}
	signal := func(ctx context.Context, proc *AgentProcess, sig syscall.Signal) error {
		if !orphanOnly {
			exited, err := recoveredLauncherExited(proc)
			if err != nil {
				return err
			}
			if !exited {
				return procutil.SignalProcessGroupID(proc.PID, sig)
			}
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

func recoveredLauncherExited(proc *AgentProcess) (bool, error) {
	if !scansRecoveredACPGroup() || proc.PID <= 1 || proc.StartedAt.IsZero() {
		return procutil.VerifyProcessExit(proc.PID, proc.StartedAt)
	}
	current, err := procutil.InspectProcess(proc.PID)
	if errors.Is(err, procutil.ErrProcessIdentityGone) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return current.Zombie || current.PGID != proc.PID ||
		!procutil.MatchesObservedStartTime(current.StartedAt, proc.StartedAt), nil
}

func scansRecoveredACPGroup() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin"
}

type recoveredACPGroup struct {
	meta *store.SessionMeta
	home string
}

func (m *Manager) reapRecoveredOrphans(ctx context.Context, meta *store.SessionMeta) error {
	if !scansRecoveredACPGroup() || !canReapRecoveredOrphans(meta) {
		return nil
	}
	proc, target := m.recoveredTerminationTarget(meta, true)
	_, err := m.runTerminationLadder(ctx, proc, target)
	return err
}

func canReapRecoveredOrphans(meta *store.SessionMeta) bool {
	if meta.Liveness == nil || meta.Liveness.SubprocessPID <= 1 ||
		meta.Liveness.SubprocessStartedAt == nil || meta.Liveness.SubprocessStartedAt.IsZero() {
		return false
	}
	switch State(meta.State) {
	case StateActive, StateStarting, StateStopping:
		return true
	case StateStopped:
		return sessionMetaStopReason(meta) == store.StopAgentCrashed
	default:
		return false
	}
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
	if !scansRecoveredACPGroup() || g.meta.Liveness == nil || g.meta.Liveness.SubprocessPID <= 1 {
		return nil, nil
	}
	pgid := g.meta.Liveness.SubprocessPID
	current, err := procutil.InspectProcess(pgid)
	if err == nil && !current.Zombie {
		return nil, nil
	}
	if err != nil && !errors.Is(err, procutil.ErrProcessIdentityGone) {
		return nil, err
	}
	snapshot, err := procutil.ScanProcesses(ctx)
	if err != nil {
		return nil, err
	}
	var members []procutil.ScannedProcess
	for _, p := range snapshot.Processes {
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
