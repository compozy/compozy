package daemon

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
)

const restartContinueStale contract.RestartContinueStatus = "stale"

var _ core.RestartReports = (*Daemon)(nil)

func (d *Daemon) readReport(
	ctx context.Context,
	id string,
	selectPage globaldb.RestartPageSelector,
) (globaldb.RestartRead, SessionManager, error) {
	d.mu.Lock()
	db, ok := d.registry.(*globaldb.GlobalDB)
	sessions := d.sessions
	d.mu.Unlock()
	if !ok {
		return globaldb.RestartRead{}, nil, errors.New("daemon: restart history unavailable")
	}
	data, err := db.ReadRestartReport(ctx, id, selectPage)
	return data, sessions, err
}

func restartIndex(history []store.DaemonRestart, id string) int {
	for i := range history {
		if history[i].ID == id {
			return i
		}
	}
	return -1
}

func reportTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func restartSummary(r *store.DaemonRestart) contract.RestartSummary {
	return contract.RestartSummary{
		ID:          r.ID,
		Kind:        contract.RestartKind(r.Kind),
		Cause:       r.Cause,
		FromVersion: r.FromVersion,
		ToVersion:   r.ToVersion,
		StoppedAt:   reportTime(r.StoppedAt),
		ReadyAt:     reportTime(r.ReadyAt),
		SettledAt:   reportTime(r.SettledAt),
	}
}

func reportVisible(scope tools.Scope, v *globaldb.ReportEntry) bool {
	row := impactRecord{profile: v.ProfileID}
	row.WorkspaceID, row.SessionID, row.Kind = v.WorkspaceID, v.SessionID, v.Kind
	if v.Kind == string(session.RestartProcess) && (!scope.Operator || scope.AgentShell || scope.RemoteCaller != nil) &&
		(scope.SessionID == "" || scope.SessionID != v.SessionID) {
		return false
	}
	return row.visible(scope)
}

func (d *Daemon) RestartHistory(ctx context.Context, scope tools.Scope, limit int) (contract.RestartHistory, error) {
	out := contract.RestartHistory{Restarts: []contract.RestartSummary{}}
	if limit < 1 || limit > 50 {
		return out, core.ErrRestartPage
	}
	data, _, err := d.readReport(ctx, "", nil)
	if err != nil {
		return out, err
	}
	counts := make(map[string]store.RestartCounts)
	hidden := make(map[string]int)
	for i := range data.Entries {
		v := &data.Entries[i]
		if !reportVisible(scope, v) {
			hidden[v.RestartID] += int(v.Total)
			continue
		}
		if v.Kind != string(session.RestartProcess) {
			c := counts[v.RestartID]
			c.AddOutcome(v.Outcome, v.Total)
			counts[v.RestartID] = c
		}
	}
	for i := range data.History[:min(limit, len(data.History))] {
		r := restartSummary(&data.History[i])
		r.Counts = contract.RestartCounts(counts[r.ID])
		r.Hidden.Items = hidden[r.ID]
		out.Restarts = append(out.Restarts, r)
	}
	return out, nil
}

