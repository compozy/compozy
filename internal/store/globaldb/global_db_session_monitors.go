package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ monitor.Store = (*SessionMonitorRepo)(nil)

// Both nonzero states keep the row exempt from pruning across restarts.
const (
	monitorReleased int64 = iota
	monitorAwaitingTurn
	monitorAwaitingNotice
)

func monitorRetention(record monitor.Record) int64 {
	if !record.AwaitingTurn {
		return monitorReleased
	}
	if record.TurnEnded {
		return monitorAwaitingNotice
	}
	return monitorAwaitingTurn
}

func (g *SessionMonitorRepo) SaveMonitor(ctx context.Context, record monitor.Record) error {
	if err := g.checkReady(ctx, "save session monitor"); err != nil {
		return err
	}
	mon := record.Monitor
	exitCode := sql.NullInt64{}
	if mon.ExitCode != nil {
		exitCode = sql.NullInt64{Int64: int64(*mon.ExitCode), Valid: true}
	}
	firedAt := ""
	if !mon.FiredAt.IsZero() {
		firedAt = mon.FiredAt.UTC().Format(time.RFC3339Nano)
	}
	targetSessionIDs, states, targets, err := encodeMonitorTargets(mon)
	if err != nil {
		return err
	}
	targetScopes, err := encodeTargetScopes(mon)
	if err != nil {
		return fmt.Errorf("store: encode session monitor %s target scopes: %w", mon.ID, err)
	}
	params := sqlcgen.UpsertSessionMonitorParams{
		ID:          mon.ID,
		SessionID:   mon.SessionID,
		WorkspaceID: record.WorkspaceID,
		ProfileID:   record.ProfileID,
		Kind: string(
			mon.Kind,
		),
		Description: mon.Description,
		ComputerID:  mon.ComputerID,
		TerminalID:  mon.TerminalID, TerminalRun: int64(max(1, mon.Run)),
		Until:              mon.Until,
		BrowserTabID:       mon.BrowserTabID,
		StatusMin:          int64(mon.StatusMin),
		Pattern:            mon.Pattern,
		TimeoutMs:          record.Timeout.Milliseconds(),
		Status:             string(mon.Status),
		CreatedAt:          mon.CreatedAt.UTC().Format(time.RFC3339Nano),
		DeadlineAt:         mon.DeadlineAt.UTC().Format(time.RFC3339Nano),
		FiredAt:            firedAt,
		Reason:             mon.Reason,
		ExitCode:           exitCode,
		OwnerBinding:       record.OwnerBinding,
		AwaitingTurn:       monitorRetention(record),
		OwnerCheckFailedAt: monitorTimestamp(record.OwnerCheckFailedAt),
		Version:            record.Version,
		Branch:             mon.Branch,
		FireCount:          int64(mon.FireCount),
		LastFiredAt:        monitorTimestamp(mon.LastFiredAt),
		TargetSessionIds:   targetSessionIDs,
		States:             states,
		Targets:            targets,
		TargetScopes:       string(targetScopes),
	}
	if record.Terminal != nil {
		params.TerminalCommand, params.TerminalCwd = record.Terminal.Command, record.Terminal.CWD
	}
	if record.PullRequest != nil {
		params.RepoKey, params.PrCursor = record.PullRequest.RepoKey, record.PullRequest.Cursor
	}
	return store.ExecuteWriteOperation(
		ctx,
		g.db,
		"save session monitor",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if mon.Status == monitor.StatusActive || mon.Status == monitor.StatusDelivering {
				if err := guardSessionReplacement(ctx, q, mon.SessionID, false); err != nil {
					return err
				}
			}
			changed, err := q.UpsertSessionMonitor(ctx, params)
			if err != nil || changed == 0 {
				return err
			}
			return g.reportLostInstanceMonitor(ctx, q, record)
		},
	)
}

