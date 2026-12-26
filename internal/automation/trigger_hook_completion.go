package automation

import (
	"errors"
	"strings"
)

func hookCompletionEvent(hookName string) string {
	return "hook." + strings.TrimSpace(hookName) + ".completed"
}

// acceptsHookCompletion reports whether an enabled trigger waits for this hook and can start now.
// Some hooks run for each message part, so the check reads only the registrations.
func (e *TriggerEngine) acceptsHookCompletion(hookName string) bool {
	event := hookCompletionEvent(hookName)
	now := e.now()

	e.mu.RLock()
	defer e.mu.RUnlock()
	for id, registration := range e.registrations {
		if registration.Trigger.Enabled && strings.TrimSpace(registration.Trigger.Event) == event &&
			!e.fireLimitHolds[id].After(now) {
			return true
		}
	}
	return false
}

func (e *TriggerEngine) fireLimitHeld(triggerID string) bool {
	now := e.now()

	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.fireLimitHolds[triggerID].After(now)
}

// A hold only saves a hook session read. The run store enforces the rolling limit.
func sameTriggerLimit(previous, current *Trigger) bool {
	return current.Enabled && previous.ID == current.ID && previous.ProfileID == current.ProfileID &&
		previous.Scope == current.Scope && previous.WorkspaceID == current.WorkspaceID &&
		previous.FireLimit == current.FireLimit
}

// holdAfterFireLimit stops the hook events of a trigger until its fire limit has room. Each refused
// event would otherwise read the session, open a transaction and write a warning.
func (e *TriggerEngine) holdAfterFireLimit(trigger *Trigger, err error) {
	limit, ok := errors.AsType[*FireLimitError](err)
	if !ok || limit.RetryAt.IsZero() {
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	registration, registered := e.registrations[trigger.ID]
	if registered && sameTriggerLimit(trigger, &registration.Trigger) &&
		limit.RetryAt.After(e.fireLimitHolds[trigger.ID]) {
		e.fireLimitHolds[trigger.ID] = limit.RetryAt
	}
}
