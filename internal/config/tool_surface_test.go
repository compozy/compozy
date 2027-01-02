package config

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config/lifecycle"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

func TestToolConfigPathPolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		path     string
		denial   PathDenial
		kind     ValueKind
		redacted bool
	}{
		{
			name: "Should allow Claude compact window as tokens",
			path: "providers.claude.auto_compact_window",
			kind: ConfigValueInt,
		},
		{
			name:   "Should keep monthly USD limits under operator control",
			path:   "agents.always_on.monthly_usd_limit",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should keep monthly token limits under operator control",
			path:   "agents.always_on.monthly_token_limit",
			denial: ConfigPathForbidden,
		},
		{
			name: "Should allow the move size limit",
			path: "agents.always_on.move.max_payload_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow the move phase timeout",
			path: "agents.always_on.move.phase_timeout",
			kind: ConfigValueDuration,
		},
		{name: "Should reserve the daily notice limit for the operator", path: "agents.always_on.notices_per_day",
			denial: ConfigPathForbidden},
		{name: "Should allow rotation threshold", path: "agents.always_on.rotation_threshold", kind: ConfigValueFloat},
		{name: "Should allow unattended limit", path: "agents.always_on.unattended_turn_limit", kind: ConfigValueInt},
		{name: "Should allow instance limit", path: "agents.always_on.max_active_instances", kind: ConfigValueInt},
		{name: "Should allow proposal limit", path: "agents.always_on.max_proposals", kind: ConfigValueInt},
		{name: "Should allow triage timeout", path: "agents.always_on.triage_timeout", kind: ConfigValueDuration},
		{name: "Should allow maximum check interval", path: "agents.heartbeat.max_interval", kind: ConfigValueDuration},
		{name: "Should allow triage concurrency", path: "agents.heartbeat.max_concurrent_triage", kind: ConfigValueInt},
		{name: "Should reject agent mutation of Claude Keychain consent",
			path: "provider_usage.providers.claude.keychain_access", denial: ConfigPathForbidden},
		{name: "Should allow provider usage enablement",
			path: "provider_usage.enabled", kind: ConfigValueBool},
		{name: "Should allow the adapter update policy",
			path: "provider_adapters.auto_update", kind: ConfigValueBool},
		{name: "Should allow the reminder schedule", path: "remote.push.reminder_delays", kind: ConfigValueStringSlice},
		{name: "Should allow agent notices", path: "remote.push.notices", kind: ConfigValueBool},
		{name: "Should allow quiet hours", path: "remote.push.quiet_hours", kind: ConfigValueString},
		{name: "Should allow phone notification enablement", path: "remote.push.enabled", kind: ConfigValueBool},
		{name: "Should allow the phone notification preview", path: "remote.push.preview", kind: ConfigValueString},
		{name: "Should reject agent mutation of the remote listener",
			path: "remote.listener", denial: ConfigPathForbidden},
		{name: "Should allow provider usage refresh interval",
			path: "provider_usage.refresh_interval", kind: ConfigValueDuration},
		{name: "Should allow Claude usage enablement",
			path: "provider_usage.providers.claude.enabled", kind: ConfigValueBool},
		{name: "Should reject parent provider usage replacement",
			path: "provider_usage.providers.claude", denial: ConfigPathForbidden},
		{name: "Should keep desktop close behavior under operator control",
			path: "desktop.close_behavior", denial: ConfigPathForbidden},
		{name: "Should keep host sleep behavior under operator control",
			path: "daemon.keep_awake", denial: ConfigPathTrustForbidden},
		{name: "Should reject agent mutation of the desktop editor command",
			path: "desktop.editor_command", denial: ConfigPathForbidden},

		{
			name: "Should reject Vault key provider trust root",
			path: "vault.key_provider", denial: ConfigPathTrustForbidden,
		},
		{
			name: "Should allow provider enabled toggle",
			path: "providers.gemini.enabled", kind: ConfigValueBool,
		},
		{
			name: "Should allow provider steer capability mutation",
			path: "providers.codex.steer_capability", kind: ConfigValueString,
		},
		{
			name: "Should allow desktop update check mutation",
			path: "app.update_check",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow desktop update interval mutation",
			path: appUpdateCheckIntervalPath,
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow default agent mutation",
			path: "defaults.agent",
			kind: ConfigValueString,
		},
		{
			name: "Should allow concurrent agent limit mutation",
			path: "limits.max_concurrent_agents",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow automatic title enablement mutation",
			path: "roles.auto_title.enabled",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow redaction enablement mutation",
			path: "redact.enabled",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow automation suggestion pending cap mutation",
			path: "automation.suggestions.pending_cap",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow session attachment max file bytes mutation",
			path: "session.attachments.max_file_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow session attachment prompt count mutation",
			path: "session.attachments.max_files_per_prompt",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow session attachment allowed mime mutation",
			path: "session.attachments.allowed_mime",
			kind: ConfigValueStringSlice,
		},
		{
			name: "Should allow session attachment retention count mutation",
			path: "session.attachments.retention.max_count",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow session attachment retention bytes mutation",
			path: "session.attachments.retention.max_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow session attachment retention age mutation",
			path: "session.attachments.retention.max_age",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow soul enabled mutation",
			path: "agents.soul.enabled",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow soul max body limit mutation",
			path: "agents.soul.max_body_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow soul context projection mutation",
			path: "agents.soul.context_projection_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow heartbeat enabled mutation",
			path: "agents.heartbeat.enabled",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow heartbeat max body limit mutation",
			path: "agents.heartbeat.max_body_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow heartbeat context projection mutation",
			path: "agents.heartbeat.context_projection_bytes",
			kind: ConfigValueInt64,
		},
		{
			name: "Should allow heartbeat min interval mutation",
			path: "agents.heartbeat.min_interval",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow heartbeat default interval mutation",
			path: "agents.heartbeat.default_interval",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow heartbeat wake cooldown mutation",
			path: "agents.heartbeat.wake_cooldown",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow heartbeat max wakes mutation",
			path: "agents.heartbeat.max_wakes_per_cycle",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow heartbeat active session only mutation",
			path: "agents.heartbeat.active_session_only",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow heartbeat active hours preference mutation",
			path: "agents.heartbeat.allow_active_hours_preferences",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow heartbeat wake event retention mutation",
			path: "agents.heartbeat.wake_event_retention",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow heartbeat stale health mutation",
			path: "agents.heartbeat.session_health_stale_after",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow heartbeat health hook interval mutation",
			path: "agents.heartbeat.session_health_hook_min_interval",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow worktree root mutation",
			path: worktreeRootConfigPath,
			kind: ConfigValueString,
		},
		{
			name: "Should allow worktree branch namespace mutation",
			path: worktreeNamespaceConfigPath,
			kind: ConfigValueString,
		},
		{
			name: "Should allow worktree copy list mutation",
			path: worktreeCopyListConfigPath,
			kind: ConfigValueStringSlice,
		},
		{
			name: "Should allow worktree setup command mutation",
			path: worktreeSetupCommandPath,
			kind: ConfigValueString,
		},
		{
			name: "Should allow worktree setup timeout mutation",
			path: worktreeSetupTimeoutPath,
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow worktree teardown command mutation",
			path: worktreeTeardownCommandPath,
			kind: ConfigValueString,
		},
		{
			name: "Should allow worktree teardown timeout mutation",
			path: worktreeTeardownTimeoutPath,
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow worktree discovery cache mutation",
			path: worktreeDiscoveryTTLPath,
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow full roles section mutation",
			path: "roles",
			kind: ConfigValueTable,
		},
		{
			name: "Should allow review role effort selection",
			path: "roles.action_review.reasoning_effort",
			kind: ConfigValueString,
		},
		{
			name: "Should allow background role activation",
			path: "roles.background.enabled",
			kind: ConfigValueBool,
		},
		{
			name: "Should allow auto-title role model mutation",
			path: "roles.auto_title.model",
			kind: ConfigValueString,
		},

		{
			name: "Should allow Marketplace catalog TTL mutation",
			path: "marketplace.catalog.ttl",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow Marketplace catalog timeout mutation",
			path: "marketplace.catalog.timeout",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow shell session sort mutation",
			path: "shell.sessions.sort",
			kind: ConfigValueString,
		},
		{
			name: "Should allow shell session computer layout mutation",
			path: "shell.sessions.computers",
			kind: ConfigValueString,
		},
		{
			name: "Should allow shell session always-on placement mutation",
			path: "shell.sessions.always_on",
			kind: ConfigValueString,
		},
		{
			name: "Should allow shell session scope mutation",
			path: "shell.sessions.scope",
			kind: ConfigValueString,
		},
		{
			name: "Should allow subprocess health escalation threshold mutation",
			path: "daemon.subprocess_health_escalation_threshold",
			kind: ConfigValueInt,
		},
		{
			name:     "Should allow write-only provider login command mutation",
			path:     "providers.claude.auth_login_command",
			kind:     ConfigValueString,
			redacted: true,
		},
		{
			// The shipped agent-facing reference states these two keys are writable by
			// compozy__config_set. Keep that statement true: they are listed in
			// skillsConfigPathIsTrustRoot but the agent-mutable lookup returns first, so a change
			// that reorders those checks would silently start denying them and falsify the doc.
			name: "Should allow skill source preset mutation",
			path: "skills.sources",
			kind: ConfigValueStringSlice,
		},
		{
			name: "Should allow skill custom source mutation",
			path: "skills.custom_sources",
			kind: ConfigValueStringSlice,
		},
		{
			// The timeout policy is operated via `compozy config set tools.clarify.timeout`.
			name: "Should allow clarify timeout mutation",
			path: "tools.clarify.timeout",
			kind: ConfigValueDuration,
		},
		{
			name:   "Should reject daemon socket trust root",
			path:   "daemon.socket",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject HTTP port trust root",
			path:   "http.port",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject provider secret binding",
			path:   "providers.claude.credential_slots[0].secret_ref",
			denial: ConfigPathSecretForbidden,
		},
		{
			name:   "Should reject MCP auth secret path",
			path:   "mcp_servers[0].env.TOKEN",
			denial: ConfigPathSecretForbidden,
		},
		{
			name:   "Should reject provider command trust root",
			path:   "providers.claude.command",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject agent mutation of an operator agent permission override",
			path:   "agents.overrides.orchestrator.permissions",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject agent mutation of provider full access preference",
			path:   "permissions.provider_full_access",
			denial: ConfigPathTrustForbidden,
		},

		{
			name:   "Should reject removed automatic title path",
			path:   "session.auto_title_enabled",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should reject tool policy trust root",
			path:   "tools.policy.external_default",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject extension trust root",
			path:   "extensions.sources.github.enabled",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject Marketplace catalog feed trust root",
			path:   "marketplace.catalog.base_url",
			denial: ConfigPathTrustForbidden,
		},
		{
			// The dictation endpoint receives the operator's microphone audio.
			name:   "Should reject voice dictation endpoint trust root",
			path:   "session.voice.endpoint",
			denial: ConfigPathTrustForbidden,
		},
		{
			// Telemetry settings decide what leaves the machine and where, so every OTLP key stays operator-only.
			name:   "Should reject OTLP export switch trust root",
			path:   "observability.otel.enabled",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject OTLP sample ratio trust root",
			path:   "observability.otel.sample_ratio",
			denial: ConfigPathTrustForbidden,
		},
		{
			// The collector endpoint decides where the resolved export headers are sent, so an agent that
			// could rewrite it would redirect operator credentials to a host it controls.
			name:   "Should reject OTLP export endpoint trust root",
			path:   "observability.otel.endpoint",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject OTLP provider forwarding trust root",
			path:   "observability.otel.forward_to_providers",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject OTLP header ref table trust root",
			path:   "observability.otel.headers",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject OTLP header ref entry trust root",
			path:   "observability.otel.headers.api-key",
			denial: ConfigPathTrustForbidden,
		},
		{
			name:   "Should reject hook declarations through config tools",
			path:   "hooks.declarations",
			denial: ConfigPathTrustForbidden,
		},
		{
			name: "Should allow delivery retry attempts",
			path: "loops.defaults.delivery.retry.max_attempts",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow delivery retry base",
			path: "loops.defaults.delivery.retry.backoff_base",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow delivery retry maximum",
			path: "loops.defaults.delivery.retry.backoff_max",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow delivery liveness window",
			path: "loops.defaults.delivery.liveness.silence_window",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow delivery resume streak",
			path: "loops.defaults.delivery.resume.death_streak_limit",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow delivery predicate cost",
			path: "loops.defaults.delivery.predicates.cost_limit",
			kind: ConfigValueUint64,
		},
		{
			name: "Should allow delivery wait attempts",
			path: "loops.defaults.delivery.waits.admission_attempts",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow delivery wait retry interval",
			path: "loops.defaults.delivery.waits.admission_retry_interval",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow delivery admission horizon",
			path: "loops.defaults.delivery.admission.tombstone_horizon",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow watch retry attempts",
			path: "loops.defaults.watch.retry.max_attempts",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow watch retry base",
			path: "loops.defaults.watch.retry.backoff_base",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow watch retry maximum",
			path: "loops.defaults.watch.retry.backoff_max",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow watch liveness window",
			path: "loops.defaults.watch.liveness.silence_window",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow watch resume streak",
			path: "loops.defaults.watch.resume.death_streak_limit",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow watch predicate cost",
			path: "loops.defaults.watch.predicates.cost_limit",
			kind: ConfigValueUint64,
		},
		{
			name: "Should allow watch wait attempts",
			path: "loops.defaults.watch.waits.admission_attempts",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow watch wait retry interval",
			path: "loops.defaults.watch.waits.admission_retry_interval",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow watch admission horizon",
			path: "loops.defaults.watch.admission.tombstone_horizon",
			kind: ConfigValueDuration,
		},
		{
			name: "Should allow global loop breaker threshold",
			path: "loops.breaker.threshold",
			kind: ConfigValueInt,
		},
		{
			name: "Should allow global loop breaker probe interval",
			path: "loops.breaker.probe_interval",
			kind: ConfigValueDuration,
		},
		{
			name:   "Should reject delivery autopause mutation",
			path:   "loops.defaults.delivery.autopause",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should reject watch autopause mutation",
			path:   "loops.defaults.watch.autopause",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should reject per-kind breaker threshold",
			path:   "loops.defaults.delivery.breaker.threshold",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should reject per-kind breaker probe interval",
			path:   "loops.defaults.watch.breaker.probe_interval",
			denial: ConfigPathForbidden,
		},
		{
			name:   "Should reject unknown mutable path",
			path:   "unknown.value",
			denial: ConfigPathForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path, err := ParseDottedConfigPath(tc.path)
			if err != nil {
				t.Fatalf("ParseDottedConfigPath() error = %v", err)
			}
			policy, err := ClassifyToolConfigPath(path)
			if err != nil {
				t.Fatalf("ClassifyToolConfigPath() error = %v", err)
			}
			if policy.Denial != tc.denial {
				t.Fatalf("PathPolicy.Denial = %q, want %q", policy.Denial, tc.denial)
			}
			if tc.denial == ConfigPathAllowed && policy.Kind != tc.kind {
				t.Fatalf("PathPolicy.Kind = %d, want %d", policy.Kind, tc.kind)
			}
			if policy.Redacted != tc.redacted {
				t.Fatalf("PathPolicy.Redacted = %t, want %t", policy.Redacted, tc.redacted)
			}
		})
	}
}

