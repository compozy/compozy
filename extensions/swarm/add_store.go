package swarm

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func reserveAdd(ctx context.Context, tx *sql.Tx, sessionID string, input addInput) (addIntent, error) {
	a, err := lookupSession(ctx, tx, sessionID)
	if err != nil {
		return addIntent{}, err
	}
	if a.hasRoster() {
		state, err := messageSwarmState(ctx, tx, a.swarmID)
		if err != nil {
			return addIntent{}, err
		}
		if state == stateFinished {
			return addIntent{}, invalidState(state)
		}
	}
	switch a.role {
	case roleHelper:
		return addIntent{}, failure("limit_depth", "A helper cannot add another member.", nil)
	case roleLead, roleMember:
	default:
		return addIntent{}, forbidden("a swarm lead or member")
	}
	if a.role == roleMember {
		if err := checkRestartConflict(ctx, tx, a.swarmID, a.name); err != nil {
			return addIntent{}, err
		}
	}
	saved, err := findAdd(ctx, tx, a, input.RequestID)
	if !errors.Is(err, sql.ErrNoRows) {
		return saved, err
	}
	if a.memberState != stateLive {
		return addIntent{}, invalidState(a.memberState)
	}
	if err := validateAdd(input); err != nil {
		return addIntent{}, err
	}
	epoch, err := checkCapacity(ctx, tx, a)
	if err != nil {
		return addIntent{}, err
	}
	if err := checkAddName(ctx, tx, a.swarmID, input); err != nil {
		return addIntent{}, err
	}
	return insertAdd(ctx, tx, a, input, epoch)
}

func findAdd(ctx context.Context, tx rowQuery, a actor, requestID string) (addIntent, error) {
	intent := addIntent{actor: a}
	var requestJSON, runtimeJSON, path, base string
	err := tx.QueryRowContext(ctx, `SELECT name, state, add_step, request_json, epoch, COALESCE(session_id, ''),
		COALESCE(worktree_id, ''), COALESCE(worktree_path, ''), COALESCE(branch, ''), COALESCE(base_commit, ''),
		uncommitted_in_caller, grant_result, COALESCE(brief_seq, 0), COALESCE(runtime_json, 'null'),
		COALESCE(last_provider_error, '') FROM members WHERE swarm_id = ? AND added_by = ? AND request_id = ?`,
		a.swarmID, a.name, requestID).Scan(
		&intent.Name, &intent.state, &intent.step, &requestJSON, &intent.epoch, &intent.SessionID,
		&intent.worktreeID, &path, &intent.branch, &base, &intent.Uncommitted, &intent.Grant, &intent.BriefSeq,
		&runtimeJSON, &intent.failureCode)
	if err != nil {
		return intent, err
	}
	if path != "" {
		intent.Worktree = &contracts.SessionChildWorktreeInfo{
			ID: intent.worktreeID, Path: path, Branch: intent.branch, BaseCommit: base,
		}
	}
	return intent, errors.Join(
		json.Unmarshal([]byte(requestJSON), &intent.input),
		json.Unmarshal([]byte(runtimeJSON), &intent.runtime),
	)
}

func validateAdd(in addInput) error {
	if !validName(in.Name) {
		return invalidName(in.Name)
	}
	if strings.TrimSpace(in.Assignment) == "" || utf8.RuneCountInString(in.Assignment) > 120 {
		return invalid("assignment", "provide between 1 and 120 characters")
	}
	if strings.TrimSpace(in.Brief) == "" {
		return invalid("brief", "provide an assignment brief")
	}
	if len(in.Brief) > maxBrief {
		return tooLarge("brief", "bytes", maxBrief, len(in.Brief))
	}
	if in.Workspace != checkoutOwn && in.Workspace != checkoutShared {
		return invalid("workspace", "use own or shared")
	}
	if in.Runtime != nil && strings.TrimSpace(in.Runtime.Provider) == "" {
		return invalid("runtime.provider", "provide a runtime provider")
	}
	return nil
}

const maxBrief = 128 * 1024

func checkCapacity(ctx context.Context, tx *sql.Tx, a actor) (int, error) {
	var state string
	var epoch, limit, live, adding, lifetime int
	var helpers, instance bool
	err := tx.QueryRowContext(ctx, `SELECT s.state, s.epoch, s.limit_live_members, s.helpers_enabled,s.instance_led,
		COUNT(*) FILTER (WHERE m.kind <> 'lead' AND m.state = 'live'),
		COUNT(*) FILTER (WHERE m.kind <> 'lead' AND m.state = 'adding'),
		COUNT(*) FILTER (WHERE m.kind <> 'lead')
		FROM swarms s JOIN members m ON m.swarm_id = s.id WHERE s.id = ? GROUP BY s.id`, a.swarmID).
		Scan(&state, &epoch, &limit, &helpers, &instance, &live, &adding, &lifetime)
	if err != nil {
		return 0, err
	}
	if state != stateOpen {
		return 0, invalidState(state)
	}
	if a.role == roleMember && instance {
		return 0, instanceRefusal(codeChildDepth, nil)
	}
	if a.role == roleMember && !helpers {
		return 0, failure("helpers_disabled", "Helpers are disabled for this swarm.", nil)
	}
	if live+adding >= limit {
		return 0, failure("limit_live_members", "The swarm has no free member slots.",
			details{fieldLimit: limit, "live": live, "adding": adding})
	}
	if lifetime >= maxLifetimeMembers {
		return 0, failure(
			"limit_lifetime_members",
			"The swarm reached its lifetime member limit.",
			details{fieldLimit: maxLifetimeMembers},
		)
	}
	return epoch, nil
}

