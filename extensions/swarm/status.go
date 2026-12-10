package swarm

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	activityWorking = "working"
	activityFailed  = "failed"
	activityStopped = "stopped"
)

type statusInput struct {
	SwarmID string `json:"swarm_id,omitempty"`
}

type listInput struct {
	State   string `json:"state,omitempty"`
	SwarmID string `json:"swarm_id,omitempty"`
}

type counts struct {
	Live          int `json:"live"`
	Working       int `json:"working"`
	StandingBy    int `json:"standing_by"`
	NeedsOperator int `json:"needs_operator"`
	Retired       int `json:"retired"`
}

type swarmSummary struct {
	SwarmID       string `json:"swarm_id"`
	Title         string `json:"title"`
	State         string `json:"state"`
	LeadSessionID string `json:"lead_session_id"`
	Counts        counts `json:"counts"`
}

type statusResult struct {
	swarmSummary
	PauseCause    string           `json:"pause_cause,omitempty"`
	Stalled       bool             `json:"stalled"`
	Objective     string           `json:"objective"`
	ObjectiveLine string           `json:"objective_line"`
	Groups        []group          `json:"groups"`
	Limits        limits           `json:"limits"`
	Members       []memberSummary  `json:"members"`
	Assignments   assignmentCounts `json:"assignments"`
	Wakes         wakeCounts       `json:"wakes"`
	Usage         usage            `json:"usage"`
	KeptWorktrees []keptWorktree   `json:"kept_worktrees"`
	createdAt     string
	finalSummary  string
	stalledSince  string
	lastMessageAt string
	spendSince    string
}

type listResult struct {
	Swarms []swarmSummary `json:"swarms"`
}

type assignment struct {
	Title string `json:"title"`
	State string `json:"state"`
}

type assignmentCounts struct {
	Total    int `json:"total"`
	Finished int `json:"finished"`
}

type wakeCounts struct {
	Outstanding int    `json:"outstanding"`
	Held        int    `json:"held"`
	Refused     int    `json:"refused"`
	Lost        int    `json:"lost"`
	LastRefusal string `json:"last_refusal,omitempty"`
}

type usage struct {
	TotalTokens    int64    `json:"total_tokens"`
	Complete       bool     `json:"complete"`
	MissingMembers []string `json:"missing_members,omitempty"`
	cost           float64
	costCurrency   string
}

type keptWorktree struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Reason     string `json:"reason"`
	worktreeID string
	sessionID  string
}

type memberSummary struct {
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	State           string   `json:"state"`
	AddedBy         string   `json:"added_by,omitempty"`
	Group           string   `json:"group,omitempty"`
	SessionID       string   `json:"session_id,omitempty"`
	Activity        string   `json:"activity,omitempty"`
	BlockedOn       []string `json:"blocked_on,omitempty"`
	OperatorStopped bool     `json:"operator_stopped,omitempty"`
	blockedText     string
	pending         int
	providerError   string
	lastTurnAt      string
	addStartedMS    int64
	retiredAt       *string
	briefSeq        int64
	worktreeID      string
	branch          string
	lastMessageSeq  int64
	lastMessage     string
	reportedAhead   *int
	Runtime         *contracts.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	Assignment      *assignment                              `json:"assignment,omitempty"`
	Uncommitted     *int                                     `json:"uncommitted,omitempty"`
}

func status(ctx context.Context, c call, input statusInput) (statusResult, error) {
	a, err := c.actor(ctx)
	if err != nil {
		return statusResult{}, err
	}
	id, err := resolveSwarm(a, input.SwarmID)
	if err != nil {
		return statusResult{}, err
	}
	summary, err := refreshStatus(ctx, c, id)
	if err != nil {
		slog.WarnContext(ctx, "Could not refresh swarm status", "swarm_id", id, "error", err)
	}
	r, err := readStatus(ctx, c.db, id)
	if err != nil {
		return statusResult{}, err
	}
	r.Usage = usageForStatus(summary, r.Members)
	if r.State == stateFinished && len(r.KeptWorktrees) == 0 {
		return r, nil
	}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		if r.State == stateFinished {
			slog.WarnContext(ctx, "Could not refresh kept swarm worktrees", "swarm_id", id, "error", err)
			return r, nil
		}
		return statusResult{}, err
	}
	r.KeptWorktrees = slices.DeleteFunc(r.KeptWorktrees, func(wt keptWorktree) bool {
		return removedKeptWorktree(ctx, c, wt, catalog[wt.sessionID])
	})
	if r.State == stateFinished {
		return r, nil
	}
	r.applySessionActivity(catalog)
	r.Counts.NeedsOperator = operatorAttention(r).count
	return r, nil
}