func TestNormalizeToolConfigValue(t *testing.T) {
	t.Run("Should normalize supported kinds and reject malformed values", func(t *testing.T) {
		t.Parallel()

		boolValue, err := NormalizeToolConfigValue(ConfigValueBool, "true")
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(bool) error = %v", err)
		}
		if boolValue != true {
			t.Fatalf("NormalizeToolConfigValue(bool) = %#v, want true", boolValue)
		}

		intValue, err := NormalizeToolConfigValue(ConfigValueInt, float64(7))
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(int) error = %v", err)
		}
		if intValue != 7 {
			t.Fatalf("NormalizeToolConfigValue(int) = %#v, want 7", intValue)
		}

		int64Value, err := NormalizeToolConfigValue(ConfigValueInt64, "922337203685477580")
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(int64) error = %v", err)
		}
		if int64Value != int64(922337203685477580) {
			t.Fatalf("NormalizeToolConfigValue(int64) = %#v, want int64", int64Value)
		}

		uint64Value, err := NormalizeToolConfigValue(ConfigValueUint64, "18446744073709551615")
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(uint64) error = %v", err)
		}
		if uint64Value != uint64(18446744073709551615) {
			t.Fatalf("NormalizeToolConfigValue(uint64) = %#v, want max uint64", uint64Value)
		}
		invalidValues := []struct {
			value       any
			wantMessage string
		}{
			{value: "-1", wantMessage: `parse unsigned integer value "-1"`},
			{value: "18446744073709551616", wantMessage: "value out of range"},
			{value: float64(1<<53) + 2, wantMessage: "expected unsigned integer value"},
		}
		for _, invalid := range invalidValues {
			if _, err := NormalizeToolConfigValue(ConfigValueUint64, invalid.value); err == nil ||
				!strings.Contains(err.Error(), invalid.wantMessage) {
				t.Fatalf(
					"NormalizeToolConfigValue(uint64 %#v) error = %v, want message containing %q",
					invalid.value,
					err,
					invalid.wantMessage,
				)
			}
		}

		floatValue, err := NormalizeToolConfigValue(ConfigValueFloat, "1.25")
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(float) error = %v", err)
		}
		if floatValue != 1.25 {
			t.Fatalf("NormalizeToolConfigValue(float) = %#v, want 1.25", floatValue)
		}

		durationValue, err := NormalizeToolConfigValue(ConfigValueDuration, "5s")
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(duration) error = %v", err)
		}
		if durationValue != "5s" {
			t.Fatalf("NormalizeToolConfigValue(duration) = %#v, want 5s", durationValue)
		}

		value, err := NormalizeToolConfigValue(ConfigValueStringSlice, []any{"codex", "claude"})
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(string slice) error = %v", err)
		}
		values, ok := value.([]string)
		if !ok || len(values) != 2 || values[0] != "codex" || values[1] != "claude" {
			t.Fatalf("NormalizeToolConfigValue(string slice) = %#v, want two strings", value)
		}
		tableValue, err := NormalizeToolConfigValue(ConfigValueTable, map[string]any{
			"auto_title": map[string]any{
				"fallback_chain": []any{map[string]any{"provider": "codex", "model": "gpt-5-mini"}},
			},
		})
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(table) error = %v", err)
		}
		table, ok := tableValue.(map[string]any)
		if !ok || table["auto_title"] == nil {
			t.Fatalf("NormalizeToolConfigValue(table) = %#v, want normalized object", tableValue)
		}
		loopRuntime, err := NormalizeToolConfigValue(ConfigValueLoopInput, map[string]any{
			"provider":  "codex",
			"model":     "gpt-5.6",
			"reasoning": "high",
		})
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(loop runtime) error = %v", err)
		}
		runtimeTable, ok := loopRuntime.(map[string]any)
		if !ok || runtimeTable["provider"] != "codex" || runtimeTable["reasoning"] != "high" {
			t.Fatalf("NormalizeToolConfigValue(loop runtime) = %#v, want runtime object", loopRuntime)
		}
		acpValue, err := NormalizeToolConfigValue(ConfigValueACPOptions, []any{
			map[string]any{"id": "thinking", "bool_value": true},
			map[string]any{"id": "context", "value_id": "1m"},
		})
		if err != nil {
			t.Fatalf("NormalizeToolConfigValue(ACP options) error = %v", err)
		}
		acpOptions, ok := acpValue.([]map[string]any)
		if !ok || len(acpOptions) != 2 || acpOptions[0]["id"] != "context" ||
			acpOptions[0]["value_id"] != "1m" || acpOptions[1]["id"] != "thinking" ||
			acpOptions[1]["bool_value"] != true {
			t.Fatalf("NormalizeToolConfigValue(ACP options) = %#v, want sorted typed values", acpValue)
		}

		if _, err := NormalizeToolConfigValue(ConfigValueDuration, "not-a-duration"); err == nil {
			t.Fatal("NormalizeToolConfigValue(invalid duration) error = nil, want non-nil")
		}
		if _, err := NormalizeToolConfigValue(ConfigValueInt, float64(1.5)); err == nil {
			t.Fatal("NormalizeToolConfigValue(non-integral int) error = nil, want non-nil")
		}
	})
}

