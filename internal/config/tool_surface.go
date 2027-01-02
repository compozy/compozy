package config

import (
	"cmp"
	"errors"
	"fmt"

	"reflect"
	"slices"

	"strings"
	"time"
)

const (
	toolSurfaceAgentsHeartbeatContextProjectionBytesPath       = "agents.heartbeat.context_projection_bytes"
	toolSurfaceAgentsHeartbeatMaxBodyBytesPath                 = "agents.heartbeat.max_body_bytes"
	toolSurfaceAgentsHeartbeatMaxWakesPerCyclePath             = "agents.heartbeat.max_wakes_per_cycle"
	toolSurfaceAgentsHeartbeatMinIntervalPath                  = "agents.heartbeat.min_interval"
	toolSurfaceAgentsHeartbeatSessionHealthHookMinIntervalPath = "agents.heartbeat.session_health_hook_min_interval"
	toolSurfaceAgentsHeartbeatSessionHealthStaleAfterPath      = "agents.heartbeat.session_health_stale_after"
	toolSurfaceAgentsHeartbeatWakeCooldownPath                 = "agents.heartbeat.wake_cooldown"
	toolSurfaceAgentsHeartbeatWakeEventRetentionPath           = "agents.heartbeat.wake_event_retention"
	toolSurfaceAgentsSoulContextProjectionBytesPath            = "agents.soul.context_projection_bytes"
	toolSurfaceAgentsSoulMaxBodyBytesPath                      = "agents.soul.max_body_bytes"
	toolSurfaceAuthLoginCommandKey                             = "auth_login_command"
	toolSurfaceCommandKey                                      = "command"
	toolSurfaceDefaultKey                                      = "default"
	toolSurfaceDaemonSubprocessHealthEscalationThresholdPath   = "daemon.subprocess_health_escalation_threshold"
	toolSurfaceDefaultsAgentPath                               = "defaults.agent"
	toolSurfaceEventKey                                        = "event"
	toolSurfaceHooksKey                                        = "hooks"
	toolSurfaceMarketplaceKey                                  = "marketplace"
	toolSurfaceMCPServersKey                                   = "mcp_servers"
	toolSurfacePermissionsKey                                  = "permissions"
	toolSurfaceToolsDefaultMaxResultBytesPath                  = "tools.default_max_result_bytes"
	toolSurfaceToolsArtifactsMaxAgePath                        = "tools.artifacts.max_age"
	toolSurfaceToolsArtifactsMaxBytesPath                      = "tools.artifacts.max_bytes"
	toolSurfaceToolsArtifactsMaxCountPath                      = "tools.artifacts.max_count"
	toolSurfaceToolsClarifyTimeoutPath                         = "tools.clarify.timeout"
	toolSurfaceWebhookSecretRefKey                             = "webhook_secret_ref"
)

// toolSurfaceToolsClarifyTimeoutSegments splits the boot-scoped clarify
// timeout path for scope checks without repeating its segments.
var toolSurfaceToolsClarifyTimeoutSegments = strings.Split(toolSurfaceToolsClarifyTimeoutPath, ".")

const mcpConfigKey = "mcp"

// mcpStdioConfigSegments prefixes the boot-scoped stdio MCP process reuse keys.
var mcpStdioConfigSegments = []string{mcpConfigKey, "stdio"}

// mcpStatusProbeTimeoutSegments names the boot-scoped MCP status probe deadline.
var mcpStatusProbeTimeoutSegments = []string{mcpConfigKey, "status_probe_timeout"}

// mcpToolCallTimeoutSegments names the boot-scoped default limit of one MCP tool call.
var mcpToolCallTimeoutSegments = []string{mcpConfigKey, "tool_call_timeout"}

var sessionAuthRecoverySegments = []string{sessionConfigKey, "auth_recovery"}

// sessionSpawnSegments prefixes the boot-scoped default spawn budget keys.
var sessionSpawnSegments = []string{sessionConfigKey, "spawn"}

