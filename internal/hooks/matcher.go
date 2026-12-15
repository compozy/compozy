package hooks

import (
	"fmt"

	"slices"
	"strings"
)

const (
	matcherTurnIDKey               = "turn_id"
	matcherCoordinatorSessionIDKey = "coordinator_session_id"
	matcherAgentNameKey            = "agent_name"
	matcherInputClassKey           = "input_class"
	matcherLoopNameKey             = "loop_name"
	matcherLoopRunIDKey            = "loop_run_id"
	matcherNodeIDKey               = "node_id"
	matcherReleaseReasonKey        = "release_reason"
	matcherRunIDKey                = "run_id"
	matcherTaskIDKey               = "task_id"
	matcherWorkflowIDKey           = "workflow_id"
	matcherWorkspaceIDKey          = "workspace_id"
	matcherWorkspaceRootKey        = "workspace_root"
	matcherWorktreeIDKey           = "worktree_id"
)

type matcherFunc[P any] func(HookMatcher, P) bool

var allowedMatcherFieldsByFamily = map[HookEventFamily]map[string]struct{}{
	HookEventFamilySession: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		"session_type":          {},
	},
	HookEventFamilyInput: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		matcherInputClassKey:    {},
	},
	HookEventFamilyPrompt: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		matcherInputClassKey:    {},
	},
	HookEventFamilyEvent: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
		matcherWorktreeIDKey:  {},
		"acp_event_type":      {},
		matcherTurnIDKey:      {},
	},
	HookEventFamilyAutomation: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
	},
	HookEventFamilyAgent: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
	},
	HookEventFamilyTurn: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		matcherInputClassKey:    {},
	},
	HookEventFamilyTool: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		"tool_id":               {},
		"tool_read_only":        {},
	},
	HookEventFamilyPermission: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
		"tool_name":             {},
		"decision_class":        {},
	},
	HookEventFamilyMessage: {
		matcherWorkspaceIDKey: {},
		matcherWorktreeIDKey:  {},
		"message_role":        {},
		"message_delta_type":  {},
	},
	HookEventFamilyContext: {
		matcherWorkspaceIDKey: {},
		matcherWorktreeIDKey:  {},
		"compaction_trigger":  {},
	},
	HookEventFamilyLoop: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
		matcherLoopRunIDKey:   {},
		matcherLoopNameKey:    {},
		matcherNodeIDKey:      {},
	},
	HookEventFamilySpawn: {
		matcherAgentNameKey:     {},
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		"parent_session_id":     {},
		"root_session_id":       {},
		"child_session_id":      {},
		"spawn_role":            {},
	},
	HookEventFamilySubagent: {
		matcherWorkspaceIDKey: {},
	},
	HookEventFamilyWindowManager: {
		matcherWorkspaceIDKey: {},
	},
	HookEventFamilyWorktree: {
		matcherWorkspaceIDKey:   {},
		matcherWorkspaceRootKey: {},
		matcherWorktreeIDKey:    {},
	},
	HookEventFamilyTerminal: {
		matcherWorkspaceIDKey: {},
	},
}

var allowedMatcherFieldsByEvent = map[HookEvent]map[string]struct{}{
	HookAgentSoulSnapshotResolved: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
	},
	HookAgentSoulMutationAfter: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
	},
	HookAgentHeartbeatPolicyResolved: {
		matcherAgentNameKey:   {},
		matcherWorkspaceIDKey: {},
	},
}

// ValidateMatcherForEvent ensures only the matcher fields defined for the event
// family are present.
func ValidateMatcherForEvent(event HookEvent, matcher HookMatcher) error {
	if err := event.Validate(); err != nil {
		return err
	}

	if matcher.OwnSessionAnnotation && !MatcherFieldAllowedForEvent(event, "own_session_annotation") {
		return fmt.Errorf("hooks: own_session_annotation is unavailable for %q", event)
	}
	fields := matcherFieldNames(matcher)
	if len(fields) == 0 {
		return nil
	}

	allowed := allowedMatcherFieldsForEvent(event)
	invalid := make([]string, 0, len(fields))
	for _, field := range fields {
		if _, ok := allowed[field]; ok {
			continue
		}
		invalid = append(invalid, field)
	}
	if len(invalid) == 0 {
		return validateMatcherPatterns(matcher)
	}

	slices.Sort(invalid)
	return fmt.Errorf("hooks: matcher fields [%s] are not valid for event %q", strings.Join(invalid, ", "), event)
}

// MatcherFieldAllowedForEvent reports whether a matcher field is valid for the event family.
func MatcherFieldAllowedForEvent(event HookEvent, field string) bool {
	if err := event.Validate(); err != nil {
		return false
	}
	if strings.TrimSpace(field) == "own_session_annotation" {
		return event == HookToolPreCall || event == HookToolPostCall || event == HookTurnEnd
	}
	allowed := allowedMatcherFieldsForEvent(event)
	_, ok := allowed[strings.TrimSpace(field)]
	return ok
}

func allowedMatcherFieldsForEvent(event HookEvent) map[string]struct{} {
	if allowed, ok := allowedMatcherFieldsByEvent[event]; ok {
		return allowed
	}
	return allowedMatcherFieldsByFamily[event.Family()]
}