func TestRedactedConfigMapEntriesAndDiff(t *testing.T) {
	t.Parallel()

	homePaths, err := ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	cfg := DefaultWithHome(homePaths)
	cfg.Defaults.Agent = "planner"
	cfg.Roles.AutoTitle.Enabled = true
	cfg.Providers["private"] = ProviderConfig{
		Command:      "provider-acp",
		AuthMode:     ProviderAuthModeNativeCLI,
		AuthLoginCmd: "provider login --token raw-login-secret",
	}
	cfg.Loops.Inputs = LoopInputDefaults{
		"release": {
			"api_token": "first-level-secret",
			"targets":   []any{map[string]any{"name": "eu", "password": "listed-secret"}},
			"settings": map[string]any{
				"mode": "safe", "password": "loop-secret", "nested": map[string]any{"api_token": "nested-secret"},
			},
		},
	}

	configMap := RedactedConfigMap(&cfg)
	entries := FlattenConfigEntries(configMap)
	agent, ok := EntryByPath(entries, "defaults.agent")
	if !ok || agent.Value != "planner" {
		t.Fatalf("EntryByPath(defaults.agent) = %#v/%v, want planner", agent, ok)
	}
	autoTitleEnabled, ok := EntryByPath(entries, "roles.auto_title.enabled")
	if !ok || autoTitleEnabled.Value != true {
		t.Fatalf(
			"EntryByPath(roles.auto_title.enabled) = %#v/%v, want true",
			autoTitleEnabled,
			ok,
		)
	}
	if _, exists := EntryByPath(entries, "roles.coordinator.enabled"); exists {
		t.Fatal("retired roles.coordinator.enabled leaked into RedactedConfigMap")
	}
	soulEnabled, ok := EntryByPath(entries, "agents.soul.enabled")
	if !ok || soulEnabled.Value != true {
		t.Fatalf("EntryByPath(agents.soul.enabled) = %#v/%v, want true", soulEnabled, ok)
	}
	soulMaxBody, ok := EntryByPath(entries, "agents.soul.max_body_bytes")
	if !ok || soulMaxBody.Value != int64(32768) {
		t.Fatalf("EntryByPath(agents.soul.max_body_bytes) = %#v/%v, want 32768", soulMaxBody, ok)
	}
	heartbeatMinInterval, ok := EntryByPath(entries, "agents.heartbeat.min_interval")
	if !ok || heartbeatMinInterval.Value != "5m0s" {
		t.Fatalf(
			"EntryByPath(agents.heartbeat.min_interval) = %#v/%v, want 5m0s",
			heartbeatMinInterval,
			ok,
		)
	}
	heartbeatMaxWakes, ok := EntryByPath(entries, "agents.heartbeat.max_wakes_per_cycle")
	if !ok || heartbeatMaxWakes.Value != int64(25) {
		t.Fatalf(
			"EntryByPath(agents.heartbeat.max_wakes_per_cycle) = %#v/%v, want 25",
			heartbeatMaxWakes,
			ok,
		)
	}
	login, ok := EntryByPath(entries, "providers.private.auth_login_command")
	if !ok || login.Value != RedactedValue() || !login.Redacted {
		t.Fatalf("EntryByPath(auth_login_command) = %#v/%v, want redacted login command", login, ok)
	}
	configText := fmt.Sprint(configMap)
	for _, secret := range []string{
		"raw-login-secret", "first-level-secret", "listed-secret", "loop-secret", "nested-secret",
	} {
		if strings.Contains(configText, secret) {
			t.Fatalf("RedactedConfigMap leaked %q: %s", secret, configText)
		}
	}
	for _, path := range []string{
		"loops.inputs.release.api_token",
		"loops.inputs.release.targets[0].password",
		"loops.inputs.release.settings.password",
		"loops.inputs.release.settings.nested.api_token",
	} {
		entry, exists := EntryByPath(entries, path)
		if !exists || entry.Value != RedactedValue() || !entry.Redacted {
			t.Fatalf("EntryByPath(%s) = %#v/%v, want redacted Loop input member", path, entry, exists)
		}
	}
	mode, exists := EntryByPath(entries, "loops.inputs.release.settings.mode")
	if !exists || mode.Value != "safe" || mode.Redacted {
		t.Fatalf("Loop input mode = %#v/%v, want visible safe value", mode, exists)
	}

	before := FlattenConfigEntries(RedactedConfigMap(&Config{Defaults: DefaultsConfig{Agent: DefaultAgentName}}))
	diff := DiffConfigEntries(before, entries)
	if len(diff) == 0 {
		t.Fatal("DiffConfigEntries() returned no differences")
	}
	found := false
	for _, entry := range diff {
		if entry.Path == "defaults.agent" && entry.After == "planner" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("DiffConfigEntries() = %#v, want defaults.agent change", diff)
	}
}

