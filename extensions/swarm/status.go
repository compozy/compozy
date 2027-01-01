package swarm

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	activityWorking    = "working"
	activityStandingBy = "standing_by"
	activityIdle       = "idle"
	activityFailed     = "failed"
	activityStopped    = "stopped"
)

type statusInput struct {
	SwarmID string `json:"swarm_id,omitempty"`
	Compact bool   `json:"compact,omitempty"`
}

type listInput struct {
	State   string `json:"state,omitempty"`
	SwarmID string `json:"swarm_id,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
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
	ReadOnly      bool   `json:"read_only,omitempty"`
}

type statusResult struct {
	Team              *contracts.AgentInstanceTeam `json:"team,omitempty"`
	instanceLed       bool
	LandingWorktreeID string `json:"landing_worktree_id,omitempty"`
	swarmSummary
	PauseCause    string           `json:"pause_cause,omitempty"`
	Stalled       bool             `json:"stalled"`
	Objective     *string          `json:"objective,omitempty"` // Set, unless the caller asks for a compact status.
	ObjectiveLine string           `json:"objective_line"`
	Groups        []group          `json:"groups"`
	Limits        limits           `json:"limits"`
	Members       []memberSummary  `json:"members"`
	Assignments   assignmentCounts `json:"assignments"`
	Result        *runResult       `json:"result,omitempty"`
	Wakes         wakeCounts       `json:"wakes"`
	Usage         usage            `json:"usage"`
	KeptWorktrees []keptWorktree   `json:"kept_worktrees"`
	locale        panelLanguage    // Set only on a view-local copy of the status.
	createdAt     string
	finishedAt    string
	finalSummary  string
	memberUsage   map[string]contracts.SessionUsage
	usageUnknown  bool // The last usage read failed, so Usage has the stored total.
	epoch         int64
	dismissed     map[needOccurrence]bool
	stalledSince  string
	lastMessageAt string
	spendSince    string
	waits         []waitEdge
	questions     []feedQuestion
	stops         map[string]stopFacts
	undelivered   []undeliveredMessage
	lead          *leadPresence
	run           runFacts
}

type listResult struct {
	Swarms     []swarmSummary `json:"swarms"`
	ReadOnly   bool           `json:"read_only,omitempty"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

type assignment struct {
	Title string     `json:"title"`
	State taskStatus `json:"state"`
	// Headline is the result in the words of the member.
	Headline string `json:"headline,omitempty"`
	// ReportedBy is "operator" when the CLI filed the report that finished the assignment.
	ReportedBy string `json:"reported_by,omitempty"`
}

type assignmentCounts struct {
	Total    int `json:"total"`
	Finished int `json:"finished"`
	// Closed counts the tasks that ended without a report.
	Closed int `json:"closed"`
}

type wakeCounts struct {
	Outstanding int    `json:"outstanding"`
	Held        int    `json:"held"`
	Refused     int    `json:"refused"`
	Lost        int    `json:"lost"`
	Failed      int    `json:"failed,omitempty"`
	LastRefusal string `json:"last_refusal,omitempty"`
}

type usage struct {
	TotalTokens    int64    `json:"total_tokens"`
	Complete       bool     `json:"complete"`
	MissingMembers []string `json:"missing_members,omitempty"`
	cost           float64
	costCurrency   string
	costEstimate   bool
}

type keptWorktree struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Reason     string `json:"reason"`
	worktreeID string
	sessionID  string
}

type memberSummary struct {
	Name                  string   `json:"name"`
	Kind                  string   `json:"kind"`
	State                 string   `json:"state"`
	AddedBy               string   `json:"added_by,omitempty"`
	Group                 string   `json:"group,omitempty"`
	SessionID             string   `json:"session_id,omitempty"`
	Activity              string   `json:"activity,omitempty"`
	BlockedOn             []string `json:"blocked_on,omitempty"`
	OperatorStopped       bool     `json:"operator_stopped,omitempty"`
	causeDetail           string   // The raw provider report.
	blockedAt             string
	pending               int
	RateLimit             string     `json:"rate_limit,omitempty"`
	Cause                 *stopCause `json:"cause,omitempty"`
	ProviderError         string     `json:"provider_error,omitempty"`
	LastTurnAt            string     `json:"last_turn_at,omitempty"`
	previousSessionIDs    []string
	Restarts              int      `json:"restarts,omitempty"`
	Restarting            bool     `json:"restarting,omitempty"`
	PreviousSessionIDs    []string `json:"previous_session_ids,omitempty"`
	attentionSeen         bool
	attentionAcknowledged bool
	stopSeq               int64
	turnID                string
	addStartedMS          int64
	retiredAt             *string
	briefSeq              int64
	reportSeq             int64 // The report of a finished task.
	worktreeID            string
	branch                string
	LastMessageSeq        int64  `json:"last_message_seq,omitempty"`
	Unread                int    `json:"unread,omitempty"`
	UnreadMentions        []int  `json:"unread_mentions,omitempty"`
	Wake                  string `json:"wake,omitempty"`
	lastMessage           string
	reportedAhead         *int
	Runtime               *contracts.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
	Assignment            *assignment                              `json:"assignment,omitempty"`
	Uncommitted           *int                                     `json:"uncommitted,omitempty"`
}

