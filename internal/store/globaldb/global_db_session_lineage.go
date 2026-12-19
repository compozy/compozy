package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const userSessionType = "user"

// UpdateSessionLineages rewrites the hierarchy columns of every listed session in
// one transaction. A missing session aborts the whole batch.
func (g *SessionRepo) UpdateSessionLineages(
	ctx context.Context,
	workspaceID string,
	updates []store.SessionLineageUpdate,
) error {
	if err := g.checkReady(ctx, "update session lineages"); err != nil {
		return err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if len(updates) == 0 {
		return nil
	}
	params := make([]sqlcgen.UpdateSessionLineageHierarchyParams, 0, len(updates))
	for i := range updates {
		update := &updates[i]
		sessionID := strings.TrimSpace(update.SessionID)
		if sessionID == "" {
			return errors.New("store: session lineage update session id is required")
		}
		lineage := store.NormalizeSessionLineage(sessionID, &update.Lineage)
		if err := store.ValidateSessionLineage(sessionID, lineage); err != nil {
			return fmt.Errorf("store: validate lineage update for %q: %w", sessionID, err)
		}
		updatedAt := update.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = g.now()
		}
		params = append(params, sqlcgen.UpdateSessionLineageHierarchyParams{
			ParentSessionID:  nullableSessionString(lineage.ParentSessionID),
			RootSessionID:    nullableSessionString(lineage.RootSessionID),
			SpawnDepth:       int64(lineage.SpawnDepth),
			LineageKind:      string(lineage.Kind),
			AutoStopOnParent: lineage.AutoStopOnParent,
			UpdatedAt:        store.FormatTimestamp(updatedAt),
			WorkspaceID:      workspaceID,
			ID:               sessionID,
		})
	}
	return g.withImmediateTransaction(ctx, "update session lineages", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if err := guardLineageBatch(ctx, exec, workspaceID, params); err != nil {
			return err
		}
		before, err := labelLineageRoots(ctx, exec, workspaceID, params)
		if err != nil {
			return err
		}
		for i := range params {
			if takeOver := updates[i].TakeOver; takeOver != nil {
				if err := g.projectWorkerTakeOver(ctx, exec, &params[i], takeOver); err != nil {
					return fmt.Errorf("store: project take-over of %q: %w", params[i].ID, err)
				}
				continue
			}
			affected, err := q.UpdateSessionLineageHierarchy(ctx, params[i])
			if err != nil {
				return fmt.Errorf("update lineage for %q: %w", params[i].ID, err)
			}
			if affected == 0 {
				return fmt.Errorf("%w: %s", store.ErrSessionNotFound, params[i].ID)
			}
		}
		return reconcileLabelLineage(ctx, exec, workspaceID, params, before)
	})
}

func (g *SessionRepo) projectWorkerTakeOver(
	ctx context.Context,
	exec globalSQLExecutor,
	update *sqlcgen.UpdateSessionLineageHierarchyParams,
	takeOver *store.SessionTakeOver,
) error {
	row := takeOver.Row
	if row.ID != update.ID || row.WorkspaceID != update.WorkspaceID || row.SessionType != userSessionType ||
		update.LineageKind != string(store.LineageKindRoot) || update.RootSessionID.String != row.ID {
		return errors.New("invalid worker take-over target")
	}
	row.Lineage = &store.SessionLineage{RootSessionID: row.ID, Kind: store.LineageKindRoot}
	if err := row.Validate(); err != nil {
		return err
	}
	if takeOver.Identity == nil {
		return g.admitSessionRegistration(ctx, exec, &row)
	}
	if err := takeOver.Identity.Validate(); err != nil {
		return err
	}
	_, err := g.registerSessionCreationTx(ctx, exec, &row, *takeOver.Identity)
	return err
}

// Recheck ownership inside the transaction. The caller can only shift a
// predecessor with its promoted owner and keep the existing edges below it.
func guardLineageBatch(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	params []sqlcgen.UpdateSessionLineageHierarchyParams,
) error {
	q := sqlcgen.New(exec)
	batch := make(map[string]*sqlcgen.UpdateSessionLineageHierarchyParams, len(params))
	for i := range params {
		batch[params[i].ID] = &params[i]
	}
	predecessors := make(map[string]string)
	for i := range params {
		p := &params[i]
		err := guardLineageSession(ctx, q, workspaceID, p.ID)
		if err == nil {
			continue
		}
		replaced, ok := errors.AsType[*store.SessionReplacedError](err)
		parent := batch[p.ParentSessionID.String]
		if !ok || !matchesPredecessorLineage(p, parent, replaced.SuccessorID) {
			return err
		}
		if predecessors[p.ID] == parent.ID {
			continue
		}
		chain, lookupErr := readOwnedSideChain(ctx, exec, workspaceID, parent.ID)
		if lookupErr != nil {
			return lookupErr
		}
		if chain.ParentID != "" {
			return err
		}
		for _, id := range chain.Predecessors {
			predecessors[id] = parent.ID
		}
		if predecessors[p.ID] != parent.ID {
			return err
		}
	}
	for i := range params {
		p := &params[i]
		if !p.ParentSessionID.Valid {
			continue
		}
		parentID := p.ParentSessionID.String
		if parent := batch[parentID]; parent == nil {
			if err := guardLineageSession(ctx, q, workspaceID, parentID); err != nil {
				return err
			}
		} else if owner := predecessors[parentID]; owner != "" {
			if err := guardPredecessorChild(ctx, exec, parent, p, owner); err != nil {
				return err
			}
		}
	}
	return nil
}

func matchesPredecessorLineage(
	child, parent *sqlcgen.UpdateSessionLineageHierarchyParams,
	successorID string,
) bool {
	return child.LineageKind == string(store.LineageKindSide) && parent != nil &&
		parent.ID == successorID && child.RootSessionID == parent.RootSessionID &&
		child.SpawnDepth == parent.SpawnDepth+1
}

// Existing children move with the predecessor. It cannot acquire new children.
func guardPredecessorChild(
	ctx context.Context,
	exec globalSQLExecutor,
	parent, child *sqlcgen.UpdateSessionLineageHierarchyParams,
	owner string,
) error {
	row, err := sessionInWorkspace(ctx, exec, child.WorkspaceID, child.ID)
	if err != nil {
		return err
	}
	if row.Lineage == nil || row.Lineage.ParentSessionID != parent.ID ||
		string(row.Lineage.Kind) != child.LineageKind ||
		child.RootSessionID != parent.RootSessionID ||
		child.SpawnDepth != parent.SpawnDepth+1 {
		return &store.SessionReplacedError{SuccessorID: owner}
	}
	return nil
}

func guardLineageSession(ctx context.Context, q *sqlcgen.Queries, workspaceID, id string) error {
	owner, err := q.GetSessionWorkspaceID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != workspaceID) {
		return fmt.Errorf("%w: %s", store.ErrSessionNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("store: read lineage owner for %q: %w", id, err)
	}
	return guardSessionReplacement(ctx, q, id, false)
}

var _ store.SessionLineageStore = (*SessionRepo)(nil)