var sessionMaxHopsSegments = []string{sessionConfigKey, "messaging", "max_hops"}

var (
	configToolDurationType = reflect.TypeFor[time.Duration]()

	agentMutableConfigKinds = mergeAgentMutableConfigKinds(map[string]ValueKind{
		browserConfigKey + "." + browserStreamMaxFPSKey:            ConfigValueInt,
		browserConfigKey + "." + browserRenderDensityKey:           ConfigValueInt,
		"provider_usage.enabled":                                   ConfigValueBool,
		"provider_usage.refresh_interval":                          ConfigValueDuration,
		"provider_adapters.auto_update":                            ConfigValueBool,
		"subagents.result_max_chars":                               ConfigValueInt,
		"app.update_check":                                         ConfigValueBool,
		appUpdateCheckIntervalPath:                                 ConfigValueDuration,
		toolSurfaceDefaultsAgentPath:                               ConfigValueString,
		"user_scope.work_dir":                                      ConfigValueString,
		"remote.push.notices":                                      ConfigValueBool,
		"remote.push.enabled":                                      ConfigValueBool,
		remoteReminderDelaysPath:                                   ConfigValueStringSlice,
		"remote.push.quiet_hours":                                  ConfigValueString,
		"remote.push.preview":                                      ConfigValueString,
		"defaults.provider":                                        ConfigValueString,
		configDefaultsModelPath:                                    ConfigValueString,
		configDefaultsReasoningEffortPath:                          ConfigValueString,
		configDefaultsTimezonePath:                                 ConfigValueString,
		"agents.always_on.delivery_check":                          ConfigValueBool,
		"agents.always_on.routine_suggestions":                     ConfigValueBool,
		"agents.always_on.memory_tidy":                             ConfigValueBool,
		"agents.always_on.rotation_threshold":                      ConfigValueFloat,
		"agents.always_on.unattended_turn_limit":                   ConfigValueInt,
		"agents.always_on.max_active_instances":                    ConfigValueInt,
		"agents.always_on.move.max_payload_bytes":                  ConfigValueInt64,
		"agents.always_on.move.phase_timeout":                      ConfigValueDuration,
		"agents.always_on.swarm.enabled":                           ConfigValueBool,
		"agents.always_on.swarm.max_live_members":                  ConfigValueInt,
		"agents.always_on.repeat_limit":                            ConfigValueInt,
		"agents.always_on.max_proposals":                           ConfigValueInt,
		"agents.always_on.triage_timeout":                          ConfigValueDuration,
		"agents.always_on.hold_timeout":                            ConfigValueDuration,
		"agents.always_on.approval_timeout":                        ConfigValueDuration,
		"agents.soul.enabled":                                      ConfigValueBool,
		toolSurfaceAgentsSoulMaxBodyBytesPath:                      ConfigValueInt64,
		toolSurfaceAgentsSoulContextProjectionBytesPath:            ConfigValueInt64,
		"agents.heartbeat.sources.scripts_enabled":                 ConfigValueBool,
		"agents.heartbeat.sources.timeout":                         ConfigValueDuration,
		"agents.heartbeat.sources.max_concurrent_polls":            ConfigValueInt,
		"agents.heartbeat.sources.max_per_agent":                   ConfigValueInt,
		"agents.heartbeat.sources.max_items":                       ConfigValueInt,
		"agents.heartbeat.sources.max_output_bytes":                ConfigValueInt,
		"agents.heartbeat.sources.max_state_bytes":                 ConfigValueInt,
		"agents.heartbeat.sources.failure_threshold":               ConfigValueInt,
		"agents.heartbeat.sources.env_allow":                       ConfigValueStringSlice,
		"agents.heartbeat.enabled":                                 ConfigValueBool,
		toolSurfaceAgentsHeartbeatMaxBodyBytesPath:                 ConfigValueInt64,
		toolSurfaceAgentsHeartbeatContextProjectionBytesPath:       ConfigValueInt64,
		toolSurfaceAgentsHeartbeatMinIntervalPath:                  ConfigValueDuration,
		"agents.heartbeat.default_interval":                        ConfigValueDuration,
		toolSurfaceAgentsHeartbeatWakeCooldownPath:                 ConfigValueDuration,
		toolSurfaceAgentsHeartbeatMaxWakesPerCyclePath:             ConfigValueInt,
		"agents.heartbeat.active_session_only":                     ConfigValueBool,
		"agents.heartbeat.allow_active_hours_preferences":          ConfigValueBool,
		toolSurfaceAgentsHeartbeatWakeEventRetentionPath:           ConfigValueDuration,
		"cases.retention":                                          ConfigValueDuration,
		"agents.heartbeat.quiet_backoff_cap":                       ConfigValueDuration,
		"agents.heartbeat.max_interval":                            ConfigValueDuration,
		"agents.heartbeat.max_concurrent_triage":                   ConfigValueInt,
		"agents.heartbeat.triage_provider":                         ConfigValueString,
		"agents.heartbeat.fatigue_limit":                           ConfigValueInt,
		toolSurfaceAgentsHeartbeatSessionHealthStaleAfterPath:      ConfigValueDuration,
		toolSurfaceAgentsHeartbeatSessionHealthHookMinIntervalPath: ConfigValueDuration,
		"limits.max_concurrent_agents":                             ConfigValueInt,
		"session.limits.timeout":                                   ConfigValueDuration,
		"session.stop.cooperative_grace":                           ConfigValueDuration,
		"daemon.shutdown_grace":                                    ConfigValueDuration,
		"session.restart.auto_continue":                            ConfigValueBool,
		"session.component_catalog":                                ConfigValueBool,
		"session.restart.max_attempts":                             ConfigValueInt,
		"session.restart.window":                                   ConfigValueDuration,
		"session.provider_fallback.on_limit":                       ConfigValueBool,
		"session.provider_fallback.min_wait":                       ConfigValueDuration,
		"session.auth_recovery.enabled":                            ConfigValueBool,
		"session.auth_recovery.window":                             ConfigValueDuration,
		"session.auth_recovery.initial_delay":                      ConfigValueDuration,
		"session.auth_recovery.max_delay":                          ConfigValueDuration,
		"session.supervision.activity_heartbeat_interval":          ConfigValueDuration,
		"session.supervision.progress_notify_interval":             ConfigValueDuration,
		"session.supervision.prompt_deadline":                      ConfigValueDuration,
		"session.supervision.inactivity_warning_after":             ConfigValueDuration,
		"session.supervision.inactivity_timeout":                   ConfigValueDuration,
		"session.supervision.quiet_after":                          ConfigValueDuration,
		"session.supervision.stop_grace":                           ConfigValueDuration,
		"session.supervision.idle_release_after":                   ConfigValueDuration,
		"session.supervision.timeout_cancel_grace":                 ConfigValueDuration,
		"session.busy_input.default_mode":                          ConfigValueString,
		"session.busy_input.steer_boundary_timeout":                ConfigValueDuration,
		"session.busy_input.queue_cap":                             ConfigValueInt,
		"session.checkpoints.enabled":                              ConfigValueBool,
		"session.checkpoints.capture_timeout":                      ConfigValueDuration,
		"session.checkpoints.max_untracked_file_bytes":             ConfigValueInt64,
		"session.checkpoints.max_checkpoints_per_session":          ConfigValueInt,
		"session.checkpoints.retention":                            ConfigValueDuration,
		"session.move.max_bundle_bytes":                            ConfigValueInt64,
		"session.move.max_transcript_bytes":                        ConfigValueInt64,
		"session.move.retention":                                   ConfigValueDuration,
		"session.move.phase_timeout":                               ConfigValueDuration,
		"session.move.writer_stop_timeout":                         ConfigValueDuration,
		"session.move.clone_root":                                  ConfigValueString,
		"session.move.ignored_regenerable":                         ConfigValueStringSlice,
		"session.busy_input.max_text_bytes":                        ConfigValueInt,
		"session.messaging.max_hops":                               ConfigValueInt,
		"session.messaging.rate_limit_messages":                    ConfigValueInt,
		"session.messaging.rate_limit_window":                      ConfigValueDuration,
		"session.messaging.reply_watch_ttl":                        ConfigValueDuration,
		"session.messaging.queue_promote_after":                    ConfigValueDuration,
		"session.spawn.max_children":                               ConfigValueInt,
		toolSurfaceDaemonSubprocessHealthEscalationThresholdPath:   ConfigValueInt,
		daemonLoadAgentNicenessPath:                                ConfigValueInt,
		daemonLoadAdmissionThreshold:                               ConfigValueFloat,
		daemonLoadAdmissionMaxWaitPath:                             ConfigValueDuration,
		"redact.enabled":                                           ConfigValueBool,
		"marketplace.catalog.ttl":                                  ConfigValueDuration,
		"marketplace.catalog.timeout":                              ConfigValueDuration,
		"skills.enabled":                                           ConfigValueBool,
		"skills.sources":                                           ConfigValueStringSlice,
		"skills.custom_sources":                                    ConfigValueStringSlice,
		"skills.disabled_skills":                                   ConfigValueStringSlice,
		"skills.poll_interval":                                     ConfigValueDuration,
		"shell.sessions.sort":                                      ConfigValueString,
		"shell.sessions.group_by":                                  ConfigValueString,
		"shell.sessions.computers":                                 ConfigValueString,
		"shell.sessions.always_on":                                 ConfigValueString,
		"shell.sessions.scope":                                     ConfigValueString,
		"cmd_palette.fallback_targets":                             ConfigValueStringSlice,
		"cmd_palette.personalization":                              ConfigValueBool,
		toolSurfaceToolsDefaultMaxResultBytesPath:                  ConfigValueInt64,
		toolSurfaceToolsArtifactsMaxAgePath:                        ConfigValueDuration,
		toolSurfaceToolsArtifactsMaxBytesPath:                      ConfigValueInt64,
		toolSurfaceToolsArtifactsMaxCountPath:                      ConfigValueInt,
		toolSurfaceToolsClarifyTimeoutPath:                         ConfigValueDuration,
	}, roleMutableConfigKinds, automationToolPathKinds(), loopAndGoalToolPathKinds(),
		worktreeToolSurfaceMutableConfigKinds(), sessionAttachmentsToolPathKinds(),
		sessionVoiceToolPathKinds())
)

