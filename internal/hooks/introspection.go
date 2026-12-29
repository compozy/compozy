package hooks

import (
	"slices"
	"strings"
	"time"
)

const (
	introspectionAuthoredContextObservationPatchValue = "AuthoredContextObservationPatch"
	introspectionAutomationFirePatchValue             = "AutomationFirePatch"
	introspectionAutomationObservationPatchValue      = "AutomationObservationPatch"
	introspectionCoordinatorObservationPatchValue     = "CoordinatorObservationPatch"
	introspectionLoopObservationPatchValue            = "LoopObservationPatch"
	introspectionSpawnObservationPatchValue           = "SpawnObservationPatch"
	introspectionTaskObservationPatchValue            = "TaskObservationPatch"
)

// CatalogFilter narrows the resolved hook catalog for one workspace/agent view.
type CatalogFilter struct {
	ProfileID     string
	WorkspaceID   string
	WorkspaceRoot string
	AgentName     string
	Event         HookEvent
	Source        *HookSource
	Mode          HookMode
}

// CatalogEntry describes one resolved hook in pipeline order.
type CatalogEntry struct {
	ApprovalState         string
	Order                 int
	Name                  string
	Event                 HookEvent
	Source                HookSource
	SkillSource           HookSkillSource
	Mode                  HookMode
	Required              bool
	Priority              int32
	Timeout               time.Duration
	ExecutorKind          HookExecutorKind
	Matcher               HookMatcher
	Metadata              map[string]string
	Retired               bool
	RetirementReplacement string
}

// EventFilter narrows the supported hook taxonomy for introspection APIs.
type EventFilter struct {
	Family   HookEventFamily
	SyncOnly bool
}

// EventDescriptor describes one supported hook event for introspection APIs.
type EventDescriptor struct {
	Event         HookEvent
	Family        HookEventFamily
	SyncEligible  bool
	PayloadSchema string
	PatchSchema   string
}

// Catalog returns the currently resolved hook catalog in deterministic pipeline order.
func (h *Hooks) Catalog(filter CatalogFilter) ([]CatalogEntry, error) {
	if h == nil {
		return nil, nil
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	entries := make([]CatalogEntry, 0)
	for _, event := range AllHookEvents() {
		order := 0
		for _, hook := range h.snapshot[event] {
			if !catalogHookMatchesFilter(hook, filter) {
				continue
			}
			executorKind := HookExecutorKind("")
			if hook.Executor != nil {
				executorKind = hook.Executor.Kind()
			}
			order++
			entries = append(entries, CatalogEntry{
				Order:        order,
				Name:         hook.Name,
				Event:        hook.Event,
				Source:       hook.Source,
				SkillSource:  hook.Decl.SkillSource,
				Mode:         hook.Mode,
				Required:     hook.Required,
				Priority:     hook.Priority,
				Timeout:      hook.Timeout,
				ExecutorKind: executorKind,
				Matcher:      hook.Matcher.Clone(),
				Metadata:     cloneStringMap(hook.Metadata),
			})
		}
	}

	entries = appendRetiredCatalogEntries(entries, h.retiredHooks, filter)
	return entries, nil
}

// AllEventDescriptors returns the hook taxonomy metadata in deterministic order.
func AllEventDescriptors() []EventDescriptor {
	return FilterEventDescriptors(EventFilter{})
}

// FilterEventDescriptors returns the hook taxonomy metadata in deterministic order.
func FilterEventDescriptors(filter EventFilter) []EventDescriptor {
	descriptors := make([]EventDescriptor, 0, len(allHookEvents))
	for _, event := range AllHookEvents() {
		if descriptor, ok := hookEventDescriptors[event]; ok {
			if filter.Family != "" && descriptor.Family != filter.Family {
				continue
			}
			if filter.SyncOnly && !descriptor.SyncEligible {
				continue
			}
			descriptors = append(descriptors, descriptor)
		}
	}
	return descriptors
}

func catalogHookMatchesFilter(hook *ResolvedHook, filter CatalogFilter) bool {
	if hook == nil {
		return false
	}
	if profileID := strings.TrimSpace(filter.ProfileID); profileID != "" {
		hookProfileID := strings.TrimSpace(hook.ProfileID)
		if hookProfileID != "" && hookProfileID != profileID {
			return false
		}
	}
	if filter.Event != "" && hook.Event != filter.Event {
		return false
	}
	if filter.Source != nil && hook.Source != *filter.Source {
		return false
	}
	if filter.Mode != "" && hook.Mode != filter.Mode {
		return false
	}
	if !catalogStringMatches(filter.AgentName, hook.Matcher.AgentName) {
		return false
	}
	if !catalogStringMatches(filter.WorkspaceID, hook.Matcher.WorkspaceID) ||
		slices.Contains(hook.Decl.PlacementWorkspaces(), filter.WorkspaceID) {
		return false
	}
	if !catalogStringMatches(filter.WorkspaceRoot, hook.Matcher.WorkspaceRoot) {
		return false
	}
	return true
}

func catalogStringMatches(filter string, value string) bool {
	if filter == "" || value == "" {
		return true
	}
	return matchStringField(value, filter)
}

// Clone isolates the optional matcher constraints.
func (src HookMatcher) Clone() HookMatcher {
	cloned := src
	if src.ToolReadOnly != nil {
		cloned.ToolReadOnly = new(*src.ToolReadOnly)
	}
	if src.CompactionMatcher != nil {
		cloned.CompactionMatcher = new(*src.CompactionMatcher)
	}
	if src.Autonomy != nil {
		cloned.Autonomy = new(*src.Autonomy)
	}
	return cloned
}

// WaitingCatalogEntry uses the active catalog filters without attaching an executor.
func WaitingCatalogEntry(raw HookDecl, filter CatalogFilter) (CatalogEntry, bool) {
	h, err := normalizeHookDecl(raw, nil, false)
	if err != nil || !h.Decl.EnabledValue() || !catalogHookMatchesFilter(&h, filter) {
		return CatalogEntry{}, false
	}
	return CatalogEntry{
		ApprovalState: "waiting",
		Name:          h.Name,
		Event:         h.Event,
		Source:        h.Source,
		SkillSource:   h.Decl.SkillSource,
		Mode:          h.Mode,
		Required:      h.Required,
		Priority:      h.Priority,
		Timeout:       h.Timeout,
		ExecutorKind:  h.Decl.ExecutorKind,
		Matcher:       h.Matcher.Clone(),
	}, true
}