func status(ctx context.Context, c call, input statusInput) (statusResult, error) {
	unavailable := func(id string) statusResult {
		r := readOnlySwarmStatus(id)
		if input.Compact {
			r.compact()
		}
		return r
	}
	a, err := c.actor(ctx)
	if err != nil {
		if c.db.readOnly {
			return unavailable(input.SwarmID), nil
		}
		return statusResult{}, err
	}
	_, id, err := resolveReadableSwarm(a, input.SwarmID)
	if err != nil {
		if c.db.readOnly {
			return unavailable(input.SwarmID), nil
		}
		return statusResult{}, err
	}
	r, err := readStatus(ctx, c.db, id)
	if err != nil {
		if c.db.readOnly {
			return unavailable(id), nil
		}
		return statusResult{}, err
	}
	if err := r.loadTeam(ctx, c); err != nil {
		return statusResult{}, err
	}
	r.applySessionActivity(nil)
	r.Counts.NeedsOperator = operatorAttention(&r).count
	if input.Compact {
		r.compact()
	} else {
		for i := range r.Members {
			r.Members[i].PreviousSessionIDs = r.Members[i].previousSessionIDs
		}
	}
	return r, nil
}

// compact drops the parts that do not change between two checks. The counts still
// include every member.
func (r *statusResult) compact() {
	r.Objective = nil
	r.Members = slices.DeleteFunc(r.Members, func(m memberSummary) bool {
		return m.State == stateRetired || m.State == stateAddFailed
	})
}

func readOnlySwarmStatus(id string) statusResult {
	summary := swarmSummary{SwarmID: id, Title: swarmTitle, State: stateReadOnly, ReadOnly: true}
	return statusResult{swarmSummary: summary, Objective: new("")}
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
			m.attentionSeen, m.attentionAcknowledged = row.AttentionSeen, row.AttentionAcknowledged
			m.stopSeq, m.turnID = row.StopSeq, sessionTurnID(row)
			m.pending = row.Pending.Questions + row.Pending.Approvals + row.Pending.Credentials
			m.ProviderError = row.LastProviderError
			m.OperatorStopped = m.OperatorStopped || explicitStop(row.StoppedBy) && row.Activity == activityStopped
		}
		if m.Kind != roleLead {
			r.Counts.countActivity(m.Activity)
		}
	}
	r.applyLeadPresence(catalog)
	if row, ok := catalog[r.LeadSessionID]; ok && row.Annotation.Key == r.SwarmID {
		r.applyTeam(row.InstanceTeam)
	}
	r.applyStopCauses()
}

func (c *counts) countActivity(current string) {
	switch current {
	case activityWorking:
		c.Working++
	case activityStandingBy:
		c.StandingBy++
	}
}

func activity(row contracts.AnnotatedSessionSummary) string {
	if row.Pending.Questions+row.Pending.Approvals+row.Pending.Credentials > 0 {
		return "needs_operator"
	}
	if row.Activity == activityIdle {
		return activityStandingBy
	}
	return row.Activity
}

// annotatedPageSize is the largest page that the host serves. It halves the paced requests of a full read.
const annotatedPageSize = 100

func annotatedSessions(ctx context.Context, c call, id string) (map[string]contracts.AnnotatedSessionSummary, error) {
	rows := make(map[string]contracts.AnnotatedSessionSummary)
	q := contracts.SessionsListParams{
		Workspace:  c.workspace,
		Archive:    "include",
		Annotation: &contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
		Limit:      annotatedPageSize,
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
	limit, cursor, err := decodeSwarmListQuery(c.workspace, input)
	if err != nil {
		return result, err
	}
	entries, next, err := listSwarms(ctx, c.db, input, limit, cursor)
	if c.db.readOnly && (err == nil || input.Cursor == "") {
		if entries == nil {
			entries = []swarmSummary{}
		}
		return listResult{Swarms: entries, ReadOnly: true, NextCursor: next}, nil
	}
	if err != nil {
		return result, err
	}
	if input.SwarmID != "" && len(entries) == 0 && input.State == "" && input.Cursor == "" {
		return result, swarmNotFound()
	}
	if input.State != stateFinished && len(entries) > 0 {
		for i := range entries {
			if entries[i].State == stateFinished {
				continue
			}
			r, err := readStatus(ctx, c.db, entries[i].SwarmID)
			if err != nil {
				return result, err
			}
			r.applySessionActivity(nil)
			r.Counts.NeedsOperator = operatorAttention(&r).count
			entries[i].Counts = r.Counts
		}
	}

	result.Swarms = entries
	result.NextCursor = next
	return result, nil
}

func swarmNotFound() error {
	return failure("swarm_not_found", "Swarm not found in this workspace and profile.", nil)
}
