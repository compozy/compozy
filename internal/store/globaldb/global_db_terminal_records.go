package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/terminal"
)

const terminalOutputDisabled = "none"

var _ terminal.RecordStore = (*SessionRepo)(nil)

func terminalWriteResult(n int64, err error) error {
	if err != nil {
		return fmt.Errorf("store: write terminal run: %w", err)
	}
	if n != 1 {
		return &terminal.Error{
			Code:    terminal.ErrorCodeRunChanged,
			Message: "This terminal started again. Read it, then try again.",
		}
	}
	return nil
}

func (g *SessionRepo) ReserveTerminalRun(ctx context.Context, r terminal.Record) error {
	base, limit := r.SeqBase, r.SeqLimit
	if base >= terminal.SequenceLimit || limit > terminal.SequenceLimit || limit != base+terminal.SequenceBlock {
		return errors.New("store: invalid terminal sequence block")
	}
	seqBase, seqLimit := int64(base), int64(limit)
	var ready string
	if r.Ready != nil {
		data, err := json.Marshal(r.Ready)
		if err != nil {
			return err
		}
		ready = string(data)
	}
	var window terminal.RelaunchWindow
	if r.Window != nil {
		window = *r.Window
	}
	state := terminal.RelaunchNone
	if r.Relaunch != nil {
		state = r.Relaunch.State
	}
	return g.executeWriteQuery(ctx, "globaldb.ReserveTerminalRun", func(ctx context.Context, q *sqlcgen.Queries) error {
		return terminalWriteResult(q.ReserveTerminalRun(ctx, sqlcgen.ReserveTerminalRunParams{
			Restartable:       boolInt64(r.Restartable),
			ReadyJson:         ready,
			ApprovedDigest:    r.ApprovedDigest,
			Relaunch:          state,
			RelaunchAttempts:  int64(window.Attempts),
			RelaunchFirstAt:   restartTimestamp(window.FirstAttempt),
			LostAt:            restartTimestamp(window.LostAt),
			TerminalID:        string(r.ID),
			Run:               int64(r.Run),
			WorkspaceID:       r.WorkspaceID,
			ProfileID:         r.ProfileID,
			SessionID:         r.SessionID,
			HomeSessionID:     r.HomeSessionID,
			WorktreeID:        r.WorktreeID,
			Mode:              string(r.Mode),
			Title:             r.Title,
			Shell:             r.Shell,
			Cols:              int64(r.Cols),
			Rows:              int64(r.Rows),
			Cwd:               r.Cwd,
			Command:           r.Command,
			LaunchJson:        r.LaunchJSON,
			NotRunnableReason: r.NotRunnableReason,
			OwnerKind:         r.OwnerKind,
			OwnerRef:          r.OwnerRef,
			InstanceID:        r.InstanceID,
			StartedAt:         restartTimestamp(r.StartedAt),
			SeqBase:           seqBase,
			SeqLimit:          seqLimit,
			LastSeq:           seqBase,
		}))
	})
}