// Invariant: each config key has a lifecycle rule. Without a rule, an agent cannot set the key and a
// reload keeps its change pending.
func TestConfigKeysHaveLifecycleRules(t *testing.T) {
	t.Parallel()

	t.Run("Should classify each key that an agent can set", func(t *testing.T) {
		t.Parallel()
		for path := range agentMutableConfigKinds {
			if _, err := lifecycle.ClassifyPath(path); err != nil {
				t.Errorf("agent key has no lifecycle rule: %v", err)
			}
		}
	})

	t.Run("Should classify each key of the config file", func(t *testing.T) {
		t.Parallel()
		for _, path := range configKeyPathsForTest(reflect.TypeFor[Config](), nil) {
			if _, err := lifecycle.ClassifyPath(path); err != nil {
				t.Errorf("config key has no lifecycle rule: %v", err)
			}
		}
	})
}

func configKeyPathsForTest(valueType reflect.Type, path []string) []string {
	if fields := configTOMLFields(valueType); len(fields) > 0 {
		var paths []string
		for _, field := range fields {
			fieldPath := path
			if field.name != "" {
				fieldPath = childConfigPath(path, field.name)
			}
			paths = append(paths, configKeyPathsForTest(valueType.Field(field.index).Type, fieldPath)...)
		}
		return paths
	}
	if valueType.Kind() == reflect.Map && valueType.Key().Kind() == reflect.String {
		entry := childConfigPath(path, "entry")
		return append([]string{strings.Join(entry, ".")}, configKeyPathsForTest(valueType.Elem(), entry)...)
	}
	return []string{strings.Join(path, ".")}
}

func TestProjectConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should take the marks without a key together with the value that they describe", func(t *testing.T) {
		t.Parallel()
		active := DefaultWithHome(HomePaths{})
		desired := DefaultWithHome(HomePaths{})
		desired.Shell.Sessions.GroupBy = ShellSessionGroupByNone
		desired.Shell.Sessions.GroupByExplicit = true
		desired.HTTP.Port++

		projected := ProjectConfig(&active, &desired, func(path []string) bool { return path[0] == "shell" })
		if !slices.Equal(projected.Applied, []string{"shell.sessions.group_by"}) ||
			!slices.Equal(projected.Pending, []string{"http.port"}) {
			t.Fatalf("applied %v and pending %v, want the group applied and the port pending",
				projected.Applied, projected.Pending)
		}
		if !reflect.DeepEqual(projected.Config.Shell, desired.Shell) || projected.Config.HTTP != active.HTTP {
			t.Fatalf("projected shell %#v and http %#v, want the desired shell and the active http",
				projected.Config.Shell, projected.Config.HTTP)
		}
	})
}

func TestConfigOverlayHookDeclarationsAndValues(t *testing.T) {
	t.Parallel()

	homePaths, err := ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	target, err := ResolveConfigWriteTarget(homePaths, "", WriteScopeUser, "")
	if err != nil {
		t.Fatalf("ResolveConfigWriteTarget() error = %v", err)
	}

	enabled := true
	readOnly := true
	decl := hookspkg.HookDecl{
		Name:        "tool-audit",
		Event:       hookspkg.HookToolPreCall,
		Source:      hookspkg.HookSourceConfig,
		Mode:        hookspkg.HookModeSync,
		Required:    true,
		Priority:    42,
		PrioritySet: true,
		Timeout:     2 * time.Second,
		Enabled:     &enabled,
		Matcher: hookspkg.HookMatcher{
			AgentName:    "general",
			ToolReadOnly: &readOnly,
		},
		Command: "/bin/echo",
		Args:    []string{"audit"},
		Env: map[string]string{
			"PHASE": "test",
		},
		SecretEnv: map[string]string{"AUDIT_TOKEN": "vault:hooks/audit/token"},
		Metadata:  map[string]string{"owner": "platform"},
	}
	if _, err := EditConfigOverlay(homePaths, "", target, func(editor *OverlayEditor) error {
		return editor.UpsertArrayTableItem(
			[]string{"hooks", "declarations"},
			"name",
			decl.Name,
			HookDeclarationOverlayValues(decl),
		)
	}); err != nil {
		t.Fatalf("EditConfigOverlay(hook) error = %v", err)
	}

	decls, err := OverlayHookDeclarations(target)
	if err != nil {
		t.Fatalf("OverlayHookDeclarations() error = %v", err)
	}
	if len(decls) != 1 {
		t.Fatalf("len(OverlayHookDeclarations()) = %d, want 1", len(decls))
	}
	got := decls[0]
	if got.Name != decl.Name ||
		got.Event != decl.Event ||
		got.Mode != decl.Mode ||
		!got.Required ||
		got.Priority != decl.Priority ||
		got.Timeout != decl.Timeout ||
		got.Command != decl.Command ||
		got.Env["PHASE"] != "test" ||
		got.Enabled == nil ||
		!*got.Enabled ||
		got.Matcher.ToolReadOnly == nil ||
		!*got.Matcher.ToolReadOnly ||
		!maps.Equal(got.SecretEnv, decl.SecretEnv) ||
		!maps.Equal(got.Metadata, decl.Metadata) {
		t.Fatalf("OverlayHookDeclarations() = %#v, want round-tripped hook", got)
	}
}

