package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionArchivedConstraintMessage = "session is archived"

// SessionArchivedAt returns workspace-scoped archive metadata for one session.
func (g *SessionRepo) SessionArchivedAt(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (*time.Time, error) {
	if err := g.checkReady(ctx, "read session archive state"); err != nil {
		return nil, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("store: session archive session id is required")
	}
	archivedAt, err := g.readQueries.GetSessionArchivedAt(ctx, sqlcgen.GetSessionArchivedAtParams{
		WorkspaceID: workspaceID, ID: sessionID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", store.ErrSessionNotFound, sessionID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: read session archive state %q: %w", sessionID, err)
	}
	value, err := parseOptionalSessionInputTimestamp(archivedAt)
	if err != nil {
		return nil, fmt.Errorf("store: parse session archive state %q: %w", sessionID, err)
	}
	return value, nil
}

// SetSessionArchived archives or restores one workspace-owned session.
func (g *SessionRepo) SetSessionArchived(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	archived bool,
) (store.SessionInfo, error) {
	if err := g.checkReady(ctx, "set session archive state"); err != nil {
		return store.SessionInfo{}, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return store.SessionInfo{}, errors.New("store: session archive session id is required")
	}

	var result store.SessionInfo
	err := g.withImmediateTransaction(ctx, "archive session family", func(exec globalSQLExecutor) error {
		current, e := scanSessionInfo(
			exec.QueryRowContext(
				ctx,
				sessionInfoSelectQuery+" WHERE workspace_id = ? AND id = ?",
				workspaceID,
				sessionID,
			),
		)
		if errors.Is(e, sql.ErrNoRows) {
			return store.ErrSessionNotFound
		}
		if e != nil {
			return e
		}
		if e := guardSideUnarchive(ctx, exec, &current, archived); e != nil {
			return e
		}

		if e := guardIndependentSubagentArchive(ctx, exec, &current, archived); e != nil {
			return e
		}
		q := sqlcgen.New(exec)
		ids, e := archiveSubagentFamilyIDs(ctx, exec, q, &current, archived)
		if e != nil {
			return e
		}
		encoded, e := subagentIDsJSON(ids)
		if e != nil {
			return e
		}
		now := store.FormatTimestamp(g.now())
		if archived {
			if e := captureSessionCredentials(ctx, exec, ids...); e != nil {
				return e
			}
		}
		if e := setSessionFamilyArchive(ctx, q, workspaceID, sessionID, encoded, now, archived); e != nil {
			return e
		}
		result, e = scanSessionInfo(
			exec.QueryRowContext(
				ctx,
				sessionInfoSelectQuery+" WHERE workspace_id = ? AND id = ?",
				workspaceID,
				sessionID,
			),
		)
		return e
	})
	return result, err
}

func setSessionFamilyArchive(
	ctx context.Context, q *sqlcgen.Queries, workspaceID, sessionID, ids, now string, archived bool,
) error {
	move, err := q.GetSessionArchiveMoveBlock(ctx, ids)
	if err == nil {
		return &store.SessionArchiveMoveBlock{
			MoveID: move.MoveID, Role: move.Role, Phase: move.Phase,
			TargetComputerID: move.TargetComputerID, TargetComputerName: move.TargetComputerName,
		}
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: check session archive move gate: %w", err)
	}
	at := sessionArchivedAt(archived, now)
	if err := q.SetSubagentFamilyArchived(ctx, sqlcgen.SetSubagentFamilyArchivedParams{
		WorkspaceID: workspaceID, Ids: ids, ArchivedAt: at, Now: now,
	}); err != nil {
		return mapSessionArchivedConstraint(sessionID, err)
	}
	if archived {
		return q.ExpirePendingSessionMoveRequests(ctx, sqlcgen.ExpirePendingSessionMoveRequestsParams{
			SessionIds: ids, ResolvedAt: at,
		})
	}
	return nil
}

func archiveSubagentFamilyIDs(
	ctx context.Context, exec globalSQLExecutor, q *sqlcgen.Queries, current *store.SessionInfo, archived bool,
) ([]string, error) {
	if archived {
		if err := guardInstanceMainArchive(ctx, q, current.ID); err != nil {
			return nil, err
		}
	}
	family, e := q.ListSubagentArchiveFamily(
		ctx,
		sqlcgen.ListSubagentArchiveFamilyParams{WorkspaceID: current.WorkspaceID, SessionID: current.ID},
	)
	if e != nil {
		return nil, e
	}
	ids, e := sessionArchiveFamilyIDs(ctx, exec, current, family, archived)
	if e != nil {
		return nil, e
	}

	if archived {
		for _, id := range ids {
			if err := guardSessionReplacement(ctx, q, id, false); err != nil {
				// A parent cascade includes both the hidden side and its visible successor.
				// Direct archive requests still require an unreplaced session.
				replaced, ok := errors.AsType[*store.SessionReplacedError](err)
				if !ok || id == current.ID || !slices.Contains(ids, replaced.SuccessorID) {
					return nil, err
				}
				member, lookupErr := sessionInWorkspace(ctx, exec, current.WorkspaceID, id)
				if lookupErr != nil {
					return nil, lookupErr
				}
				if member.Lineage == nil || member.Lineage.Kind != store.LineageKindSide ||
					member.Lineage.ParentSessionID != current.ID || member.ProfileID != current.ProfileID {
					return nil, err
				}
			}
		}
	}
	return ids, nil
}

func guardIndependentSubagentArchive(
	ctx context.Context, exec globalSQLExecutor, current *store.SessionInfo, archived bool,
) error {
	if current.Lineage == nil || current.Lineage.SpawnRole != store.SubagentSpawnRole {
		return nil
	}
	q := sqlcgen.New(exec)
	if current.Lineage.RemoteSubagentRoot(current.ID) {
		return guardRemoteSubagentArchive(ctx, q, current, archived)
	}
	row, err := q.GetSubagentByChild(ctx, sql.NullString{String: current.ID, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		// Deleting a parent without its children also removes their roster rows.
		if !archived && current.Lineage.ParentSessionID != "" {
			_, parentErr := q.GetSessionWorkspaceID(ctx, current.Lineage.ParentSessionID)
			if errors.Is(parentErr, sql.ErrNoRows) {
				return nil
			}
			if parentErr != nil {
				return parentErr
			}
		}
		return store.ErrSubagentNotArchivable
	}
	if err != nil {
		return err
	}
	if row.Origin != store.SubagentOriginDelegated || row.WorkspaceID != current.WorkspaceID ||
		row.ParentSessionID != current.Lineage.ParentSessionID {
		return store.ErrSubagentNotArchivable
	}
	if archived {
		if !store.IsSubagentStatusTerminal(row.Status) {
			return store.ErrSubagentArchiveRequiresSettled
		}
		if current.State != globalDBSessionStateStopped {
			return store.ErrSubagentArchiveNeedsIdleStop
		}
		return nil
	}
	parent, err := sessionInWorkspace(ctx, exec, row.WorkspaceID, row.ParentSessionID)
	if err != nil {
		return err
	}
	if parent.ArchivedAt != nil {
		return store.ErrSubagentUnarchiveParentArchived
	}
	return nil
}

// A remote subagent has no roster row here. Its delegation journal reports live work.
func guardRemoteSubagentArchive(
	ctx context.Context, q *sqlcgen.Queries, current *store.SessionInfo, archived bool,
) error {
	by := current.StartedBy
	if by.Kind != computerOrigin || by.ComputerID == "" || by.SessionID == "" {
		return store.ErrSubagentNotArchivable
	}
	live, err := q.HasLiveTargetDelegation(ctx, current.ID)
	if err != nil {
		return err
	}
	if live {
		return store.ErrSubagentArchiveRequiresSettled
	}
	if archived && current.State != globalDBSessionStateStopped {
		return store.ErrSubagentArchiveNeedsIdleStop
	}
	return nil
}

// sessionArchivedAt is the archived_at value an archive (now) or restore (NULL) writes.
func sessionArchivedAt(archived bool, now string) sql.NullString {
	if !archived {
		return sql.NullString{}
	}
	return sql.NullString{String: now, Valid: true}
}

func mapSessionArchivedConstraint(sessionID string, err error) error {
	if err != nil && strings.Contains(err.Error(), sessionArchivedConstraintMessage) {
		return fmt.Errorf("%w: %s", store.ErrSessionArchived, strings.TrimSpace(sessionID))
	}
	return err
}

var _ store.SessionArchiveStore = (*SessionRepo)(nil)

func (g *SessionRepo) GuardInstanceMain(ctx context.Context, sessionID string) error {
	if err := g.checkReady(ctx, "guard instance main"); err != nil {
		return err
	}
	return guardInstanceMainArchive(ctx, g.readQueries, sessionID)
}

func guardInstanceMainArchive(ctx context.Context, q *sqlcgen.Queries, sessionID string) error {
	main, err := q.IsInstanceMainSession(ctx, sql.NullString{String: sessionID, Valid: true})
	if err != nil {
		return err
	}
	if main {
		return store.ErrSessionIsInstanceMain
	}
	return nil
}

func guardSideUnarchive(ctx context.Context, exec globalSQLExecutor, current *store.SessionInfo, archived bool) error {
	if archived || current.Lineage == nil || current.Lineage.Kind != store.LineageKindSide {
		return nil
	}
	parent, err := sessionInWorkspace(ctx, exec, current.WorkspaceID, current.Lineage.ParentSessionID)
	if err != nil {
		return err
	}
	if parent.ArchivedAt != nil {
		return store.ErrSessionSideParentArchived
	}
	return nil
}

// Restore only family members that share the root archive stamp.
func sessionArchiveFamilyIDs(ctx context.Context, exec globalSQLExecutor, current *store.SessionInfo,
	family []sqlcgen.ListSubagentArchiveFamilyRow, archived bool) ([]string, error) {
	ids := make([]string, 0, len(family))
	for _, member := range family {
		if archived && member.State != globalDBSessionStateStopped {
			return nil, &store.SessionArchiveLiveMemberError{SessionID: member.ID}
		}
		if !archived && member.ID != current.ID {
			child, err := sessionInWorkspace(ctx, exec, current.WorkspaceID, member.ID)
			if err != nil {
				return nil, err
			}
			if child.Lineage != nil &&
				(child.Lineage.Kind == store.LineageKindSide || store.IsInternalSpawnRole(child.Lineage.SpawnRole) ||
					child.Lineage.SpawnRole == store.SubagentSpawnRole) &&
				(child.ArchivedAt == nil || current.ArchivedAt == nil || !child.ArchivedAt.Equal(*current.ArchivedAt)) {
				continue
			}
		}
		ids = append(ids, member.ID)
	}
	return ids, nil
}
