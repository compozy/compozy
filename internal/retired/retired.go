package retired

import (
	"maps"
	"slices"
	"strings"
)

// RemovalVersion is the breaking release version where the Task product surface was retired.
const RemovalVersion = "v0.9.0"

// Surface identifies a persisted-input or public-boundary namespace that recognizes retired names.
type Surface string

const (
	Tool             Surface = "tool"
	Toolset          Surface = "toolset"
	HookEvent        Surface = "hook_event"
	HookMatcher      Surface = "hook_matcher"
	HostMethod       Surface = "host_method"
	Permission       Surface = "permission"
	WatchEvent       Surface = "watch_event"
	WatchField       Surface = "watch_field"
	ConfigKey        Surface = "config_key"
	App              Surface = "app"
	AutomationTarget Surface = "automation_target"
)

const (
	// LegacyMaxActiveRunsConfigPath is the retired Task cap key translated per layer into [loops].
	LegacyMaxActiveRunsConfigPath = "task.orchestration.max_active_runs_per_workspace"
	// LoopsMaxActiveExecutionsConfigPath is the replacement cap key under [loops].
	LoopsMaxActiveExecutionsConfigPath = "loops.max_active_executions_per_workspace"
)

var retiredConfigKeyPrefixes = []string{
	"task",
	"autonomy",
	"roles.coordinator",
}

// Lookup recognizes retired names only at persisted-input and public boundaries.
func Lookup(surface Surface, name string) (replacement string, found bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	switch surface {
	case WatchEvent:
		return Lookup(HookEvent, name)
	case Permission:
		if replacement, ok := catalog[HostMethod][name]; ok {
			return replacement, true
		}
	case ConfigKey:
		if name == LegacyMaxActiveRunsConfigPath {
			return LoopsMaxActiveExecutionsConfigPath, true
		}
		for _, prefix := range retiredConfigKeyPrefixes {
			if name == prefix || strings.HasPrefix(name, prefix+".") {
				return "", true
			}
		}
	}
	replacement, found = catalog[surface][name]
	return replacement, found
}

// IsRetired reports whether name is recognized as retired on the given surface.
func IsRetired(surface Surface, name string) bool {
	_, found := Lookup(surface, name)
	return found
}

// LookupConfigPath reports whether a segmented TOML path refers to a retired config key or section.
func LookupConfigPath(path []string) (replacement string, found bool) {
	if len(path) == 0 {
		return "", false
	}
	segments := make([]string, 0, len(path))
	for _, segment := range path {
		trimmed := strings.TrimSpace(segment)
		if trimmed == "" {
			return "", false
		}
		segments = append(segments, trimmed)
	}
	return Lookup(ConfigKey, strings.Join(segments, "."))
}

// Names returns all explicitly cataloged retired names for a surface in sorted order.
func Names(surface Surface) []string {
	switch surface {
	case WatchEvent:
		return Names(HookEvent)
	case Permission:
		set := make(map[string]struct{}, len(catalog[Permission])+len(catalog[HostMethod]))
		for name := range catalog[Permission] {
			set[name] = struct{}{}
		}
		for name := range catalog[HostMethod] {
			set[name] = struct{}{}
		}
		names := slices.AppendSeq(make([]string, 0, len(set)), maps.Keys(set))
		slices.Sort(names)
		return names
	}
	entries := catalog[surface]
	if len(entries) == 0 {
		return nil
	}
	names := slices.AppendSeq(make([]string, 0, len(entries)), maps.Keys(entries))
	slices.Sort(names)
	return names
}