func TestToolConfigPathAlias(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"agents.stays_on", "agents.stays_on.max_proposals", "agents.stays_on.approval_timeout", "agents. stays_on.max_proposals", " agents . stays_on . max_proposals "} {
		t.Run("Should reject removed path "+raw, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseDottedConfigPath(raw); err == nil || !strings.Contains(err.Error(), "agents.always_on") {
				t.Fatalf("parse error = %v", err)
			}
			if _, err := ClassifyToolConfigPath(
				strings.Split(raw, "."),
			); err == nil ||
				!strings.Contains(err.Error(), "agents.always_on") {
				t.Fatalf("classify error = %v", err)
			}
		})
	}
}

// Invariant: each config key has a reader in the runtime, or the loader reports it as a key without
// an effect. Owner: the config key surface.
func TestConfigKeysHaveReaderOrDeprecation(t *testing.T) {
	t.Parallel()

	keys := make(map[string]configKeyField)
	collectConfigKeyFields(reflect.TypeFor[Config](), "", "", keys)
	readers := scanConfigFieldReaders(t, findRepoRootForReleaseConfigTest(t))
	for path, key := range keys {
		if _, inert := inertConfigKeys[path]; inert || configKeyIndirectReaders[path] != "" {
			continue
		}
		if !slices.ContainsFunc(readers, key.readBy) {
			t.Errorf(
				"config key %s has no reader: use it, add it to inertConfigKeys, or name its reader in configKeyIndirectReaders",
				path,
			)
		}
	}
	for path := range inertConfigKeys {
		if _, exists := keys[path]; !exists {
			t.Errorf("inertConfigKeys has %s, which is not a config key", path)
		}
	}
	for path := range configKeyIndirectReaders {
		if _, exists := keys[path]; !exists {
			t.Errorf("configKeyIndirectReaders has %s, which is not a config key", path)
		}
	}
}

