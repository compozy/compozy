package daemon

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
)

func bindSessionMoveRuntime(state *bootState, env *session.MoveEnvironment) {
	env.ListWriters = func(ctx context.Context, info *session.Info) ([]session.MoveWriter, error) {
		snapshot, err := state.sessionProcesses.Refresh(ctx)
		if err != nil {
			return nil, err
		}
		if !snapshot.Supported {
			return nil, errors.New("session move writer ownership is unavailable")
		}
		var writers []session.MoveWriter
		for _, process := range snapshot.Processes {
			if process.Owner.SessionID != info.ID || !ownsMoveWriter(info, process.Owner) {
				continue
			}
			kind, id := "process", strconv.Itoa(process.PID)
			if process.TerminalID != "" {
				kind, id = "terminal", process.TerminalID
			}
			writers = append(writers, session.MoveWriter{
				ID: id, Kind: kind, Name: process.Argv0, Command: diagnostics.RedactAndBound(process.Command, 2048),
				PID: process.PID, StartedAt: process.StartedAt,
			})
		}
		return writers, nil
	}
	env.StopWriter = func(ctx context.Context, info *session.Info, writer session.MoveWriter) error {
		identity := sessionprocess.Identity{PID: writer.PID, StartedAt: writer.StartedAt}
		results, err := state.sessionProcesses.Terminate(ctx, info.ID, []sessionprocess.Identity{identity},
			sessionprocess.Captured, func(owner sessionprocess.Owner) bool { return ownsMoveWriter(info, owner) })
		if err != nil {
			return err
		}
		for _, result := range results {
			if result.Outcome == "terminated" || result.Outcome == "already_exited" {
				return nil
			}
		}
		if _, err := procutil.InspectProcess(writer.PID); errors.Is(err, procutil.ErrProcessIdentityGone) {
			return nil
		}
		return fmt.Errorf("could not prove the exit of %s", writer.Name)
	}
	env.ListMonitors = func(_ context.Context, id string) ([]session.MoveMonitor, error) {
		watches := state.sessionMonitors.MoveWatches(id)
		result := make([]session.MoveMonitor, 0, len(watches))
		for _, watch := range watches {
			result = append(result, session.MoveMonitor{
				ID: watch.Monitor.ID, Kind: string(watch.Monitor.Kind), Summary: watch.Monitor.Description,
				Repository: watch.Repository, Number: watch.Number, Branch: watch.Monitor.Branch,
				Undelivered: watch.Monitor.Status == monitor.StatusUndelivered,
			})
		}
		return result, nil
	}
	env.CancelMonitors = func(id string) { state.sessionMonitors.CancelSession(id) }
	env.RecreatePRMonitor = func(ctx context.Context, id, _ string, watch session.MoveMonitor) error {
		info, err := state.sessions.Status(ctx, id)
		if err != nil {
			return err
		}
		check, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		return state.sessionMonitors.RecreateMovedPullRequest(check, monitor.Spec{
			SessionID: id, ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID,
			Kind: monitor.KindPullRequest, Description: watch.Summary, Branch: watch.Branch,
		}, watch.Repository, watch.Number)
	}
}

func ownsMoveWriter(info *session.Info, owner sessionprocess.Owner) bool {
	return owner.ProfileID == info.ProfileID && owner.WorkspaceID == info.WorkspaceID
}