func (r *statusResult) applySessionActivity(catalog map[string]contracts.AnnotatedSessionSummary) {
	if r.State == stateFinished {
		return
	}
	for i := range r.Members {
		m := &r.Members[i]
		if m.State != stateLive {
			continue
		}
		if row, ok := catalog[m.SessionID]; ok && row.Annotation.Key == r.SwarmID {
			m.Activity = activity(row)
			m.pending = row.Pending.Questions + row.Pending.Approvals
			m.providerError = row.LastProviderError
			m.OperatorStopped = m.OperatorStopped || row.StoppedBy == stopActorHuman && row.Activity == activityStopped
		}
		if m.Kind != roleLead {
			r.Counts.countActivity(m.Activity)
		}
	}
}

func loadBlockedOn(members []memberSummary) {
	roster := make([]wakeTarget, 0, len(members))
	for _, m := range members {
		if m.State == stateLive {
			roster = append(roster, wakeTarget{name: m.Name, group: m.Group, state: m.State})
		}
	}
	for i := range members {
		m := &members[i]
		if m.blockedText != "" && m.State == stateLive {
			refs := parseReferences(m.blockedText, actor{name: m.Name, role: m.Kind}, roster, false)
			for _, target := range refs.targets {
				m.BlockedOn = append(m.BlockedOn, target.name)
			}
		}
	}
}

func removedKeptWorktree(ctx context.Context, c call, wt keptWorktree, row contracts.AnnotatedSessionSummary) bool {
	// A deleted session also loses the ownership receipt needed for this read.
	if !row.Archived || wt.worktreeID == "" {
		return false
	}
	var result contracts.WorktreesGetResult
	err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
		WorkspaceID: c.workspace, WorktreeID: wt.worktreeID,
	}, &result)
	code, _ := hostError(err)
	return code == codeWorktreeNotFound
}

func refreshStatus(ctx context.Context, c call, id string) (usageCheck, error) {
	unlock, err := c.db.lockLifecycle(ctx, id)
	if err != nil {
		return usageCheck{}, err
	}
	defer unlock()
	if _, err := messageSwarmState(ctx, c.db, id); err != nil {
		return usageCheck{}, err
	}
	summary, err := readSwarmUsage(ctx, c, id)
	if err == nil {
		err = checkSpendLimit(ctx, c, id, &summary.totalTokens)
	}
	return summary, errors.Join(err, refreshWakeStatuses(ctx, c, id, ""), sendWakeNotice(ctx, c, id, time.Now()))
}

func (c *counts) countActivity(current string) {
	switch current {
	case activityWorking:
		c.Working++
	case "standing_by":
		c.StandingBy++
	}
}

func activity(row contracts.AnnotatedSessionSummary) string {
	if row.Pending.Questions+row.Pending.Approvals > 0 {
		return "needs_operator"
	}
	if row.Activity == "idle" {
		return "standing_by"
	}
	return row.Activity
}

func annotatedSessions(ctx context.Context, c call, id string) (map[string]contracts.AnnotatedSessionSummary, error) {
	rows := make(map[string]contracts.AnnotatedSessionSummary)
	q := contracts.SessionsListParams{
		Workspace:  c.workspace,
		Archive:    "include",
		Annotation: &contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
	}
	for {
		page, err := c.host.ListAnnotatedSessions(ctx, q)
		if err != nil {
			return nil, err
		}
		for i := range page.Sessions {
			row := &page.Sessions[i]
			rows[row.ID] = *row
		}
		if page.Complete {
			return rows, nil
		}
		if page.NextCursor == "" || page.NextCursor == q.Cursor {
			return nil, errors.New("swarm session catalog did not advance")
		}
		q.Cursor = page.NextCursor
	}
}

func list(ctx context.Context, c call, input listInput) (result listResult, err error) {
	if input.State != "" && input.State != stateOpen && input.State != statePaused && input.State != stateFinished {
		return result, invalid("state", "use open, paused, or finished")
	}
	entries, err := listSwarms(ctx, c.db, input)
	if err != nil {
		return result, err
	}
	if input.SwarmID != "" && len(entries) == 0 && input.State == "" {
		return result, swarmNotFound()
	}
	if input.State != stateFinished && len(entries) > 0 {
		catalog, err := annotatedSessions(ctx, c, input.SwarmID)
		if err != nil {
			return result, err
		}
		for i := range entries {
			if entries[i].State == stateFinished {
				continue
			}
			r, err := readStatus(ctx, c.db, entries[i].SwarmID)
			if err != nil {
				return result, err
			}
			r.applySessionActivity(catalog)
			r.Counts.NeedsOperator = operatorAttention(r).count
			entries[i].Counts = r.Counts
		}
	}

	result.Swarms = entries
	return result, nil
}

func swarmNotFound() error {
	return failure("swarm_not_found", "Swarm not found in this workspace and profile.", nil)
}
