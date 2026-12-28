package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionNotReplaced = `NOT EXISTS (
 SELECT 1 FROM session_replacements AS replacement WHERE replacement.source_session_id = sessions.id)`

func replaceDerivedSource(ctx context.Context, exec globalSQLExecutor, receipt store.SessionDerivationReceipt) error {
	source, err := sessionInWorkspace(ctx, exec, receipt.WorkspaceID, receipt.SourceSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrSessionNotFound
	}
	if err != nil {
		return err
	}
	if source.ArchivedAt != nil {
		return store.ErrSessionArchived
	}
	if receipt.Kind != store.LineageKindContinue || source.ProfileID != receipt.ProfileID ||
		source.SessionType != userSessionType || (source.Lineage != nil &&
		source.Lineage.Kind == store.LineageKindSpawn) {
		return store.ErrSessionNotReplaceable
	}
	side := source.Lineage != nil && source.Lineage.Kind == store.LineageKindSide
	if side {
		if err := guardSideReplacement(ctx, exec, receipt, source.Lineage.ParentSessionID); err != nil {
			return err
		}
	}
	queries := sqlcgen.New(exec)
	main, err := queries.IsInstanceMainSession(ctx, sql.NullString{String: source.ID, Valid: true})
	if err != nil {
		return err
	}
	if main {
		return store.ErrSessionNotReplaceable
	}
	work, err := queries.SessionReplacementBlockingWork(ctx, source.ID)
	if err != nil {
		return fmt.Errorf("store: check work before session replacement: %w", err)
	}
	if work != "" {
		return &store.SessionReplacementBlockedError{Work: work}
	}
	affected, err := queries.ReplaceDerivedSource(ctx, sqlcgen.ReplaceDerivedSourceParams{
		SourceID: source.ID,
		ChildID:  receipt.ChildSessionID,
	})
	if err != nil {
		return fmt.Errorf("store: record session replacement: %w", err)
	}
	if affected == 0 {
		return store.ErrSessionNotReplaceable
	}
	if err := endReplacementCredentials(ctx, exec, source.ID); err != nil {
		return err
	}
	if side {
		return nil
	}
	return transferReplacementPlacement(ctx, queries, source.ID, receipt.ChildSessionID)
}

func guardSideReplacement(
	ctx context.Context, exec globalSQLExecutor, receipt store.SessionDerivationReceipt, parentID string,
) error {
	child, err := sessionInWorkspace(ctx, exec, receipt.WorkspaceID, receipt.ChildSessionID)
	if err != nil {
		return err
	}
	if child.Lineage == nil ||
		child.Lineage.Kind != store.LineageKindSide ||
		child.Lineage.ParentSessionID != parentID ||
		child.ProfileID != receipt.ProfileID ||
		child.SessionType != userSessionType ||
		child.ArchivedAt != nil {
		return store.ErrSessionNotReplaceable
	}
	parent := receipt
	parent.Kind = store.LineageKindSide
	parent.SourceSessionID = parentID
	return guardSideSource(ctx, exec, parent)
}

func transferReplacementPlacement(ctx context.Context, queries *sqlcgen.Queries, sourceID, childID string) error {
	if err := queries.CopyReplacementPin(ctx, sqlcgen.CopyReplacementPinParams{
		SourceID: sourceID, ChildID: childID,
	}); err != nil {
		return fmt.Errorf("store: copy replacement pin: %w", err)
	}
	if err := queries.CopyReplacementPlacement(ctx, sqlcgen.CopyReplacementPlacementParams{
		SourceID: sourceID, ChildID: childID,
	}); err != nil {
		return fmt.Errorf("store: copy replacement placement: %w", err)
	}
	_, err := queries.TransferRootSelection(
		ctx,
		sqlcgen.TransferRootSelectionParams{SourceID: sourceID, ChildID: childID},
	)
	return err
}

