package agentinstance

import (
	"errors"
	"fmt"
)

// ErrorMessage describes a domain failure without changing its stable code.
func ErrorMessage(err error, activeLimit int) string {
	if errors.Is(err, ErrLimit) {
		if activeLimit > 0 {
			return fmt.Sprintf(
				"You have %d active always-on agents. Pause one or raise `agents.always_on.max_active_instances`.",
				activeLimit,
			)
		}
		return "The active always-on agent limit has been reached. Pause one or raise `agents.always_on.max_active_instances`."
	}
	for _, item := range []struct {
		domain  error
		message string
	}{
		{ErrNotAlwaysOn, "This agent is on-demand. Only always-on agents have instances."},
		{ErrForbidden, "An agent can only act on its own instance, within its limits."},
		{ErrDepth, "An instance created by an agent can't create more instances."},
		{ErrWorkspaceAccessDenied, "This agent can't reach that workspace."},
		{ErrConflict, "Another instance of this agent occupies the selected workspace and profile."},
		{ErrExists, "This agent already runs in that scope."},
		{ErrSessionNotRoot, "Only root sessions can be adopted."},
		{ErrScopeMismatch, "This session can't be adopted by this agent and profile."},
		{ErrDefinitionMissing, "This agent's definition is gone. Reinstall it to resume. Its memory is kept."},
		{ErrStarting, "This agent is already starting there."},
		{ErrInstanceMoving, "This agent is moving to another computer. Try again after the move."},
		{ErrInstanceMoved, "This agent moved to another computer. Open it there."},
		{ErrPaused, "This agent is paused. Dry runs still work."},
		{ErrBudgetHistoryUncertain, "An earlier session's usage could not be recovered. " +
			"Wait until the next local day before enabling a budget."},
		{ErrNotFound, "This agent instance was not found."},
		{ErrSkillAutoApproveOperatorOnly, "only an operator can turn on skill auto-approve"},
	} {
		if errors.Is(err, item.domain) {
			return item.message
		}
	}
	return ""
}
