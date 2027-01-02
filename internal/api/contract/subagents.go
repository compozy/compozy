package contract

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/uilocale"
)

const (
	SessionStreamEventSubagentsSnapshot = "subagents_snapshot"
	SessionStreamEventSubagentUpdated   = "subagent_updated"
	SessionStreamEventSubagentRemoved   = "subagent_removed"
)

// SubagentChildActivity is a delegated child session's liveness: working, idle, or stopped.
type SubagentChildActivity string

type SubagentRuntimePayload struct {
	Agent           string `json:"agent"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	Speed           string `json:"speed"`
}

// SubagentUsagePayload is the reported usage for a provider-native subagent's current run.
type SubagentUsagePayload struct {
	TotalTokens int64 `json:"total_tokens"`
	ToolUses    int64 `json:"tool_uses"`
}

type SubagentPayload struct {
	Placement            *hooks.SubagentPlacementPayload  `json:"placement,omitempty"`
	Computer             *hooks.SubagentComputerPayload   `json:"computer,omitempty"`
	CodeReturn           *hooks.SubagentCodeReturnPayload `json:"code_return,omitempty"`
	FileReturn           *hooks.SubagentFileReturnPayload `json:"file_return,omitempty"`
	Isolation            string                           `json:"isolation"`
	Worktree             *SubagentWorktreePayload         `json:"worktree,omitempty"`
	SubagentID           string                           `json:"subagent_id"`
	WorkspaceID          string                           `json:"workspace_id"`
	ParentSessionID      string                           `json:"parent_session_id"`
	ParentTurnID         string                           `json:"parent_turn_id"`
	ArchivedAt           *time.Time                       `json:"archived_at"`
	AttentionDismissible bool                             `json:"attention_dismissible,omitzero"`
	// FailureSeen reports that the operator marked the failure as seen.
	FailureSeen              bool    `json:"failure_seen,omitzero"`
	AttentionAcknowledgeable bool    `json:"attention_acknowledgeable,omitzero"`
	AttentionAcknowledged    bool    `json:"attention_acknowledged,omitzero"`
	ChildSessionID           *string `json:"child_session_id"`
	Origin                   string  `json:"origin"`
	ProviderToolCallID       *string `json:"provider_tool_call_id"`
	Title                    string  `json:"title"`
	Role                     string  `json:"role"`
	Status                   string  `json:"status"`
	WorkState                string  `json:"work_state"`
	// ChildActivity is the delegated child session's liveness (working, idle,
	// stopped), independent of the delegation's terminal status. Omitted for
	// provider-native rows and rows recorded before the field existed.
	ChildActivity SubagentChildActivity  `json:"child_activity,omitempty"`
	Runtime       SubagentRuntimePayload `json:"runtime"`
	// Usage is omitted until the provider reports one, and for delegated rows.
	Usage           *SubagentUsagePayload `json:"usage,omitempty"`
	Labels          map[string]string     `json:"labels,omitempty"`
	Depth           int                   `json:"depth"`
	Progress        string                `json:"progress"`
	Result          *string               `json:"result"`
	ResultPreview   string                `json:"result_preview"`
	ResultTruncated bool                  `json:"result_truncated"`
	Error           *string               `json:"error"`
	WaitTimedOut    bool                  `json:"wait_timed_out"`
	WaitingForQuota bool                  `json:"waiting_for_quota,omitempty"`
	Until           *time.Time            `json:"until,omitempty"`
	Hint            string                `json:"hint,omitempty"`
	Hints           []string              `json:"hints,omitempty"`
	Delivery        string                `json:"delivery"`
	StartedAt       *time.Time            `json:"started_at"`
	SettledAt       *time.Time            `json:"settled_at"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
}

type SubagentListPayload struct {
	Subagents  []SubagentPayload `json:"subagents"`
	NextCursor *string           `json:"next_cursor"`
}

type SubagentRenameRequest struct {
	Title string `json:"title"`
}

type SubagentCancelRequest struct {
	Reason string `json:"reason"`
}

type SubagentCancelPayload struct {
	SubagentID string `json:"subagent_id"`
	Status     string `json:"status"`
}