func (g *SessionRepo) AdvanceTerminalRun(
	ctx context.Context,
	ref terminal.RunRef,
	from, to terminal.RunState,
	change terminal.RunChange,
) (bool, error) {
	n, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.AdvanceTerminalRun",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			id, run := string(ref.ID), int64(ref.Run)
			switch {
			case from == terminal.Launching && to == terminal.Live:
				return q.ActivateTerminalRun(
					ctx,
					sqlcgen.ActivateTerminalRunParams{
						TerminalID:       id,
						Run:              run,
						Pid:              int64(change.PID),
						KernelToken:      change.KernelToken,
						ProcessStartedAt: restartTimestamp(change.ProcessStartedAt),
					},
				)
			case from == terminal.Live && to == terminal.Live &&
				change.SeqLimit <= terminal.SequenceLimit && change.SeqLimit > terminal.SequenceBlock:
				return q.GrowTerminalSequence(
					ctx,
					sqlcgen.GrowTerminalSequenceParams{
						TerminalID: id,
						Run:        run,
						OldLimit:   int64(change.SeqLimit - terminal.SequenceBlock),
						NewLimit:   int64(change.SeqLimit),
					},
				)
			case (from == terminal.Launching || from == terminal.Live) && to == terminal.EndedState &&
				change.Reason == terminal.DidNotStart:
				return q.FailTerminalStart(
					ctx,
					sqlcgen.FailTerminalStartParams{
						TerminalID: id, Run: run, EndedAt: restartTimestamp(change.At),
						ProcessStarted: boolInt64(change.ProcessStarted),
					},
				)
			case (from == terminal.Live || from == terminal.Launching || from == terminal.EndedState) && to == "":
				return q.DeleteTerminalRecord(
					ctx,
					sqlcgen.DeleteTerminalRecordParams{
						TerminalID:    id,
						Run:           run,
						WorkspaceID:   ref.WorkspaceID,
						ProfileID:     ref.ProfileID,
						ExpectedState: string(from),
					},
				)
			default:
				return 0, errors.New("store: invalid terminal transition")
			}
		},
	)
	return n == 1, err
}

func (g *SessionRepo) DeleteTerminalRecord(ctx context.Context, ref terminal.RunRef) error {
	ok, err := g.AdvanceTerminalRun(ctx, ref, terminal.EndedState, "", terminal.RunChange{})
	if err == nil && !ok {
		return terminalWriteResult(0, nil)
	}
	return err
}

func (g *SessionRepo) EndTerminalRuns(
	ctx context.Context,
	instance string,
	reason terminal.EndReason,
	at time.Time,
) ([]terminal.RunRef, error) {
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.EndTerminalRuns",
		func(ctx context.Context, q *sqlcgen.Queries) ([]terminal.RunRef, error) {
			if err := q.StageTerminalRestartNotes(ctx, sqlcgen.StageTerminalRestartNotesParams{
				Stamp: store.FormatTimestamp(at), InstanceID: instance,
			}); err != nil {
				return nil, fmt.Errorf("store: capture terminal restart notes: %w", err)
			}
			rows, err := q.EndTerminalRuns(
				ctx,
				sqlcgen.EndTerminalRunsParams{
					InstanceID: instance,
					EndReason:  string(reason),
					EndedAt:    store.FormatTimestamp(at),
				},
			)
			if err != nil {
				return nil, err
			}
			refs := make([]terminal.RunRef, 0, len(rows))
			for _, r := range rows {
				refs = append(
					refs,
					terminal.RunRef{
						ID:          terminal.ID(r.TerminalID),
						WorkspaceID: r.WorkspaceID,
						ProfileID:   r.ProfileID,
						Run:         int(r.Run),
					},
				)
			}
			return refs, nil
		},
	)
}

func (g *SessionRepo) PruneTerminalRecords(ctx context.Context, cutoff time.Time) ([]terminal.RunRef, error) {
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.PruneTerminalRecords",
		func(ctx context.Context, q *sqlcgen.Queries) ([]terminal.RunRef, error) {
			rows, err := q.PruneTerminalRecords(ctx, store.FormatTimestamp(cutoff))
			if err != nil {
				return nil, err
			}
			refs := make([]terminal.RunRef, 0, len(rows))
			for _, r := range rows {
				refs = append(
					refs,
					terminal.RunRef{
						ID:          terminal.ID(r.TerminalID),
						WorkspaceID: r.WorkspaceID,
						ProfileID:   r.ProfileID,
						Run:         int(r.Run),
					},
				)
			}
			return refs, nil
		},
	)
}

