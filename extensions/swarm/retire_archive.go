package swarm

import (
	"context"
	"fmt"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func archiveMemberSession(ctx context.Context, c call, id string) (string, error) {
	reason, _, err := archiveSessionTime(ctx, c, id)
	return reason, err
}

// archiveSessionTime also returns the time of the archive. A repeated archive keeps the first time.
func archiveSessionTime(ctx context.Context, c call, id string) (string, *time.Time, error) {
	var result contracts.SessionStatus
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, contracts.SessionArchiveParams{
		WorkspaceID: c.workspace, SessionID: id, Processes: "terminate",
	}, &result)
	if err == nil {
		return "", result.ArchivedAt, nil
	}
	code, _ := hostError(err)
	if !incompleteProcessCleanup(code) {
		return "", nil, fmt.Errorf("archive member %s with process cleanup: %w", id, err)
	}
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, target(c, id), &result); err != nil {
		return code, nil, fmt.Errorf("archive member %s after process cleanup refusal: %w", id, err)
	}
	return code, result.ArchivedAt, nil
}

const (
	cleanupUnsupported = "processes_unsupported"
	cleanupIncomplete  = "processes_capture_incomplete"
)

// A shared helper can leave processes in the parent's checkout even after the helper retires.
func retainAfterCleanup(
	ctx context.Context,
	db *swarmStore,
	id string,
	m *lifecycleMember,
) (retirementWorktree, error) {
	if incompleteProcessCleanup(m.keptReason) {
		return retirementWorktree{Path: m.path, KeptReason: m.keptReason}, nil
	}
	if m.workspaceMode != checkoutOwn || m.worktreeID == "" {
		return retirementWorktree{}, nil
	}
	var reason string
	err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT worktree_kept_reason FROM members
		WHERE swarm_id = ? AND worktree_id = ? AND worktree_kept_reason IN (?, ?) ORDER BY rowid LIMIT 1), '')`,
		id, m.worktreeID, cleanupUnsupported, cleanupIncomplete).Scan(&reason)
	return retirementWorktree{Path: m.path, KeptReason: reason}, err
}

func retireMissingMember(ctx context.Context, c call, id string, m memberCheck) error {
	current, err := readLifecycleMember(ctx, c.db, id, m.name)
	if err != nil || current.state != stateLive || current.kind == roleLead {
		return err
	}
	if current.sessionID != m.sessionID {
		return nil
	}
	current.step = retireArchived
	current.state = stateRetiring
	// A shared helper can hold the only warning about processes in its parent's checkout.
	incomplete := incompleteProcessCleanup(current.keptReason)
	if !incomplete {
		current.keptReason = externalRetirementReason
	}
	// The session is already gone or archived. Journal that progress before cascading to helpers.
	updated, err := c.db.ExecContext(ctx, `UPDATE members SET state = 'retiring', retire_step = ?,
		worktree_kept_reason = CASE WHEN ? OR (workspace_mode = 'own' AND worktree_path <> '') THEN ? END
		WHERE swarm_id = ? AND name = ? AND state = 'live' AND session_id = ?`,
		current.step, incomplete, current.keptReason, id, current.name, m.sessionID)
	if err != nil {
		return err
	}
	if count, err := updated.RowsAffected(); err != nil || count == 0 {
		return err
	}
	_, err = retireMember(ctx, c, id, current, "")
	return err
}

func incompleteProcessCleanup(reason string) bool {
	return reason == cleanupUnsupported || reason == cleanupIncomplete
}

func cleanupWarnings(reason string) []string {
	if !incompleteProcessCleanup(reason) {
		return nil
	}
	return []string{
		"This host cannot verify process termination. Stop any remaining member processes before removing its working copy.",
	}
}