// RedactedConfigMap converts config to the same redacted map shape used by operator-facing CLI output.
func RedactedConfigMap(cfg *Config) map[string]any {
	// Reflection avoids a duplicate TOML schema on the administrative path measured by BenchmarkRedactedConfigMap.
	node, ok := configNodeFromValue(reflect.ValueOf(cfg), "")
	if !ok {
		return map[string]any{}
	}
	values, ok := node.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	addQuietCompatibilityView(cfg, values)
	addWorktreeCloneCompatibilityView(cfg, values)
	addAutomationTimezoneView(cfg, values)
	maskLoopInputSecrets(values)
	return values
}

// FlattenConfigEntries returns deterministic flattened config entries.
func FlattenConfigEntries(configMap map[string]any) []Entry {
	entries := make([]Entry, 0)
	flattenConfigValue(&entries, "", configMap, false)
	slices.SortFunc(entries, func(left, right Entry) int {
		return cmp.Compare(left.Path, right.Path)
	})
	return entries
}

// DiffConfigEntries returns sorted redacted differences between two effective entry sets.
func DiffConfigEntries(before []Entry, after []Entry) []DiffEntry {
	beforeByPath := make(map[string]Entry, len(before))
	for _, entry := range before {
		beforeByPath[entry.Path] = entry
	}
	afterByPath := make(map[string]Entry, len(after))
	for _, entry := range after {
		afterByPath[entry.Path] = entry
	}
	paths := make(map[string]struct{}, len(beforeByPath)+len(afterByPath))
	for path := range beforeByPath {
		paths[path] = struct{}{}
	}
	for path := range afterByPath {
		paths[path] = struct{}{}
	}

	diff := make([]DiffEntry, 0)
	for path := range paths {
		left, hasLeft := beforeByPath[path]
		right, hasRight := afterByPath[path]
		if hasLeft && hasRight && reflect.DeepEqual(left.Value, right.Value) && left.Redacted == right.Redacted {
			continue
		}
		entry := DiffEntry{Path: path}
		if hasLeft {
			entry.Before = left.Value
			entry.BeforeRedacted = left.Redacted
		}
		if hasRight {
			entry.After = right.Value
			entry.AfterRedacted = right.Redacted
		}
		diff = append(diff, entry)
	}
	slices.SortFunc(diff, func(left, right DiffEntry) int {
		return cmp.Compare(left.Path, right.Path)
	})
	return diff
}