func (g *SessionRepo) SessionReplacement(ctx context.Context, sessionID string) (string, error) {
	if err := g.checkReady(ctx, "read session replacement"); err != nil {
		return "", err
	}
	id, err := g.readQueries.GetSessionReplacement(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read session replacement for %q: %w", sessionID, err)
	}
	return id, nil
}

func (g *SessionRepo) SessionReplacements(ctx context.Context) (map[string]string, error) {
	if err := g.checkReady(ctx, "list session replacements"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionReplacements(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list session replacements: %w", err)
	}
	replacements := make(map[string]string, len(rows))
	for _, row := range rows {
		replacements[row.SourceSessionID] = row.ChildSessionID
	}
	return replacements, nil
}

func guardSessionReplacement(ctx context.Context, queries *sqlcgen.Queries, id string, deleting bool) error {
	successor, err := queries.GetCurrentSessionReplacement(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: check session replacement: %w", err)
	}
	return &store.SessionReplacedError{SuccessorID: successor, Delete: deleting}
}

// A catalog refresh can mirror a stopped predecessor without changing its name.
func guardReplacedSessionRegistration(ctx context.Context, exec globalSQLExecutor, session *store.SessionInfo) error {
	refusal := guardSessionReplacement(ctx, sqlcgen.New(exec), session.ID, false)
	if _, replaced := errors.AsType[*store.SessionReplacedError](refusal); !replaced ||
		session.State == globalDBSessionStateStarting {
		return refusal
	}
	current, err := sessionInWorkspace(ctx, exec, session.WorkspaceID, session.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// Registration reports the workspace mismatch.
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read current name for session %q: %w", session.ID, err)
	}
	if current.Name != strings.TrimSpace(session.Name) {
		return refusal
	}
	return nil
}

func (g *SessionRepo) CurrentSessionReplacement(ctx context.Context, sessionID string) (string, error) {
	if err := g.checkReady(ctx, "read current session replacement"); err != nil {
		return "", err
	}
	id, err := g.readQueries.GetCurrentSessionReplacement(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read current replacement for %q: %w", sessionID, err)
	}
	return id, nil
}

func (g *SessionRepo) SessionReplacementSource(ctx context.Context, childID string) (string, error) {
	if err := g.checkReady(ctx, "read session replacement source"); err != nil {
		return "", err
	}
	return readSessionReplacementSource(ctx, g.readQueries, childID)
}

func readSessionReplacementSource(ctx context.Context, q *sqlcgen.Queries, childID string) (string, error) {
	id, err := q.GetSessionReplacementSource(ctx, childID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read replacement source for %q: %w", childID, err)
	}
	return id, nil
}

func (g *SessionRepo) PendingReplacementStops(ctx context.Context) ([]store.SessionReplacementEdge, error) {
	if err := g.checkReady(ctx, "list pending replacement stops"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingReplacementStops(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("store: list pending replacement stops: %w", err)
	}
	edges := make([]store.SessionReplacementEdge, 0, len(rows))
	for _, row := range rows {
		edges = append(edges, store.SessionReplacementEdge{SourceID: row.SourceSessionID, ChildID: row.ChildSessionID})
	}
	return edges, nil
}

func (g *SessionRepo) ReplacementStopEligible(ctx context.Context, sourceID, childID string) (bool, error) {
	if err := g.checkReady(ctx, "check replacement stop eligibility"); err != nil {
		return false, err
	}
	rows, err := g.readQueries.ListPendingReplacementStops(ctx, sourceID)
	if err != nil {
		return false, fmt.Errorf("store: check replacement stop eligibility for %q: %w", sourceID, err)
	}
	return len(rows) == 1 && rows[0].ChildSessionID == childID, nil
}

var _ store.OwnedSideChainStore = (*SessionRepo)(nil)

func (g *GlobalDB) OwnedSideChain(ctx context.Context, workspaceID, ownerID string) (store.OwnedSideChain, error) {
	if !g.hasSideStore() {
		return store.OwnedSideChain{}, store.ErrSessionSideUnavailable
	}
	return g.SessionRepo.OwnedSideChain(ctx, workspaceID, ownerID)
}

func (g *GlobalDB) DeleteOwnedSideChainTx(ctx context.Context, expected store.OwnedSideChain, archivedOnly bool) error {
	if !g.hasSideStore() {
		return store.ErrSessionSideUnavailable
	}
	return g.SessionRepo.DeleteOwnedSideChainTx(ctx, expected, archivedOnly)
}

func (g *SessionRepo) OwnedSideChain(ctx context.Context, workspaceID, ownerID string) (store.OwnedSideChain, error) {
	if err := g.checkReady(ctx, "read side chain"); err != nil {
		return store.OwnedSideChain{}, err
	}
	return readOwnedSideChain(ctx, g.readDB, workspaceID, ownerID)
}

func readOwnedSideChain(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID, ownerID string,
) (store.OwnedSideChain, error) {
	return readSideFamily(ctx, exec, workspaceID, ownerID, false)
}

func readSideFamily(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID, ownerID string,
	recovery bool,
) (store.OwnedSideChain, error) {
	owner, err := sessionInWorkspace(ctx, exec, workspaceID, ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.OwnedSideChain{}, store.ErrSessionNotFound
	}
	if err != nil {
		return store.OwnedSideChain{}, err
	}
	chain := store.OwnedSideChain{OwnerID: ownerID, WorkspaceID: workspaceID, ProfileID: owner.ProfileID}
	if owner.Lineage != nil && owner.Lineage.Kind == store.LineageKindSide {
		chain.ParentID = owner.Lineage.ParentSessionID
	} else if !recovery && owner.Lineage != nil && owner.Lineage.Kind != store.LineageKindRoot &&
		owner.Lineage.Kind != store.LineageKindProvenance {
		return chain, store.ErrSessionNotReplaceable
	}
	q := sqlcgen.New(exec)
	if !recovery {
		if err := guardSessionReplacement(ctx, q, ownerID, true); err != nil {
			return chain, err
		}
	}
	seen := map[string]bool{ownerID: true}
	if err := readSidePredecessors(ctx, exec, q, &chain, seen); err != nil {
		return chain, err
	}
	if err := guardSideFamilyOwner(ctx, q, &owner, &chain, recovery); err != nil {
		return chain, err
	}
	return readSideSpawns(ctx, q, chain, seen)
}

func guardSideFamilyOwner(
	ctx context.Context,
	q *sqlcgen.Queries,
	owner *store.SessionInfo,
	chain *store.OwnedSideChain,
	recovery bool,
) error {
	if owner.SessionType != userSessionType || (!recovery && chain.ParentID == "" && len(chain.Predecessors) == 0) {
		return store.ErrSessionNotReplaceable
	}
	// Adoption changes the hierarchy parent, but the promotion receipt
	// still identifies the owner of the hidden side predecessors.
	if recovery || owner.Lineage == nil || owner.Lineage.Kind != store.LineageKindProvenance {
		return nil
	}
	rows, err := q.ListSessionSidePromotions(ctx, chain.OwnerID)
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].WorkspaceID != chain.WorkspaceID || rows[0].ProfileID != chain.ProfileID {
		return store.ErrSessionNotReplaceable
	}
	return nil
}

func readSidePredecessors(
	ctx context.Context, exec globalSQLExecutor, q *sqlcgen.Queries, chain *store.OwnedSideChain, seen map[string]bool,
) error {
	parent := chain.ParentID
	if parent == "" {
		parent = chain.OwnerID
	}
	for tip := chain.OwnerID; ; {
		id, err := readSessionReplacementSource(ctx, q, tip)
		if err != nil {
			return err
		}
		if id == "" {
			break
		}
		prev, err := sessionInWorkspace(ctx, exec, chain.WorkspaceID, id)
		if err != nil {
			return err
		}
		if prev.Lineage == nil || prev.Lineage.Kind != store.LineageKindSide {
			break
		}
		if parent == "" || seen[id] || prev.ProfileID != chain.ProfileID || prev.Lineage.ParentSessionID != parent ||
			prev.SessionType != userSessionType {
			return store.ErrSessionNotReplaceable
		}
		seen[id] = true
		chain.Predecessors = append(chain.Predecessors, id)
		tip = id
	}
	return nil
}

// A spawn can commit before the roster links the child. Lineage already proves ownership.
func readSideSpawns(
	ctx context.Context,
	q *sqlcgen.Queries,
	chain store.OwnedSideChain,
	seen map[string]bool,
) (store.OwnedSideChain, error) {
	pending := append([]string{chain.OwnerID}, chain.Predecessors...)
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		children, err := q.ListOwnedSideChildren(ctx, sqlcgen.ListOwnedSideChildrenParams{
			WorkspaceID: chain.WorkspaceID, ProfileID: chain.ProfileID, ParentSessionID: nullableSessionString(id),
		})
		if err != nil {
			return chain, err
		}
		for _, child := range children {
			childID := child.ID
			if seen[childID] {
				return chain, store.ErrSessionNotReplaceable
			}
			seen[childID] = true
			// Daemon helpers consume one prompt and cannot delegate.
			if child.SpawnRole.String != store.SubagentSpawnRole {
				chain.Helpers = append(chain.Helpers, childID)
				continue
			}
			chain.Subagents = append(chain.Subagents, childID)
			pending = append(pending, childID)
		}
	}
	return chain, nil
}

