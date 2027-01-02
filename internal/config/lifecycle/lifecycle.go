// Package lifecycle owns the config-apply lifecycle matrix shared by runtime,
// API, CLI, web, docs, and codegen checks.
package lifecycle

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Lifecycle names how a desired config change becomes daemon runtime truth.
type Lifecycle string

const (
	// Live applies in-place and advances the active config generation.
	Live Lifecycle = "live"
	// LiveAdd applies a new catalog entry in-place and advances the active generation.
	LiveAdd Lifecycle = "live-add"
	// LiveRemoveIfUnused applies a removal only when the removed resource has no active users.
	LiveRemoveIfUnused Lifecycle = "live-remove-if-unused"
	// RestartRequired writes desired state but cannot update daemon runtime truth.
	RestartRequired Lifecycle = "restart-required"
	// SessionRebind applies to new sessions while existing sessions keep their bound runtime values.
	SessionRebind Lifecycle = "session-rebind"
)

// Status names the persisted apply-record state.
type Status string

const (
	StatusPendingApply Status = "pending_apply"
	StatusApplied      Status = "applied"
	StatusBlocked      Status = "blocked"
	StatusFailed       Status = "failed"
)

// DiffClass summarizes the broad subsystem touched by one apply attempt.
type DiffClass string

const (
	DiffClassLive               DiffClass = DiffClass(Live)
	DiffClassLiveAdd            DiffClass = DiffClass(LiveAdd)
	DiffClassLiveRemoveIfUnused DiffClass = DiffClass(LiveRemoveIfUnused)
	DiffClassRestartRequired    DiffClass = DiffClass(RestartRequired)
	DiffClassSessionRebind      DiffClass = DiffClass(SessionRebind)
)

// NextAction is the user/agent-facing recovery or continuation hint.
type NextAction string

const (
	NextActionNone          NextAction = "none"
	NextActionRestartDaemon NextAction = "restart-daemon"
	NextActionNewSession    NextAction = "new-session"
	NextActionRetry         NextAction = "retry"
)

const (
	pathDaemonReloadTimeoutProviders  = "daemon.reload_timeouts.providers"
	pathDaemonReloadTimeoutMCP        = "daemon.reload_timeouts.mcp"
	pathRoles                         = "roles"
	pathWindowManagerNavStackLimit    = "window_manager.nav_stack_limit"
	pathWindowManagerClosedEntryLimit = "window_manager.closed_entry_limit"
)

// Rule records the lifecycle for a config path pattern.
type Rule struct {
	Pattern   string
	Lifecycle Lifecycle
	DiffClass DiffClass
}