// configKeyIndirectReaders names the reader of each key that the source scan cannot connect to its
// reader: a method of the config type, or the web client.
var configKeyIndirectReaders = map[string]string{
	"browser.custom_search_url":                  "web browser app",
	"browser.search_engine":                      "web browser app",
	"cmd_palette.fallback_targets":               "web command palette",
	"credentials.max_grant":                      "CredentialsConfig.Limits",
	"credentials.request_ttl":                    "CredentialsConfig.Limits",
	"desktop.close_behavior":                     "web useDesktopShellBody sends the preference to the Electron tray",
	"desktop.editor_command":                     "web open-in-editor action",
	"loops.max_active_executions_per_workspace":  "LoopsConfig.ActiveExecutionLimit",
	"observability.agent_probe_timeout":          "ObservabilityConfig.AgentProbeTimeoutOrDefault",
	"observability.max_global_bytes":             "web diagnostics storage warning",
	"session.auth_recovery.initial_delay":        "SessionAuthRecoveryConfig.Delays",
	"session.auth_recovery.max_delay":            "SessionAuthRecoveryConfig.Delays",
	"shell.appearance.letter_spacing":            "web appearance",
	"shell.appearance.mono_font":                 "web appearance",
	"shell.appearance.text_size":                 "web appearance",
	"shell.appearance.ui_font":                   "web appearance",
	"subagents.result_max_chars":                 "Config.SubagentResultMaxChars",
	"terminal.appearance.cursor_blink":           "web terminal",
	"terminal.appearance.cursor_style":           "web terminal",
	"terminal.appearance.minimum_contrast_ratio": "web terminal",
	"terminal.appearance.scrollback_lines":       "web terminal",
	"tools.hosted_mcp.bind_nonce_ttl_seconds":    "ToolsHostedMCPConfig.BindNonceTTL",
	"tools.policy.approval_timeout_seconds":      "ToolsPolicyConfig.ApprovalTimeout",
}

