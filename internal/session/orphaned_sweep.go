package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

const sessionSubagentExportWriteTimeout = 5 * time.Second

var subagentExportRedactFields = redact.NewJSONFieldSet([]string{string(GoalOutcomeError), "result"})

// OrphanedSessionSweepResult reports what a boot sweep did with residual catalog rows.
type OrphanedSessionSweepResult struct {
	Removed              []string
	RetainedBudget       []string
	RetainedInstanceMain []string
	RetainedSideChats    []string
}

// OrphanedSessionSummary describes a residual catalog row kept out of the sweep.
type OrphanedSessionSummary struct {
	UpdatedAt   time.Time
	ID          string
	ProfileID   string
	WorkspaceID string
	// Reason is budget_unresolved, instance_main, side_chats, or sweep_pending.
	Reason string
}

// SweepOrphanedSessions removes catalog rows whose session directory is gone and whose
// budget lineage is fully resolved. Rows that are an instance main or that still own
// unresolved token receipts are retained and reported. The sweep is idempotent: a second
// run finds nothing left to remove.
func (m *Manager) SweepOrphanedSessions(ctx context.Context) (OrphanedSessionSweepResult, error) {
	var result OrphanedSessionSweepResult
	if m == nil || m.sessionCatalog == nil {
		return result, nil
	}
	if ctx == nil {
		return result, errors.New("session: orphaned session sweep context is required")
	}
	rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		State:     string(StateOrphaned),
		Archive:   store.SessionArchiveInclude,
	})
	if err != nil {
		return result, fmt.Errorf("session: list orphaned sessions: %w", err)
	}

	var failures []error
	for index := range rows {
		id := strings.TrimSpace(rows[index].ID)
		if id == "" || State(rows[index].State) != StateOrphaned || !m.sessionDirectoryMissing(id) {
			continue
		}
		outcome, sweepErr := m.sweepOrphanedSession(ctx, id)
		if sweepErr != nil {
			failures = append(failures, sweepErr)
			continue
		}
		switch outcome {
		case orphanSweepRemoved:
			result.Removed = append(result.Removed, id)
		case orphanSweepRetainedBudget:
			result.RetainedBudget = append(result.RetainedBudget, id)
		case orphanSweepRetainedInstanceMain:
			result.RetainedInstanceMain = append(result.RetainedInstanceMain, id)
		case orphanSweepRetainedSideChats:
			result.RetainedSideChats = append(result.RetainedSideChats, id)
		}
	}
	return result, errors.Join(failures...)
}

type orphanSweepOutcome uint8

const (
	orphanSweepNone orphanSweepOutcome = iota
	orphanSweepRemoved
	orphanSweepRetainedBudget
	orphanSweepRetainedInstanceMain
	orphanSweepRetainedSideChats
)

// sweepOrphanedSession decides one residual row's fate and deletes it when safe.
func (m *Manager) sweepOrphanedSession(ctx context.Context, id string) (orphanSweepOutcome, error) {
	if err := ctx.Err(); err != nil {
		return orphanSweepNone, err
	}
	ctx, unlock, err := m.lockSessionDelete(ctx, id)
	if err != nil {
		return orphanSweepNone, err
	}
	var finish func(bool)
	succeeded := false
	defer func() {
		unlock()
		if finish != nil {
			finish(succeeded)
		}
	}()
	if !m.sessionDirectoryMissing(id) {
		return orphanSweepNone, nil
	}
	if _, active := m.Get(id); active || m.isPending(id) || m.hasPendingStopSettlement(id) {
		return orphanSweepNone, nil
	}
	if err := m.guardInstanceMain(ctx, id); err != nil {
		if errors.Is(err, store.ErrSessionIsInstanceMain) {
			return orphanSweepRetainedInstanceMain, nil
		}
		return orphanSweepNone, fmt.Errorf("session: inspect instance main %q: %w", id, err)
	}
	unresolved, err := m.sessionHasUnresolvedTokenOwnership(ctx, id)
	if err != nil {
		return orphanSweepNone, fmt.Errorf("session: inspect budget receipts for %q: %w", id, err)
	}
	if unresolved {
		return orphanSweepRetainedBudget, nil
	}
	if sides, ok := m.sessionCatalog.(store.SessionSideStore); ok {
		info, err := m.durableSessionInfoForLifecycleTransition(ctx, id)
		if err != nil {
			return orphanSweepNone, fmt.Errorf("session: inspect side chats for %q: %w", id, err)
		}
		rows, err := sides.ListSessionSidesForLifecycle(ctx, info.WorkspaceID, id)
		if err != nil {
			return orphanSweepNone, fmt.Errorf("session: inspect side chats for %q: %w", id, err)
		}
		if len(rows) > 0 {
			return orphanSweepRetainedSideChats, nil
		}
	}
	handled, finishDelete, deleteErr := m.deleteMissingSession(
		ctx, id, sessionDeleteOptions{preserveSideSessions: true},
	)
	finish = finishDelete
	succeeded = deleteErr == nil
	if deleteErr != nil {
		return orphanSweepNone, fmt.Errorf("session: sweep orphaned session %q: %w", id, deleteErr)
	}
	if handled {
		return orphanSweepRemoved, nil
	}
	return orphanSweepNone, nil
}

