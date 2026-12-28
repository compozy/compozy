package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	worktreeDirty        = "worktree_dirty_requires_force"
	worktreeUnmerged     = "worktree_unmerged"
	worktreeUnpushed     = "worktree_unpushed_requires_force"
	worktreeSafetyFailed = "worktree_safety_check_failed"
	worktreeActive       = "worktree_session_active"
	worktreeBound        = "worktree_session_bound"
)

func journalOrphanCheckout(ctx context.Context, c call, row, parent contracts.AnnotatedSessionSummary) error {
	if parent.ID == "" || row.WorktreeID == "" || row.WorktreeID == parent.WorktreeID {
		return nil
	}
	target, err := landingTarget(ctx, c, row.Annotation.Key, parent.ID)
	if err != nil || target.WorktreeID == row.WorktreeID {
		return err
	}
	_, err = c.db.ExecContext(ctx, `INSERT OR IGNORE INTO orphan_checkout_cleanup
		(session_id, workspace_id, worktree_id, landing_session_id) VALUES (?, ?, ?, ?)`,
		row.ID, c.workspace, row.WorktreeID, parent.ID)
	if err != nil {
		return fmt.Errorf("journal orphan checkout for session %s: %w", row.ID, err)
	}
	return nil
}

func reconcileOrphanCheckout(ctx context.Context, c call, row, parent contracts.AnnotatedSessionSummary) error {
	if err := journalOrphanCheckout(ctx, c, row, parent); err != nil {
		return err
	}
	var worktree, landing, disposition string
	err := c.db.QueryRowContext(ctx, `SELECT worktree_id, landing_session_id, disposition
		FROM orphan_checkout_cleanup WHERE workspace_id = ? AND session_id = ?`, c.workspace, row.ID).
		Scan(&worktree, &landing, &disposition)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read orphan checkout for session %s: %w", row.ID, err)
	}
	if disposition != "" || row.Archived && worktree == "" {
		return nil
	}
	if !row.Archived {
		var reply struct{}
		if err := c.host.Request(
			ctx,
			sdk.HostAPIMethodSessionsStop,
			target(c, row.ID),
			&reply,
		); err != nil &&
			!isMissingWakeSession(err) {
			return err
		}
	}
	warning, err := archiveMemberSession(ctx, c, row.ID)
	if isMissingWakeSession(err) {
		// Owner identity can no longer be verified, so the checkout remains.
		warning, err = "session_unavailable", nil
	}
	if err != nil {
		return fmt.Errorf("archive orphan session %s: %w", row.ID, err)
	}
	if warning != "" {
		return settleOrphanCheckout(ctx, c, row.ID, warning)
	}
	if worktree == "" {
		return nil
	}
	removed, err := removeRetiredCheckout(ctx, c, row.Annotation.Key, worktree, landing)
	if removed {
		return settleOrphanCheckout(ctx, c, row.ID, "removed")
	}
	code, _ := hostError(err)
	switch code {
	case worktreeDirty, worktreeUnmerged, worktreeUnpushed,
		worktreeActive, worktreeBound, worktreeSafetyFailed:
		return settleOrphanCheckout(ctx, c, row.ID, code)
	}
	if err == nil {
		err = errors.New("host did not remove the orphan checkout")
	}
	return err
}

func settleOrphanCheckout(ctx context.Context, c call, sessionID, disposition string) error {
	_, err := c.db.ExecContext(ctx, `UPDATE orphan_checkout_cleanup SET disposition = ?
		WHERE session_id = ?`, disposition, sessionID)
	if err != nil {
		return fmt.Errorf("record orphan checkout outcome for session %s: %w", sessionID, err)
	}
	if disposition != "removed" {
		slog.WarnContext(ctx, "Swarm kept an orphan member checkout", "session_id", sessionID, "reason", disposition)
	}
	return nil
}

// Retry the durable journal even when the original annotation is no longer
// returned. Only an authoritative, complete workspace catalog reaches here.
func replayOrphanCheckouts(ctx context.Context, c call, catalog map[string]contracts.AnnotatedSessionSummary) error {
	ids, err := retentionStrings(ctx, c.db, `SELECT session_id FROM orphan_checkout_cleanup
		WHERE workspace_id = ? AND disposition = '' ORDER BY session_id`, c.workspace)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		var worktree, landing string
		err := c.db.QueryRowContext(ctx, `SELECT worktree_id, landing_session_id
			FROM orphan_checkout_cleanup WHERE session_id = ?`, id).Scan(&worktree, &landing)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		row, ok := catalog[id]
		parent := catalog[landing]
		if !ok || !row.CreatedByExtension || row.Annotation.Kind != roleMember ||
			row.WorktreeID != worktree || row.ParentSessionID != landing || parent.ID == "" || parent.WorktreeID == worktree {
			result = errors.Join(result, settleOrphanCheckout(ctx, c, id, "ownership_unverified"))
			continue
		}
		result = errors.Join(result, reconcileOrphanCheckout(ctx, c, row, parent))
	}
	return result
}