type SubagentSummaryPayload struct {
	Live      int `json:"live"`
	Total     int `json:"total"`
	Failed    int `json:"failed"`
	Attention int `json:"attention"`
	// Unseen counts the delegated subagents that a family Mark seen can clear.
	Unseen     int    `json:"unseen,omitzero"`
	MostUrgent string `json:"most_urgent"`
}

type SubagentsSnapshotEvent struct {
	SessionID string            `json:"session_id"`
	Subagents []SubagentPayload `json:"subagents"`
}

type SubagentUpdatedEvent struct {
	SessionID string          `json:"session_id"`
	Subagent  SubagentPayload `json:"subagent"`
}

// SubagentRemovedEvent tells roster subscribers that a deleted row is gone.
type SubagentRemovedEvent struct {
	SessionID  string `json:"session_id"`
	SubagentID string `json:"subagent_id"`
}

func uncommittedHint(n int) string {
	if n == 1 {
		return "1 uncommitted file of this checkout is not in the subagent's starting commit."
	}
	return fmt.Sprintf("%d uncommitted files of this checkout are not in the subagent's starting commit.", n)
}

func SubagentFromDomain(row *session.Subagent) SubagentPayload {
	return LocalizedSubagent(row, "")
}

func LocalizedSubagent(row *session.Subagent, locale uilocale.Locale) SubagentPayload {
	location := session.SubagentLocationFor(&row.SessionSubagent, locale)
	if location.Tree != nil {
		withTree := *row
		withTree.Worktree = location.Tree
		row = &withTree
	}
	runtimeSpeed, resultPreview := row.RuntimeSpeed, row.ResultPreview
	if row.Origin == store.SubagentOriginDelegated && row.RuntimeSpeed == "" {
		runtimeSpeed = "normal"
	}
	if row.ResultPreview == "" && row.Result != nil {
		line, _, _ := strings.Cut(*row.Result, "\n")
		preview := []rune(line)
		resultPreview = string(preview[:min(len(preview), 280)])
	}
	hint, hints := subagentHints(row, location)
	var toolCallID *string
	if row.ProviderToolCallID != "" {
		toolCallID = new(row.ProviderToolCallID)
	}
	return SubagentPayload{
		Placement:                location.Placement,
		Computer:                 location.Computer,
		CodeReturn:               location.Code,
		FileReturn:               session.SubagentFileReturn(&row.SessionSubagent),
		Isolation:                subagentIsolation(row.Isolation),
		Worktree:                 subagentWorktreePayload(row),
		SubagentID:               row.ID,
		WorkspaceID:              row.WorkspaceID,
		ParentSessionID:          row.ParentSessionID,
		ParentTurnID:             row.ParentTurnID,
		ArchivedAt:               row.ArchivedAt,
		AttentionDismissible:     row.AttentionDismissible,
		FailureSeen:              row.FailureSeen,
		AttentionAcknowledged:    row.AttentionAcknowledged,
		AttentionAcknowledgeable: row.AttentionAcknowledgeable,
		ChildSessionID:           row.ChildSessionID,
		Origin:                   row.Origin,
		ProviderToolCallID:       toolCallID,
		Title:                    row.Title,
		Role:                     row.Role,
		Status:                   row.Status,
		WorkState:                row.WorkState,
		ChildActivity:            subagentChildActivity(row),
		Runtime: SubagentRuntimePayload{Agent: row.RuntimeAgent, Provider: row.RuntimeProvider,
			Model: row.RuntimeModel, ReasoningEffort: row.RuntimeEffort, Speed: runtimeSpeed},
		Usage:           subagentUsagePayload(row.Usage),
		Labels:          maps.Clone(row.Labels),
		Depth:           row.Depth,
		Progress:        row.Progress,
		Result:          row.Result,
		ResultPreview:   resultPreview,
		ResultTruncated: row.ResultTruncated,
		Error:           row.Error,
		WaitTimedOut:    row.WaitTimedOut,
		WaitingForQuota: row.WaitingForQuota,
		Until:           row.QuotaWaitUntil,
		Hint:            hint,
		Hints:           hints,
		Delivery:        row.Delivery,
		StartedAt:       row.StartedAt,
		SettledAt:       row.SettledAt,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func subagentHints(row *session.Subagent, location session.SubagentLocation) (string, []string) {
	hint := row.Hint
	if row.ResultTruncated && row.Hint == "" {
		hint = "Read the full answer with compozy__session_history on child_session_id."
	}
	if row.ResultTruncated && location.Computer != nil {
		hint = location.ResultHint()
	}
	var hints []string
	if hint != "" {
		hints = append(hints, hint)
	}
	if fileHint := session.SubagentFileHint(&row.SessionSubagent); fileHint != "" && fileHint != hint {
		hints = append(hints, fileHint)
		if hint == "" {
			hint = fileHint
		}
	}
	if location.Dirty > 0 {
		dirty := uncommittedHint(location.Dirty)
		hints = append(hints, dirty)
		if hint == "" {
			hint = dirty
		}
	}
	return hint, hints
}

// subagentChildActivity projects the cached child liveness. Deleting the child
// session nulls child_session_id (ON DELETE SET NULL) and leaves the cached
// value frozen, so a terminal row without a child can only be stopped.
func subagentChildActivity(row *session.Subagent) SubagentChildActivity {
	if row.ChildSessionID == nil && store.IsSubagentStatusTerminal(row.Status) {
		switch row.ChildActivity {
		case store.SubagentChildActivityWorking, store.SubagentChildActivityIdle:
			return SubagentChildActivity(store.SubagentChildActivityStopped.String())
		}
	}
	return SubagentChildActivity(row.ChildActivity.String())
}

func subagentUsagePayload(usage *store.SubagentUsage) *SubagentUsagePayload {
	if usage == nil {
		return nil
	}
	return &SubagentUsagePayload{TotalTokens: usage.TotalTokens, ToolUses: usage.ToolUses}
}

func SubagentSummaryFromStore(summary store.SubagentSummary) *SubagentSummaryPayload {
	if summary.Total == 0 {
		return nil
	}
	// A resumed child displays as running, so it counts live on the payload.
	return &SubagentSummaryPayload{Live: summary.Live + summary.Resumed, Total: summary.Total,
		Failed: summary.Failed, Attention: summary.Attention,
		Unseen: summary.Unseen, MostUrgent: summary.MostUrgent}
}

type SubagentPullRequestPayload struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
	State  string `json:"state"`
}
type SubagentWorktreePayload struct {
	ID                string                      `json:"id"`
	Name              string                      `json:"name"`
	Branch            string                      `json:"branch"`
	BaseRef           string                      `json:"base_ref"`
	BaseSHA           string                      `json:"base_sha,omitempty"`
	Path              string                      `json:"path"`
	HeadSHA           string                      `json:"head_sha,omitempty"`
	CommitsAhead      *int                        `json:"commits_ahead,omitempty"`
	DirtyFiles        *int                        `json:"dirty_files,omitempty"`
	ObservedAt        *time.Time                  `json:"observed_at,omitempty"`
	PullRequestStatus string                      `json:"pull_request_status,omitempty"`
	PullRequest       *SubagentPullRequestPayload `json:"pull_request,omitempty"`
}

func subagentIsolation(mode string) string {
	if mode == "" {
		return "shared"
	}
	return mode
}
func subagentWorktreePayload(row *session.Subagent) *SubagentWorktreePayload {
	if row.Isolation != "worktree" || row.WorktreeState().ID == "" {
		return nil
	}
	facts := row.WorktreeState().Facts
	out := &SubagentWorktreePayload{
		ID:                row.WorktreeState().ID,
		Name:              row.WorktreeState().Name,
		Branch:            row.WorktreeState().Branch,
		BaseRef:           row.WorktreeState().BaseRef,
		BaseSHA:           row.WorktreeState().BaseSHA,
		Path:              row.WorktreeState().Path,
		HeadSHA:           facts.HeadSHA,
		CommitsAhead:      facts.CommitsAhead,
		DirtyFiles:        facts.DirtyFiles,
		PullRequestStatus: facts.PRStatus,
	}
	if !facts.ObservedAt.IsZero() {
		out.ObservedAt = &facts.ObservedAt
	}
	if facts.PRNumber != nil && facts.PRURL != "" && (facts.PRStatus == "open" || facts.PRStatus == "draft" ||
		facts.PRStatus == "merged" || facts.PRStatus == "closed") {
		out.PullRequest = &SubagentPullRequestPayload{URL: facts.PRURL, Number: *facts.PRNumber, State: facts.PRStatus}
	}
	return out
}