// configKeyField locates one config key in the Go config types.
type configKeyField struct {
	ownerType  string
	ownerField string
	field      string
}

// configFieldReader holds the selectors that one package uses.
type configFieldReader struct {
	fields map[string]bool
	pairs  map[string]bool
}

// readBy reports whether the package reads Owner.Field, or uses the owner and reads the field.
func (k configKeyField) readBy(reader configFieldReader) bool {
	return reader.pairs[k.ownerField+"."+k.field] ||
		reader.fields[k.field] && (reader.fields[k.ownerType] || reader.fields[k.ownerField])
}

func collectConfigKeyFields(typ reflect.Type, prefix, ownerField string, keys map[string]configKeyField) {
	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("toml"), ",")
		if name == "" || name == "-" || !field.IsExported() {
			continue
		}
		path := strings.TrimPrefix(prefix+"."+name, ".")
		child := field.Type
		for slices.Contains([]reflect.Kind{reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map}, child.Kind()) {
			if child.Kind() == reflect.Map {
				path += ".*"
			}
			child = child.Elem()
		}
		if child.Kind() == reflect.Struct && child.PkgPath() == typ.PkgPath() {
			collectConfigKeyFields(child, path, field.Name, keys)
			continue
		}
		keys[path] = configKeyField{ownerType: typ.Name(), ownerField: ownerField, field: field.Name}
	}
}

// scanConfigFieldReaders reads the production packages. It skips the code that only loads, edits or
// transports the config document.
func scanConfigFieldReaders(t *testing.T, root string) []configFieldReader {
	t.Helper()
	documentCode := []string{
		"internal/config/", "internal/settings/", "internal/codegen/", "internal/api/contract/", "internal/api/spec/",
		"internal/api/core/settings", "internal/api/core/conversions", "internal/cli/config", "cmd/compozy-codegen/",
	}
	packages := make(map[string]configFieldReader)
	files := token.NewFileSet()
	scan := func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if !strings.HasSuffix(relative, ".go") || strings.HasSuffix(relative, "_test.go") ||
			slices.ContainsFunc(documentCode, func(prefix string) bool { return strings.HasPrefix(relative, prefix) }) {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		reader, exists := packages[filepath.Dir(path)]
		if !exists {
			reader = configFieldReader{fields: make(map[string]bool), pairs: make(map[string]bool)}
			packages[filepath.Dir(path)] = reader
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			reader.fields[selector.Sel.Name] = true
			if owner, ok := selector.X.(*ast.SelectorExpr); ok {
				reader.pairs[owner.Sel.Name+"."+selector.Sel.Name] = true
			}
			return true
		})
		return nil
	}
	for _, directory := range []string{"internal", "cmd"} {
		if err := filepath.WalkDir(filepath.Join(root, directory), scan); err != nil {
			t.Fatalf("scan %s: %v", directory, err)
		}
	}
	return slices.Collect(maps.Values(packages))
}