func checkAddName(ctx context.Context, tx *sql.Tx, id string, in addInput) error {
	var memberTaken, groupTaken, groupExists bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM members WHERE swarm_id = ? AND name = ?),
		EXISTS(SELECT 1 FROM groups WHERE swarm_id = ? AND name = ?),
		EXISTS(SELECT 1 FROM groups WHERE swarm_id = ? AND name = ?)`,
		id, in.Name, id, in.Name, id, in.Group).Scan(&memberTaken, &groupTaken, &groupExists)
	if err != nil {
		return err
	}
	if memberTaken || groupTaken {
		return failure("name_taken", "The name has already been used in this swarm.", details{fieldName: in.Name})
	}
	if in.Group != "" && !groupExists {
		return invalid("group", "use a group from the swarm plan")
	}
	return nil
}

func insertAdd(ctx context.Context, tx *sql.Tx, a actor, input addInput, epoch int) (addIntent, error) {
	input.Agent = firstNonempty(input.Agent, "swarm-member")
	raw, err := json.Marshal(input)
	if err != nil {
		return addIntent{}, err
	}
	kind := roleMember
	if a.role == roleMember {
		kind = roleHelper
	}
	intent := addIntent{Name: input.Name, actor: a, input: input, epoch: epoch, state: stateAdding}
	if input.Workspace == checkoutShared {
		intent.worktreeID, err = landingForChild(ctx, tx, a.swarmID, a.name)
		if err != nil {
			return addIntent{}, err
		}
	}
	if input.Workspace == checkoutOwn {
		var b [8]byte
		rand.Read(b[:])
		intent.worktreeID = "wt-" + hex.EncodeToString(b[:])
		intent.branch = "swarm/" + a.swarmID[3:] + "/" + input.Name
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO members (swarm_id, name, kind, added_by, state, request_id,
		request_json, epoch, group_name, assignment_title, workspace_mode, worktree_id, branch, add_started_ms)
		VALUES (?, ?, ?, ?, 'adding', ?, ?, ?, ?, ?, ?, ?, ?, CAST(unixepoch('subsec') * 1000 AS INTEGER))`,
		a.swarmID, input.Name, kind, a.name,
		input.RequestID, raw, epoch, input.Group, input.Assignment, input.Workspace, intent.worktreeID, intent.branch)
	return intent, err
}

func checkAddFence(ctx context.Context, q rowQuery, m *addIntent) error {
	var swarmState, memberState, parentState string
	var epoch int
	err := q.QueryRowContext(ctx, `SELECT s.state, s.epoch, m.state, p.state FROM members m
		JOIN swarms s ON s.id = m.swarm_id JOIN members p ON p.swarm_id = s.id AND p.name = m.added_by
		WHERE m.swarm_id = ? AND m.name = ?`, m.actor.swarmID, m.Name).
		Scan(&swarmState, &epoch, &memberState, &parentState)
	if err != nil {
		return err
	}
	if swarmState != stateOpen || epoch != m.epoch {
		return invalidState(swarmState)
	}
	if memberState != stateAdding {
		return invalidState(memberState)
	}
	if parentState != stateLive {
		return invalidState(parentState)
	}
	return nil
}

func journalChildAttempt(ctx context.Context, db *swarmStore, m *addIntent) error {
	runtime, err := json.Marshal(m.runtime)
	if err != nil {
		return err
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		if err := checkAddFence(ctx, tx, m); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET runtime_json = ?, add_step = ?
			WHERE swarm_id = ? AND name = ?`, runtime, addStepCreating, m.actor.swarmID, m.Name)
		return err
	})
}

func recordChild(ctx context.Context, c call, m *addIntent) error {
	baseline, err := readUsageBaseline(ctx, c, m.SessionID)
	if err != nil {
		return fmt.Errorf("record usage baseline for Swarm child %s: %w", m.SessionID, err)
	}
	var path, base string
	id, branch := m.worktreeID, m.branch
	if m.Worktree != nil {
		id, path, branch, base = m.Worktree.ID, m.Worktree.Path, m.Worktree.Branch, m.Worktree.BaseCommit
	}
	_, err = c.db.ExecContext(ctx, `UPDATE members SET session_id = ?, worktree_id = ?, worktree_path = ?,
		branch = ?, base_commit = ?, uncommitted_in_caller = ?, grant_result = ?, add_step = ?,
		usage_baseline_tokens = ?, usage_baseline_cost = ?, usage_baseline_currency = ?
		WHERE swarm_id = ? AND name = ?`,
		m.SessionID, id, path, branch, base, m.Uncommitted, m.Grant, addStepRecorded,
		baseline.tokens, baseline.cost, baseline.currency, m.actor.swarmID, m.Name)
	return err
}

func retireAdd(ctx context.Context, db *swarmStore, m *addIntent) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET state = 'canceled'
			WHERE idempotency_key = ? AND state IN ('pending', 'sending')`, m.promptKey()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE members SET state = 'retired', add_step = ?,
			retired_at = COALESCE(retired_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
			worktree_kept_reason = CASE WHEN workspace_mode = 'own' AND worktree_path <> ''
				THEN COALESCE(worktree_kept_reason, 'swarm_state') ELSE worktree_kept_reason END
			WHERE swarm_id = ? AND name = ?`, addStepRetired, m.actor.swarmID, m.Name)
		return err
	})
}