func (g *SessionMonitorRepo) reportLostInstanceMonitor(
	ctx context.Context,
	q *sqlcgen.Queries,
	record monitor.Record,
) error {
	mon := record.Monitor
	switch mon.Status {
	case monitor.StatusInterrupted, monitor.StatusUndelivered, monitor.StatusCanceled:
	default:
		return nil
	}
	// An owner's explicit cancel drops a wake it no longer wants; nothing was lost.
	if mon.Reason == "shutdown" || mon.Reason == monitor.ReasonCancelRequested {
		return nil
	}
	detail := mon.Description
	if detail == "" {
		detail = string(mon.Kind) + " monitor"
	}
	payload, err := json.Marshal(struct {
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}{Reason: "wake_lost", Detail: detail})
	if err != nil {
		return fmt.Errorf("encode lost monitor report: %w", err)
	}
	id, err := store.NewID("arpt")
	if err != nil {
		return err
	}
	return q.InsertLostInstanceMonitorReport(ctx, sqlcgen.InsertLostInstanceMonitorReportParams{
		ID: id, SourceKey: (monitor.Notification{Monitor: mon}).WakeMessageID(), Payload: string(payload),
		CreatedAt: store.FormatTimestamp(g.now()), SessionID: sql.NullString{String: mon.SessionID, Valid: true},
		ProfileID: record.ProfileID, WorkspaceID: record.WorkspaceID,
	})
}

func (g *SessionMonitorRepo) LoadMonitors(ctx context.Context) ([]monitor.Record, error) {
	if err := g.checkReady(ctx, "load session monitors"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: load session monitors: %w", err)
	}
	records := make([]monitor.Record, 0, len(rows))
	for i := range rows {
		record, err := sessionMonitorRecord(&rows[i])
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

func (g *SessionMonitorRepo) PruneFinishedMonitors(ctx context.Context, cutoff time.Time) error {
	if err := g.checkReady(ctx, "prune session monitors"); err != nil {
		return err
	}
	if err := g.executeWriteQuery(
		ctx,
		"globaldb.PruneFinishedSessionMonitors",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.PruneFinishedSessionMonitors(ctx, cutoff.UTC().Format(time.RFC3339Nano))
		},
	); err != nil {
		return fmt.Errorf("store: prune session monitors: %w", err)
	}
	return nil
}

func sessionMonitorRecord(row *sqlcgen.SessionMonitor) (monitor.Record, error) {
	created, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return monitor.Record{}, fmt.Errorf("store: parse session monitor %s created_at: %w", row.ID, err)
	}
	deadline, err := time.Parse(time.RFC3339Nano, row.DeadlineAt)
	if err != nil {
		return monitor.Record{}, fmt.Errorf("store: parse session monitor %s deadline_at: %w", row.ID, err)
	}
	var fired time.Time
	if row.FiredAt != "" {
		if fired, err = time.Parse(time.RFC3339Nano, row.FiredAt); err != nil {
			return monitor.Record{}, fmt.Errorf("store: parse session monitor %s fired_at: %w", row.ID, err)
		}
	}
	var checkFailed *time.Time
	if row.OwnerCheckFailedAt != "" {
		failedAt, err := time.Parse(time.RFC3339Nano, row.OwnerCheckFailedAt)
		if err != nil {
			return monitor.Record{}, fmt.Errorf(
				"store: parse session monitor %s owner_check_failed_at: %w", row.ID, err)
		}
		checkFailed = &failedAt
	}
	var lastFired *time.Time
	if row.LastFiredAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, row.LastFiredAt)
		if err != nil {
			return monitor.Record{}, fmt.Errorf("store: parse session monitor %s last_fired_at: %w", row.ID, err)
		}
		if !parsed.IsZero() {
			lastFired = &parsed
		}
	}
	var exitCode *int
	if row.ExitCode.Valid {
		exitCode = new(int(row.ExitCode.Int64))
	}
	mon := monitor.Monitor{
		ID:           row.ID,
		SessionID:    row.SessionID,
		Kind:         monitor.Kind(row.Kind),
		Description:  row.Description,
		BrowserTabID: row.BrowserTabID,
		StatusMin:    int(row.StatusMin),
		ComputerID:   row.ComputerID,
		TerminalID:   row.TerminalID,
		Until:        row.Until,
		Pattern:      row.Pattern,
		Status:       monitor.Status(row.Status),
		CreatedAt:    created,
		DeadlineAt:   deadline,
		FiredAt:      fired,
		Reason:       row.Reason,
		ExitCode:     exitCode,
		Branch:       row.Branch,
		FireCount:    int(row.FireCount),
		LastFiredAt:  lastFired,
	}
	if mon.Kind == monitor.KindTerminal {
		if row.TerminalRun < 1 || row.TerminalRun > 65535 {
			return monitor.Record{}, fmt.Errorf("store: invalid terminal run for monitor %s", row.ID)
		}
		mon.Run = uint16(row.TerminalRun)
	}
	if err := decodeMonitorTargets(row, &mon); err != nil {
		return monitor.Record{}, err
	}
	record := monitor.Record{
		AwaitingTurn: row.AwaitingTurn != monitorReleased,
		TurnEnded:    row.AwaitingTurn == monitorAwaitingNotice,
		Monitor:      mon, WorkspaceID: row.WorkspaceID, ProfileID: row.ProfileID,
		Timeout:      time.Duration(row.TimeoutMs) * time.Millisecond,
		OwnerBinding: row.OwnerBinding, OwnerCheckFailedAt: checkFailed, Version: row.Version,
	}
	if row.TerminalCommand != "" || row.TerminalCwd != "" {
		record.Terminal = &monitor.TerminalContext{Command: row.TerminalCommand, CWD: row.TerminalCwd}
	}
	if mon.Kind == monitor.KindPullRequest {
		record.PullRequest = &monitor.PullRequestRecord{RepoKey: row.RepoKey, Cursor: row.PrCursor}
	}
	return record, nil
}

