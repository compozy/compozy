package lifecycle

import "testing"

func TestClassifyPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		path          string
		wantLifecycle Lifecycle
		wantDiffClass DiffClass
		wantPattern   string
		wantErr       bool
	}{
		{
			name:          "Should apply browser remote stream limits to new viewers",
			path:          "browser.remote.max_width",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should apply the default browser runtime to new tabs",
			path:          "browser.default_runtime",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify disabled skills as live",
			path:          "skills.disabled_skills",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify skill source presets as live",
			path:          "skills.sources",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify custom skill sources as live",
			path:          "skills.custom_sources",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should keep the skills enabled switch restart required",
			path:          "skills.enabled",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the desktop editor command as live",
			path:          "desktop.editor_command",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify provider model changes as live",
			path:          "providers.codex.models",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify worktree setup changes as live",
			path:          "worktrees.setup_command",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify worktree teardown changes as live",
			path:          "worktrees.teardown_command",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify task worktree default changes as live",
			path:          "task.orchestration.profile.default_worktree_mode",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify provider model descendants as live",
			path:          "providers.codex.models.curated",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the provider enabled toggle as live",
			path:          "providers.gemini.enabled",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify provider descendants as restart required",
			path:          "providers.codex.command",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify reload timeout as live",
			path:          "daemon.reload_timeouts.providers",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify daemon memory reports as restart required",
			path:          "daemon.memory_report_interval",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify Loop reconciliation cadence as restart required",
			path:          "loops.reconcile_interval",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify subprocess health escalation as restart required",
			path:          "daemon.subprocess_health_escalation_threshold",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify clarification timeout as restart required",
			path:          "tools.clarify.timeout",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify tool artifact retention as restart required",
			path:          "tools.artifacts.max_age",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify marketplace catalog changes as live",
			path:          "marketplace.catalog.timeout",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should require a restart for project file approvals",
			path:          "project_approvals",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify extension side-load policy as live",
			path:          "extensions.trust.allow_unverified",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the complete roles section as live",
			path:          "roles",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify role changes as live",
			path:          "roles.auto_title.model",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should keep extension registry changes restart required",
			path:          "extensions.sources.github.enabled",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify redaction changes as restart required",
			path:          "redact.enabled",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify Goal config as restart required",
			path:          "goals.context_nudge_ratio",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify task orchestration config as restart required",
			path:          "task.orchestration.max_active_runs_per_workspace",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify terminal settings as live",
			path:          "terminal.max_subscribers",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   "terminal.*",
		},
		{
			name:          "Should classify phone notification settings as live",
			path:          "remote.push.preview",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   "remote.*",
		},
		{
			name:          "Should classify the client request budget as live",
			path:          "client.request_timeout",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   "client.*",
		},
		{
			name:          "Should classify navigation stack history as live with its specific rule",
			path:          pathWindowManagerNavStackLimit,
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   pathWindowManagerNavStackLimit,
		},
		{
			name:          "Should classify closed tab history as live with its specific rule",
			path:          pathWindowManagerClosedEntryLimit,
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   pathWindowManagerClosedEntryLimit,
		},
		{
			name:          "Should classify window-manager behavior as live",
			path:          "window_manager.snap.repeat_ratios",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
			wantPattern:   "window_manager.*",
		},
		{
			name:          "Should classify MCP OAuth client metadata as restart required",
			path:          "mcp.oauth.client_metadata_url",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify MCP OAuth redirect URI as restart required",
			path:          "mcp.oauth.redirect_uri",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify stdio MCP process reuse bounds as restart required",
			path:          "mcp.stdio.idle_timeout",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the config file MCP server list as live",
			path:          "mcp_servers",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify remote access changes as live",
			path:          "remote.direct.enabled",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the default agent for new sessions",
			path:          "defaults.agent",
			wantLifecycle: SessionRebind,
			wantDiffClass: DiffClassSessionRebind,
		},
		{
			name:          "Should classify the default timezone as restart required",
			path:          "defaults.timezone",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the permission mode for new sessions",
			path:          "permissions.mode",
			wantLifecycle: SessionRebind,
			wantDiffClass: DiffClassSessionRebind,
		},
		{
			name:          "Should classify per-agent overrides for new sessions",
			path:          "agents.overrides.reviewer.model",
			wantLifecycle: SessionRebind,
			wantDiffClass: DiffClassSessionRebind,
		},
		{
			name:          "Should classify the Soul limits for new sessions",
			path:          "agents.soul.max_body_bytes",
			wantLifecycle: SessionRebind,
			wantDiffClass: DiffClassSessionRebind,
		},
		{
			name:          "Should classify the always-on rotation threshold as live",
			path:          "agents.always_on.rotation_threshold",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the always-on instance limit as restart required",
			path:          "agents.always_on.max_active_instances",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the heartbeat triage model as live",
			path:          "agents.heartbeat.triage_models.codex",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the heartbeat sources as restart required",
			path:          "agents.heartbeat.sources.timeout",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the app update check as restart required",
			path:          "app.update_check",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the case retention as live",
			path:          "cases.retention",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the session derivation for new sessions",
			path:          "session.derive.max_replay_bytes",
			wantLifecycle: SessionRebind,
			wantDiffClass: DiffClassSessionRebind,
		},
		{
			name:          "Should classify the tool result limit as restart required",
			path:          "tools.default_max_result_bytes",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify the Loop breaker policy as live",
			path:          "loops.breaker.threshold",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the Loop input defaults as live",
			path:          "loops.inputs.review.channel",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:          "Should classify the model catalog sources as restart required",
			path:          "model_catalog.sources.models_dev.enabled",
			wantLifecycle: RestartRequired,
			wantDiffClass: DiffClassRestartRequired,
		},
		{
			name:          "Should classify a removed autonomy key as live",
			path:          "autonomy.scheduler.min_queued_age",
			wantLifecycle: Live,
			wantDiffClass: DiffClassLive,
		},
		{
			name:    "Should reject unknown paths",
			path:    "unknown.path",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := ClassifyPath(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatal("ClassifyPath() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ClassifyPath() error = %v", err)
			}
			if got.Lifecycle != tt.wantLifecycle {
				t.Fatalf("ClassifyPath().Lifecycle = %q, want %q", got.Lifecycle, tt.wantLifecycle)
			}
			if got.DiffClass != tt.wantDiffClass {
				t.Fatalf("ClassifyPath().DiffClass = %q, want %q", got.DiffClass, tt.wantDiffClass)
			}
			if tt.wantPattern != "" && got.Pattern != tt.wantPattern {
				t.Fatalf("ClassifyPath().Pattern = %q, want %q", got.Pattern, tt.wantPattern)
			}
		})
	}
}