// ParseDottedConfigPath parses a user-facing dotted config path.
func ParseDottedConfigPath(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("config: config path is required")
	}
	parts := strings.Split(trimmed, ".")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		segment := strings.TrimSpace(part)
		if segment == "" {
			return nil, fmt.Errorf("config: config path %q contains an empty segment", trimmed)
		}
		clean = append(clean, segment)
	}
	if err := ValidateRemovedConfigPath(clean); err != nil {
		return nil, err
	}
	return parts, nil
}

// ClassifyToolConfigUnsetPath applies the agent-facing config unset policy, allowing
// permanent removal of retired Task, Autonomy, and Coordinator config paths.
func ClassifyToolConfigUnsetPath(path []string) (PathPolicy, error) {
	clean, err := normalizeMutationPath(path)
	if err != nil {
		return PathPolicy{}, err
	}
	if IsRetiredConfigPath(clean) {
		return PathPolicy{Segments: clean, Kind: ConfigValueScalar, Denial: ConfigPathAllowed}, nil
	}
	return ClassifyToolConfigPath(clean)
}

// ClassifyToolConfigPath applies the agent-facing mutable config policy.
func ClassifyToolConfigPath(path []string) (PathPolicy, error) {
	clean, err := normalizeMutationPath(path)
	if err != nil {
		return PathPolicy{}, err
	}
	clean = CanonicalToolConfigPath(clean)
	policy := PathPolicy{Segments: clean, Kind: ConfigValueString}
	if kind, ok := sessionEnvMutationKind(clean); ok {
		policy.Kind = kind
		return policy, nil
	}
	if len(clean) == 4 && clean[0] == AgentsDirName && clean[1] == "heartbeat" && clean[2] == "triage_models" {
		policy.Kind = ConfigValueString
		return policy, nil
	}
	joined := strings.Join(clean, ".")
	if kind, ok := agentMutableConfigKinds[joined]; ok {
		policy.Kind = kind
		return policy, nil
	}
	if len(clean) == 4 && clean[0] == LoopsConfigKey && clean[1] == LoopInputsConfigKey {
		policy.Kind = ConfigValueLoopInput
		return policy, nil
	}
	if IsMonthlyBudgetConfigPath(clean) {
		policy.Denial = ConfigPathForbidden
		return policy, nil
	}
	if configPathIsSecret(clean) {
		policy.Denial = ConfigPathSecretForbidden
		return policy, nil
	}
	if configPathHasArraySyntax(clean) {
		policy.Denial = ConfigPathForbidden
		return policy, nil
	}
	if configPathIsTrustRoot(clean) {
		policy.Denial = ConfigPathTrustForbidden
		return policy, nil
	}
	if providerUsageToolPath(clean) {
		policy.Kind = ConfigValueBool
		return policy, nil
	}
	if providerPolicy, ok := providerMutableConfigPolicy(clean); ok {
		return providerPolicy, nil
	}
	policy.Denial = ConfigPathForbidden
	return policy, nil
}