// Verify the whole ownership set again before any replacement edge can cascade.
func (g *SessionRepo) DeleteOwnedSideChainTx(
	ctx context.Context,
	expected store.OwnedSideChain,
	archivedOnly bool,
) error {
	if err := g.checkReady(ctx, "delete side chain"); err != nil {
		return err
	}
	at := g.now()
	return g.withSessionDeleteTransaction(
		ctx,
		"delete side chain",
		expected.MemberIDs(),
		func(exec globalSQLExecutor) error {
			chain, err := readOwnedSideChain(ctx, exec, expected.WorkspaceID, expected.OwnerID)
			if err != nil {
				return err
			}
			if !chain.Equal(expected) {
				return store.ErrSessionSideFamilyChanged
			}
			q := sqlcgen.New(exec)
			ids := slices.Concat(chain.Subagents, chain.Helpers)
			slices.Reverse(ids)
			ids = append(ids, chain.Predecessors...)
			ids = append(ids, chain.OwnerID)
			for _, id := range ids {
				row, err := sessionInWorkspace(ctx, exec, chain.WorkspaceID, id)
				if err != nil {
					return err
				}
				if archivedOnly && id == chain.OwnerID && row.ArchivedAt == nil {
					return store.ErrSessionNotArchived
				}
				main, err := q.IsInstanceMainSession(ctx, sql.NullString{String: id, Valid: true})
				if err != nil {
					return err
				}
				if main {
					return store.ErrSessionIsInstanceMain
				}
				// A row whose directory is gone is catalog-only and terminal, so it
				// deletes with the side family that owns it. A live row still refuses.
				if row.State != globalDBSessionStateStopped && row.State != sessionStateOrphaned {
					return store.ErrSessionNotReplaceable
				}
				if err := q.StopDeletedSubagentChildActivity(ctx, sqlcgen.StopDeletedSubagentChildActivityParams{
					ChildID: sql.NullString{String: id, Valid: true}, Now: store.FormatTimestamp(at),
				}); err != nil {
					return err
				}
				n, err := q.DeleteSession(ctx, id)
				if err != nil {
					return err
				}
				if n != 1 {
					return store.ErrSessionNotFound
				}
				if err := markSessionDeleted(ctx, q, id, at); err != nil {
					return err
				}
			}
			return nil
		},
	)
}