// Matrix is the canonical config lifecycle matrix. Patterns use "." path
// segments and "*" wildcards for one segment.
var Matrix = []Rule{
	{Pattern: "user_scope.work_dir", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "subagents.result_max_chars", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "remote.push.notices", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "remote.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "attention.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "provider_adapters.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "provider_proxy.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "provider_proxy.providers.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "provider_usage.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "provider_usage.providers.*.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "shell.*.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "desktop.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "skills.disabled_skills", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "skills.sources", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "skills.custom_sources", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: pathDaemonReloadTimeoutProviders, Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: pathDaemonReloadTimeoutMCP, Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "providers.*.runtime_mcp", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "providers.*.enabled", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "providers.*.models", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "providers.*.models.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "marketplace.catalog.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "marketplace.plugin_sources", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "marketplace.plugin_sources.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "extensions.trust.allow_unverified", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: pathRoles, Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: pathRoles + ".*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "providers.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "vault.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "mcp.oauth.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "mcp.stdio.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "mcp.status_probe_timeout", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "mcp.tool_call_timeout", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "mcp-servers.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "mcp_servers", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "hooks.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "extensions.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	// A session start reads its project config from the file, so a new session uses these keys at once.
	{Pattern: "defaults.agent", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "defaults.provider", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "defaults.model", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "defaults.reasoning_effort", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "defaults.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "agents.soul.*", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "agents.overrides.*", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	// Each check and each turn reads these keys again. The other keys are copied when the daemon starts.
	{Pattern: "agents.always_on.monthly_token_limit", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.monthly_usd_limit", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.hold_timeout", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.delivery_check", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.routine_suggestions", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.notices_per_day", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.memory_tidy", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.rotation_threshold", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.check_in_max_tool_calls", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.check_in_max_write_calls", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.check_in_audit_retention", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.move.max_payload_bytes", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.move.phase_timeout", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.swarm.enabled", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.swarm.max_live_members", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.repeat_limit", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.always_on.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "agents.heartbeat.triage_provider", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.heartbeat.triage_models.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.heartbeat.max_body_bytes", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.heartbeat.context_projection_bytes", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.heartbeat.allow_active_hours_preferences", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "agents.heartbeat.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "app.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "cases.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "limits.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "session.provider_fallback.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "session.busy_input.default_mode", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "session.checkpoints.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "session.component_catalog", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "session.derive.*", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "session.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "permissions.*", Lifecycle: SessionRebind, DiffClass: DiffClassSessionRebind},
	{Pattern: "tools.hosted_mcp.schema_max_bytes", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "tools.terminal.inspection", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "tools.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "http.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "daemon.keep_awake", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "daemon.memory_report_interval", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{
		Pattern:   "daemon.subprocess_health_escalation_threshold",
		Lifecycle: RestartRequired,
		DiffClass: DiffClassRestartRequired,
	},
	{Pattern: "daemon.socket", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "daemon.shutdown_grace", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "daemon.load.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "computers.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "automation.prechecks.max_concurrent", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "automation.prechecks.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "automation.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "loops.breaker.*", Lifecycle: Live, DiffClass: DiffClassLive},
	// Each run start reads the input defaults from the file.
	{Pattern: "loops.inputs.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "loops.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "goals.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "worktrees.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{
		Pattern:   "task.orchestration.profile.default_worktree_mode",
		Lifecycle: Live,
		DiffClass: DiffClassLive,
	},
	{Pattern: "task", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "task.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: pathWindowManagerNavStackLimit, Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: pathWindowManagerClosedEntryLimit, Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "window_manager.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "cmd_palette.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "observability.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "log.level", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "log.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "redact.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "native_apps.*", Lifecycle: Live, DiffClass: DiffClassLive},
	// Launch settings apply to the next Chromium process without a daemon restart.
	{Pattern: "browser.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "terminal.*", Lifecycle: Live, DiffClass: DiffClassLive},
	// Each request and approval reads the active limits.
	{Pattern: "credentials.*", Lifecycle: Live, DiffClass: DiffClassLive},
	// The CLI resolves the client budget per invocation, so a change applies live.
	{Pattern: "client.*", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "skills.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	{Pattern: "model_catalog.*", Lifecycle: RestartRequired, DiffClass: DiffClassRestartRequired},
	// The daemon ignores this removed section, so to unset its keys changes nothing in the running daemon.
	{Pattern: "autonomy", Lifecycle: Live, DiffClass: DiffClassLive},
	{Pattern: "autonomy.*", Lifecycle: Live, DiffClass: DiffClassLive},
}

// ClassifyPath returns the matrix rule for one changed config path.
func ClassifyPath(path string) (Rule, error) {
	normalized := normalizePath(path)
	if normalized == "" {
		return Rule{}, fmt.Errorf("config lifecycle: path is required")
	}
	for _, rule := range Matrix {
		if pathMatches(rule.Pattern, normalized) {
			return rule, nil
		}
	}
	return Rule{}, fmt.Errorf("config lifecycle: unsupported path %q", normalized)
}

// ClassifyPaths returns the aggregate lifecycle and diff class for a mutation.
func ClassifyPaths(paths []string) (Lifecycle, DiffClass, error) {
	if len(paths) == 0 {
		return Live, DiffClassLive, nil
	}
	var (
		lifecycle Lifecycle
		diffClass DiffClass
		seen      bool
	)
	for _, path := range paths {
		rule, err := ClassifyPath(path)
		if err != nil {
			return "", "", err
		}
		if !seen {
			lifecycle = rule.Lifecycle
			diffClass = rule.DiffClass
			seen = true
			continue
		}
		lifecycle = dominantLifecycle(lifecycle, rule.Lifecycle)
		diffClass = DiffClass(lifecycle)
	}
	return lifecycle, diffClass, nil
}

// DiffClassForRoot maps a settings section or collection name onto a diff class.
func DiffClassForRoot(root string) DiffClass {
	switch strings.TrimSpace(root) {
	case "always-on", "marketplace",
		"skills",
		pathRoles,
		"window-manager",
		"cmd-palette",
		"attention",
		"shell",
		"provider-adapters",
		"provider_adapters",
		"provider-usage",
		"provider_proxy", "provider_usage":
		return DiffClassLive
	default:
		return DiffClassRestartRequired
	}
}

// NextActionForLifecycle returns the canonical user-visible next action.
func NextActionForLifecycle(lifecycle Lifecycle, status Status) NextAction {
	switch {
	case status == StatusFailed:
		return NextActionRetry
	case lifecycle == RestartRequired && status == StatusBlocked:
		return NextActionRestartDaemon
	case lifecycle == SessionRebind && status == StatusApplied:
		return NextActionNewSession
	default:
		return NextActionNone
	}
}

// SortedMatrix returns a stable copy for docs and tests.
func SortedMatrix() []Rule {
	rules := append([]Rule(nil), Matrix...)
	slices.SortFunc(rules, func(left, right Rule) int {
		return cmp.Compare(left.Pattern, right.Pattern)
	})
	return rules
}

func normalizePath(path string) string {
	parts := strings.Split(strings.TrimSpace(path), ".")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, ".")
}

func pathMatches(pattern string, path string) bool {
	patternParts := strings.Split(normalizePath(pattern), ".")
	pathParts := strings.Split(normalizePath(path), ".")
	if len(patternParts) > 0 && patternParts[len(patternParts)-1] == "*" && len(pathParts) >= len(patternParts) {
		for i := range patternParts[:len(patternParts)-1] {
			if patternParts[i] == "*" {
				continue
			}
			if patternParts[i] != pathParts[i] {
				return false
			}
		}
		return true
	}
	if len(patternParts) != len(pathParts) {
		return false
	}
	for i, part := range patternParts {
		if part == "*" {
			continue
		}
		if part != pathParts[i] {
			return false
		}
	}
	return true
}

func dominantLifecycle(current Lifecycle, next Lifecycle) Lifecycle {
	rank := map[Lifecycle]int{
		Live:               0,
		LiveAdd:            1,
		LiveRemoveIfUnused: 2,
		SessionRebind:      3,
		RestartRequired:    4,
	}
	if rank[next] > rank[current] {
		return next
	}
	return current
}
