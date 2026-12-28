package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// Always acquire controls before lifecycle. Nested operations use the locks of their caller.
func lockMemberControl(ctx context.Context, c call, a actor) (func(), error) {
	release, err := c.db.controls.lock(ctx, a.swarmID)
	if err != nil {
		return nil, err
	}
	unlock, err := c.db.lockLifecycle(ctx, a.swarmID)
	if err != nil {
		release()
		return nil, err
	}
	both := func() { unlock(); release() }
	if err := a.checkSession(ctx, c.db); err != nil {
		both()
		return nil, err
	}
	return both, nil
}

// A competing restart can still be reading the checkout when this caller arrives.
// Remember the last journal ID so a switch during the lock wait also counts as a conflict,
// also when a later restart failed.
func lockRestartTarget(ctx context.Context, c call, a actor, name, request string) (func(), error) {
	seen := int64(-1)
	check := func() error {
		var id int64
		var owner, key, state string
		err := c.db.QueryRowContext(ctx, `SELECT id, requested_by, json_extract(request_json, '$.request_id'), state
			FROM member_restarts
			WHERE swarm_id = ?1 AND member_name = ?2
			AND NOT EXISTS (SELECT 1 FROM member_restarts WHERE swarm_id = ?1 AND requested_by = ?3 AND request_id = ?4)
			AND (?5 < 0 OR id > ?5 AND state <> 'failed')
			ORDER BY id DESC LIMIT 1`, a.swarmID, name, a.name, request, seen).
			Scan(&id, &owner, &key, &state)
		if errors.Is(err, sql.ErrNoRows) {
			seen = 0
			return nil
		}
		if err != nil {
			return err
		}
		if state == restartRunning || seen >= 0 {
			if owner != a.name && (request != "" || a.role == roleMember) {
				return forbidden(restartAuthority)
			}
			return restartConflict(name, key)
		}
		seen = id
		return nil
	}
	if err := check(); err != nil {
		return nil, err
	}
	unlock, err := lockMemberControl(ctx, c, a)
	if err != nil {
		return nil, err
	}
	if err := check(); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func checkRestartConflict(ctx context.Context, q rowQuery, id, name string) error {
	var key string
	err := q.QueryRowContext(ctx, `SELECT json_extract(request_json, '$.request_id') FROM member_restarts
		WHERE swarm_id = ? AND member_name = ? AND state = 'running'`, id, name).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return restartConflict(name, key)
}

func restartConflict(name, key string) error {
	return failure(
		"restart_in_progress",
		fmt.Sprintf("A restart of %s is not finished. Call ext__swarm__restart again with request_id %q.", name, key),
		details{fieldName: name, "request_id": key},
	)
}

func reconcileCurrentMember(
	ctx context.Context,
	c call,
	id string,
	m memberCheck,
	row contracts.AnnotatedSessionSummary,
) error {
	retiring := m.kind != roleLead && (m.state == stateRetiring || row.ID == "" || row.Archived)
	if retiring {
		release, err := c.db.controls.lock(ctx, id)
		if err != nil {
			return err
		}
		defer release()
	}
	unlock, err := c.db.lockLifecycle(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	var current bool
	err = c.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM members
		WHERE swarm_id = ?1 AND name = ?2 AND session_id = ?3
		AND NOT EXISTS(SELECT 1 FROM member_restarts WHERE swarm_id = ?1 AND member_name = ?2 AND state = 'running'))`,
		id, m.name, m.sessionID).
		Scan(&current)
	if err != nil || !current {
		return err
	}
	if retiring {
		if _, err := settleRestart(ctx, c, id, m.name, true); err != nil {
			return err
		}
	}
	return reconcileMember(ctx, c, id, m, row)
}

func protectRestartChild(ctx context.Context, c call, row contracts.AnnotatedSessionSummary) (bool, error) {
	var owned, late bool
	err := c.db.QueryRowContext(ctx, `SELECT COUNT(*) > 0,
		COUNT(*) FILTER (WHERE child_name=?2 AND state='failed' AND session_id IS NULL AND child_archived=1)>0
		FROM member_restarts WHERE swarm_id = ?1 AND (child_name = ?2 OR session_id = ?3 OR previous_session_id = ?3)`,
		row.Annotation.Key, row.Annotation.Name, row.ID).Scan(&owned, &late)
	if err == nil && late && !row.Archived {
		return true, repairLateRestartChild(ctx, c, row)
	}
	if err != nil || owned || !strings.Contains(row.Annotation.Name, "#") {
		return owned, err
	}
	if !row.Archived {
		_, _, err = archiveRestartSession(ctx, c, row.ID)
		if isMissingWakeSession(err) {
			err = nil
		}
	}
	return true, err
}