func TestClassifyPaths(t *testing.T) {
	t.Parallel()

	t.Run("Should default empty mutations to live", func(t *testing.T) {
		t.Parallel()

		gotLifecycle, gotDiffClass, err := ClassifyPaths(nil)
		if err != nil {
			t.Fatalf("ClassifyPaths() error = %v", err)
		}
		if gotLifecycle != Live || gotDiffClass != DiffClassLive {
			t.Fatalf(
				"ClassifyPaths() = (%q, %q), want (%q, %q)",
				gotLifecycle,
				gotDiffClass,
				Live,
				DiffClassLive,
			)
		}
	})

	t.Run("Should let restart required dominate mixed changes", func(t *testing.T) {
		t.Parallel()

		gotLifecycle, gotDiffClass, err := ClassifyPaths([]string{
			"providers.codex.models",
			"providers.codex.command",
		})
		if err != nil {
			t.Fatalf("ClassifyPaths() error = %v", err)
		}
		if gotLifecycle != RestartRequired || gotDiffClass != DiffClassRestartRequired {
			t.Fatalf(
				"ClassifyPaths() = (%q, %q), want (%q, %q)",
				gotLifecycle,
				gotDiffClass,
				RestartRequired,
				DiffClassRestartRequired,
			)
		}
	})
}

func TestNextActionForLifecycle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		lifecycle Lifecycle
		status    Status
		want      NextAction
	}{
		{
			name:      "Should retry failed applies",
			lifecycle: Live,
			status:    StatusFailed,
			want:      NextActionRetry,
		},
		{
			name:      "Should request daemon restart for blocked restart required applies",
			lifecycle: RestartRequired,
			status:    StatusBlocked,
			want:      NextActionRestartDaemon,
		},
		{
			name:      "Should request new sessions for applied session rebind changes",
			lifecycle: SessionRebind,
			status:    StatusApplied,
			want:      NextActionNewSession,
		},
		{
			name:      "Should return none for live applied changes",
			lifecycle: Live,
			status:    StatusApplied,
			want:      NextActionNone,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := NextActionForLifecycle(tt.lifecycle, tt.status); got != tt.want {
				t.Fatalf("NextActionForLifecycle() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDiffClassForRoot(t *testing.T) {
	t.Parallel()

	t.Run("Should classify the window-manager settings section as live", func(t *testing.T) {
		t.Parallel()

		if got, want := DiffClassForRoot("window-manager"), DiffClassLive; got != want {
			t.Fatalf("DiffClassForRoot(window-manager) = %q, want %q", got, want)
		}
	})

	t.Run("Should classify the command-palette settings section as live", func(t *testing.T) {
		t.Parallel()

		if got, want := DiffClassForRoot("cmd-palette"), DiffClassLive; got != want {
			t.Fatalf("DiffClassForRoot(cmd-palette) = %q, want %q", got, want)
		}
	})
}
