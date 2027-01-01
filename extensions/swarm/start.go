package swarm

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"strings"
	"unicode/utf8"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	planFields = "Use only title, objective_line and groups. Each group must be an object with name and title. " +
		"Omit swarm_id from plan and add calls."
	planStep = "Call ext__swarm__plan alone. " + planFields +
		" Wait for the plan result before you call ext__swarm__add."
)

type startInput struct {
	team              *contracts.AgentInstanceTeam
	LandingWorktreeID string `json:"landing_worktree_id,omitempty"`
	Objective         string `json:"objective"`
	Title             string `json:"title,omitempty"`
	RequestID         string `json:"request_id"`
}

type limits struct {
	LiveMembers int    `json:"live_members"`
	SpendTokens *int64 `json:"spend_tokens"`
	Helpers     bool   `json:"helpers"`
}

type startResult struct {
	LandingWorktreeID string `json:"landing_worktree_id,omitempty"`
	SwarmID           string `json:"swarm_id"`
	State             string `json:"state"`
	Lead              string `json:"lead"`
	Limits            limits `json:"limits"`
	Existing          bool   `json:"existing,omitempty"`
	NextStep          string `json:"next_step,omitempty"`
}

type startIntent struct {
	instanceLed bool
	startResult
	expectedKey *string
}

func (p *provider) start(ctx context.Context, c call, in startInput) (startResult, error) {
	if c.caller.Kind != callerSession || c.caller.SessionID == "" {
		return startResult{}, forbidden("an agent session")
	}
	if err := validateStart(in); err != nil {
		return startResult{}, err
	}
	unlock, err := p.intents.lock(ctx, "start\x00"+c.workspace+"\x00"+c.caller.SessionID)
	if err != nil {
		return startResult{}, err
	}
	defer unlock()
	saved, readErr := existingStart(ctx, c.db, c, in)
	if readErr == nil {
		if saved.State != stateStarting {
			return saved.replay(ctx, c)
		}
		// A retry cannot change the checkout of a reserved start.
		in.LandingWorktreeID = saved.LandingWorktreeID
	} else if !errors.Is(readErr, sql.ErrNoRows) {
		return startResult{}, readErr
	}
	if in.LandingWorktreeID != "" {
		var facts contracts.WorktreesGetResult
		if err := c.host.Request(
			ctx,
			sdk.HostAPIMethodWorktreesGet,
			contracts.WorktreesGetParams{
				WorkspaceID:         c.workspace,
				WorktreeID:          in.LandingWorktreeID,
				LandingInvocationID: c.invocation,
			},
			&facts,
		); err != nil {
			return startResult{}, err
		}
		if facts.ID != in.LandingWorktreeID {
			return startResult{}, invalid("landing_worktree_id", "select a ready managed worktree in this workspace")
		}
	}
	var lead contracts.SessionStatus
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target(c, c.caller.SessionID), &lead); err != nil {
		return startResult{}, err
	}
	in.team = lead.InstanceTeam
	var intent startIntent
	err = c.db.write(ctx, func(tx *sql.Tx) error {
		var err error
		intent, err = reserveStart(ctx, tx, c, in)
		return err
	})
	if err != nil || intent.State != stateStarting {
		return intent.startResult, err
	}
	if err := annotateLead(ctx, c, intent); err != nil {
		return startResult{}, err
	}
	baseline, err := readUsageBaseline(ctx, c, c.caller.SessionID)
	if err != nil {
		return startResult{}, err
	}
	if err := c.db.write(ctx, func(tx *sql.Tx) error {
		return openSwarm(ctx, tx, intent.SwarmID, c.caller.SessionID, baseline)
	}); err != nil {
		return startResult{}, err
	}
	intent.State = stateOpen
	if in.team != nil {
		intent.Limits.LiveMembers = min(intent.Limits.LiveMembers, in.team.Limit)
	}
	// A group must exist before add can reference it. A replay can already have a plan.
	if !intent.Existing {
		intent.NextStep = planStep
	}
	return intent.startResult, nil
}

func (s *startIntent) replay(ctx context.Context, c call) (startResult, error) {
	if !s.instanceLed || s.State == stateFinished {
		return s.startResult, nil
	}
	var lead contracts.SessionStatus
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStatus, target(c, c.caller.SessionID), &lead); err != nil {
		return startResult{}, err
	}
	if lead.InstanceTeam != nil {
		s.Limits.LiveMembers = min(s.Limits.LiveMembers, lead.InstanceTeam.Limit)
	}
	return s.startResult, nil
}

const maxObjectiveBytes = 8 * 1024

func validateStart(in startInput) error {
	if err := requireRequestID(in.RequestID); err != nil {
		return err
	}
	if strings.TrimSpace(in.Objective) == "" {
		return invalid("objective", "provide the operator objective")
	}
	if len(in.Objective) > maxObjectiveBytes {
		return tooLarge("objective", "bytes", maxObjectiveBytes, len(in.Objective))
	}
	if utf8.RuneCountInString(in.Title) > 80 {
		return invalid("title", "use up to 80 characters")
	}
	return nil
}

