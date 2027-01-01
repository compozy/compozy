package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func unavailableRun(reason string) error {
	message := "This command cannot run again: " + reason + "."
	switch reason {
	case "sequence_exhausted":
		message = "This terminal cannot start again. Open a new one."
	case "previous_process_uncertain":
		message = "CompozyOS cannot confirm that the previous process ended. End it, then run the command again."
	}
	return &Error{Code: ErrorCodeRunAgainUnavailable, Reason: reason, Message: message}
}

func (m *Service) recordAction(ctx context.Context, ref RunRef, actor Actor) (Record, error) {
	ref.WorkspaceID = terminalWorkspaceID(ref.WorkspaceID)
	if ref.ProfileID != actor.ProfileID || ref.ID == "" {
		return Record{}, recordMissing()
	}
	if m.stopping.Load() {
		return Record{}, ErrShuttingDown
	}
	if item, err := m.lookup(
		terminalKey{workspaceID: ref.WorkspaceID, profileID: ref.ProfileID, id: ref.ID},
	); err == nil {
		info := item.Info()
		if !info.CanReadRecord(actor) {
			return Record{}, recordMissing()
		}
		if err := info.CheckRun(ref.Run); err != nil {
			return Record{}, err
		}
		return Record{}, &Error{Code: ErrorCodeRunning, Message: "This terminal is still running."}
	}
	r, err := m.lookupRecord(ctx, ref, true)
	if err != nil {
		return Record{}, err
	}
	if !r.info().CanReadRecord(actor) {
		return Record{}, recordMissing()
	}
	if err := r.info().CheckRun(ref.Run); err != nil {
		return Record{}, err
	}
	if r.State != EndedState {
		return Record{}, &Error{Code: ErrorCodeRunning, Message: "This terminal is still running."}
	}
	return r, nil
}

func (m *Service) Dismiss(ctx context.Context, ref RunRef, actor Actor) error {
	record, err := m.recordAction(ctx, ref, actor)
	if err != nil {
		return err
	}
	if err := m.records.DeleteTerminalRecord(ctx, record.RunRef); err != nil {
		return err
	}
	m.notifyRecordDeletion(ctx, record.RunRef)
	return nil
}

func (m *Service) Relaunch(ctx context.Context, ref RunRef, actor Actor) (Info, error) {
	r, err := m.recordAction(ctx, ref, actor)
	if err != nil {
		return Info{}, err
	}
	if reason := r.info().Ended.NotRunnableReason; reason != "" {
		return Info{}, unavailableRun(reason)
	}
	encoded, err := m.records.GetTerminalLaunch(ctx, r.RunRef)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if _, currentErr := m.recordAction(ctx, ref, actor); currentErr != nil {
				return Info{}, currentErr
			}
			return Info{}, recordMissing()
		}
		return Info{}, err
	}
	var launch launchRequest
	if err := json.Unmarshal([]byte(encoded), &launch); err != nil || len(launch.Argv) == 0 {
		return Info{}, unavailableRun("scope_changed")
	}
	if actor.Kind == ActorKindRemoteAgent && len(launch.Credentials) > 0 {
		return Info{}, credential.ErrRemoteUnsupported
	}

	if !m.previousGone(ctx, r) {
		return Info{}, unavailableRun("previous_process_uncertain")
	}
	ws := r.WorkspaceID
	if ws == "" {
		ws = workspaceaccess.UserSelector
	}
	if launch.Shell {
		handle, err := m.Open(ctx, OpenRequest{previous: &r, Actor: actor, WS: ws, Worktree: r.WorktreeID, Cwd: r.Cwd,
			Shell: launch.Argv[0], Title: r.Title, Cols: r.Cols, Rows: r.Rows, SessionID: r.SessionID})
		if err != nil {
			return Info{}, err
		}
		return handle.Info(), nil
	}
	result, err := m.Exec(ctx, ExecRequest{
		Restartable: r.Restartable, Ready: r.readyForLaunch(),
		previous:    &r,
		Actor:       actor,
		WS:          ws,
		Worktree:    r.WorktreeID,
		Cwd:         r.Cwd,
		Command:     launch.Argv[0],
		Args:        launch.Argv[1:],
		Env:         launch.Env,
		Credentials: launch.Credentials,
		Visible:     launch.Visible,
	})
	if err != nil {
		return Info{}, err
	}
	return *result.relaunched, nil
}

type observationReader interface {
	LoadProcessObservations(context.Context) ([]sessionprocess.Observation, error)
}

func (m *Service) previousGone(ctx context.Context, r Record) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	var observed []sessionprocess.Observation
	if source, ok := m.records.(observationReader); ok {
		rows, err := source.LoadProcessObservations(ctx)
		if err != nil {
			return false
		}
		for _, row := range rows {
			if row.TerminalID == string(r.ID) && row.TerminalRun == r.Run {
				observed = append(observed, row)
			}
		}
	}
	for range 3 {
		if ctx.Err() != nil {
			return false
		}
		snapshot, err := m.scan(ctx)
		if err != nil || !snapshot.Supported || !snapshot.Complete {
			continue
		}
		return runAbsent(r, observed, snapshot.Processes)
	}
	return false
}

func runAbsent(r Record, observed []sessionprocess.Observation, processes []procutil.ScannedProcess) bool {
	marker := fmt.Sprintf("%s:%d", r.ID, r.Run)
	for _, p := range processes {
		if p.Zombie || p.KernelThread {
			continue
		}
		if p.TerminalRun == marker {
			return false
		}
		if p.PID == r.PID &&
			(p.KernelToken == "" || r.KernelToken == "" ||
				p.KernelToken == r.KernelToken && p.StartedAt.Equal(r.ProcessStartedAt)) {
			return false
		}
		for _, o := range observed {
			if p.PID == o.PID && p.StartedAt.Equal(o.StartedAt) &&
				(p.KernelToken == "" || p.KernelToken == o.KernelToken) {
				return false
			}
		}
	}
	return true
}

func (r Record) readyForLaunch() *ReadyCheck {
	if !r.Restartable {
		return nil
	}
	return r.Ready
}