func (d *Daemon) RestartReport(
	ctx context.Context,
	scope tools.Scope,
	id string,
	limit int,
	cursor string,
) (contract.RestartReport, error) {
	var out contract.RestartReport
	if id == "" || limit < 1 || limit > 50 {
		return out, core.ErrRestartPage
	}
	data, sessions, err := d.readReport(ctx, id, func(data *globaldb.RestartRead) ([]*globaldb.ReportEntry, error) {
		return selectRestartPage(data, scope, id, limit, cursor, &out)
	})
	if err != nil {
		return out, err
	}
	newest := data.History[0].ID == id
	out.Items = make([]contract.RestartReportItem, 0, len(data.Page))
	for _, v := range data.Page {
		item := contract.RestartReportItem{
			RestartID:      v.RestartID,
			Kind:           contract.RestartItemKind(v.Kind),
			ID:             v.ItemID,
			SessionID:      v.SessionID,
			WorkspaceID:    v.WorkspaceID,
			ProfileID:      v.ProfileID,
			Label:          redact.String(v.Label),
			SessionName:    redact.String(v.SessionName),
			WorkspaceName:  redact.String(v.WorkspaceName),
			InterruptedAt:  v.InterruptedAt,
			InterruptionID: v.InterruptionID,
			Outcome:        contract.RestartOutcome(v.Outcome),
			Reason:         v.Reason,
		}
		if v.Run > 0 {
			item.Run, item.CanRunAgain = v.Run, new(v.CanRunAgain)
		}
		if newest && v.State == store.InterruptionNeedsYou && sessions != nil {
			info, readErr := sessions.Status(ctx, v.SessionID)
			if readErr == nil && info != nil && info.WorkspaceID == v.WorkspaceID && info.ProfileID == v.ProfileID &&
				info.Restart != nil &&
				info.Restart.InterruptionID == v.InterruptionID {
				item.CanContinue = info.Restart.CanContinue
				item.Reason = info.Restart.Reason
			}
		}
		out.Items = append(out.Items, item)
	}
	d.labelRestartProcesses(&out)
	return out, ctx.Err()
}

func selectRestartPage(
	data *globaldb.RestartRead,
	scope tools.Scope,
	id string,
	limit int,
	cursor string,
	out *contract.RestartReport,
) ([]*globaldb.ReportEntry, error) {
	index := restartIndex(data.History, id)
	if index < 0 {
		return nil, core.ErrRestartNotFound
	}
	out.RestartSummary = restartSummary(&data.History[index])
	var counts store.RestartCounts
	visible := make([]*globaldb.ReportEntry, 0, len(data.Entries))
	for i := range data.Entries {
		v := &data.Entries[i]
		if !reportVisible(scope, v) {
			out.Hidden.Items++
			continue
		}
		if v.RestartID != id {
			out.Earlier.NeedsYou++
		} else if v.Kind != string(session.RestartProcess) {
			counts.AddOutcome(v.Outcome, 1)
		}
		visible = append(visible, v)
	}
	out.Counts = contract.RestartCounts(counts)
	slices.SortFunc(visible, compareReportEntries)
	fence := reportPageFence(id, scope, visible)
	start, err := reportOffset(cursor, fence, len(visible))
	if err != nil {
		return nil, err
	}
	end := min(start+limit, len(visible))
	if end < len(visible) {
		out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(fence + "/" + strconv.Itoa(end)))
	}
	return visible[start:end], nil
}

func compareReportEntries(a, b *globaldb.ReportEntry) int {
	if (a.Outcome == store.InterruptionNeedsYou) != (b.Outcome == store.InterruptionNeedsYou) {
		if a.Outcome == store.InterruptionNeedsYou {
			return -1
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(b.InterruptedAt, a.InterruptedAt),
		cmp.Compare(a.RestartID, b.RestartID),
		cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.ItemID, b.ItemID),
	)
}