// Older readers decode only an array and would time out an active next-idle
// registration. Require a compatible reader until the condition is settled.
type nextIdleScopes struct {
	Scopes []monitor.TargetScope `json:"next_idle"`
}

func encodeTargetScopes(mon monitor.Monitor) ([]byte, error) {
	if mon.Status == monitor.StatusActive && slices.Contains(mon.States, monitor.TargetStateNextIdle) {
		return json.Marshal(nextIdleScopes{Scopes: mon.TargetScopes})
	}
	return json.Marshal(mon.TargetScopes)
}

func decodeTargetScopes(data []byte, mon *monitor.Monitor) error {
	if len(data) != 0 && data[0] == '{' {
		var saved nextIdleScopes
		if err := json.Unmarshal(data, &saved); err != nil {
			return err
		}
		if len(saved.Scopes) == 0 || !slices.Contains(mon.States, monitor.TargetStateNextIdle) {
			return errors.New("invalid next-idle target scopes")
		}
		mon.TargetScopes = saved.Scopes
		return nil
	}
	return json.Unmarshal(data, &mon.TargetScopes)
}

// encodeMonitorTargets renders the session monitor columns; other kinds store empty arrays.
func encodeMonitorTargets(mon monitor.Monitor) (targetSessionIDs, states, targets string, err error) {
	values := []any{mon.TargetSessionIDs, mon.States, mon.Targets}
	encoded := make([]string, len(values))
	for index, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			return "", "", "", fmt.Errorf("store: encode session monitor %s targets: %w", mon.ID, err)
		}
		encoded[index] = string(data)
	}
	return encoded[0], encoded[1], encoded[2], nil
}

func decodeMonitorTargets(row *sqlcgen.SessionMonitor, mon *monitor.Monitor) error {
	if mon.Kind == monitor.KindTerminal && mon.ComputerID != "" {
		if err := decodeTargetScopes([]byte(row.TargetScopes), mon); err != nil {
			return fmt.Errorf("store: parse terminal monitor %s target_scopes: %w", row.ID, err)
		}
		if len(mon.TargetScopes) == 0 {
			mon.TargetScopes = nil
		}
		return nil
	}
	if row.Kind != string(monitor.KindSession) {
		return nil
	}
	if err := json.Unmarshal([]byte(row.TargetSessionIds), &mon.TargetSessionIDs); err != nil {
		return fmt.Errorf("store: parse session monitor %s target_session_ids: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.States), &mon.States); err != nil {
		return fmt.Errorf("store: parse session monitor %s states: %w", row.ID, err)
	}
	if err := json.Unmarshal([]byte(row.Targets), &mon.Targets); err != nil {
		return fmt.Errorf("store: parse session monitor %s targets: %w", row.ID, err)
	}
	if err := decodeTargetScopes([]byte(row.TargetScopes), mon); err != nil {
		return fmt.Errorf("store: parse session monitor %s target_scopes: %w", row.ID, err)
	}
	if len(mon.TargetScopes) == 0 {
		mon.TargetScopes = nil
	}
	if len(mon.Targets) == 0 {
		mon.Targets = nil
	}
	return nil
}

func monitorTimestamp(at *time.Time) string {
	if at == nil || at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}
