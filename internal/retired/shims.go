package retired

// Shim records one compatibility rule and the production files that implement it.
// A public rule has a removal release. A saved document must always remain readable.
type Shim struct {
	ID          string
	Regime      string
	Files       []string
	Replacement string
	Removal     string
}

const (
	PublicShim    = "public"
	UserStateShim = "user-state"
)

// CompatibilityShims lists active translations. Historical removals belong in the release notes.
func CompatibilityShims() []Shim {
	return append(publicShims(), savedStateShims()...)
}

func public(id, removal, replacement string, files ...string) Shim {
	return Shim{ID: id, Regime: PublicShim, Files: files, Replacement: replacement, Removal: removal}
}

func publicShims() []Shim {
	earlier := []Shim{
		public(
			"automation-delivery-mode-default",
			"v0.10.0",
			"Set delivery_mode to act, check or report_always.",
			"internal/automation/job_author.go",
			"internal/config/automation.go",
			"internal/cli/automation_job_create.go",
			"internal/api/core/automation.go",
			"internal/daemon/native_automation_tools.go",
			"internal/extension/host_api_automation.go",
		),
		public("gateway-verbs", "v0.9.0", "Use compozy computer.",
			"internal/cli/removed_verbs.go"),
		public("config-home", "v0.9.0", "Set COMPOZY_HOME in the shell.",
			"internal/cli/config_display.go"),
		public("layout-shortcut-negotiation", "v0.9.0", "Read and write layout markers in window manager shortcuts.",
			"internal/api/core/settings_window_manager_payload.go", "internal/api/core/settings.go",
			"internal/api/core/settings_generic_handlers.go", "internal/api/core/settings_section_requests.go",
			"internal/settings/models.go", "internal/settings/window_manager_request.go",
			"internal/windowmanager/shortcut_binding.go",
			"web/src/systems/os/index.ts",
			"web/src/systems/os/adapters/window-manager-settings-api.ts",
			"web/src/systems/os/lib/window-manager-settings-section.ts",
			"web/src/systems/os/lib/window-manager-shortcut-overrides.ts",
			"web/src/systems/settings/adapters/window-manager-layouts-api.ts",
		),
		public("project-declaration-consent", "v0.9.0", "Require approval before any project declaration takes effect.",
			"internal/config/project_declarations.go"),
		public("extension-env-template", "v0.9.0", "Declare credential variables in secret_env.",
			"internal/extension/manifest_resolution.go"),
		public("swarm-wake", "v0.9.0", "Submit the current wake text for new reservations.",
			"extensions/swarm/wake_deferral.go"),
		public("swarm-read-limit", "v0.9.0", "Read at most 100 messages per page.",
			"extensions/swarm/read.go"),
		public(
			"swarm-post-fields",
			"v0.9.0",
			"Send only declared fields and observe the capture limits.",
			"extensions/swarm/messages.go",
			"extensions/swarm/captures.go",
			"extensions/swarm/message_compatibility.go",
		),
	}
	return append(earlier, publicShimsForV010()...)
}

