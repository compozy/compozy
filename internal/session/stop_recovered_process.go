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
	if unboundRuntimeWithoutProcess(meta) {
		return nil, terminationTarget{}
	}
	proc := NewAgentProcess(AgentProcessOptions{Done: make(chan struct{})})
	if unrecordedLaunch(meta) && scansRecoveredACPGroup() {
		scan := m.scanForExit
		if scan == nil {
			scan = procutil.ScanProcessesForExit
		}
		verify := func(ctx context.Context, _ *AgentProcess) (bool, error) {
			return verifyUnrecordedLaunchExit(ctx, meta.ID, scan)
		}
		observe := func(ctx context.Context, proc *AgentProcess) error {
			_, err := verify(ctx, proc)
			return err
		}
		return proc, terminationTarget{
			cooperative:       func(context.Context, *AgentProcess) error { return nil },
			forced:            observe,
			kill:              observe,
			verifyExitContext: verify,
		}
	}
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
		return verifyRecoveredGroupExit(ctx, group.orphans)
	}
	signal := func(ctx context.Context, proc *AgentProcess, sig syscall.Signal) error {
		launcher, exited, err := inspectRecoveredLauncher(proc)
		if err != nil {
			return err
		}
		if !exited {
			if err := signalRecoveredLauncher(ctx, proc, launcher, sig); err != nil || launcher.PID == 0 {
				return err
			}
			if err := awaitRecoveredProcessExit(ctx, proc, verifyRecoveredLauncherExit); err != nil {
				return err
			}
		}
		members, err := group.orphans(ctx)
		if err != nil || len(members.owned) == 0 {
			return err
		}
		return procutil.SignalScannedGroupMembers(ctx, members.owned, sig)
	}
	return proc, terminationTarget{
		cooperative:       func(context.Context, *AgentProcess) error { return nil },
		forced:            recoveredProcessSignal(syscall.SIGTERM, verify, signal),
		kill:              recoveredProcessSignal(syscall.SIGKILL, verify, signal),
		verifyExitContext: verify,
	}
}

func signalRecoveredLauncher(
	ctx context.Context, proc *AgentProcess, launcher procutil.ScannedProcess, sig syscall.Signal,
) error {
	if launcher.PID > 0 && launcher.PGID != proc.PID {
		return procutil.SignalScannedGroupMembers(ctx, []procutil.ScannedProcess{launcher}, sig)
	}
	return procutil.SignalProcessGroupID(proc.PID, sig)
}

func verifyRecoveredLauncherExit(_ context.Context, proc *AgentProcess) (bool, error) {
	_, exited, err := inspectRecoveredLauncher(proc)
	return exited, err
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

type recoveredGroupMembers struct {
	owned      []procutil.ScannedProcess
	zombies    map[int]time.Time
	unverified bool
}

func (g recoveredACPGroup) owns(p procutil.ScannedProcess) bool {
	liveness := g.meta.Liveness
	if liveness == nil || liveness.SubprocessPID <= 1 || liveness.SubprocessStartedAt == nil ||
		liveness.SubprocessStartedAt.IsZero() || p.PID <= 1 || p.PID == os.Getpid() || p.Zombie ||
		p.PID == p.PGID || p.PGID != liveness.SubprocessPID || p.StartedAt.IsZero() {
		return false
	}
	// Separate process groups hold terminal and background work that can survive a session stop.
	return g.home != "" && p.Home == g.home && g.meta.ID != "" && p.SessionID == g.meta.ID &&
		g.meta.ProfileID != "" && p.Profile == g.meta.ProfileID &&
		p.Workspace == g.meta.WorkspaceID &&
		(!p.StartedAt.Before(*liveness.SubprocessStartedAt) ||
			procutil.MatchesObservedStartTime(p.StartedAt, *liveness.SubprocessStartedAt))
}

func (g recoveredACPGroup) orphans(ctx context.Context) (recoveredGroupMembers, error) {
	var members recoveredGroupMembers
	liveness := g.meta.Liveness
	if !scansRecoveredACPGroup() || g.home == "" || liveness == nil || liveness.SubprocessPID <= 1 ||
		liveness.SubprocessStartedAt == nil || liveness.SubprocessStartedAt.IsZero() {
		return members, nil
	}
	pgid := liveness.SubprocessPID
	current, err := procutil.InspectProcess(pgid)
	if err == nil && !current.Zombie {
		return members, nil
	}
	if err != nil && !errors.Is(err, procutil.ErrProcessIdentityGone) {
		return members, err
	}
	rows, valid, err := procutil.ScanProcessGroup(ctx, pgid)
	if err != nil {
		return members, err
	}
	members.unverified = !valid
	for _, p := range rows {
		if p.Zombie {
			if members.zombies == nil {
				members.zombies = make(map[int]time.Time)
			}
			members.zombies[p.PID] = p.StartedAt
			continue
		}
		if p.PID == pgid {
			return recoveredGroupMembers{}, nil
		}
		if g.owns(p) {
			members.owned = append(members.owned, p)
		}
		members.unverified = members.unverified || p.AttributionUnreadable
	}
	return members, nil
}

func verifyRecoveredGroupExit(
	ctx context.Context, scan func(context.Context) (recoveredGroupMembers, error),
) (bool, error) {
	var previousZombies map[int]time.Time
	for attempt := range 2 {
		members, err := scan(ctx)
		if err != nil || members.unverified || len(members.owned) > 0 {
			return false, err
		}
		if attempt == 0 {
			previousZombies = members.zombies
			continue
		}
		// A newly observed zombie could have forked after enumeration began.
		for pid, startedAt := range members.zombies {
			if previous, ok := previousZombies[pid]; !ok || !previous.Equal(startedAt) {
				return false, nil
			}
		}
	}
	return true, nil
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
		return awaitRecoveredProcessExit(ctx, proc, verify)
	}
}

func awaitRecoveredProcessExit(
	ctx context.Context, proc *AgentProcess, verify func(context.Context, *AgentProcess) (bool, error),
) error {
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
