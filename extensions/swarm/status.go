package swarm

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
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
	TotalTokens int64 `json:"total_tokens"`
	Complete    bool  `json:"complete"`
}

type keptWorktree struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type memberSummary struct {
	Name        string      `json:"name"`
	Kind        string      `json:"kind"`
	State       string      `json:"state"`
	Group       string      `json:"group,omitempty"`
	SessionID   string      `json:"session_id,omitempty"`
	Activity    string      `json:"activity,omitempty"`
	Assignment  *assignment `json:"assignment,omitempty"`
	Uncommitted *int        `json:"uncommitted,omitempty"`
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
	if err := refreshWakeStatuses(ctx, c, id, ""); err != nil {
		slog.WarnContext(ctx, "Could not refresh swarm wake status", "swarm_id", id, "error", err)
	}
	if err := sendWakeNotice(ctx, c, id, time.Now()); err != nil {
		slog.WarnContext(ctx, "Could not send swarm lead notice", "swarm_id", id, "error", err)
	}
	r, err := readStatus(ctx, c.db, id)
	if err != nil {
		return statusResult{}, err
	}
	if r.State == stateFinished {
		return r, nil
	}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		return statusResult{}, err
	}
	for i := range r.Members {
		m := &r.Members[i]
		if row, ok := catalog[m.SessionID]; ok && m.State == stateLive {
			m.Activity = activity(row)
			if m.Kind != roleLead {
				r.Counts.countActivity(m.Activity)
			}
		}
	}
	return r, nil
}

func (c *counts) countActivity(current string) {
	switch current {
	case "working":
		c.Working++
	case "standing_by":
		c.StandingBy++
	case "needs_operator":
		c.NeedsOperator++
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
	entries, owners, err := listSwarms(ctx, c.db, input)
	if err != nil {
		return result, err
	}
	if input.SwarmID != "" && len(entries) == 0 && input.State == "" {
		return result, swarmNotFound()
	}
	if len(owners) > 0 {
		catalog, err := annotatedSessions(ctx, c, input.SwarmID)
		if err != nil {
			return result, err
		}
		for sessionID, index := range owners {
			if row, ok := catalog[sessionID]; ok {
				entries[index].Counts.countActivity(activity(row))
			}
		}
	}
	result.Swarms = entries
	return result, nil
}

func swarmNotFound() error {
	return failure("swarm_not_found", "Swarm not found in this workspace and profile.", nil)
}