func publicShimsForV010() []Shim {
	return []Shim{
		public("goal_on_instance_main", "v0.10.0", "Use the linked Goal",
			"internal/api/contract/goals.go",
			"web/src/systems/session/lib/session-goal-chat-transport.ts"),
		public("worktree-clone-child-checkouts", "v0.10.0", "Use worktrees.clone_checkouts.",
			"internal/config/tool_surface.go", "internal/config/tool_surface_worktrees.go",
			"internal/cli/config_daemon_mutation.go", "internal/cli/config_value_commands.go",
			"internal/daemon/native_config_mutation_tools.go", "internal/daemon/native_config_hook_tools.go"),
		public("triage-proposal-envelope", "v0.10.0", "Supply kind, fact and next_step for each proposal.",
			"internal/heartbeat/triage_reply.go"),
		public("swarm-progress", "v0.10.0", "Use Overview or the member view.",
			"extensions/swarm/panel_progress.go", "extensions/swarm/tools.go"),
		public("extension-environment", "v0.10.0", "Bind required variables before enabling the extension.",
			"internal/extension/input_state.go"),
		public("windows-control", "v0.10.0", "Use the app subdirectory for desktop control.",
			"internal/cli/app_control_windows.go"),
		public("destructive-confirmation", "v0.10.0", "Supply --yes when no operator can answer.",
			"internal/cli/prompt.go"),
		public("browser-import", "v0.10.0", "Import logins in Browser or use /api/browser/logins.",
			"internal/cli/browser.go", "internal/cli/browser_logins.go",
			"internal/api/core/browser_logins.go", "internal/api/spec/browser_logins.go"),
		public("browser-dialogs", "v0.10.0", "Advertise desktop capabilities and use page dialogs.",
			"internal/browser/service_runtime_relay_capabilities.go",
			"web/src/systems/browser/hooks/use-browser-page-events.ts"),
		public("browser-background", "v0.10.0", "Omit the background field from the tab origin.",
			"internal/browser/types_catalog.go"),
		public("settings-revision", "v0.10.0", "Send expected_revision with settings updates.",
			"internal/api/core/settings_generic_handlers.go", "internal/api/spec/registry_settings.go"),
		public("session-timeout", "v0.10.0", "Use idle_release_after.",
			"internal/api/core/settings.go", "internal/api/contract/settings_config_payloads.go",
			"internal/api/spec/settings_update_schema.go"),
		public("inert-settings", "v0.10.0", "Omit obsolete reload, heartbeat, timeout and transcript options.",
			"internal/config/inert_keys.go", "internal/api/contract/settings_config_payloads.go",
			"internal/api/spec/settings_update_schema.go", "internal/settings/section_feature_apply.go"),
		public("prompt-attribution", "v0.10.0", "Retry with the original prompt identity.",
			"internal/store/globaldb/global_db_session_prompt_admission.go"),
	}
}

func savedStateShims() []Shim {
	saved := func(id, replacement string, files ...string) Shim {
		return Shim{ID: id, Regime: UserStateShim, Files: files, Replacement: replacement}
	}

	return []Shim{
		saved(
			"workspace-paths-mode",
			"Resolve folder limits from the session row and the instance row separately.",
			"internal/store/session_permission_intent.go",
			"internal/store/meta.go",
			"internal/store/session_catalog_owner.go",
		),
		saved("config-upgrade", "Translate released keys at load time.",
			"internal/config/merge_worktrees.go", "internal/config/persistence.go", "internal/config/write_override.go",
			"internal/config/merge.go", "internal/config/merge_session.go", "internal/config/shell.go",
			"internal/config/supervision_compatibility.go", "internal/config/persistence_marketplace.go",
			"internal/config/persistence_memory_retirement.go", "internal/config/retired_window_manager.go"),
		saved("installed-manifests", "Translate paths in installed extension manifests.",
			"internal/extension/manifest_installed.go"),
		saved("agent-documents", "Translate saved agent definitions and retired hook matchers.",
			"internal/config/agent_hook_retirement.go", "internal/config/agent_persisted_kind.go",
			"internal/config/agent_persisted_config.go"),
		saved("provider-settings", "Read previous provider names and permission keys.",
			"internal/config/provider_retired.go", "internal/config/retired_provider_full_access.go"),
		saved("profile-icons", "Resolve the current icon name.",
			"internal/profile/icons.go"),
		saved("browser-profiles", "Recover browser storage and unfinished purges.",
			"internal/browser/profile_reset.go", "internal/browser/profiles.go",
			"internal/daemon/browser_profile_reset.go", "internal/store/workspacedb/browser_store_profiles.go"),
		saved("settings-routes", "Restore General, Computers and Shortcuts from saved routes.",
			"web/src/routes/_app/settings/defaults.tsx", "web/src/routes/_app/settings/gateway.tsx",
			"web/src/systems/settings/lib/section-paths.ts"),
		saved("window-layouts", "Translate saved window settings and application IDs.",
			"internal/windowmanager/saved_config.go", "internal/windowmanager/layout_apps.go",
			"internal/windowmanager/saved_shortcuts.go", "internal/windowmanager/snapshot_v4.go",
			"internal/windowmanager/retired_shortcuts.go",
			"internal/windowmanager/snapshot_v5.go", "internal/config/merge_window_manager.go"),
		saved("empty-desktops", "Remove seeded New Tabs only once per saved desktop.",
			"internal/windowmanager/empty_desktop.go", "internal/windowmanager/statekeys/keys.go",
			"internal/daemon/window_manager_repository_reconcile.go"),
		saved("retired-definitions", "Recognize retired names in saved definitions.",
			"internal/retired/catalog.go"),
	}
}