// RetainedOrphanedSessions lists residual rows a sweep keeps, with the reason they stay.
// Doctor uses it to report work the daemon deliberately did not delete.
func (m *Manager) RetainedOrphanedSessions(ctx context.Context) ([]OrphanedSessionSummary, error) {
	if m == nil || m.sessionCatalog == nil {
		return nil, nil
	}
	if ctx == nil {
		return nil, errors.New("session: retained orphaned session context is required")
	}
	rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		State:     string(StateOrphaned),
		Archive:   store.SessionArchiveInclude,
	})
	if err != nil {
		return nil, fmt.Errorf("session: list orphaned sessions: %w", err)
	}
	retained := make([]OrphanedSessionSummary, 0, len(rows))
	for index := range rows {
		row := &rows[index]
		id := strings.TrimSpace(row.ID)
		if id == "" || State(row.State) != StateOrphaned || !m.sessionDirectoryMissing(id) {
			continue
		}
		summary := OrphanedSessionSummary{
			ID: id, ProfileID: strings.TrimSpace(row.ProfileID),
			WorkspaceID: strings.TrimSpace(row.WorkspaceID), UpdatedAt: row.UpdatedAt,
			Reason: "sweep_pending",
		}
		if err := m.guardInstanceMain(ctx, id); err != nil {
			if !errors.Is(err, store.ErrSessionIsInstanceMain) {
				return nil, fmt.Errorf("session: inspect instance main %q: %w", id, err)
			}
			summary.Reason = "instance_main"
		} else if unresolved, err := m.sessionHasUnresolvedTokenOwnership(ctx, id); err != nil {
			return nil, fmt.Errorf("session: inspect budget receipts for %q: %w", id, err)
		} else if unresolved {
			summary.Reason = "budget_unresolved"
		} else if sides, ok := m.sessionCatalog.(store.SessionSideStore); ok {
			rows, err := sides.ListSessionSidesForLifecycle(ctx, summary.WorkspaceID, id)
			if err != nil {
				return nil, fmt.Errorf("session: inspect side chats for %q: %w", id, err)
			}
			if len(rows) > 0 {
				summary.Reason = "side_chats"
			}
		}
		retained = append(retained, summary)
	}
	return retained, nil
}

// Any stat failure other than not-exist keeps the session out of the sweep.
func (m *Manager) sessionDirectoryMissing(id string) bool {
	dir := filepath.Join(m.homePaths.SessionsDir, id)
	_, err := os.Lstat(dir)
	return errors.Is(err, os.ErrNotExist)
}

type sessionUnresolvedTokenOwnershipReader interface {
	SessionHasUnresolvedTokenOwnership(context.Context, string) (bool, error)
}

func (m *Manager) sessionHasUnresolvedTokenOwnership(ctx context.Context, id string) (bool, error) {
	reader, ok := m.sessionCatalog.(sessionUnresolvedTokenOwnershipReader)
	if !ok || reader == nil {
		return false, errors.New("session: token ownership reader is unavailable")
	}
	return reader.SessionHasUnresolvedTokenOwnership(ctx, id)
}

type subagentResultExport struct {
	ID              string `json:"id"`
	ChildSessionID  string `json:"child_session_id,omitempty"`
	Status          string `json:"status"`
	Result          string `json:"result,omitempty"`
	Error           string `json:"error,omitempty"`
	ResultTruncated bool   `json:"result_truncated,omitempty"`
}

type subagentResultsExportPayload struct {
	SessionID string                 `json:"session_id"`
	Subagents []subagentResultExport `json:"subagents"`
}

type subagentResultReader interface {
	ListSubagents(context.Context, store.SubagentListQuery) (store.SubagentPage, error)
}