// Reject a cursor if the scope, item order, or set of open interruptions changed.
func reportPageFence(id string, scope tools.Scope, rows []*globaldb.ReportEntry) string {
	h := sha256.New()
	fmt.Fprintf(h, "v1/%q/%q/%q/%q/%t/%t/%t/%t", id, scope.ProfileID, scope.WorkspaceID, scope.SessionID,
		scope.Operator, scope.AgentShell, scope.RemoteCaller != nil, scope.AllProfiles)
	for _, r := range rows {
		fmt.Fprintf(h, "/%q/%q/%q/%q", r.RestartID, r.Kind, r.ItemID, r.Outcome)
	}
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func reportOffset(cursor, fence string, size int) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	if len(cursor) > 256 {
		return 0, core.ErrRestartPage
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	prefix, num, found := strings.Cut(string(raw), "/")
	n, parseErr := strconv.Atoi(num)
	if err != nil || !found || prefix != fence || parseErr != nil || n <= 0 || n > size {
		return 0, core.ErrRestartPage
	}
	return n, nil
}

func (d *Daemon) ContinueRestart(
	ctx context.Context,
	scope tools.Scope,
	id string,
) (contract.RestartContinueResponse, error) {
	result := contract.RestartContinueResponse{Results: []contract.RestartContinueResult{}}
	if !scope.Operator || scope.AgentShell || scope.RemoteCaller != nil || scope.AllProfiles || scope.ProfileID == "" {
		return result, errors.New("daemon: select one operator profile")
	}
	data, sessions, err := d.readReport(ctx, id, nil)
	if err != nil {
		return result, err
	}
	if id == "" || restartIndex(data.History, id) < 0 {
		return result, core.ErrRestartNotFound
	}
	manager, ok := sessions.(core.InterruptionManager)
	if !ok {
		return result, errors.New("daemon: interrupted turns unavailable")
	}
	for i := range data.Entries {
		v := &data.Entries[i]
		if !reportVisible(scope, v) || v.InterruptionID == "" ||
			(v.State != store.InterruptionNeedsYou && v.State != store.InterruptionAsking) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}
		res := contract.RestartContinueResult{
			SessionID:      v.SessionID,
			InterruptionID: v.InterruptionID,
			Status:         restartContinueStale,
			Reason:         session.StaleInterruptionCode,
		}
		if data.History[0].ID == id {
			claim := session.InterruptionClaim{
				SessionID:      v.SessionID,
				InterruptionID: v.InterruptionID,
				Actor:          operatorExit,
			}
			_, err = manager.ClaimInterruption(ctx, claim)
			if err == nil {
				res.Status, res.Reason = "continuing", ""
			} else if refused, typed := errors.AsType[*session.InterruptionError](err); typed {
				if refused.Code == session.ContinueRefusedCode {
					res.Status, res.Reason = "refused", refused.Reason
				}
			} else {
				res.Status, res.Reason = "refused", "continuation_failed"
			}
		}
		result.Results = append(result.Results, res)
	}
	return result, nil
}

func (n *daemonNativeTools) daemonRestarts(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	var input struct {
		RestartID string `json:"restart_id"`
		Limit     int    `json:"limit"`
		Cursor    string `json:"cursor"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return tools.ToolResult{}, err
	}
	if input.Limit == 0 {
		input.Limit = 20
	}
	var value any
	var err error
	switch {
	case input.RestartID != "":
		value, err = n.deps.RestartReports.RestartReport(ctx, scope, input.RestartID, input.Limit, input.Cursor)
	case input.Cursor != "":
		err = core.ErrRestartPage
	default:
		value, err = n.deps.RestartReports.RestartHistory(ctx, scope, input.Limit)
	}
	if err != nil {
		return tools.ToolResult{}, fmt.Errorf("daemon: read restart history: %w", err)
	}
	return structuredResult(value, "Restart history")
}

func (d *Daemon) labelRestartProcesses(out *contract.RestartReport) {
	d.mu.Lock()
	processes := d.sessionProcesses
	d.mu.Unlock()
	if processes == nil || out.ReadyAt == nil {
		return
	}
	for i := range out.Items {
		item := &out.Items[i]
		if item.Kind != "process" {
			continue
		}
		pid, err := strconv.Atoi(item.ID)
		if err != nil {
			continue
		}
		owner := sessionprocess.Owner{
			SessionID:   item.SessionID,
			WorkspaceID: item.WorkspaceID,
			ProfileID:   item.ProfileID,
		}
		cmd := processes.SurvivorCommand(owner, pid, *out.ReadyAt)
		item.Label = redact.String(strings.Join(diagnostics.RedactArgs(strings.Fields(cmd)), " "))
	}
}