func (g *SessionRepo) SaveTerminalOutputTail(ctx context.Context, ref terminal.RunRef, t terminal.OutputTail) error {
	state := "saved"
	if t.Off {
		state = terminalOutputDisabled
		t.Bytes = nil
	}
	seq := t.Seq
	if seq > terminal.SequenceLimit {
		return errors.New("store: invalid terminal cursor")
	}
	lastSeq := int64(seq)
	return g.executeWriteQuery(
		ctx,
		"globaldb.SaveTerminalOutputTail",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return terminalWriteResult(q.SaveTerminalOutputTail(ctx, sqlcgen.SaveTerminalOutputTailParams{
				OutputTail: t.Bytes, OutputClipped: boolInt64(t.Clipped), OutputState: state, LastSeq: lastSeq,
				Directory: t.Cwd, TerminalID: string(ref.ID), Run: int64(ref.Run),
			}))
		},
	)
}

func (g *SessionRepo) GetTerminalLaunch(ctx context.Context, ref terminal.RunRef) (string, error) {
	v, err := g.readQueries.GetTerminalLaunch(
		ctx,
		sqlcgen.GetTerminalLaunchParams{
			TerminalID:  string(ref.ID),
			Run:         int64(ref.Run),
			WorkspaceID: ref.WorkspaceID,
			ProfileID:   ref.ProfileID,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", terminal.ErrNotFound
	}
	return v, err
}

func (g *SessionRepo) ReadTerminalOutput(ctx context.Context, ref terminal.RunRef) (terminal.OutputTail, error) {
	r, err := g.readQueries.ReadTerminalOutput(
		ctx,
		sqlcgen.ReadTerminalOutputParams{
			TerminalID:  string(ref.ID),
			OutputRun:   int64(ref.Run),
			WorkspaceID: ref.WorkspaceID,
			ProfileID:   ref.ProfileID,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return terminal.OutputTail{}, terminal.ErrNotFound
	}
	if err != nil {
		return terminal.OutputTail{}, err
	}
	return terminal.OutputTail{
		Bytes:   r.OutputTail,
		Clipped: r.OutputClipped != 0,
		Seq:     uint64(max(0, r.LastSeq)),
		Off:     r.OutputState == terminalOutputDisabled,
	}, nil
}

func (g *SessionRepo) ListEndedTerminalRecords(
	ctx context.Context,
	scope terminal.RecordScope,
) ([]terminal.Record, error) {
	rows, err := g.readQueries.ListEndedTerminalRecords(ctx, sqlcgen.ListEndedTerminalRecordsParams{
		TerminalID: string(scope.ID), WorkspaceID: scope.WorkspaceID, ProfileID: scope.ProfileID,
		AllWorkspaces: scope.AllWorkspaces, AllProfiles: scope.AllProfiles, IncludeActive: scope.IncludeActive,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list ended terminals: %w", err)
	}
	records := make([]terminal.Record, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		started, err := store.ParseTimestamp(r.StartedAt)
		if err != nil {
			return nil, err
		}
		ended, err := terminalOptionalTime(r.EndedAt)
		if err != nil {
			return nil, err
		}
		process, err := terminalOptionalTime(r.ProcessStartedAt)
		if err != nil {
			return nil, err
		}
		if r.Cols < 0 || r.Cols > 65535 || r.Rows < 0 || r.Rows > 65535 || r.SeqBase < 0 || r.SeqLimit < 0 ||
			r.LastSeq < 0 {
			return nil, errors.New("store: invalid terminal record")
		}
		ready, relaunch, err := terminalReadiness(r)
		if err != nil {
			return nil, err
		}
		first, err := terminalOptionalTime(r.RelaunchFirstAt)
		if err != nil {
			return nil, err
		}
		lost, err := terminalOptionalTime(r.LostAt)
		if err != nil {
			return nil, err
		}
		records = append(records, terminal.Record{
			ID:                terminal.ID(r.TerminalID),
			WorkspaceID:       r.WorkspaceID,
			ProfileID:         r.ProfileID,
			Run:               int(r.Run),
			SessionID:         r.SessionID,
			HomeSessionID:     r.HomeSessionID,
			WorktreeID:        r.WorktreeID,
			Mode:              terminal.Mode(r.Mode),
			Title:             r.Title,
			Shell:             r.Shell,
			Cwd:               r.Cwd,
			Command:           r.Command,
			Cols:              uint16(r.Cols),
			Rows:              uint16(r.Rows),
			NotRunnableReason: r.NotRunnableReason,
			OwnerKind:         r.OwnerKind,
			OwnerRef:          r.OwnerRef,
			InstanceID:        r.InstanceID,
			State:             terminal.RunState(r.State),
			EndReason:         terminal.EndReason(r.EndReason),
			PID:               int(r.Pid),
			StartedAt:         started,
			EndedAt:           ended,
			ProcessStartedAt:  process,
			KernelToken:       r.KernelToken,
			SeqBase:           uint64(r.SeqBase),
			SeqLimit:          uint64(r.SeqLimit),
			LastSeq:           uint64(r.LastSeq),
			OutputState:       r.OutputState,
			OutputRun:         int(r.OutputRun),
			OutputClipped:     r.OutputClipped != 0,
			Ready:             ready, ApprovedDigest: r.ApprovedDigest, Relaunch: relaunch,
			Window:      &terminal.RelaunchWindow{Attempts: int(r.RelaunchAttempts), FirstAttempt: first, LostAt: lost},
			Restartable: r.Restartable != 0, RestartableSet: r.RestartableSet != 0 || r.Restartable != 0,
		})
	}
	return records, nil
}

func (g *SessionRepo) MarkTerminalRestartable(ctx context.Context, ref terminal.RunRef, on bool) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.MarkTerminalRestartable",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return terminalWriteResult(q.MarkTerminalRestartable(ctx, sqlcgen.MarkTerminalRestartableParams{
				TerminalID: string(
					ref.ID,
				),
				Run:         int64(ref.Run),
				WorkspaceID: ref.WorkspaceID,
				ProfileID:   ref.ProfileID,
				Mark:        boolInt64(on),
			}))
		},
	)
}