// exportSubagentResultsBeforeDelete writes a deleted parent's subagent results to the
// audit ledger before the catalog cascade erases the owning rows. A failed write stops
// the deletion so a result is never lost silently. Callers must hold the parent's
// subagent finalization lock so a concurrent finalizer cannot commit between the
// snapshot and the cascade.
func (m *Manager) exportSubagentResultsBeforeDelete(ctx context.Context, info *Info) error {
	if m == nil || info == nil || strings.TrimSpace(info.ID) == "" {
		return nil
	}
	service := m.subagentService()
	reader, hasReader := m.sessionCatalog.(subagentResultReader)
	if service == nil && !hasReader && m.eventLedger == nil {
		return nil
	}
	if service == nil && !hasReader {
		return errors.New("session: subagent result reader is unavailable")
	}
	var rows []store.SessionSubagent
	query := store.SubagentListQuery{ParentSessionID: info.ID, Archive: store.SessionArchiveInclude, Limit: 100}
	for {
		var page store.SubagentPage
		var err error
		if service != nil {
			page, err = service.List(ctx, query)
		} else {
			page, err = reader.ListSubagents(ctx, query)
		}
		if err != nil {
			return fmt.Errorf("session: list subagent results before delete %q: %w", info.ID, err)
		}
		rows = append(rows, page.Items...)
		if page.NextCursor == "" {
			break
		}
		query.Cursor = page.NextCursor
	}
	items := subagentResultExports(rows)
	if len(items) == 0 {
		return nil
	}
	if m.eventLedger == nil {
		return errors.New("session: event ledger is required to preserve subagent results")
	}
	content, err := json.Marshal(subagentResultsExportPayload{SessionID: info.ID, Subagents: items})
	if err != nil {
		return fmt.Errorf("session: encode subagent results for %q: %w", info.ID, err)
	}
	summary := store.EventSummary{
		ID:   subagentResultsExportID(content),
		Type: eventspkg.SessionSubagentsExported, AgentName: info.AgentName,
		Outcome:   string(eventspkg.OutcomeFor(eventspkg.SessionSubagentsExported)),
		Summary:   fmt.Sprintf("%d subagent results preserved before session deletion", len(items)),
		Timestamp: m.now(), ProfileID: strings.TrimSpace(info.ProfileID),
		WorkspaceID: info.WorkspaceID,
	}
	if summary.ProfileID == "" {
		summary.ProfileID = store.DefaultProfileID
	}
	summary.SetContent(content)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionSubagentExportWriteTimeout)
	defer cancel()
	if err := m.eventLedger.WriteEventSummary(writeCtx, summary); err != nil {
		if identical, verifyErr := m.hasIdenticalSubagentExport(writeCtx, summary); verifyErr == nil && identical {
			return nil
		}
		return fmt.Errorf("session: export subagent results for %q: %w", info.ID, err)
	}
	return nil
}

func (m *Manager) hasIdenticalSubagentExport(
	ctx context.Context,
	expected store.EventSummary,
) (bool, error) {
	query := store.EventSummaryQuery{
		ReadScope:   store.ReadScope{AllProfiles: true},
		WorkspaceID: expected.WorkspaceID,
		Type:        expected.Type,
		Limit:       100,
		Forward:     true,
	}
	expectedContent := canonicalSubagentExportContent(expected.ContentValue())
	for {
		rows, err := m.eventLedger.ListEventSummaries(ctx, query)
		if err != nil {
			return false, err
		}
		for i := range rows {
			if rows[i].ID != expected.ID {
				continue
			}
			return rows[i].ProfileID == expected.ProfileID &&
				rows[i].WorkspaceID == expected.WorkspaceID &&
				rows[i].AgentName == expected.AgentName &&
				rows[i].Outcome == expected.Outcome &&
				rows[i].Summary == expected.Summary &&
				bytes.Equal(canonicalSubagentExportContent(rows[i].ContentValue()), expectedContent), nil
		}
		if len(rows) < query.Limit {
			return false, nil
		}
		query.AfterSequence = rows[len(rows)-1].Sequence
	}
}

func canonicalSubagentExportContent(content []byte) []byte {
	redacted, ok := redact.ProcessEngine().RedactJSONStringWithFieldSet(
		string(content), subagentExportRedactFields, nil, nil,
	)
	if !ok {
		return bytes.Clone(content)
	}
	return []byte(redacted)
}

func subagentResultsExportID(content []byte) string {
	hash := sha256.Sum256(content)
	return "sum_subagents_export_" + hex.EncodeToString(hash[:])
}

func subagentResultExports(rows []store.SessionSubagent) []subagentResultExport {
	items := make([]subagentResultExport, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.Result == nil && row.Error == nil {
			continue
		}
		child := ""
		if row.ChildSessionID != nil {
			child = strings.TrimSpace(*row.ChildSessionID)
		}
		item := subagentResultExport{
			ID: strings.TrimSpace(row.ID), ChildSessionID: child, Status: row.Status,
			ResultTruncated: row.ResultTruncated,
		}
		if row.Result != nil {
			item.Result = *row.Result
		}
		if row.Error != nil {
			item.Error = *row.Error
		}
		items = append(items, item)
	}
	return items
}
