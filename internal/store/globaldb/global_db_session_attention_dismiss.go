package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// DismissSessionAttention marks the operator-dismissible Needs you sources of one
// session as seen: a failed turn, a turn that ended early, a return from Later, and
// the failure of a stopped session. It also records a failed delegation as seen.
// Marking a session alert as seen also observes any unseen settled turn.
// Pending interactions, unverified stops, and live supervision evidence stay with
// their owners. The next occurrence of any source raises it again, and a fence that
// no longer matches leaves a newer occurrence in place.
func (g *SessionRepo) DismissSessionAttention(
	ctx context.Context,
	sessionID string,
	fence store.SessionAttentionFence,
	at time.Time,
) (commit store.SessionAttentionCommit, err error) {
	if err := g.checkReady(ctx, "dismiss session attention"); err != nil {
		return store.SessionAttentionCommit{}, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return store.SessionAttentionCommit{}, errors.New("store: session id is required")
	}
	if at.IsZero() {
		at = g.now()
	}
	stamp := store.FormatTimestamp(at.UTC())
	err = g.withImmediateTransaction(ctx, "dismiss session attention", func(exec globalSQLExecutor) error {
		before, readErr := getSessionAttention(ctx, exec, target)
		if readErr != nil {
			return readErr
		}
		// Verify membership under the write lock. A move after enumeration must
		// not carry a batch acknowledgement into another profile or workspace.
		if owner := fence.Owner; owner != nil {
			owned, err := sqlcgen.New(exec).SessionAttentionOwner(ctx, sqlcgen.SessionAttentionOwnerParams{
				ID: target, ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID,
			})
			if err != nil {
				return fmt.Errorf("store: verify session attention owner: %w", err)
			}
			if !owned || owner.ID != target {
				return fmt.Errorf("%w: %s", store.ErrSessionAttentionChanged, target)
			}
		}
		current := before.Fence()
		current.Owner = fence.Owner
		current.AcknowledgeBlockers = fence.AcknowledgeBlockers
		if current != fence {
			return fmt.Errorf("%w: %s", store.ErrSessionAttentionChanged, target)
		}
		q := sqlcgen.New(exec)
		affected, updateErr := q.DismissSessionAttention(ctx, sqlcgen.DismissSessionAttentionParams{
			Acknowledge:     boolInt64(fence.AcknowledgeBlockers),
			Stamp:           sql.NullString{String: stamp, Valid: true},
			ID:              target,
			Revision:        fence.AttentionRevision,
			TurnID:          strings.TrimSpace(fence.EndedEarlyTurnID),
			FailureIdentity: sql.NullString{String: fence.FailureIdentity, Valid: true},
		})
		if updateErr != nil {
			return fmt.Errorf("store: dismiss session %q attention: %w", target, updateErr)
		}
		if before.DelegationFailureUnseen {
			dismissed, err := q.DismissDelegationFailure(ctx, sqlcgen.DismissDelegationFailureParams{
				ChildID: sql.NullString{String: target, Valid: true},
				Stamp:   sql.NullString{String: stamp, Valid: true},
			})
			if err != nil {
				return fmt.Errorf("store: dismiss session %q delegation failure: %w", target, err)
			}
			affected += dismissed
		}
		if affected == 0 {
			commit = store.SessionAttentionCommit{
				Before:  before,
				After:   before,
				Outcome: store.SessionAttentionOutcomeUnchanged,
			}
			return nil
		}
		after, readErr := getSessionAttention(ctx, exec, target)
		if readErr != nil {
			return readErr
		}
		commit = store.SessionAttentionCommit{Before: before, After: after, Outcome: globalDBStatusDismissed}
		return nil
	})
	return commit, err
}

func (g *SessionRepo) RaiseDelegationFailure(
	ctx context.Context,
	sessionID string,
) (store.SessionAttentionCommit, error) {
	var commit store.SessionAttentionCommit
	if err := g.checkReady(ctx, "raise delegation failure"); err != nil {
		return commit, err
	}
	err := g.withImmediateTransaction(ctx, "raise delegation failure", func(exec globalSQLExecutor) error {
		affected, err := sqlcgen.New(exec).RaiseDelegationFailure(ctx, sql.NullString{String: sessionID, Valid: true})
		if err != nil {
			return fmt.Errorf("store: raise session %q delegation failure: %w", sessionID, err)
		}
		commit.Outcome = store.SessionAttentionOutcomeUnchanged
		if affected > 0 {
			commit.Outcome = "delegation-failed"
		}
		commit.After, err = getSessionAttention(ctx, exec, sessionID)
		return err
	})
	return commit, err
}

// AttentionTargets captures membership and occurrence revisions before any batch write.
func (g *SessionRepo) AttentionTargets(
	ctx context.Context,
	profile, workspace, root string,
	ids []string,
) (targets []store.AttentionTarget, err error) {
	if err := g.checkReady(ctx, "read session attention targets"); err != nil {
		return nil, err
	}
	if root == "" {
		return attentionTargets(ctx, g.readQueries, profile, workspace, ids)
	}
	// Read the projected family and its occurrence fences from one snapshot.
	tx, err := g.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("store: begin attention family read: %w", err)
	}
	defer func() { err = errors.Join(err, rollbackTx(tx, "read attention family")) }()
	q := sqlcgen.New(tx)
	roots, err := attentionTargets(ctx, q, profile, workspace, []string{root})
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, store.ErrSessionNotFound
	}
	workspace = roots[0].WorkspaceID
	members, err := archiveTreeMembers(
		ctx,
		tx,
		&store.SessionInfo{ID: root, ProfileID: profile, WorkspaceID: workspace},
	)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, store.ErrSessionNotFound
	}
	family := make([]string, 0, len(members))
	for _, member := range members {
		family = append(family, member.SessionID)
	}
	return attentionTargets(ctx, q, profile, workspace, family)
}

func attentionTargets(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, workspace string,
	ids []string,
) ([]store.AttentionTarget, error) {
	raw, err := subagentIDsJSON(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.SessionAttentionTargets(
		ctx,
		sqlcgen.SessionAttentionTargetsParams{ProfileID: profile, Workspace: workspace, Ids: raw},
	)
	if err != nil {
		return nil, fmt.Errorf("store: read session attention targets: %w", err)
	}
	out := make([]store.AttentionTarget, 0, len(rows))
	for _, r := range rows {
		out = append(
			out,
			store.AttentionTarget{
				ID:                r.ID,
				ProfileID:         profile,
				WorkspaceID:       r.WorkspaceID,
				AttentionRevision: r.AttentionRevision,
				BlockerRevision:   r.BlockerRevision,
			},
		)
	}
	return out, nil
}
