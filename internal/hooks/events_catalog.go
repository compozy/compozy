package hooks

import (
	"fmt"

	"github.com/compozy/compozy/internal/retired"
)

var allHookEvents, hookEventSpecs = buildHookEventCatalog()

func buildHookEventCatalog() ([]HookEvent, map[HookEvent]hookEventDefinition) {
	definitions := make([]hookEventDefinition, 0, len(baseHookEventDefinitions)+32)
	definitions = append(definitions, baseHookEventDefinitions...)
	definitions = append(definitions, sessionAttentionHookEventDefinitions()...)
	definitions = append(definitions, windowManagerHookEventDefinitions()...)
	definitions = append(definitions, worktreeHookEventDefinitions()...)
	definitions = append(definitions, terminalHookEventDefinitions()...)
	definitions = append(definitions, browserHookEventDefinitions()...)
	definitions = append(definitions, remotePushHookEventDefinitions()...)
	definitions = append(
		definitions,
		hookEventDefinition{event: HookAgentInstanceProposalPicked, family: HookEventFamilyAgent},
		hookEventDefinition{event: HookLoopExecutionEnqueued, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionPreClaim, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionClaimed, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionLeaseExtended, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionLeaseExpired, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionLeaseRecovered, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionReleased, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionCompleted, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookLoopExecutionFailed, family: HookEventFamilyLoop, syncEligible: true},
		hookEventDefinition{event: HookAgentInstanceFollowUpChanged, family: HookEventFamilyAgent},
		hookEventDefinition{event: HookAgentInstanceContentHeld, family: HookEventFamilyAgent},
		hookEventDefinition{event: HookDaemonRestartSettled, family: HookEventFamilyDaemon},
	)

	events := make([]HookEvent, 0, len(definitions))
	specs := make(map[HookEvent]hookEventDefinition, len(definitions))
	for _, definition := range definitions {
		events = append(events, definition.event)
		specs[definition.event] = definition
	}
	return events, specs
}

// AllHookEvents returns the full taxonomy in deterministic order.
func AllHookEvents() []HookEvent {
	return append([]HookEvent(nil), allHookEvents...)
}

// String returns the literal hook event value.
func (e HookEvent) String() string {
	return string(e)
}

// Family reports the taxonomy family for the event.
func (e HookEvent) Family() HookEventFamily {
	spec, ok := hookEventSpecs[e]
	if !ok {
		return ""
	}
	return spec.family
}

// SyncEligible reports whether the event accepts sync hooks.
func (e HookEvent) SyncEligible() bool {
	spec, ok := hookEventSpecs[e]
	return ok && spec.syncEligible
}

// Validate ensures the event is part of the supported taxonomy.
func (e HookEvent) Validate() error {
	if _, ok := hookEventSpecs[e]; !ok {
		if replacement, isRetired := retired.Lookup(retired.HookEvent, string(e)); isRetired {
			return &RetiredHookEventError{Event: e, Replacement: replacement}
		}
		return fmt.Errorf("hooks: invalid hook event %q", e)
	}
	return nil
}

// ValidateStored accepts active hook events as well as permanently retired events
// so historical hook runs and saved declarations remain readable.
func (e HookEvent) ValidateStored() error {
	if _, ok := hookEventSpecs[e]; ok {
		return nil
	}
	if retired.IsRetired(retired.HookEvent, string(e)) {
		return nil
	}
	return fmt.Errorf("hooks: invalid hook event %q", e)
}