func (g *SessionRepo) UpdateTerminalRelaunch(
	ctx context.Context,
	ref terminal.RunRef,
	info terminal.RelaunchInfo,
) error {
	reason := info.Reason
	if info.Process != "" {
		reason += ":" + info.Process
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.UpdateTerminalRelaunch",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return terminalWriteResult(q.UpdateTerminalRelaunch(ctx, sqlcgen.UpdateTerminalRelaunchParams{
				TerminalID: string(ref.ID), Run: int64(ref.Run), WorkspaceID: ref.WorkspaceID, ProfileID: ref.ProfileID,
				Relaunch: info.State, RelaunchReason: reason,
			}))
		},
	)
}

func terminalOptionalTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return store.ParseTimestamp(value)
}
func terminalReadiness(r *sqlcgen.ListEndedTerminalRecordsRow) (*terminal.ReadyCheck, *terminal.RelaunchInfo, error) {
	var ready *terminal.ReadyCheck
	if r.ReadyJson != "" {
		if err := json.Unmarshal([]byte(r.ReadyJson), &ready); err != nil {
			return nil, nil, errors.New("store: invalid terminal readiness check")
		}
	}
	var relaunch *terminal.RelaunchInfo
	if r.Relaunch != terminal.RelaunchNone {
		reason, process, _ := strings.Cut(r.RelaunchReason, ":")
		relaunch = &terminal.RelaunchInfo{State: r.Relaunch, Reason: reason, Process: process}
		if ready != nil {
			relaunch.Port = ready.Port
		}
	}
	return ready, relaunch, nil
}

func (g *SessionRepo) SettleInactiveTerminalRestarts(ctx context.Context, id string) error {
	err := g.executeWriteQuery(
		ctx,
		"globaldb.SettleInactiveTerminalRestarts",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.SettleInactiveTerminalRestarts(ctx, sqlcgen.SettleInactiveTerminalRestartsParams{
				RestartID: id, Stamp: store.FormatTimestamp(g.now()),
			})
		},
	)
	if err != nil {
		return err
	}
	return g.SettleRestart(ctx, id, g.now())
}