func existingStart(ctx context.Context, tx rowQuery, c call, in startInput) (startIntent, error) {
	var result startIntent
	const selectStart = `SELECT id, state, instance_led, limit_live_members, limit_spend_tokens,
		helpers_enabled, expected_annotation_key, landing_worktree_id FROM swarms WHERE lead_session_id = ? AND `
	sessionID := c.caller.SessionID
	query := func(predicate string, args ...any) error {
		return tx.QueryRowContext(ctx, selectStart+predicate, append([]any{sessionID}, args...)...).Scan(
			&result.SwarmID, &result.State, &result.instanceLed, &result.Limits.LiveMembers, &result.Limits.SpendTokens,
			&result.Limits.Helpers, &result.expectedKey, &result.LandingWorktreeID,
		)
	}
	result.Lead = roleLead
	if err := query("request_id = ?", in.RequestID); !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	if err := query("state <> 'finished'"); !errors.Is(err, sql.ErrNoRows) {
		result.Existing = true
		return result, err
	}
	return result, sql.ErrNoRows
}

func reserveStart(ctx context.Context, tx *sql.Tx, c call, in startInput) (startIntent, error) {
	result, err := existingStart(ctx, tx, c, in)
	if !errors.Is(err, sql.ErrNoRows) {
		return result, err
	}
	sessionID := c.caller.SessionID
	a, err := lookupSession(ctx, tx, sessionID)
	if err != nil {
		return result, err
	}
	if a.role == roleMember || a.role == roleHelper {
		var lead string
		err := tx.QueryRowContext(ctx, "SELECT lead_session_id FROM swarms WHERE id = ?", a.swarmID).Scan(&lead)
		if err != nil {
			return result, err
		}
		return result, failure("already_in_swarm", "The session already belongs to a swarm.",
			details{"lead_session_id": lead})
	}
	if a.role == roleLead {
		result.expectedKey = &a.swarmID
	}
	return insertStart(ctx, tx, c, in, result.expectedKey)
}

func insertStart(ctx context.Context, tx *sql.Tx, c call, in startInput, expected *string) (startIntent, error) {
	defaults, err := startSettings(ctx, tx, in.team != nil)
	if err != nil {
		return startIntent{}, err
	}
	result := startIntent{
		State: stateStarting, Lead: roleLead, Limits: defaults.limits(), LandingWorktreeID: in.LandingWorktreeID,
		expectedKey: expected,
	}
	for {
		result.SwarmID = newSwarmID()
		var inserted string
		err := tx.QueryRowContext(
			ctx,
			`INSERT INTO swarms (
			id, workspace_id, lead_session_id, objective, title, state, request_id, expected_annotation_key,
			limit_live_members, limit_spend_tokens, helpers_enabled, stall_minutes, landing_worktree_id, instance_led
		) VALUES (?, ?, ?, ?, ?, 'starting', ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING RETURNING id`,
			result.SwarmID,
			c.workspace,
			c.caller.SessionID,
			in.Objective,
			firstNonempty(in.Title, defaultTitle(in.Objective)),
			in.RequestID,
			expected,
			defaults.LiveMembers,
			defaults.SpendTokens,
			defaults.Helpers,
			defaults.StallMinutes, in.LandingWorktreeID, in.team != nil,
		).Scan(&inserted)
		if !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
	}
}

func newSwarmID() string {
	var bytes [4]byte
	rand.Read(bytes[:])
	return "sw_" + strings.ToLower(base32.StdEncoding.EncodeToString(bytes[:])[:5])
}

func defaultTitle(objective string) string {
	chars := []rune(objective)
	return string(chars[:min(60, len(chars))])
}

func annotateLead(ctx context.Context, c call, intent startIntent) error {
	tools, err := memberTools()
	if err != nil {
		return err
	}
	_, err = c.host.AnnotateSession(ctx, contracts.SessionsAnnotateParams{
		InvocationID:         c.invocation,
		ExpectKey:            intent.expectedKey,
		RequireChildEligible: true,
		RequiredChildTools:   tools,
		Annotation: &contracts.SessionAnnotationPayload{
			Namespace: Name,
			Key:       intent.SwarmID,
			Kind:      roleLead,
			Name:      roleLead,
		},
	})
	code, namespace := hostError(err)
	switch code {
	case "annotation_conflict":
		if namespace == "" {
			rows, listErr := annotatedSessions(ctx, c, intent.SwarmID)
			if listErr != nil {
				return listErr
			}
			if row, ok := rows[c.caller.SessionID]; ok && row.Annotation.Kind == roleLead {
				return nil
			}
			namespace = Name
		}
		err = failure("session_annotated_by_other", "The session already has a conflicting annotation.",
			details{"namespace": namespace})
	case codeParentPolicyRestricted:
		err = failure(code, "Start the swarm in a session the operator started.", nil)
	default:
		refusal := instanceRefusal(code, err)
		if refusal == nil {
			return err
		}
		err = refusal
	}
	_, cleanupErr := c.db.ExecContext(ctx, "DELETE FROM swarms WHERE id = ? AND state = 'starting'", intent.SwarmID)
	return errors.Join(err, cleanupErr)
}

func openSwarm(ctx context.Context, tx *sql.Tx, id, leadSession string, baseline usageBaseline) error {
	opened, err := tx.ExecContext(ctx, "UPDATE swarms SET state = 'open' WHERE id = ? AND state = 'starting'", id)
	if err != nil {
		return err
	}
	count, err := opened.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO members (swarm_id, name, kind, session_id, state,
		usage_baseline_tokens, usage_baseline_cost, usage_baseline_currency)
		VALUES (?, 'lead', 'lead', ?, 'live', ?, ?, ?)`, id, leadSession, baseline.tokens, baseline.cost, baseline.currency)
	if err != nil {
		return err
	}
	if err := claimLeadFacts(ctx, tx, id); err != nil {
		return err
	}
	return appendSystemMessage(ctx, tx, id, "Swarm started.")
}