// NormalizeToolConfigValue coerces a JSON-decoded tool value into a supported TOML value.
func NormalizeToolConfigValue(kind ValueKind, value any) (any, error) {
	switch kind {
	case ConfigValueSessionEnv, ConfigValueSessionEnvBinding:
		return normalizeSessionEnvMutation(kind, value)
	case ConfigValueString:
		typed, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("config: expected string value, got %T", value)
		}
		return typed, nil
	case ConfigValueBool:
		return coerceConfigBool(value)
	case ConfigValueInt:
		return coerceConfigInt(value)
	case ConfigValueInt64:
		return coerceConfigInt64(value)
	case ConfigValueUint64:
		return coerceConfigUint64(value)
	case ConfigValueFloat:
		return coerceConfigFloat(value)
	case ConfigValueDuration:
		raw, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("config: expected duration string, got %T", value)
		}
		trimmed := strings.TrimSpace(raw)
		if _, err := time.ParseDuration(trimmed); err != nil {
			return nil, fmt.Errorf("config: parse duration value %q: %w", raw, err)
		}
		return trimmed, nil
	case ConfigValueStringSlice:
		return coerceConfigStringSlice(value)
	case ConfigValueTable:
		table, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("config: expected object value, got %T", value)
		}
		return normalizeTreeValue(table)
	case ConfigValueACPOptions:
		return normalizeToolACPOptions(value)
	case ConfigValueScalar, ConfigValueLoopInput:
		return normalizeScalarConfigValue(kind, value)
	default:
		return nil, fmt.Errorf("config: unsupported config value kind %d", kind)
	}
}

