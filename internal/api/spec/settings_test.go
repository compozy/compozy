package spec

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestSettingsRoutesAndSchemas(t *testing.T) {
	t.Parallel()

	doc := sharedSpecDocument(t)

	t.Run("Should register settings routes and HTTP extension parity", func(t *testing.T) {
		t.Parallel()

		operations := []struct {
			path       string
			method     string
			transports []Transport
		}{
			{path: "/api/settings/general", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/persona", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/update", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/update/check", method: "POST", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/general", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/persona", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/roles", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/roles", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/skills", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/skills", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/always-on", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/automation", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/always-on", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/automation", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},

			{
				path:       "/api/settings/cmd-palette",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/cmd-palette",
				method:     "PATCH",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/window-manager",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/window-manager",
				method:     "PATCH",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{path: "/api/settings/attention", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/attention", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/shell", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/shell", method: "PATCH", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/observability", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{
				path:       "/api/settings/observability",
				method:     "PATCH",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/observability/log-tail",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/hooks-extensions",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/hooks-extensions",
				method:     "PATCH",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{path: "/api/settings/providers", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{
				path:       "/api/settings/providers/{name}",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/providers/{name}",
				method:     "PUT",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/providers/{name}",
				method:     "DELETE",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{path: "/api/settings/mcp-servers", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{
				path:       "/api/settings/mcp-servers/{name}/auth/begin",
				method:     "POST",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/mcp-servers/{name}/auth/exchange",
				method:     "POST",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/mcp-servers/{name}/auth/logout",
				method:     "POST",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/mcp/oauth/callback",
				method:     "GET",
				transports: []Transport{TransportHTTP},
			},
			{
				path:       "/api/settings/mcp-servers/{name}",
				method:     "PUT",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/mcp-servers/{name}",
				method:     "DELETE",
				transports: []Transport{TransportHTTP, TransportUDS},
			},

			{path: "/api/settings/hooks", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/settings/hooks/{name}", method: "PUT", transports: []Transport{TransportHTTP, TransportUDS}},
			{
				path:       "/api/settings/hooks/{name}",
				method:     "DELETE",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/actions/restart",
				method:     "POST",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       "/api/settings/actions/restart/{operation_id}",
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{path: "/api/extensions", method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: "/api/extensions", method: "POST", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: specAPIExtensionsNamePath, method: "GET", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: specAPIExtensionsNamePath, method: "PUT", transports: []Transport{TransportHTTP, TransportUDS}},
			{path: specAPIExtensionsNamePath, method: "DELETE", transports: []Transport{TransportHTTP, TransportUDS}},
			{
				path:       specAPIExtensionsNameProvenancePath,
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       specAPIExtensionsNameEnablementPath,
				method:     "GET",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
			{
				path:       specAPIExtensionsNameEnablementPath,
				method:     "PUT",
				transports: []Transport{TransportHTTP, TransportUDS},
			},
		}

		for _, operation := range operations {
			t.Run("Should register "+operation.method+" "+operation.path, func(t *testing.T) {
				t.Parallel()

				op := operationFor(t, doc, operation.path, operation.method)
				assertOperationTransports(t, op, operation.transports...)
			})
		}
	})

	t.Run("Should expose workspace scope for window-manager and command-palette settings", func(t *testing.T) {
		t.Parallel()

		for _, path := range []string{"/api/settings/window-manager"} {
			for _, method := range []string{"GET", "PATCH"} {
				operation := operationFor(t, doc, path, method)
				assertParameter(t, operation, "scope", openapi3.ParameterInQuery, false)
				assertParameter(t, operation, "workspace_id", openapi3.ParameterInQuery, false)
				assertParameterEnumValues(t, operation, "scope", "user", "workspace")
			}
		}
		for _, method := range []string{"GET", "PATCH"} {
			operation := operationFor(t, doc, "/api/settings/cmd-palette", method)
			assertParameter(t, operation, "profile", openapi3.ParameterInQuery, false)
			assertParameterEnumValues(t, operation, "scope", "profile", "user", "workspace")
		}
	})

	t.Run("Should describe daemon-mediated MCP OAuth contracts", func(t *testing.T) {
		t.Parallel()

		begin := operationFor(t, doc, "/api/settings/mcp-servers/{name}/auth/begin", "POST")
		assertOperationTransports(t, begin, TransportHTTP, TransportUDS)
		assertParameter(t, begin, "name", openapi3.ParameterInPath, true)
		assertParameter(t, begin, "scope", openapi3.ParameterInQuery, true)
		assertParameter(t, begin, "workspace_id", openapi3.ParameterInQuery, false)
		assertParameter(t, begin, "profile", openapi3.ParameterInQuery, false)
		assertParameterEnumValues(t, begin, "scope", "profile", "user", "workspace")
		beginRequest := jsonRequestSchema(t, begin)
		assertRequired(t, beginRequest, "mode")
		assertEnumValues(t, propertySchema(t, beginRequest, "mode"), "automatic", "manual")
		beginSchema := jsonResponseSchema(t, begin, 200)
		assertRequired(
			t,
			beginSchema,
			"authorization_url",
			"state",
			"expires_at",
			"callback_url",
			"manual_supported",
		)

		exchange := operationFor(t, doc, "/api/settings/mcp-servers/{name}/auth/exchange", "POST")
		assertOperationTransports(t, exchange, TransportHTTP, TransportUDS)
		exchangeRequest := jsonRequestSchema(t, exchange)
		assertMCPAuthExchangeRedirectURLRequest(t, exchangeRequest)
		exchangeStatus := jsonResponseSchema(t, exchange, 200)
		assertRequired(
			t,
			exchangeStatus,
			"server_name",
			"scope",
			"status",
			"refreshable",
			"token_present",
		)

		logout := operationFor(t, doc, "/api/settings/mcp-servers/{name}/auth/logout", "POST")
		assertOperationTransports(t, logout, TransportHTTP, TransportUDS)
		callback := operationFor(t, doc, "/api/mcp/oauth/callback", "GET")
		assertOperationTransports(t, callback, TransportHTTP)
		assertParameter(t, callback, "code", openapi3.ParameterInQuery, false)
		assertParameter(t, callback, "state", openapi3.ParameterInQuery, true)
		assertParameter(t, callback, "error", openapi3.ParameterInQuery, false)
		for _, status := range []int{200, 400, 403, 503} {
			assertResponseStatus(t, callback, status)
		}
	})

	t.Run("Should mark the transcript settings without an effect as deprecated", func(t *testing.T) {
		t.Parallel()

		update := operationFor(t, doc, "/api/settings/observability", "PATCH")
		config := propertySchema(t, jsonRequestSchema(t, update), "config")
		transcripts := propertySchema(t, config, "transcripts")
		if !transcripts.Deprecated || !strings.Contains(transcripts.Description, "v0.10.0") {
			t.Fatalf("transcripts = deprecated %t, %q, want a deprecation with its removal release",
				transcripts.Deprecated, transcripts.Description)
		}
		for _, name := range []string{"enabled", "segment_bytes", "max_bytes_per_session"} {
			if !propertySchema(t, transcripts, name).Deprecated {
				t.Fatalf("transcripts.%s deprecated = false, want true", name)
			}
		}
		if propertySchema(t, config, "enabled").Deprecated {
			t.Fatal("observability.enabled deprecated = true, want a live setting")
		}
	})

	t.Run("Should describe settings mutation and restart schemas", func(t *testing.T) {
		t.Parallel()

		updateGeneral := operationFor(t, doc, "/api/settings/general", "PATCH")
		updateGeneralSchema := jsonRequestSchema(t, updateGeneral)
		assertRequired(t, updateGeneralSchema, "config")

		generalConfig := propertySchema(t, updateGeneralSchema, "config")
		assertRequired(t, generalConfig, "limits", "permissions", "session_timeout", "http", "daemon")
		assertPropertyAbsent(t, generalConfig, "defaults")

		updatePersona := operationFor(t, doc, "/api/settings/persona", "PATCH")
		personaRequest := jsonRequestSchema(t, updatePersona)
		assertRequired(t, personaRequest, "config")
		assertRequired(t, propertySchema(t, personaRequest, "config"), "agent")
		assertParameterEnumValues(t, updatePersona, "scope", "profile", "user", "workspace")
		assertEnumValues(t, propertySchema(t, propertySchema(t, generalConfig, "permissions"), "mode"),
			"approve-all",
			"approve-edits",
			"approve-reads",
			"auto",
			"deny-all",
		)

		updateRoles := operationFor(t, doc, "/api/settings/roles", "PATCH")
		rolesRequest := jsonRequestSchema(t, updateRoles)
		assertRequired(t, rolesRequest, "config")
		rolesConfig := propertySchema(t, rolesRequest, "config")
		assertRequired(
			t,
			rolesConfig,
			"auto_title",
		)

		assertNotRequired(t, rolesConfig, "action_review", "background")
		for _, name := range []string{"action_review", "background"} {
			assertRequired(t, propertySchema(t, rolesConfig, name), "enabled", "provider", "model", "reasoning_effort")
		}

		mutationSchema := jsonResponseSchema(t, updateGeneral, 200)
		assertRequired(
			t,
			mutationSchema,
			"active_config_hash",
			"active_generation",
			"applied",
			"apply_record_id",
			"lifecycle",
			"next_action",
		)
		assertNotRequired(
			t,
			mutationSchema,
			"section",
			"scope",
			"write_target",
			"workspace_id",
			"agent_name",
			"restart_required",
			"restart_scope",
			"warnings",
			"warning_codes",
			"partial_failures",
			"skipped",
			"skipped_reason",
		)
		assertEnumValues(t, propertySchema(t, mutationSchema, "lifecycle"),
			"live",
			"live-add",
			"live-remove-if-unused",
			"restart-required",
			"session-rebind",
		)
		assertEnumValues(t, propertySchema(t, mutationSchema, "next_action"),
			"new-session",
			"none",
			"restart-daemon",
			"retry",
		)
		assertEnumValues(t, propertySchema(t, mutationSchema, "write_target"),
			"global-agent-file",
			"global-config",
			"global-mcp-sidecar",
			"profile-config",
			"profile-mcp-sidecar",
			"workspace-agent-file",
			"workspace-config",
			"workspace-mcp-sidecar",
		)

		updateSkills := operationFor(t, doc, "/api/settings/skills", "PATCH")
		assertParameterEnumValues(t, updateSkills, "scope", "agent", "profile", "user", "workspace")
		skillsMutationSchema := jsonResponseSchema(t, updateSkills, 200)
		assertRequired(
			t,
			skillsMutationSchema,
			"active_config_hash",
			"active_generation",
			"applied",
			"apply_record_id",
			"available_scopes",
			"config",
			"disabled_count",
			"discovered_count",
			"lifecycle",
			"next_action",
			"runtime_available",
			"scope",
			"section",
			"sources",
		)
		assertNotRequired(
			t,
			skillsMutationSchema,
			"write_target",
			"workspace_id",
			"profile",
			"agent_name",
			"diagnostics",
			"inherits",
			"links",
			"restart_required",
			"restart_scope",
			"warnings",
		)
		assertEnumValues(t, propertySchema(t, skillsMutationSchema, "lifecycle"),
			"live",
			"live-add",
			"live-remove-if-unused",
			"restart-required",
			"session-rebind",
		)

		updateShell := operationFor(t, doc, "/api/settings/shell", "PATCH")
		shellRequestSchema := jsonRequestSchema(t, updateShell)
		assertRequired(t, shellRequestSchema, "config")
		shellConfigSchema := propertySchema(t, shellRequestSchema, "config")
		assertRequired(t, shellConfigSchema, "sessions")
		shellSessionsSchema := propertySchema(t, shellConfigSchema, "sessions")
		if len(shellSessionsSchema.Required) != 0 {
			t.Fatalf("shell patch fields must be optional: %v", shellSessionsSchema.Required)
		}
		assertNotRequired(t, shellConfigSchema, "appearance")
		shellAppearanceSchema := propertySchema(t, shellConfigSchema, "appearance")
		assertSchemaHasAdditionalProperties(t, shellAppearanceSchema, false)
		if len(shellAppearanceSchema.Required) != 0 {
			t.Fatalf("shell appearance fields must be optional: %v", shellAppearanceSchema.Required)
		}
		for _, field := range []string{"ui_font", "mono_font"} {
			fontSchema := propertySchema(t, shellAppearanceSchema, field)
			if fontSchema.MaxLength == nil || *fontSchema.MaxLength != uint64(compozyconfig.ShellFontFamilyMaxLen) {
				t.Fatalf(
					"shell appearance %s maxLength = %v, want %d",
					field,
					fontSchema.MaxLength,
					compozyconfig.ShellFontFamilyMaxLen,
				)
			}
		}
		assertEnumValues(
			t,
			propertySchema(t, shellAppearanceSchema, "text_size"),
			"small", "default", "large", "larger",
		)
		assertEnumValues(
			t,
			propertySchema(t, shellAppearanceSchema, "letter_spacing"),
			"tight", "default", "relaxed", "wide",
		)
		assertEnumValues(t, propertySchema(t, shellSessionsSchema, "group_by"), "none", "project", "profile")
		assertEnumValues(t, propertySchema(t, shellSessionsSchema, "always_on"), "inline", "strip", "drawer")
		assertEnumValues(
			t,
			propertySchema(t, shellSessionsSchema, "sort"),
			"created",
			"name",
			"attention",
			"last_activity",
			"manual",
		)
		assertEnumValues(
			t,
			propertySchema(t, shellSessionsSchema, "scope"),
			"all-workspaces",
			"workspace",
		)

		updateWindowManager := operationFor(t, doc, "/api/settings/window-manager", "PATCH")
		windowManagerRequestSchema := jsonRequestSchema(t, updateWindowManager)
		assertSchemaHasAdditionalProperties(t, windowManagerRequestSchema, false)
		propertySchema(t, windowManagerRequestSchema, "shortcuts")
		propertySchema(t, windowManagerRequestSchema, "aliases")
		propertySchema(t, windowManagerRequestSchema, "overwrite")
		windowManagerConfigSchema := propertySchema(t, windowManagerRequestSchema, "config")
		assertSchemaHasAdditionalProperties(t, windowManagerConfigSchema, false)
		assertRequired(
			t,
			windowManagerConfigSchema,
			"new_window_policy",
			"small_viewport_policy",
			"focus_policy",
			"focus_wrap",
			"focus_follows_pointer",
			"swap_modifier",
			"history_limit",
			"nav_stack_limit",
			"closed_entry_limit",
			"desktop_transition",
			"gaps",
			"shortcuts",
		)
		for _, name := range []string{"raise_on_focus", "drag_away_policy", "group_move_modifier", "snap", "bindings"} {
			if windowManagerConfigSchema.Properties[name] != nil {
				t.Fatalf("retired setting %s remains in the schema", name)
			}
		}
		if propertySchema(t, windowManagerConfigSchema, "swap_modifier").Deprecated {
			t.Fatal("kept swap modifier is deprecated")
		}
		assertEnumValues(
			t,
			propertySchema(t, windowManagerConfigSchema, "new_window_policy"),
			"beside_focus",
			"tab",
		)
		assertEnumValues(
			t,
			propertySchema(t, windowManagerConfigSchema, "small_viewport_policy"),
			"reject",
			"stack",
		)
		assertEnumValues(
			t,
			propertySchema(t, windowManagerConfigSchema, "focus_policy"),
			"click_directional",
			"directional",
		)
		assertEnumValues(
			t,
			propertySchema(t, windowManagerConfigSchema, "swap_modifier"),
			"alt",
			"control",
			"meta",
			"none",
			"shift",
		)
		assertEnumValues(
			t,
			propertySchema(t, windowManagerConfigSchema, "desktop_transition"),
			"crossfade",
			"instant",
			"slide",
		)
		gapsSchema := propertySchema(t, windowManagerConfigSchema, "gaps")
		assertRequired(t, gapsSchema, "inner", "top", "right", "bottom", "left")
		assertSchemaHasAdditionalProperties(t, gapsSchema, false)
		shortcutsSchema := propertySchema(t, windowManagerConfigSchema, "shortcuts")
		if shortcutsSchema.AdditionalProperties.Schema == nil ||
			shortcutsSchema.AdditionalProperties.Schema.Value == nil {
			t.Fatal("window-manager shortcuts additionalProperties schema = nil")
		}
		assertSchemaHasAdditionalProperties(t, shortcutsSchema, true)
		assertAdditionalPropertiesSchemaIncludesType(t, shortcutsSchema, openapi3.TypeString)
		for _, status := range []int{200, 400, 403, 409, 422, 500} {
			assertResponseStatus(t, updateWindowManager, status)
		}

		getWindowManager := operationFor(t, doc, "/api/settings/window-manager", "GET")
		windowManagerResponseSchema := jsonResponseSchema(t, getWindowManager, 200)
		assertSchemaHasAdditionalProperties(t, windowManagerResponseSchema, false)
		assertRequired(
			t,
			windowManagerResponseSchema,
			"section",
			"scope",
			"available_scopes",
			"config",
			"defaults",
			"effective_shortcuts",
			"aliases",
			"commands",
			"extension_defaults",
			"diagnostics",
			"global_shortcuts",
		)
		assertNotRequired(t, windowManagerResponseSchema, "workspace_id", "agent_name")
		assertEnumValues(t, propertySchema(t, windowManagerResponseSchema, "scope"), "user", "workspace")

		updateCmdPalette := operationFor(t, doc, "/api/settings/cmd-palette", "PATCH")
		cmdPaletteRequestSchema := jsonRequestSchema(t, updateCmdPalette)
		assertSchemaHasAdditionalProperties(t, cmdPaletteRequestSchema, false)
		assertNotRequired(
			t,
			cmdPaletteRequestSchema,
			"fallback_agent_enabled",
			"personalization",
		)
		for _, status := range []int{200, 400, 403, 422, 500} {
			assertResponseStatus(t, updateCmdPalette, status)
		}

		getCmdPalette := operationFor(t, doc, "/api/settings/cmd-palette", "GET")
		cmdPaletteResponseSchema := jsonResponseSchema(t, getCmdPalette, 200)
		assertSchemaHasAdditionalProperties(t, cmdPaletteResponseSchema, false)
		assertRequired(
			t,
			cmdPaletteResponseSchema,
			"section",
			"scope",
			"available_scopes",
			"fallback_agent_enabled",
			"personalization",
		)
		assertNotRequired(t, cmdPaletteResponseSchema, "workspace_id", "profile", "agent_name")
		assertEnumValues(t, propertySchema(t, cmdPaletteResponseSchema, "scope"), "profile", "user", "workspace")

		reloadSettings := operationFor(t, doc, "/api/settings/reload", "POST")
		assertOperationTransports(t, reloadSettings, TransportHTTP, TransportUDS)
		reloadSchema := jsonResponseSchema(t, reloadSettings, 200)
		assertRequired(
			t,
			reloadSchema,
			"active_config_hash",
			"active_generation",
			"applied",
			"apply_record_id",
			"lifecycle",
			"next_action",
		)

		applyRecords := operationFor(t, doc, "/api/settings/apply", "GET")
		assertOperationTransports(t, applyRecords, TransportHTTP, TransportUDS)
		assertParameterEnumValues(t, applyRecords, "status", "applied", "blocked", "failed", "pending_apply")
		applyRecordsSchema := jsonResponseSchema(t, applyRecords, 200)
		assertRequired(t, applyRecordsSchema, "entries")
		applyRecordSchema := propertySchema(t, applyRecordsSchema, "entries").Items.Value
		assertRequired(
			t,
			applyRecordSchema,
			"id",
			"desired_config_hash",
			"active_config_hash",
			"generation",
			"actor",
			"diff_class",
			"status",
			"lifecycle",
			"next_action",
			"created_at",
			"updated_at",
		)
		assertNotRequired(t, applyRecordSchema, "write_target", "write_path")
		assertEnumValues(
			t,
			propertySchema(t, applyRecordSchema, "write_target"),
			"global-agent-file",
			"global-config",
			"global-mcp-sidecar",
			"profile-config",
			"profile-mcp-sidecar",
			"workspace-agent-file",
			"workspace-config",
			"workspace-mcp-sidecar",
		)
		assertEnumValues(t, propertySchema(t, applyRecordSchema, "status"),
			"applied",
			"blocked",
			"failed",
			"pending_apply",
		)

		readSkills := operationFor(t, doc, "/api/settings/skills", "GET")
		skillsResponseSchema := jsonResponseSchema(t, readSkills, 200)
		diagnosticsSchema := propertySchema(t, skillsResponseSchema, "diagnostics").Items.Value
		assertRequired(t, diagnosticsSchema, "name", "state", "verification_status")
		assertEnumValues(
			t,
			propertySchema(t, diagnosticsSchema, "state"),
			"inactive",
			"shadowed",
			"valid",
			"verification_failed",
		)
		assertEnumValues(
			t,
			propertySchema(t, diagnosticsSchema, "verification_status"),
			"failed",
			"passed",
			"warning",
		)

		restartAction := operationFor(t, doc, "/api/settings/actions/restart", "POST")
		restartActionSchema := jsonResponseSchema(t, restartAction, 202)
		assertRequired(t, restartActionSchema, "operation_id", "status", "status_url", "active_session_count")
		assertEnumValues(t, propertySchema(t, restartActionSchema, "status"),
			"failed",
			"pending",
			"ready",
			"starting",
			"stopping",
			"waiting_release",
		)

		restartStatus := operationFor(t, doc, "/api/settings/actions/restart/{operation_id}", "GET")
		restartStatusSchema := jsonResponseSchema(t, restartStatus, 200)
		assertRequired(
			t,
			restartStatusSchema,
			"operation_id",
			"status",
			"old_pid",
			"old_started_at",
			"old_socket_path",
			"active_session_count",
			"started_at",
			"updated_at",
		)
		assertNotRequired(t, restartStatusSchema, "new_pid", "failure_reason", "completed_at")
		assertEnumValues(t, propertySchema(t, restartStatusSchema, "status"),
			"failed",
			"pending",
			"ready",
			"starting",
			"stopping",
			"waiting_release",
		)

		updateStatus := operationFor(t, doc, "/api/settings/update", "GET")
		updateStatusSchema := jsonResponseSchema(t, updateStatus, 200)
		assertRequired(
			t,
			updateStatusSchema,
			"aggregate",
			"operation",
			"runtime",
			"app",
		)
		assertEnumValues(t, propertySchema(t, updateStatusSchema, "aggregate"),
			"accepted",
			"applying",
			"available",
			"blocked",
			"canceled",
			"failed",
			"staged",
			"unsupported",
			"up-to-date",
			"updated",
		)
		runtimeSchema := propertySchema(t, updateStatusSchema, "runtime")
		assertRequired(
			t,
			runtimeSchema,
			"status",
			"install_method",
			"managed",
			"current_version",
			"latest_version",
			"release_url",
			"recommendation",
			"restored_version",
			"daemon_restarted",
			"message",
			"last_error",
		)
		assertEnumValues(t, propertySchema(t, runtimeSchema, "status"),
			"accepted", "applying", "available", "blocked", "canceled", "failed",
			"staged", "unsupported", "up-to-date", "updated",
		)
		assertEnumValues(t, propertySchema(t, runtimeSchema, "install_method"),
			"apt", "desktop-app", "direct-binary", "dnf", "go-install",
			"homebrew", "npm", "pacman", "rpm", "scoop", "unknown",
		)
		operationSchema := propertySchema(t, updateStatusSchema, "operation")
		assertRequired(
			t,
			operationSchema,
			"id",
			"revision",
			"targets",
			"phase",
			"percent",
			"holder",
			"waiting",
			"started_at",
			"last_error",
		)
		assertNotRequired(t, operationSchema, "active_target")
		assertEnumValues(t, propertySchema(t, operationSchema, "active_target"), "app", "runtime")
		assertEnumValues(t, propertySchema(t, operationSchema, "phase"),
			"applying", "downloading", "failed", "finalized", "health-checking",
			"installer-handoff", "pending", "restarted", "restarting", "rolled-back",
			"staged", "swapping", "verified", "verifying",
		)
		assertEnumValues(t, propertySchema(t, operationSchema, "waiting"), "", "waiting-for-app")
		holderSchema := propertySchema(t, operationSchema, "holder")
		assertRequired(
			t,
			holderSchema,
			"pid",
			"pid_start_time",
			"surface",
			"executor_generation",
			"lease_expires_at",
		)
		assertEnumValues(t, propertySchema(t, holderSchema, "surface"), "cli", "daemon", "shell", "web")
		appSchema := propertySchema(t, updateStatusSchema, "app")
		assertRequired(
			t,
			appSchema,
			"status",
			"running",
			"current_version",
			"latest_version",
			"release_url",
			"attempt_id",
			"last_error",
			"message",
		)
		assertEnumValues(t, propertySchema(t, appSchema, "status"),
			"accepted", "applying", "available", "blocked", "canceled", "failed",
			"staged", "unsupported", "up-to-date", "updated",
		)

		applyUpdate := operationFor(t, doc, "/api/settings/update/apply", "POST")
		applyRequestSchema := jsonRequestSchema(t, applyUpdate)
		assertRequired(t, applyRequestSchema, "targets")
		applyTargetsSchema := propertySchema(t, applyRequestSchema, "targets")
		assertSettingsUpdateTargetSetSchema(t, applyTargetsSchema)
		applyResponseSchema := jsonResponseSchema(t, applyUpdate, 200)
		assertRequired(t, applyResponseSchema, "targets", "status", "message")
		applyResponseTargetsSchema := propertySchema(t, applyResponseSchema, "targets")
		assertSettingsUpdateTargetSetSchema(t, applyResponseTargetsSchema)
		assertEnumValues(t, propertySchema(t, applyResponseSchema, "status"), "accepted", "blocked", "failed")

		cancelUpdate := operationFor(t, doc, "/api/settings/update/cancel", "POST")
		assertRequired(t, jsonResponseSchema(t, cancelUpdate, 200), "status", "message")
	})

	t.Run("Should describe settings collections and log tail", func(t *testing.T) {
		t.Parallel()

		mcpList := operationFor(t, doc, "/api/settings/mcp-servers", "GET")
		assertParameter(t, mcpList, "scope", openapi3.ParameterInQuery, false)
		assertParameter(t, mcpList, "workspace_id", openapi3.ParameterInQuery, false)
		assertParameter(t, mcpList, "profile", openapi3.ParameterInQuery, false)
		assertParameterEnumValues(t, mcpList, "scope", "profile", "user", "workspace")

		putMCP := operationFor(t, doc, "/api/settings/mcp-servers/{name}", "PUT")
		assertParameter(t, putMCP, "name", openapi3.ParameterInPath, true)
		assertParameter(t, putMCP, "scope", openapi3.ParameterInQuery, false)
		assertParameter(t, putMCP, "workspace_id", openapi3.ParameterInQuery, false)
		assertParameter(t, putMCP, "profile", openapi3.ParameterInQuery, false)
		assertParameter(t, putMCP, "target", openapi3.ParameterInQuery, false)
		assertParameterEnumValues(t, putMCP, "scope", "profile", "user", "workspace")
		assertParameterEnumValues(t, putMCP, "target", "auto", "config", "sidecar")

		putMCPSchema := jsonRequestSchema(t, putMCP)
		assertRequired(t, putMCPSchema, "server")
		serverSchema := propertySchema(t, putMCPSchema, "server")
		assertRequired(t, serverSchema, "name")
		assertNotRequired(t, serverSchema, "transport", "command", "args", "env", "url", "auth")
		assertNotRequired(t, putMCPSchema, "secret_values", "preserve_secrets", "preserve_env", "preserve_headers")
		if !propertySchema(t, putMCPSchema, "preserve_headers").Type.Is("boolean") {
			t.Fatal("preserve_headers must be a boolean")
		}

		mcpListSchema := jsonResponseSchema(t, mcpList, 200)
		assertRequired(t, mcpListSchema, "collection", "scope", "available_scopes", "mcp_servers")
		assertNotRequired(t, mcpListSchema, "workspace_id", "profile")
		assertEnumValues(t, propertySchema(t, mcpListSchema, "scope"), "profile", "user", "workspace")
		mcpItemRootSchema := propertySchema(t, mcpListSchema, "mcp_servers").Items.Value
		assertRequired(t, mcpItemRootSchema, "name", "transport", "scope", "source_metadata")
		assertNotRequired(t, mcpItemRootSchema, "headers_configured")
		if !propertySchema(t, mcpItemRootSchema, "headers_configured").Type.Is("boolean") {
			t.Fatal("headers_configured must be a boolean")
		}
		assertPropertyAbsent(t, mcpItemRootSchema, "headers")
		assertPropertyAbsent(t, mcpItemRootSchema, "secret_headers")
		assertNotRequired(
			t,
			mcpItemRootSchema,
			"command",
			"args",
			"env_keys",
			"secret_env_keys",
			"url",
			"auth",
			"auth_status",
			"runtime_status",
			"profile",
			"catalog_entry",
			"catalog_version",
		)
		assertPropertyAbsent(t, mcpItemRootSchema, "env")
		assertPropertyAbsent(t, mcpItemRootSchema, "secret_env")
		mcpAuthSchema := propertySchema(t, mcpItemRootSchema, "auth")
		assertRequired(t, mcpAuthSchema, "client_secret_configured")
		assertPropertyAbsent(t, mcpAuthSchema, "client_secret_ref")
		mcpRuntimeSchema := propertySchema(t, mcpItemRootSchema, "runtime_status")
		assertRequired(t, mcpRuntimeSchema, "configured", "initialized", "state", "probe", "tool_count")
		assertParameter(t, mcpList, "status", "query", false)
		assertEnumValues(t, parameterSchema(t, mcpList, "status", "query"), "cached", "live")
		assertNotRequired(t, mcpRuntimeSchema, "reason", "diagnostic", "checking", "observed_at")
		assertSchemaIncludesType(t, propertySchema(t, mcpRuntimeSchema, "checking"), "boolean")
		if observed := propertySchema(
			t,
			mcpRuntimeSchema,
			"observed_at",
		); observed.Format != "date-time" ||
			!observed.Nullable {
			t.Fatal("observed_at must be a nullable timestamp")
		}
		mcpItemSchema := propertySchema(t, mcpItemRootSchema, "source_metadata")
		assertRequired(t, mcpItemSchema, "effective_source", "available_targets")
		assertNotRequired(t, mcpItemSchema, "shadowed_sources")

		getObservability := operationFor(t, doc, "/api/settings/observability", "GET")
		observabilitySchema := jsonResponseSchema(t, getObservability, 200)
		assertRequired(t, observabilitySchema, "section", "scope", "available_scopes", "config", "runtime", "log_tail")
		assertNotRequired(t, observabilitySchema, "workspace_id", "agent_name")
		assertEnumValues(t, propertySchema(t, observabilitySchema, "scope"), "user")
		logTailSchema := propertySchema(t, observabilitySchema, "log_tail")
		assertRequired(t, logTailSchema, "available")
		assertNotRequired(t, logTailSchema, "stream_url", "transport")
		assertEnumValues(t, propertySchema(t, logTailSchema, "transport"), "sse")

		getProviders := operationFor(t, doc, "/api/settings/providers", "GET")
		providersSchema := jsonResponseSchema(t, getProviders, 200)
		assertRequired(t, providersSchema, "collection", "scope", "available_scopes", "providers")
		assertNotRequired(t, providersSchema, "workspace_id", "agent_name")
		assertEnumValues(t, propertySchema(t, providersSchema, "scope"), "user")
		providerItemSchema := propertySchema(t, providersSchema, "providers").Items.Value
		authStatusSchema := propertySchema(t, providerItemSchema, "auth_status")
		assertRequired(t, authStatusSchema, "mode", "env_policy", "home_policy", "state", "login")
		assertNotRequired(
			t,
			authStatusSchema,
			"code",
			"message",
			"status_command",
		)
		assertPropertyAbsent(t, authStatusSchema, "login_command")
		assertPropertyAbsent(t, authStatusSchema, "login_env")
		assertPropertyAbsent(t, authStatusSchema, "native_cli")
		loginSchema := propertySchema(t, authStatusSchema, "login")
		assertRequired(t, loginSchema, "configured", "presence")
		assertNotRequired(t, loginSchema, "source", "executable", "recommended_action")
		assertEnumValues(
			t,
			propertySchema(t, loginSchema, "source"),
			string(contract.ProviderLoginSourceAuthLoginCommand),
			string(contract.ProviderLoginSourceAuthACPMethod),
		)
		assertEnumValues(
			t,
			propertySchema(t, loginSchema, "presence"),
			string(contract.ProviderLoginPresencePresent),
			string(contract.ProviderLoginPresenceMissing),
			string(contract.ProviderLoginPresenceUnknown),
		)

		logTail := operationFor(t, doc, "/api/settings/observability/log-tail", "GET")
		response := logTail.Responses.Status(200)
		if response == nil || response.Value == nil {
			t.Fatal("expected 200 response for log-tail stream")
		}
		stream := response.Value.Content[specContentTypeEventStream]
		if len(response.Value.Content) != 1 || stream == nil || stream.Schema == nil || stream.Schema.Value == nil {
			t.Fatalf(
				"log-tail 200 response content = %#v, want a typed SSE body and no JSON response",
				response.Value.Content,
			)
		}
		assertRequired(t, stream.Schema.Value, "line")
		if line := propertySchema(t, stream.Schema.Value, "line"); !line.Type.Is("string") {
			t.Fatalf("log-tail line schema = %#v, want string", line)
		}

		installExtension := operationFor(t, doc, "/api/extensions", "POST")
		if installExtension.Responses.Status(403) == nil {
			t.Fatal("expected 403 response on POST /api/extensions")
		}
	})
}

func assertSettingsUpdateTargetSetSchema(t *testing.T, schema *openapi3.Schema) {
	t.Helper()

	if schema.Type == nil || !schema.Type.Is("array") {
		t.Fatalf("settings update target set schema type = %#v, want array", schema.Type)
	}
	got := make([]string, 0, len(schema.Enum))
	for index, value := range schema.Enum {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("settings update target set enum[%d] marshal error = %v", index, err)
		}
		got = append(got, string(encoded))
	}
	slices.Sort(got)
	want := []string{`["app"]`, `["runtime","app"]`, `["runtime"]`}
	if !slices.Equal(got, want) {
		t.Fatalf("settings update target set enum = %v, want %v", got, want)
	}
	for _, test := range []struct {
		name  string
		value []any
	}{
		{name: "Should reject app before runtime", value: []any{"app", "runtime"}},
		{name: "Should reject duplicate runtime", value: []any{"runtime", "runtime"}},
		{name: "Should reject an empty target set", value: []any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if schema.IsMatching(test.value) {
				t.Fatalf("settings update target set schema accepts invalid targets %v", test.value)
			}
		})
	}
}

func assertMCPAuthExchangeRedirectURLRequest(t *testing.T, schema *openapi3.Schema) {
	t.Helper()

	if len(schema.OneOf) != 0 {
		t.Fatalf("MCP auth exchange oneOf = %#v, want none", schema.OneOf)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "redirect_url" {
		t.Fatalf("MCP auth exchange required = %v, want [redirect_url]", schema.Required)
	}
	if len(schema.Properties) != 1 {
		t.Fatalf("MCP auth exchange properties = %#v, want only redirect_url", schema.Properties)
	}
	redirectURL, ok := schema.Properties["redirect_url"]
	if !ok || redirectURL == nil || redirectURL.Value == nil {
		t.Fatalf("MCP auth exchange redirect_url property is missing")
	}
	if redirectURL.Value.MinLength == 0 || !redirectURL.Value.WriteOnly {
		t.Fatalf("MCP auth exchange redirect_url = %#v, want non-empty write-only string", redirectURL)
	}
	if schema.AdditionalProperties.Has == nil || *schema.AdditionalProperties.Has {
		t.Fatalf("MCP auth exchange allows additional properties")
	}
}

func assertOperationTransports(t *testing.T, operation *openapi3.Operation, want ...Transport) {
	t.Helper()

	raw, ok := operation.Extensions["x-compozy-transports"]
	if !ok {
		t.Fatal("missing x-compozy-transports extension")
	}

	got, ok := raw.([]Transport)
	if !ok {
		t.Fatalf("x-compozy-transports = %#v, want []Transport", raw)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("x-compozy-transports = %v, want %v", got, want)
	}
}

func assertParameterEnumValues(t *testing.T, operation *openapi3.Operation, name string, values ...string) {
	t.Helper()

	for _, ref := range operation.Parameters {
		if ref == nil || ref.Value == nil || ref.Value.Name != name {
			continue
		}
		schema := ref.Value.Schema
		if schema == nil || schema.Value == nil {
			t.Fatalf("parameter %q schema = nil", name)
		}
		assertEnumValues(t, schema.Value, values...)
		return
	}

	t.Fatalf("parameter %q not found", name)
}

// The optional failure class leaves the historical reason and diagnostic unchanged.
func addMCPFailureClass(t *testing.T, baseline map[string]any) {
	t.Helper()
	signature := []string{
		"configured",
		"diagnostic",
		"initialized",
		"probe",
		"protocol_version",
		"reason",
		"state",
		"tool_count",
	}
	field := map[string]any{
		"failure_class": map[string]any{"type": "string"},
		"checking":      map[string]any{"type": "boolean"},
		"observed_at":   map[string]any{"type": "string", "format": "date-time", "nullable": true},
	}
	if addSchemaPropertiesBySignature(
		baseline,
		signature,
		len(signature),
		[]string{"failure_class", "checking", "observed_at"},
		field,
		nil,
	) == 0 {
		t.Fatal("no historical MCP runtime status schemas found")
	}
}

// #1305: optional presence and preservation flags; values and existing required sets stay unchanged.
func addSettingsMCPHeaderPresence(t *testing.T, baseline map[string]any) {
	t.Helper()
	reads, writes := 0, 0
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case map[string]any:
			for _, child := range node {
				walk(child)
			}
			properties, ok := node["properties"].(map[string]any)
			if !ok {
				return
			}
			if properties["secret_env_keys"] != nil && properties["runtime_status"] != nil &&
				properties["source_metadata"] != nil {
				properties["headers_configured"] = map[string]any{"type": "boolean"}
				reads++
			}
			if properties["server"] != nil && properties["preserve_env"] != nil &&
				properties["preserve_secrets"] != nil {
				properties["preserve_headers"] = map[string]any{"type": "boolean"}
				writes++
			}
		}
	}
	walk(baseline)
	if reads == 0 || writes == 0 {
		t.Fatalf("approved MCP header additions: found %d read schemas and %d write schemas", reads, writes)
	}
}

// The HTTP listener setting is optional and nullable on both general settings operations.
func addSettingsHTTPEnabled(t *testing.T, baseline map[string]any) {
	t.Helper()
	general := nodeAt(t, baseline, "paths", "/api/settings/general")
	for _, path := range [][]string{
		{"get", "responses", "200", "content", "application/json", "schema"},
		{"patch", "requestBody", "content", "application/json", "schema"},
	} {
		schema := nodeAt(t, general, path...)
		properties := nodeAt(t, schema, "properties", "config", "properties", "http", "properties")
		if _, exists := properties["enabled"]; exists {
			t.Fatalf("historical %s settings already contain http.enabled", path[0])
		}
		properties["enabled"] = map[string]any{"type": "boolean", "nullable": true}
	}
}

// The released session_timeout field names v0.10.0, because v0.5.0 shipped without its removal.
func correctSessionTimeoutRemovalRelease(t *testing.T, baseline map[string]any) {
	t.Helper()
	for _, path := range [][]string{
		{"get", "responses", "200", "content", "application/json", "schema"},
		{"patch", "requestBody", "content", "application/json", "schema"},
	} {
		schema := nodeAt(t, nodeAt(t, baseline, "paths", "/api/settings/general"), path...)
		nodeAt(t, schema, "properties", "config", "properties", "session_timeout")["description"] =
			"Deprecated: mirrors session.limits.timeout, which no session enforces. " +
				"Use idle_release_after. Removed in v0.10.0."
	}
}

// The transcript settings stay readable and writable until v0.10.0, and the storage limit is a warning level.
func deprecateObservabilityTranscriptSettings(t *testing.T, baseline map[string]any) {
	t.Helper()
	for _, path := range [][]string{
		{"get", "responses", "200", "content", "application/json", "schema"},
		{"patch", "requestBody", "content", "application/json", "schema"},
	} {
		schema := nodeAt(t, nodeAt(t, baseline, "paths", "/api/settings/observability"), path...)
		properties := nodeAt(t, schema, "properties", "config", "properties")
		nodeAt(t, properties, "max_global_bytes")["description"] =
			"Warning level for the size of the saved data. CompozyOS does not enforce it."
		transcripts := nodeAt(t, properties, "transcripts")
		transcripts["deprecated"] = true
		transcripts["description"] = "Deprecated: these fields have no effect, because CompozyOS always saves " +
			"complete conversations. Removed in v0.10.0."
		for _, name := range []string{"enabled", "segment_bytes", "max_bytes_per_session"} {
			nodeAt(t, transcripts, "properties", name)["deprecated"] = true
		}
	}
}

func removeRetiredWindowManagerSettings(t *testing.T, baseline map[string]any) {
	t.Helper()
	for _, path := range [][]string{
		{"get", "responses", "200", "content", "application/json", "schema"},
		{"patch", "requestBody", "content", "application/json", "schema"},
		{"patch", "responses", "200", "content", "application/json", "schema"},
	} {
		value := baseline["paths"].(map[string]any)["/api/settings/window-manager"].(map[string]any)
		for _, key := range path {
			next, ok := value[key].(map[string]any)
			if !ok {
				t.Fatalf("approved window-manager deprecations: missing %v at %s", path, key)
			}
			value = next
		}
		config := value["properties"].(map[string]any)["config"].(map[string]any)
		properties := config["properties"].(map[string]any)
		removeRetiredWindowManagerProperties(config, properties)
	}
}

// addPacmanInstallMethod declares the approved additive install method of #2684: an update status reports
// a pacman-owned runtime as pacman, after rpm.
func addPacmanInstallMethod(value any) int {
	count := 0
	switch node := value.(type) {
	case []any:
		for _, child := range node {
			count += addPacmanInstallMethod(child)
		}
	case map[string]any:
		values, _ := node["enum"].([]any)
		pacman := any(string(contract.SettingsUpdateInstallPacman))
		if index := slices.Index(values, any(string(contract.SettingsUpdateInstallRPM))); index >= 0 &&
			slices.Contains(
				values,
				any(string(contract.SettingsUpdateInstallDNF)),
			) && !slices.Contains(values, pacman) {
			node["enum"] = slices.Insert(slices.Clone(values), index+1, pacman)
			count++
		}
		for _, child := range node {
			count += addPacmanInstallMethod(child)
		}
	}
	return count
}
