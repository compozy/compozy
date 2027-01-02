package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/terminal"
)

type ReportEntry struct {
	RestartID, Kind, ItemID, SessionID, ProfileID, WorkspaceID   string
	InterruptionID, InterruptedAt, State, Outcome, Reason, Label string
	SessionName, WorkspaceName                                   string
	Run                                                          int
	CanRunAgain                                                  bool
	Total                                                        int64
}

type RestartRead struct {
	History []store.DaemonRestart
	Entries []ReportEntry
	Page    []*ReportEntry
}

type RestartPageSelector func(*RestartRead) ([]*ReportEntry, error)

// History and detail use the same snapshot as their interruption identities.
func (g *SessionRepo) ReadRestartReport(
	ctx context.Context,
	id string,
	selectPage RestartPageSelector,
) (result RestartRead, err error) {
	if err := g.checkReady(ctx, "read restart report"); err != nil {
		return result, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer func() { joinCleanupError(&err, rollbackTx(tx, "restart report")) }()
	q := sqlcgen.New(tx)
	history, err := q.RestartHistoryRows(ctx)
	if err != nil {
		return result, err
	}
	for i := range history {
		r := &history[i]
		item := store.DaemonRestart{ID: r.ID, Kind: r.Kind, Cause: r.Cause}
		if r.FromVersion != "" && r.ToVersion != "" && r.FromVersion != r.ToVersion {
			item.FromVersion, item.ToVersion = r.FromVersion, r.ToVersion
		}
		for _, value := range []struct {
			raw  string
			dest *time.Time
		}{{r.StoppedAt, &item.StoppedAt}, {r.ReadyAt, &item.ReadyAt}, {r.SettledAt, &item.SettledAt}} {
			if value.raw != "" {
				if *value.dest, err = store.ParseTimestamp(value.raw); err != nil {
					return result, err
				}
			}
		}
		result.History = append(result.History, item)
	}
	if id == "" {
		groups, readErr := q.RestartHistoryGroups(ctx)
		if readErr != nil {
			return result, readErr
		}
		for _, v := range groups {
			result.Entries = append(
				result.Entries,
				ReportEntry{
					RestartID:   v.RestartID,
					Kind:        v.Kind,
					SessionID:   v.SessionID,
					ProfileID:   v.ProfileID,
					WorkspaceID: v.WorkspaceID,
					Outcome:     v.Outcome,
					Total:       v.Total,
				},
			)
		}
	} else {
		result.Entries, err = readRestartEntries(ctx, q, id, len(history) > 0 && history[0].ID == id)
		if err != nil {
			return result, err
		}
	}
	if selectPage != nil {
		result.Page, err = selectPage(&result)
		if err != nil {
			return result, err
		}
		if err := hydrateRestartPage(ctx, q, result.Page); err != nil {
			return result, err
		}
	}
	return result, tx.Commit()
}

func hydrateRestartPage(ctx context.Context, q *sqlcgen.Queries, page []*ReportEntry) error {
	if len(page) == 0 {
		return nil
	}
	if len(page) > 50 {
		return errors.New("store: restart report page exceeds 50 entries")
	}
	type lookup struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		Session   string `json:"session"`
		Profile   string `json:"profile"`
		Workspace string `json:"workspace"`
	}
	keys := make([]lookup, 0, len(page))
	for _, row := range page {
		keys = append(
			keys,
			lookup{
				ID:        row.ItemID,
				Kind:      row.Kind,
				Session:   row.SessionID,
				Profile:   row.ProfileID,
				Workspace: row.WorkspaceID,
			},
		)
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	details, err := q.RestartPageDetails(ctx, string(raw))
	if err != nil {
		return err
	}
	if len(details) != len(page) {
		return errors.New("store: incomplete restart report page")
	}
	for i := range details {
		v := &details[i]
		entry := page[i]
		entry.Label, entry.SessionName, entry.WorkspaceName = v.Label, v.SessionName, v.WorkspaceName
		entry.Run = int(v.TerminalRun)
		if entry.Run > 0 && v.TerminalState == string(terminal.EndedState) && v.SeqLimit >= 0 {
			reason := terminal.RunAgainReason(v.NotRunnableReason, uint64(v.SeqLimit), v.Relaunch)
			entry.CanRunAgain = reason == ""
			if reason == credential.ErrOwnerUnavailable.Code {
				entry.Reason = reason
			}
		}
	}
	return nil
}

func readRestartEntries(ctx context.Context, q *sqlcgen.Queries, id string, newest bool) ([]ReportEntry, error) {
	rows, err := q.RestartReportItems(ctx, id)
	if err != nil {
		return nil, err
	}
	entries := make([]ReportEntry, 0, len(rows))
	for i := range rows {
		v := &rows[i]
		entry := ReportEntry{
			RestartID:      v.RestartID,
			Kind:           v.Kind,
			ItemID:         v.ItemID,
			SessionID:      v.SessionID,
			ProfileID:      v.ProfileID,
			WorkspaceID:    v.WorkspaceID,
			Outcome:        v.Outcome,
			Reason:         v.Reason,
			InterruptionID: v.InterruptionID,
			InterruptedAt:  v.InterruptedAt,
			State:          v.InterruptionState,
			Total:          1,
		}
		if entry.State == store.InterruptionClaimed {
			entry.Outcome, entry.Reason = store.RestartItemPending, ""
		}
		if entry.State == store.InterruptionAsking || v.QuestionID != "" {
			entry.Kind = store.RestartItemQuestion
		}
		entries = append(entries, entry)
	}
	if !newest {
		return entries, nil
	}
	older, err := q.EarlierRestartInterruptions(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range older {
		v := &older[i]
		kind := store.RestartItemTurn
		if v.State == store.InterruptionAsking || v.QuestionID != "" {
			kind = store.RestartItemQuestion
		}
		entries = append(
			entries,
			ReportEntry{
				RestartID:      v.RestartID,
				Kind:           kind,
				ItemID:         v.TurnID,
				SessionID:      v.SessionID,
				ProfileID:      v.ProfileID,
				WorkspaceID:    v.WorkspaceID,
				Outcome:        store.InterruptionNeedsYou,
				Reason:         v.Reason,
				InterruptionID: v.ID,
				InterruptedAt:  v.InterruptedAt,
				State:          v.State,
				Total:          1,
			},
		)
	}
	return entries, nil
}

// Capture the previous instance before terminal retention removes any rows.
func (g *SessionRepo) CaptureRestartResources(
	ctx context.Context,
	id string,
	previous, at time.Time,
	paused bool,
) error {
	stamp := store.FormatTimestamp(at)
	return g.executeWriteQuery(
		ctx,
		"globaldb.CaptureRestartResources",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			if previous.IsZero() {
				previous = at
			}
			if err := q.CaptureRestartTerminals(
				ctx,
				sqlcgen.CaptureRestartTerminalsParams{
					RestartID:     id,
					Stamp:         stamp,
					PreviousStart: store.FormatTimestamp(previous),
				},
			); err != nil {
				return err
			}
			if err := q.RecordTerminalCount(ctx, id); err != nil {
				return err
			}
			return q.CaptureRestartMonitors(
				ctx,
				sqlcgen.CaptureRestartMonitorsParams{RestartID: id, Paused: paused, Stamp: stamp},
			)
		},
	)
}

func (g *SessionRepo) CaptureRestartSessionItems(
	ctx context.Context,
	id string,
	at time.Time,
	processes map[string][]int,
) error {
	stamp := store.FormatTimestamp(at)
	return g.executeWriteQuery(
		ctx,
		"globaldb.CaptureRestartSessionItems",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			for sessionID, pids := range processes {
				for _, pid := range pids {
					if err := q.CaptureRestartProcess(
						ctx,
						sqlcgen.CaptureRestartProcessParams{
							RestartID: id,
							Stamp:     stamp,
							SessionID: sessionID,
							Pid:       strconv.Itoa(pid),
						},
					); err != nil {
						return err
					}
				}
			}
			return nil
		},
	)
}
