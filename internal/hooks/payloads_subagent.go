package hooks

import (
	"context"
	"maps"
	"slices"
	"time"
)

type SubagentSpawnPayload struct {
	Isolation  string `json:"isolation"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Title      string `json:"title"`
	Role       string `json:"role"`
	TaskChars  int    `json:"task_chars"`
}

type SubagentRuntimePayload struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type SubagentUsagePayload struct {
	TotalTokens *int64 `json:"total_tokens,omitempty"`
	ToolUses    *int64 `json:"tool_uses,omitempty"`
}

type SubagentSkippedFilePayload struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type SubagentFileReturnPayload struct {
	State      string                       `json:"state"`
	Path       string                       `json:"path,omitempty"`
	Files      []string                     `json:"files,omitempty"`
	FilesTotal int                          `json:"files_total"`
	Bytes      int64                        `json:"bytes"`
	Skipped    []SubagentSkippedFilePayload `json:"skipped,omitempty"`
	ExpiresAt  *time.Time                   `json:"expires_at,omitempty"`
}
type SubagentSettledPayload struct {
	Placement  *SubagentPlacementPayload  `json:"placement,omitempty"`
	Computer   *SubagentComputerPayload   `json:"computer,omitempty"`
	CodeReturn *SubagentCodeReturnPayload `json:"code_return,omitempty"`
	FileReturn *SubagentFileReturnPayload `json:"file_return,omitempty"`
	PayloadBase
	Isolation       string                   `json:"isolation"`
	Worktree        *SubagentWorktreePayload `json:"worktree,omitempty"`
	ProfileID       string                   `json:"profile_id,omitempty"`
	WorkspaceID     string                   `json:"workspace_id"`
	SubagentID      string                   `json:"subagent_id"`
	ParentSessionID string                   `json:"parent_session_id"`
	ChildSessionID  *string                  `json:"child_session_id"`
	Origin          string                   `json:"origin"`
	Status          string                   `json:"status"`
	Runtime         SubagentRuntimePayload   `json:"runtime"`
	DurationMS      int64                    `json:"duration_ms"`
	Role            string                   `json:"role"`
	Depth           int                      `json:"depth"`
	TaskChars       int                      `json:"task_chars"`
	ResultTruncated bool                     `json:"result_truncated"`
	Usage           *SubagentUsagePayload    `json:"usage,omitempty"`
	Labels          map[string]string        `json:"labels,omitempty"`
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

type SubagentPullRequestPayload struct {
	URL    string `json:"url"`
	Number int    `json:"number"`
	State  string `json:"state"`
}

func (p SubagentSettledPayload) HookProfileID() string { return p.ProfileID }

type SubagentObservationPatch = AutonomyObservationPatch

func subagentHookEventDescriptors() map[HookEvent]EventDescriptor {
	return map[HookEvent]EventDescriptor{HookSubagentSettled: {
		Event: HookSubagentSettled, Family: HookEventFamilySubagent,
		PayloadSchema: "SubagentSettledPayload", PatchSchema: "SubagentObservationPatch",
	}}
}

func (h *Hooks) DispatchSubagentSettled(
	ctx context.Context,
	payload SubagentSettledPayload,
) (SubagentSettledPayload, error) {
	return h.executeDispatch(ctx, HookSubagentSettled, payload,
		dispatchConfig[SubagentSettledPayload, SubagentObservationPatch]{
			match: func(m HookMatcher, p SubagentSettledPayload) bool {
				return m.MatchesSpawn(
					SpawnContext{
						ParentSessionID: p.ParentSessionID,
						ChildSessionID:  subagentChildID(p),
						WorkspaceID:     p.WorkspaceID,
						SpawnRole:       "subagent",
					},
				)
			},
			apply: applyNoop[SubagentSettledPayload, SubagentObservationPatch],
		})
}

func subagentChildID(p SubagentSettledPayload) string {
	if p.ChildSessionID == nil {
		return ""
	}
	return *p.ChildSessionID
}

func (p SubagentSettledPayload) cloneForAsync() SubagentSettledPayload {
	if p.ChildSessionID != nil {
		p.ChildSessionID = new(*p.ChildSessionID)
	}
	if p.Worktree != nil {
		wt := *p.Worktree
		if wt.CommitsAhead != nil {
			wt.CommitsAhead = new(*wt.CommitsAhead)
		}
		if wt.DirtyFiles != nil {
			wt.DirtyFiles = new(*wt.DirtyFiles)
		}
		if wt.ObservedAt != nil {
			wt.ObservedAt = new(*wt.ObservedAt)
		}
		if wt.PullRequest != nil {
			wt.PullRequest = new(*wt.PullRequest)
		}
		p.Worktree = &wt
	}
	if p.Usage != nil {
		usage := *p.Usage
		if usage.TotalTokens != nil {
			usage.TotalTokens = new(*usage.TotalTokens)
		}
		if usage.ToolUses != nil {
			usage.ToolUses = new(*usage.ToolUses)
		}
		p.Usage = &usage
	}
	if p.Placement != nil {
		p.Placement = new(*p.Placement)
	}
	if p.Computer != nil {
		c := *p.Computer
		if c.WaitingFor != nil {
			c.WaitingFor = new(*c.WaitingFor)
		}
		if c.Failure != nil {
			c.Failure = new(*c.Failure)
		}
		if c.Absent != nil {
			a := *c.Absent
			a.Skills = slices.Clone(a.Skills)
			a.MCPServers = slices.Clone(a.MCPServers)
			c.Absent = &a
		}
		p.Computer = &c
	}
	if p.CodeReturn != nil {
		c := *p.CodeReturn
		c.ChangedFiles = slices.Clone(c.ChangedFiles)
		if c.ExpiresAt != nil {
			c.ExpiresAt = new(*c.ExpiresAt)
		}
		p.CodeReturn = &c
	}
	if p.FileReturn != nil {
		ret := *p.FileReturn
		ret.Files = slices.Clone(ret.Files)
		ret.Skipped = slices.Clone(ret.Skipped)
		if ret.ExpiresAt != nil {
			ret.ExpiresAt = new(*ret.ExpiresAt)
		}
		p.FileReturn = &ret
	}
	if p.Labels != nil {
		p.Labels = maps.Clone(p.Labels)
	}
	return p
}

func (p SubagentSettledPayload) hookSessionContext() SessionContext {
	return SessionContext{ProfileID: p.ProfileID, SessionID: p.ParentSessionID, WorkspaceID: p.WorkspaceID}
}
