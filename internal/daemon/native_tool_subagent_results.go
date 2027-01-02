package daemon

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	daemonSinceKey = "since"
	daemonCodeKey  = "code"
)

func subagentRuntimePayload(target session.SubagentTarget) map[string]any {
	return map[string]any{
		daemonAgentField:              target.Agent,
		watchEventsPayloadProviderKey: target.Provider,
		"model":                       target.Model,
		"reasoning_effort":            target.ReasoningEffort,
		"speed":                       target.Speed,
	}
}

func subagentCapabilitiesPayload(c session.SubagentCapabilities) map[string]any {
	agents := make([]map[string]any, 0, len(c.Agents))
	for _, a := range c.Agents {
		agents = append(
			agents,
			map[string]any{
				"name":                        a.Name,
				watchEventsPayloadProviderKey: a.Provider,
				"model":                       a.Model,
				"reasoning_effort":            a.ReasoningEffort,
				"speed":                       a.Speed,
				"can_delegate":                a.CanDelegate,
				"constraints":                 nonNilSubagentStrings(a.Constraints),
			},
		)
	}
	providers := make([]map[string]any, 0, len(c.Providers))
	for _, p := range c.Providers {
		models := make([]map[string]any, 0, len(p.Models))
		for _, m := range p.Models {
			models = append(
				models,
				map[string]any{
					"id":                m.ID,
					"label":             m.Label,
					"reasoning_efforts": nonNilSubagentStrings(m.ReasoningEfforts),
					"speeds":            nonNilSubagentStrings(m.Speeds),
				},
			)
		}
		providers = append(
			providers,
			map[string]any{
				watchEventsPayloadProviderKey: p.Provider,
				"display_name":                p.DisplayName,
				"can_delegate":                p.CanDelegate,
				"constraints":                 nonNilSubagentStrings(p.Constraints),
				"models":                      models,
				"models_total":                p.ModelsTotal,
				"models_truncated":            p.ModelsTruncated,
			},
		)
	}
	return map[string]any{
		parentSessionIDPayloadKey: c.ParentSessionID,
		"distribution": map[string]any{
			enabledKey:           c.DistributionEnabled,
			"requires_isolation": session.SubagentIsolationWorktree,
			"computers":          append([]session.SubagentCapacity{}, c.Computers...),
		},
		"inherited":       subagentRuntimePayload(c.Inherited),
		"permission_mode": c.PermissionMode,
		"depth":           c.Depth,
		"live_subagents":  c.Live,
		"agents":          agents,
		"providers":       providers,
	}
}

func nonNilSubagentStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func subagentPayload(s *session.Subagent) map[string]any {
	p := map[string]any{
		subagentIDPayloadKey:      s.ID,
		parentSessionIDPayloadKey: s.ParentSessionID,
		"parent_turn_id":          s.ParentTurnID,
		"child_session_id":        s.ChildSessionID,
		daemonPayloadOriginKey:    s.Origin,
		"title":                   s.Title,
		"role":                    s.Role,
		subagentStatusPayloadKey:  s.Status,
		"work_state":              s.WorkState,
		"progress":                s.Progress,
		"runtime": subagentRuntimePayload(
			session.SubagentTarget{
				Agent:           s.RuntimeAgent,
				Provider:        s.RuntimeProvider,
				Model:           s.RuntimeModel,
				ReasoningEffort: s.RuntimeEffort,
				Speed:           s.RuntimeSpeed,
			},
		),
		"depth":                    s.Depth,
		"result":                   s.Result,
		"result_truncated":         s.ResultTruncated,
		watchEventsPayloadErrorKey: s.Error,
		"wait_timed_out":           s.WaitTimedOut,
		"delivery":                 s.Delivery,
		"started_at":               s.StartedAt,
		"settled_at":               s.SettledAt,
	}
	full := contract.SubagentFromDomain(s)
	if len(s.Warnings) > 0 {
		p[resultWarningsKey] = s.Warnings
	}
	p["isolation"] = full.Isolation
	if full.ChildActivity != "" {
		p["child_activity"] = string(full.ChildActivity)
	}
	if full.Usage != nil {
		p["usage"] = full.Usage
	}
	if full.Worktree != nil {
		p["worktree"] = full.Worktree
	}
	if len(full.Labels) > 0 {
		p["labels"] = full.Labels
	}
	if full.Computer != nil {
		p["computer"] = full.Computer
	}
	if full.Placement != nil {
		p["placement"] = full.Placement
	}
	if full.CodeReturn != nil {
		p["code_return"] = full.CodeReturn
	}
	if full.FileReturn != nil {
		p["file_return"] = full.FileReturn
	}
	if full.Computer == nil && s.ResultTruncated && s.Hint == "" {
		full.Hint = "Read the full answer with compozy__session_history on child_session_id, type=agent_message, limit=1."
		full.Hints[0] = full.Hint
	}
	if full.Hint != "" {
		p["hint"] = full.Hint
		p["hints"] = full.Hints
	}
	if s.WaitingForQuota {
		p["waiting_for_quota"] = true
	}
	if s.QuotaWaitUntil != nil {
		p["until"] = s.QuotaWaitUntil
	}
	return p
}

