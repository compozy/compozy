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

// ListSessionDescendants returns the hierarchy descendants of one session,
// shallowest first. The walk stays inside the root's workspace and profile.
func (g *SessionRepo) ListSessionDescendants(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (descendants []store.SessionInfo, err error) {
	if err := g.checkReady(ctx, "list session descendants"); err != nil {
		return nil, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("store: session descendants session id is required")
	}
	// A read snapshot keeps the walk consistent without holding the write lock.
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("store: begin session descendants read: %w", err)
	}
	defer func() { err = errors.Join(err, rollbackTx(tx, "list session descendants")) }()
	return sessionTreeDescendants(ctx, tx, workspaceID, sessionID)
}

// ListProjectedSessionDescendants reads the same hierarchy as ArchiveSessionTree.
func (g *SessionRepo) ListProjectedSessionDescendants(
	ctx context.Context, workspaceID, sessionID string,
) (descendants []store.SessionInfo, err error) {
	if err := g.checkReady(ctx, "list projected session descendants"); err != nil {
		return nil, err
	}
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("store: begin projected session descendants read: %w", err)
	}
	defer func() { err = errors.Join(err, rollbackTx(tx, "list projected session descendants")) }()
	root, err := sessionInWorkspace(ctx, tx, strings.TrimSpace(workspaceID), strings.TrimSpace(sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	members, err := archiveTreeMembers(ctx, tx, &root)
	if err != nil {
		return nil, err
	}
	return archiveTreeDescendants(ctx, tx, &root, members)
}

// ArchiveSessionTree archives one session and every hierarchy descendant in one
// transaction, so a live member leaves the whole tree unarchived.
func (g *SessionRepo) ArchiveSessionTree(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (store.SessionTreeArchive, error) {
	return g.archiveSessionTree(ctx, workspaceID, sessionID, nil)
}

// archiveTreeRecheck may refuse a tree archive or narrow its members inside the transaction.
type archiveTreeRecheck func(
	context.Context, *sqlcgen.Queries, *store.SessionInfo, []archiveTreeMember,
) ([]archiveTreeMember, error)

// archiveSessionTree runs the tree archive transaction. It reads the tree one time,
// because the archive changes no parent, replacement, or lineage.
func (g *SessionRepo) archiveSessionTree(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	recheck archiveTreeRecheck,
) (store.SessionTreeArchive, error) {
	if err := g.checkReady(ctx, "archive session tree"); err != nil {
		return store.SessionTreeArchive{}, err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return store.SessionTreeArchive{}, errors.New("store: session archive session id is required")
	}
	var result store.SessionTreeArchive
	err := g.withImmediateTransaction(ctx, "archive session tree", func(exec globalSQLExecutor) error {
		root, e := sessionInWorkspace(ctx, exec, workspaceID, sessionID)
		if errors.Is(e, sql.ErrNoRows) {
			return store.ErrSessionNotFound
		}
		if e != nil {
			return e
		}
		q := sqlcgen.New(exec)
		if e := guardSessionReplacement(ctx, q, root.ID, false); e != nil {
			return e
		}
		members, e := archiveTreeMembers(ctx, exec, &root)
		if e != nil {
			return e
		}
		if recheck != nil {
			if members, e = recheck(ctx, q, &root, members); e != nil {
				return e
			}
		}
		if e := guardIndependentSubagentArchive(ctx, exec, &root, true); e != nil {
			return e
		}
		ids, e := archiveTreeMemberIDs(ctx, q, &root, members)
		if e != nil {
			return e
		}
		encoded, e := subagentIDsJSON(ids)
		if e != nil {
			return e
		}
		now := store.FormatTimestamp(g.now())
		if e := captureSessionCredentials(ctx, exec, ids...); e != nil {
			return e
		}
		if e := setSessionFamilyArchive(ctx, q, workspaceID, sessionID, encoded, now, true); e != nil {
			return e
		}
		if result.Root, e = sessionInWorkspace(ctx, exec, workspaceID, sessionID); e != nil {
			return e
		}
		if result.Descendants, e = archiveTreeDescendants(ctx, exec, &root, members); e != nil {
			return e
		}
		return nil
	})
	if err != nil {
		return store.SessionTreeArchive{}, err
	}
	return result, nil
}

// archiveTreeMemberIDs refuses a tree holding an instance main session or a
// live member and returns its member IDs, root first.
func archiveTreeMemberIDs(
	ctx context.Context,
	q *sqlcgen.Queries,
	root *store.SessionInfo,
	members []archiveTreeMember,
) ([]string, error) {
	if err := guardInstanceMainArchive(ctx, q, root.ID); err != nil {
		return nil, err
	}
	for i := range members {
		if members[i].SessionID == root.ID {
			continue
		}
		if err := guardInstanceMainArchive(ctx, q, members[i].SessionID); err != nil {
			return nil, err
		}
	}
	// A catalog-only row whose directory is gone is terminal, so it archives
	// like a stopped session. A live row still refuses.
	if root.State != globalDBSessionStateStopped && root.State != sessionStateOrphaned {
		return nil, &store.SessionArchiveLiveMemberError{SessionID: root.ID}
	}
	ids := make([]string, 1, len(members)+1)
	ids[0] = root.ID
	for i := range members {
		if members[i].SessionID == root.ID {
			continue
		}
		if members[i].State != globalDBSessionStateStopped && members[i].State != sessionStateOrphaned {
			return nil, &store.SessionArchiveLiveMemberError{SessionID: members[i].SessionID}
		}
		ids = append(ids, members[i].SessionID)
	}
	return ids, nil
}

func sessionInWorkspace(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	sessionID string,
) (store.SessionInfo, error) {
	return scanSessionInfo(
		exec.QueryRowContext(ctx, sessionInfoSelectQuery+" WHERE workspace_id = ? AND id = ?", workspaceID, sessionID),
	)
}

func sessionTreeDescendants(
	ctx context.Context,
	exec globalSQLExecutor,
	workspaceID string,
	sessionID string,
) ([]store.SessionInfo, error) {
	ids, err := sqlcgen.New(exec).ListSessionTreeDescendantIDs(ctx, sqlcgen.ListSessionTreeDescendantIDsParams{
		WorkspaceID: workspaceID, SessionID: sessionID,
	})
	if err != nil {
		return nil, err
	}
	descendants := make([]store.SessionInfo, 0, len(ids))
	for _, id := range ids {
		member, err := sessionInWorkspace(ctx, exec, workspaceID, id)
		if err != nil {
			return nil, err
		}
		descendants = append(descendants, member)
	}
	return descendants, nil
}

var _ store.SessionTreeStore = (*SessionRepo)(nil)