func normalizeScalarConfigValue(kind ValueKind, value any) (any, error) {
	if kind == ConfigValueLoopInput {
		if table, ok := value.(map[string]any); ok {
			return normalizeTreeValue(table)
		}
	}
	switch value.(type) {
	case string, bool:
		return value, nil
	}
	if normalized, ok := normalizeIntegerValue(value); ok {
		return normalized, nil
	}
	if normalized, ok := normalizeUnsignedValue(value); ok {
		return normalized, nil
	}
	if normalized, ok := normalizeFloatValue(value); ok {
		return normalized, nil
	}
	if kind == ConfigValueLoopInput {
		return nil, fmt.Errorf("config: expected string, boolean, number, or object value, got %T", value)
	}
	return nil, fmt.Errorf("config: expected string, boolean, or number value, got %T", value)
}

func providerMutableConfigPolicy(clean []string) (PathPolicy, bool) {
	policy := PathPolicy{Segments: clean, Kind: ConfigValueString}
	if len(clean) == 3 && clean[0] == providersConfigKey {
		switch clean[2] {
		case toolSurfaceCommandKey,
			"auth_mode",
			"env_policy",
			"home_policy",
			"runtime_mcp",
			"steer_capability",
			"session_mcp_transport",
			"auth_status_command":
			policy.Kind = ConfigValueString
			return policy, true
		case toolSurfaceAuthLoginCommandKey:
			policy.Kind = ConfigValueString
			policy.Redacted = true
			return policy, true
		case "auto_compact_window":
			policy.Kind = ConfigValueInt
			return policy, true
		case "session_mcp", "enabled":
			policy.Kind = ConfigValueBool
			return policy, true
		}
	}
	if len(clean) == 4 && clean[0] == providersConfigKey && clean[2] == toolSurfaceModelsKey {
		if clean[3] == toolSurfaceDefaultKey {
			policy.Kind = ConfigValueString
			return policy, true
		}
	}
	return PathPolicy{}, false
}