func subagentInvalidResult(message string) (toolspkg.ToolResult, error) {
	return subagentErrorResult(subagentInvalidRequestCode, message)
}
func subagentInputFailure(err error) (toolspkg.ToolResult, error) {
	return subagentInvalidResult(err.Error())
}
func subagentErrorResult(code, message string) (toolspkg.ToolResult, error) {
	return structuredResult(
		map[string]any{watchEventsPayloadErrorKey: map[string]string{daemonCodeKey: code, "message": message}},
		message,
	)
}

func subagentFailure(err error, id string) (toolspkg.ToolResult, error) {
	if code, message := remoteSubagentError(err); code != "" {
		return subagentErrorResult(code, message)
	}
	if detail, ok := errors.AsType[*session.SubagentError](err); ok {
		return subagentErrorResult(detail.Code, detail.Message)
	}
	if code, message := subagentMutationConflict(err); code != "" {
		return subagentErrorResult(string(code), message)
	}
	switch {
	case errors.Is(err, session.ErrValidation):
		return subagentInvalidResult(err.Error())
	case errors.Is(err, session.ErrSubagentParentNotActive):
		return subagentErrorResult("parent_not_active", "Subagents require an active turn in the calling session.")
	case errors.Is(err, session.ErrSubagentNotFound), errors.Is(err, store.ErrSubagentNotFound):
		return subagentErrorResult("subagent_not_found", fmt.Sprintf("Subagent %s not found.", id))
	case errors.Is(err, session.ErrSubagentNotCancelable):
		return subagentErrorResult(
			"subagent_not_cancelable",
			"Provider-native subagents cannot be canceled; stop the parent turn instead.",
		)
	case errors.Is(err, session.ErrSubagentArchiveFollows):
		return subagentErrorResult(
			"subagent_archive_follows_parent",
			"Subagent sessions are archived with their parent session.",
		)
	case errors.Is(err, session.ErrSubagentInvalidRequest), errors.Is(err, store.ErrSubagentIdempotencyConflict):
		return subagentInvalidResult(subagentFailureMessage(err, session.ErrSubagentInvalidRequest))
	case errors.Is(err, session.ErrSubagentCapabilityDenied):
		return subagentErrorResult(
			"capability_denied",
			subagentFailureMessage(err, session.ErrSubagentCapabilityDenied),
		)
	case errors.Is(err, session.ErrSpawnPermissionDenied):
		return subagentErrorResult(
			"permission_escalation_denied",
			subagentFailureMessage(err, session.ErrSpawnPermissionDenied),
		)
	case errors.Is(err, session.ErrSubagentTargetUnavailable):
		return subagentErrorResult(
			"provider_unavailable",
			subagentFailureMessage(err, session.ErrSubagentTargetUnavailable),
		)
	default:
		return toolspkg.ToolResult{}, err
	}
}

func subagentFailureMessage(err, sentinel error) string {
	for inner := errors.Unwrap(err); inner != nil && inner != sentinel; inner = errors.Unwrap(err) {
		err = inner
	}
	return strings.TrimPrefix(err.Error(), sentinel.Error()+": ")
}
