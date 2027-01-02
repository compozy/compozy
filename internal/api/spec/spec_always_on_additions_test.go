package spec

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/tools"
)

// alwaysOnHardeningAdditions lists the response fields the always-on hardening spec adds
// (`_dx.md`). Each is additive: existing fields, types and required members stay unchanged.
var alwaysOnHardeningAdditions = []struct {
	pathPrefix string
	keys       []string
}{
	{"#/components/schemas/SettingsRolesConfigPayload", []string{"action_review", "background"}},
	{"#/components/schemas/SessionGoalCommandRequest", []string{"request_id"}},
	{"#/components/schemas/GoalSnapshot", []string{
		"goal_session_id", "instance_id", "worktree_id", "branch", "link_state", "shared_folder",
	}},
	{"#/components/schemas/AgentInstanceProposal", []string{
		"action_text", "confidence", "fact", "group_key", "held_until", "kind", "next_step",
	}},
	{"#/components/schemas/ResolveToolApprovalRequest", []string{"edits", "note"}},
	{"#/components/schemas/CmdPaletteError", []string{"approval_status", "decided_by", "edited"}},
	{
		"#/components/schemas/ToolApprovalStatusResponse",
		[]string{
			"workspace_id",
			"approval_id",
			"instance_id",
			"session_id",
			"agent_name",
			"origin",
			"tool_id",
			"title",
			"reason",
			"input",
			"editable",
			"requested_at",
			"resolved_at",
			"decided_by",
			"note",
			"edited",
			"grant_state",
			"grant_expires_at",
		},
	},
	// The production readiness sweep: MCP launch settings, safe retries, and readable states.
	{"#/components/schemas/AgentMCPServerInput", []string{"cwd", "home_policy", "tool_timeout"}},
	{"#/components/schemas/AgentMCPServerJSON", []string{"cwd", "home_policy", "tool_timeout"}},
	{"#/components/schemas/CreateSessionRequest", []string{"idempotency_key"}},
	{"#/components/schemas/ObserveHealthPayload", []string{"reasons"}},
	{"#/components/schemas/ProviderStatusPayload", []string{"enabled", "in_use", "unverified"}},
	{"#/components/schemas/SessionStatusResponse", []string{
		"computer_move",
		"created_at",
		"failure",
		"runtime",
		"stop_detail",
		"stop_reason",
		"supervision",
	}},
	{"#/components/schemas/SettingsMCPServerItemPayload", []string{"cwd", "home_policy", "launch", "tool_timeout"}},
	{"#/components/schemas/SettingsMCPServerPayload", []string{"cwd", "home_policy", "tool_timeout"}},
	{"#/components/schemas/WorktreePayload", []string{"empty_submodules"}},
	{"#/components/schemas/AutomationSuggestionPayload", []string{"evidence", "person_only"}},
	{"#/components/schemas/AutomationHealthPayload", []string{"failing_prechecks", "precheck_results"}},
	{"#/components/schemas/JobPayload", []string{"action_id", "action_linked_by", "precheck"}},
	{"#/components/schemas/CreateJobRequest", []string{"action_id", "precheck"}},
	{"#/components/schemas/UpdateJobRequest", []string{"action_id", "precheck", "clear_precheck"}},
	{
		"#/components/schemas/TriggerPayload",
		[]string{"disabled_reason", "filter_rules", "template_id", "template_config"},
	},
	{"#/components/schemas/CreateTriggerRequest", []string{"filter_rules", "template_id", "template_config"}},
	{"#/components/schemas/UpdateTriggerRequest", []string{"filter_rules", "template_id", "template_config"}},
	{"#/components/schemas/RunPayload", []string{"quiet_count", "quiet_since", "precheck_result", "change_count"}},
	{
		"#/components/schemas/AutomationLastRunPayload",
		[]string{"quiet_count", "quiet_since", "precheck_result", "change_count"},
	},
	// Scheduled jobs, read audits, and heartbeat preferences.
	{"#/components/schemas/AgentInstancePayload", []string{"triage_remediation"}},
	{"#/components/schemas/AgentInstanceCheckInPayload", []string{
		"read_evidence",
		"read_status",
		"unsatisfied_reads",
	}},
	{"#/components/schemas/AgentInstanceCheckRequest", []string{"mode", "instruction", "required_reads"}},
	{"#/components/schemas/AgentInstanceCheckResponse", []string{"preview", "state"}},
	{"#/components/schemas/AgentInstanceOccurrenceResponse", []string{
		"preview",
		"preview_proposals",
		"preview_summary",
		"read_evidence",
		"read_status",
		"tool_calls",
		"unsatisfied_reads",
	}},
	{"#/components/schemas/AgentInstanceReportPayload", []string{
		"day_card", "day_card_ref", "items",
		"delivery_state",
		"gap",
		"next_action",
		"evidence",
		"dispositions",
		"origin_session_id",
		"request_id",
		"read_evidence",
		"read_status",
		"summary",
		"unsatisfied_reads",
	}},
	{"#/components/schemas/CheckInProposalSummary", []string{"dispositions"}},
	{"#/components/schemas/CheckInToolCall", []string{"approval_id", "matched_read_ids"}},
	{"#/components/schemas/CheckInToolSummary", []string{"errors"}},
	{"#/components/schemas/UnsatisfiedRead", []string{"observed", "call_seq"}},
	{"#/components/schemas/HeartbeatPreferencesPayload", []string{"active_days", "timezone"}},
	{"#/components/schemas/HeartbeatFrontmatterPreferencesPayload", []string{"active_days", "timezone"}},
	{"#/components/schemas/HeartbeatTimeWindowPayload", []string{"days"}},
	{"#/components/schemas/ScheduleSpec", []string{"timezone"}},
	{"#/components/schemas/CreateJobRequest", []string{
		"delivery_mode",
		"expires_at",
		"required_reads",
		"respect_quiet_window",
		"target_instance_scope",
	}},
	{"#/components/schemas/JobPayload", []string{
		"delivery_mode",
		"expires_at",
		"required_reads",
		"respect_quiet_window",
		"target_instance_scope",
		"last_read_status",
	}},
	{"#/components/schemas/UpdateJobRequest", []string{
		"delivery_mode",
		"expires_at",
		"required_reads",
		"respect_quiet_window",
		"target_instance_scope",
		"clear_expires_at",
	}},
	// Managed harness controls are optional additions to these exact public contracts.
	{"#/components/schemas/AgentEffectiveRuntimePayload", []string{"auto_compact_window", "lean_environment"}},
	{"#/components/schemas/AgentPayload", []string{"auto_compact_window", "lean_environment"}},
	{"#/components/schemas/CreateAgentPayload", []string{"auto_compact_window", "lean_environment"}},
	{"#/components/schemas/DuplicateAgentOverrides", []string{"auto_compact_window", "lean_environment"}},
	{"#/components/schemas/SettingsProviderSettingsPayload", []string{"auto_compact_window"}},
	{"#/components/schemas/SettingsProviderWritePayload", []string{"auto_compact_window"}},
	// Check-in sources add only these reviewed fields to the named wire components.
	{"#/components/schemas/HeartbeatContextProjectionPayload", []string{"sources"}},
	{"#/components/schemas/AgentInstancePayload", []string{"sources"}},
	// #1393: only instances expose whether operator acknowledgement can clear attention.
	{"#/components/schemas/AgentInstancePayload", []string{"attention_dismissible"}},
	{"#/components/schemas/AgentInstanceCheckResponse", []string{"sources"}},
	{"#/components/schemas/AgentInstanceCheckDigest", []string{"source"}},
	{"#/components/schemas/AgentInstanceProposalSource", []string{"source_id", "source_ref", "item_key", "url"}},
	{"#/components/schemas/AgentInstanceReportSource", []string{"source_id", "source_ref", "item_key", "url"}},
	// Every session payload: the mode a session runs at, and whether the reviewer fell back.
	{"#/", []string{"effective_permissions", "permission_mode_degraded"}},
	// Side chat receipts and catalog wake identities are optional additions to these exact contracts.
	{"#/components/schemas/SendPromptResultPayload", []string{"side"}},
	{"#/components/schemas/SessionDeriveErrorPayload", []string{"child_session_id"}},
	{"#/components/schemas/SessionCatalogEventPayload", []string{"name", "side_session_id"}},
	// A catalog wake says when a running turn only made progress.
	{"#/components/schemas/SessionCatalogEventPayload", []string{"activity_only"}},
	// Structured wake classification is optional on durable inputs and their events.
	{"#/components/schemas/SessionInputPayload", []string{"synthetic_kind"}},
	{"#/components/schemas/SessionEventPayload", []string{"synthetic_kind"}},
	// Held diagnostics are optional additions to these three exact contracts.
	{"#/components/schemas/SendPromptResultPayload", []string{"held_reason", "held_instance_id"}},
	{"#/components/schemas/SessionInputPayload", []string{"held_reason", "held_instance_id"}},
	{"#/components/schemas/WorkSignal", []string{"held_reason", "held_instance_id"}},
	// A provider limit carries its reset time and quota-wait flag on the refusal and on each wake that waits for it.
	{"#/components/schemas/ProviderErrorDiagnostic", []string{"retry_at", "quota_wait"}},
	{"#/components/schemas/SessionInputPayload", []string{"held_until"}},
	// Queued input rows: input held while an always-on lineage is paused.
	{"#/", []string{"held"}},
	// Agent definitions: operator-only approval reach and exceptions.
	{"#/", []string{"session_approval", "permission_rules"}},
	// Steer and queue results name the instance main a message reached.
	{"#/", []string{"target_session_id"}},
	// Triggers record the scope of the always-on agent they target.
	{"#/", []string{"target_instance_scope"}},
	// Agent instances: the spend brake counter, its limit, held wakes and the next wake.
	{"#/", []string{"unattended_turns", "unattended_turn_limit", "held_wakes", "next_wake"}},
	// #1849: opt-in instance budgets expose their configured ceilings and daily usage.
	{"#/components/schemas/AgentInstancePayload", []string{"daily_budget", "daily_budget_usage"}},
	{"#/components/schemas/SessionPayload", []string{"limit_fallback"}},
	{"#/components/schemas/SessionStatusResponse", []string{"limit_fallback"}},
	{"#/components/schemas/AgentInstancePayload", []string{"limit_fallback"}},
	{"#/components/schemas/AgentInstancePayload", []string{"team"}},
	{"#/components/schemas/AgentInstancePayload", []string{
		"owner_generation", "moved_to_computer_id", "moved_to_computer_name", "move_id",
	}},
	{"#/components/schemas/AgentInstancePayload", []string{"monthly_budget", "global_monthly_budget"}},
	{"#/components/schemas/AgentInstanceUpdateRequest", []string{"monthly_budget"}},
	{"#/components/schemas/AgentInstanceProposalKindsResponse", []string{"notices_today", "notices_per_day"}},
	{"#/components/schemas/DayCardSection", []string{"quiet"}},
	{"#/components/schemas/ProposalKind", []string{"ignored", "hold_reason"}},
	{"#/components/schemas/SettingsAlwaysOnConfigPayload", []string{"notices", "notices_per_day"}},
	{"#/components/schemas/SettingsAlwaysOnConfigPayload", []string{"move_max_payload_bytes", "move_phase_timeout"}},
	{"#/components/schemas/SettingsAlwaysOnPatch", []string{"move_max_payload_bytes", "move_phase_timeout"}},
	{"#/components/schemas/SettingsAlwaysOnPatch", []string{"notices", "notices_per_day"}},
	{"#/components/schemas/SettingsAlwaysOnConfigPayload", []string{"swarm_enabled", "swarm_max_live_members"}},
	{"#/components/schemas/SettingsAlwaysOnPatch", []string{"swarm_enabled", "swarm_max_live_members"}},
	{
		"#/components/schemas/SettingsAlwaysOnConfigPayload",
		[]string{"monthly_token_limit", "monthly_usd_limit", "memory_tidy"},
	},
	{"#/components/schemas/SettingsAlwaysOnPatch", []string{"monthly_token_limit", "monthly_usd_limit", "memory_tidy"}},
	{"#/components/schemas/AgentInstanceUpdateRequest", []string{"daily_budget"}},
	// #1293: the operator-only per-instance skill auto-approve toggle, read and changed on its own.
	{"#/components/schemas/AgentInstancePayload", []string{"skill_auto_approve"}},
	{"#/components/schemas/AgentInstancePayload", []string{"follow_ups_enabled", "auto_memory_enabled"}},
	{"#/components/schemas/AgentInstanceUpdateRequest", []string{"follow_ups_enabled", "auto_memory_enabled"}},
	// Follow-up requests select an answer. Only responses expose the message and verdict.
	{"#/components/schemas/AddFollowUpRequest", []string{"expects"}},
	{"#/components/schemas/UpdateFollowUpRequest", []string{"expects"}},
	{"#/components/schemas/Item", []string{
		"expects", "answer_message_id", "answer_at", "answer_text", "answer_verdict",
	}},
	{"#/components/schemas/JobPayload", []string{"warning", "authored_by", "author_level"}},
	{"#/components/schemas/CreateTriggerRequest", []string{"action_id", "delivery_mode"}},
	{"#/components/schemas/UpdateTriggerRequest", []string{"action_id", "delivery_mode"}},
	{"#/components/schemas/AgentInstanceUpdateRequest", []string{"skill_auto_approve"}},
	// Provider summaries: the reviewer mode the `auto` level selects.
	{"#/", []string{"reviewer_mode"}},
	// Agent definitions and reachable peers: the input forms an always-on agent declares.
	{"#/", []string{"accepts"}},
	// Extension removal reports whether a built-in was removed permanently and its tombstone time (`_dx.md`).
	{"#/components/schemas/ManagedExtensionRemovePayload", []string{"permanent", "tombstoned_at"}},
	// Agent memory documents identify notes and their source turns.
	{"#/components/schemas/AgentMemoryEntry", []string{"sources"}},
	{"#/components/schemas/AgentMemoryDocument", []string{"entries", "search_ready"}},
	{"#/paths/~1api~1agents~1{name}~1memory", []string{"entries"}},
	// Agent memory add: note (default) or operator rule.
	{"#/components/schemas/AgentMemoryAddRequest", []string{"kind"}},
	{"#/paths/~1api~1agents~1{name}~1memory~1entries", []string{"kind"}},
	// #2126: agent context gains the user clock; settings expose the global zone, the daemon host zone
	// on General, the schedule zone an unset automation.timezone inherits, and whether it inherits.
	{"#/paths/~1api~1agent~1context", []string{"clock"}},
	{"#/components/schemas/AgentContextPayload", []string{"clock"}},
	{"#/paths/~1api~1settings~1general", []string{
		"timezone", "host_timezone", "fallback_timezone", "fallback_timezone_source",
	}},
	{"#/components/schemas/SettingsGeneralConfigPayload", []string{"timezone"}},
	{"#/paths/~1api~1settings~1general", generalSettingsInputs},
	{"#/components/schemas/SettingsGeneralConfigPayload", generalSettingsInputs},
	{"#/components/schemas/SettingsDaemonRuntimePayload", []string{
		"host_timezone", "fallback_timezone", "fallback_timezone_source",
	}},
	{"#/paths/~1api~1settings~1automation", []string{"inherited_timezone", "timezone_inherited"}},
	{"#/components/schemas/SettingsAutomationRuntimePayload", []string{"inherited_timezone"}},
	{"#/components/schemas/SettingsAutomationConfigPayload", []string{"timezone_inherited"}},
	{"#/paths/~1api~1settings~1automation", automationSettingsInputs},
	{"#/components/schemas/SettingsAutomationConfigPayload", automationSettingsInputs},
	// Session catalog pages can include an authorized main session summary.
	{"#/components/schemas/SessionInstanceSummary", []string{"moved_to_computer_id", "moved_to_computer_name"}},
	{"#/components/schemas/SessionPayload", []string{"instance_summary"}},
	// #2192: source replacement and profile provider detail are optional additions.
	{"#/components/schemas/ContinueSessionRequest", []string{"replace_source"}},
	{"#/components/schemas/SessionDerivationPayload", []string{"replace_source"}},
	{"#/components/schemas/SessionPayload", []string{"replaced_by_session_id", "supports_source_replacement"}},
	{"#/components/schemas/WorkspaceDetailPayload", []string{"profile_providers", "profile_providers_unavailable"}},
	// General settings preserve omitted voice and browser blocks.
	{"#/paths/~1api~1settings~1general", []string{"voice", "browser"}},
	{"#/components/schemas/SettingsGeneralConfigPayload", []string{"voice", "browser"}},
	// Session catalog stream notifications carry the permission request they announce.
	{"#/paths/~1api~1sessions~1catalog-stream", []string{"action", "kind", "resource"}},
	// #2141: the attention bell can carry the repair target of an ended MCP OAuth grant.
	{"#/components/schemas/AttentionNotificationPayload", []string{
		"detail_source", "retired_hook_count", "floating_to_tabs", "minimized_to_tabs", "pins_dropped",
	}},
	{"#/components/schemas/AttentionNotificationPayload", []string{"mcp_auth"}},
	// The attention bell can name and open the subject of a notice that has no session.
	{"#/components/schemas/AttentionNotificationPayload", []string{"action", "resource"}},
	// The failure limit of a scheduled job, and the run and the bell item that report it.
	{"#/components/schemas/CreateJobRequest", []string{"failure_limit"}},
	{"#/components/schemas/UpdateJobRequest", []string{"failure_limit"}},
	{"#/components/schemas/JobPayload", []string{"failure_limit"}},
	{"#/components/schemas/AutomationLastRunPayload", []string{"failure_streak", "paused_job"}},
	{"#/components/schemas/AttentionNotificationPayload", []string{"failure_streak", "paused_job"}},
}

// addAlwaysOnHardeningSchemas copies exactly the approved fields from the current document into
// the historical baseline, including their required membership, and fails on any other key.
func addAlwaysOnHardeningSchemas(t *testing.T, baseline map[string]any) {
	t.Helper()
	doc := sharedSpecDocument(t)
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var current map[string]any
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Preserve the established tool error codes and include the explicit operation outcomes.
	for _, code := range []tools.ErrorCode{
		tools.ErrorCodeAgentInstanceNotFound,
		tools.ErrorCodeAgentInstanceStarting,
		tools.ErrorCodeOperationUncertain,
		nativeapps.Unavailable, nativeapps.NotAllowed, nativeapps.Active, nativeapps.Stale,
		tools.ErrorCodeOperationProofRequired,
		tools.ErrorCodePrecheckPrivateAddress,
		tools.ErrorCodePrecheckNotApproved,
	} {
		if addToolErrorCode(baseline, string(code)) == 0 {
			t.Fatal("approved agent instance tool errors: no historical tool error enums found")
		}
	}
	relaxAutomationCreatePrompt(t, baseline, "/api/automation/triggers")
	relaxAutomationCreatePrompt(t, baseline, "/api/automation/jobs")
	addAutomationAgentNameFilter(t, baseline, "/api/automation/jobs")
	addAutomationAgentNameFilter(t, baseline, "/api/automation/triggers")
	removeWorkspaceProfileSelection(t, baseline)
	addHeldApprovalDenial(t, baseline)
	components := current["components"].(map[string]any)["schemas"].(map[string]any)
	walker := approvedAdditionWalker{
		oldComponents: baseline["components"].(map[string]any)["schemas"].(map[string]any),
		components:    components,
		seen:          map[string]bool{},
	}
	// Align both session streams and the catalog before pairing alternatives by index.
	addSubagentRemovedStreamEvent(t, baseline, current)
	addCatalogStreamSchema(t, baseline, walker, "MCPAuthGrantRejectedEventPayload")
	addCatalogStreamSchema(t, baseline, walker, "SessionMessagePayload")
	walker.copy(baseline["paths"], current["paths"], "#/paths")
	walker.copy(baseline["components"].(map[string]any)["schemas"], components, "#/components/schemas")
}

func addCatalogStreamSchema(t *testing.T, baseline map[string]any, walker approvedAdditionWalker, name string) {
	t.Helper()
	if walker.components[name] == nil {
		t.Fatalf("approved catalog event: missing component %s", name)
	}
	ref := map[string]any{"$ref": "#/components/schemas/" + name}
	walker.carryComponents(ref)
	schema := baseline
	for _, key := range []string{
		"paths", "/api/sessions/catalog-stream", "get", "responses", "200", "content", specContentTypeEventStream, "schema",
	} {
		schema = schema[key].(map[string]any)
	}
	schema["oneOf"] = append(schema["oneOf"].([]any), ref)
}

func approvedAdditionKeys(pointer string) map[string]bool {
	keys := map[string]bool{}
	for _, addition := range alwaysOnHardeningAdditions {
		if strings.HasPrefix(pointer, addition.pathPrefix) {
			for _, key := range addition.keys {
				keys[key] = true
			}
		}
	}
	return keys
}

// approvedAdditionWalker walks the inlined baseline beside the current document, resolving the
// current side's component references so both sides compare the same schema.
type approvedAdditionWalker struct {
	oldComponents map[string]any
	components    map[string]any
	seen          map[string]bool
}

// alwaysOnHardeningEnumValues are the enum members the spec adds; no existing member is removed.
var alwaysOnHardeningEnumValues = map[string][]string{
	"#/components/schemas/ToolCallEventPayload/properties/kind":           {"tool_call.held"},
	"#/components/schemas/WorkSignal/properties/kind":                     {"held_input", "provider_quota"},
	"#/components/schemas/SignalSourceState/properties/kind":              {"held_input", "provider_quota"},
	"#/components/schemas/CreateAgentPayload/properties/permissions":      {"approve-edits", "auto"},
	"#/components/schemas/DuplicateAgentOverrides/properties/permissions": {"approve-edits", "auto"},
	"#/components/schemas/SettingsPermissionsPayload/properties/mode":     {"approve-edits", "auto"},
	"#/components/schemas/GoalCommandResult/properties/reason_code": {
		"goal_on_instance_main", "goal_request_conflict", "instance_paused", "instance_budget_exhausted",
	},
	"#/components/schemas/GoalSnapshot/properties/cause": {
		"goal_on_instance_main", "goal_request_conflict", "instance_paused", "instance_budget_exhausted",
	},
	"#/components/schemas/GoalTurn/properties/reason_code": {
		"goal_on_instance_main", "goal_request_conflict", "instance_paused", "instance_budget_exhausted",
	},
	"#/components/schemas/HeartbeatWakeDecisionPayload/properties/reason": {
		"source_poll_in_flight",
		"quiet",
		"reported",
		"cancelled", //nolint:misspell // Stored spelling.
		"digest_empty",
		"digest_unchanged",
		"policy_disabled",
		"definition_not_always_on",
		"definition_missing",
		"no_slot",
		"hook_cancelled", //nolint:misspell // Stored spelling.
		"duplicate_suppressed",
		"triage_unsupported",
		"triage_output_invalid",
		"triage_timeout",
		"triage_interrupted",
		"triage_config_unavailable",
		"triage_failed",
	},
	"#/components/schemas/HeartbeatWakeEventPayload/properties/reason": {
		"source_poll_in_flight",
		"quiet",
		"reported",
		"cancelled", //nolint:misspell // Stored spelling.
		"digest_empty",
		"digest_unchanged",
		"policy_disabled",
		"definition_not_always_on",
		"definition_missing",
		"no_slot",
		"hook_cancelled", //nolint:misspell // Stored spelling.
		"duplicate_suppressed",
		"triage_unsupported",
		"triage_output_invalid",
		"triage_timeout",
		"triage_interrupted",
		"triage_config_unavailable",
		"triage_failed",
	},
	"#/components/schemas/HeartbeatWakeStatePayload/properties/last_reason": {
		"source_poll_in_flight",
		"quiet",
		"reported",
		"cancelled", //nolint:misspell // Stored spelling.
		"digest_empty",
		"digest_unchanged",
		"policy_disabled",
		"definition_not_always_on",
		"definition_missing",
		"no_slot",
		"hook_cancelled", //nolint:misspell // Stored spelling.
		"duplicate_suppressed",
		"triage_unsupported",
		"triage_output_invalid",
		"triage_timeout",
		"triage_interrupted",
		"triage_config_unavailable",
		"triage_failed",
	},
	"#/paths/~1api~1automation~1jobs/get/parameters/schema":               {"agent_instance"},
	"#/paths/~1api~1automation~1triggers/get/parameters/schema":           {"agent_instance"},
	"#/components/schemas/HeartbeatWakeDecisionPayload/properties/source": {"timer", "instance_check"},
	"#/components/schemas/HeartbeatWakeByPathRequest/properties/source":   {"timer", "instance_check"},
	"#/components/schemas/HeartbeatWakeEventPayload/properties/source":    {"timer", "instance_check"},
	"#/components/schemas/HeartbeatWakeDecisionPayload/properties/result": {
		"quiet",
		"cancelled", //nolint:misspell // Stored spelling.
		"reported",
	},
	"#/components/schemas/HeartbeatWakeEventPayload/properties/result": {
		"quiet",
		"cancelled", //nolint:misspell // Stored spelling.
		"reported",
	},
	"#/components/schemas/HeartbeatWakeStatePayload/properties/last_result": {
		"quiet",
		"cancelled", //nolint:misspell // Stored spelling.
		"reported",
	},
}

// copyApprovedEnum extends a baseline enum with approved members the current document added.
func copyApprovedEnum(expected, actual map[string]any, pointer, reference string) {
	if pointer == "#/components/schemas/ApproveSessionRequest/properties/decision" && expected["enum"] == nil {
		expected["enum"] = []any{"allow-once", "allow-session", "allow-always", "reject-once", "reject-always"}
		return
	}
	oldEnum, okOld := expected["enum"].([]any)
	newEnum, okNew := actual["enum"].([]any)
	if !okOld || !okNew || len(newEnum) <= len(oldEnum) {
		return
	}
	for _, value := range oldEnum {
		if !slices.Contains(newEnum, value) {
			return
		}
	}
	for _, value := range newEnum {
		text, _ := value.(string)
		if !slices.Contains(oldEnum, value) &&
			!slices.Contains(alwaysOnHardeningEnumValues[pointer], text) &&
			!slices.Contains(alwaysOnHardeningEnumValues[reference], text) {
			return // an unapproved member stays a diff the comparison reports
		}
	}
	expected["enum"] = slices.Clone(newEnum)
}

// underlyingSchema follows a component reference or a nullable oneOf to the schema object the
// comparison normalizes, returning the original map so edits persist.
func underlyingSchema(value any, components map[string]any) (any, string) {
	object, ok := value.(map[string]any)
	if !ok {
		return value, ""
	}
	reference, _ := object["$ref"].(string)
	if reference != "" {
		resolved, found := components[strings.TrimPrefix(reference, "#/components/schemas/")].(map[string]any)
		if !found {
			return nil, reference
		}
		object = resolved
	}
	if alternatives, ok := object["oneOf"].([]any); ok && len(alternatives) == 2 {
		if null, ok := alternatives[1].(map[string]any); ok && reflect.DeepEqual(null["enum"], []any{nil}) {
			target, ref := underlyingSchema(alternatives[0], components)
			if reference == "" {
				reference = ref
			}
			return target, reference
		}
	}
	return object, reference
}

// carryComponents copies the components an approved field references into the baseline, so the
// comparison can resolve them; a component the baseline already has is left unchanged.
func (w approvedAdditionWalker) carryComponents(schema any) {
	switch node := schema.(type) {
	case map[string]any:
		if ref, ok := node["$ref"].(string); ok {
			name := strings.TrimPrefix(ref, "#/components/schemas/")
			if _, exists := w.oldComponents[name]; !exists {
				w.oldComponents[name] = w.components[name]
				w.carryComponents(w.components[name])
			}
		}
		for _, child := range node {
			w.carryComponents(child)
		}
	case []any:
		for _, child := range node {
			w.carryComponents(child)
		}
	}
}

func (w approvedAdditionWalker) copy(oldValue, nextValue any, pointer string) {
	old, oldRef := underlyingSchema(oldValue, w.oldComponents)
	next, newRef := underlyingSchema(nextValue, w.components)
	if old == nil || next == nil {
		return
	}
	if oldRef != "" || newRef != "" {
		// Inlined baselines repeat a schema per path, so dedupe by object identity, not by name.
		key := fmt.Sprintf("%p|%p", old, next)
		if w.seen[key] {
			return
		}
		w.seen[key] = true
	}
	switch expected := old.(type) {
	case map[string]any:
		actual, ok := next.(map[string]any)
		if !ok {
			return
		}
		copyApprovedEnum(expected, actual, pointer, newRef)
		approved := approvedAdditionKeys(pointer)
		// Inlined historical responses still use the current component's exact allowlist.
		for key := range approvedAdditionKeys(newRef) {
			approved[key] = true
		}
		childPointer := pointer
		if newRef != "" {
			childPointer = newRef
		}
		oldProperties, hasOld := expected["properties"].(map[string]any)
		newProperties, hasNew := actual["properties"].(map[string]any)
		if hasOld && hasNew {
			addApprovedSessionFields(childPointer, oldProperties)
			component := strings.TrimPrefix(childPointer, "#/components/schemas/")
			for _, field := range agentReachFields[component] {
				approved[field] = true
			}
			for _, field := range agentLookFields[component] {
				if look, ok := oldProperties[field].(map[string]any); ok && look["properties"] == nil {
					look["properties"] = agentLookProperties()
				}
			}
			added := []string{}
			for key, schema := range newProperties {
				if _, exists := oldProperties[key]; !exists && approved[key] {
					oldProperties[key] = schema
					w.carryComponents(schema)
					added = append(added, key)
				}
			}
			copyApprovedRequired(expected, actual, added)
		}
		for key, value := range expected {
			w.copy(value, actual[key], childPointer+"/"+escapePointerToken(key))
		}
	case []any:
		actual, ok := next.([]any)
		if !ok || len(actual) != len(expected) {
			return
		}
		for index := range expected {
			w.copy(expected[index], actual[index], pointer)
		}
	}
}

// Pin the types of optional session fields without changing the historical required members.
func addApprovedSessionFields(schema string, properties map[string]any) {
	switch schema {
	case "#/components/schemas/SendPromptResultPayload":
		// #2663 reports queued child messages that need operator action.
		properties["waiting_for_operator"] = map[string]any{"type": "boolean"}
		properties["stop_reason"] = map[string]any{"type": "string"}
	case "#/components/schemas/SessionDerivationPayload":
		// #1892 adds these optional fields to the session derivation response.
		for _, field := range []string{"inherited_message_count", "replay_message_count", "replay_omitted_count"} {
			properties[field] = map[string]any{"type": "integer", "nullable": true}
		}
	case "#/components/schemas/SessionDerivePreviewResponse":
		properties["native_fork_refusal_reason"] = map[string]any{"type": "string"}
	}
}

func copyApprovedRequired(expected, actual map[string]any, added []string) {
	newRequired, ok := actual["required"].([]any)
	if !ok || len(added) == 0 {
		return
	}
	oldRequired, _ := expected["required"].([]any)
	for _, key := range added {
		if slices.Contains(newRequired, any(key)) && !slices.Contains(oldRequired, any(key)) {
			oldRequired = append(oldRequired, key)
		}
	}
	slices.SortFunc(oldRequired, func(left, right any) int {
		return strings.Compare(left.(string), right.(string))
	})
	expected["required"] = oldRequired
}

func escapePointerToken(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// Both denials require error. Keep the original self-denial schema and use the
// historical palette response for held actions. The shapes can overlap.
func addHeldApprovalDenial(t *testing.T, baseline map[string]any) {
	t.Helper()
	responses := nodeAt(t, baseline, "paths", "/api/tools/approvals/{id}/resolve", "post", "responses")
	forbidden := nodeAt(t, responses, "403", "content", "application/json")
	palette := nodeAt(t, responses, "400", "content", "application/json", "schema")
	forbidden["schema"] = map[string]any{"anyOf": []any{nodeAt(t, forbidden, "schema"), palette}}
}

// The profile choice for one workspace expired in v0.5.0. Only the shared choice remains.
func removeWorkspaceProfileSelection(t *testing.T, baseline map[string]any) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	get := paths["/api/profiles/selection"].(map[string]any)["get"].(map[string]any)
	params := get["parameters"].([]any)
	if len(params) != 2 {
		t.Fatalf("historical profile selection parameters = %d, want 2", len(params))
	}
	scope := params[0].(map[string]any)
	if scope["name"] != "scope" || params[1].(map[string]any)["name"] != "workspace_id" {
		t.Fatal("missing historical profile selection parameters")
	}
	scope["schema"].(map[string]any)["enum"] = []any{"global"}
	get["parameters"] = params[:1]
}

func addAutomationAgentNameFilter(t *testing.T, baseline map[string]any, path string) {
	t.Helper()
	paths := baseline["paths"].(map[string]any)
	get := paths[path].(map[string]any)["get"].(map[string]any)
	params := get["parameters"].([]any)
	for i, param := range params {
		if param.(map[string]any)["name"] == "target" {
			get["parameters"] = slices.Insert(params, i+1, any(map[string]any{
				"name": "agent_name", "in": "query", "schema": map[string]any{"type": "string"},
			}))
			return
		}
	}
	t.Fatalf("%s has no historical target filter", path)
}

// The automation model requires a prompt for ordinary agent targets.
func relaxAutomationCreatePrompt(t *testing.T, baseline map[string]any, path string) {
	t.Helper()
	node := baseline
	for _, key := range []string{
		"paths", path, "post", "requestBody", "content", "application/json", "schema",
	} {
		next, ok := node[key].(map[string]any)
		if !ok {
			t.Fatalf("approved automation prompt relaxation: missing object %q", key)
		}
		node = next
	}
	required, ok := node["required"].([]any)
	if !ok || !slices.Contains(required, any("prompt")) {
		t.Fatal("approved automation prompt relaxation: historical create request does not require prompt")
	}
	node["required"] = slices.DeleteFunc(slices.Clone(required), func(value any) bool {
		return value == "prompt" || (path == "/api/automation/triggers" && value == "event")
	})
}

// The compatibility walker copies approved fields, including required membership.
// Check the original schema independently before that normalization.
func TestSourceReplacementSchemas(t *testing.T) {
	t.Parallel()
	schemas := sharedSpecDocument(t).Components.Schemas
	for _, field := range []struct{ schema, name, kind string }{
		{"ContinueSessionRequest", "replace_source", "boolean"},
		{"SessionDerivationPayload", "replace_source", "boolean"},
		{"SessionPayload", "replaced_by_session_id", "string"},
		{"SessionPayload", "supports_source_replacement", "boolean"},
		{"WorkspaceDetailPayload", "profile_providers", "array"},
		{"WorkspaceDetailPayload", "profile_providers_unavailable", "boolean"},
	} {
		t.Run("Should preserve optional "+field.schema+"."+field.name, func(t *testing.T) {
			t.Parallel()
			ref := schemas[field.schema]
			if ref == nil || ref.Value == nil {
				t.Fatalf("missing schema %s", field.schema)
			}
			assertNotRequired(t, ref.Value, field.name)
			property := ref.Value.Properties[field.name]
			if property == nil || property.Value == nil || !property.Value.Type.Is(field.kind) {
				t.Fatalf("%s.%s must be a %s", field.schema, field.name, field.kind)
			}
		})
	}
}

// UT-023 requires two canonical request kinds and a plain string in responses.
func TestAgentKindRequestSchemas(t *testing.T) {
	t.Parallel()

	doc := sharedSpecDocument(t)
	schemas := doc.Components.Schemas
	for _, name := range []string{"CreateAgentPayload", "DuplicateAgentRequest", "DuplicateAgentOverrides"} {
		t.Run("Should list the request kinds on "+name, func(t *testing.T) {
			t.Parallel()

			ref := schemas[name]
			if ref == nil || ref.Value == nil || ref.Value.Properties["kind"] == nil {
				t.Fatalf("%s.kind is missing", name)
			}
			kind := ref.Value.Properties["kind"].Value
			if !reflect.DeepEqual(kind.Enum, []any{"on_demand", "always_on"}) ||
				kind.Description != agentKindRequestDescription {
				t.Fatalf(
					"%s.kind = %v %q, want the two canonical kinds and identity description",
					name,
					kind.Enum,
					kind.Description,
				)
			}
		})
	}
	for _, name := range []string{"AgentPayload", "GroupedAgentCatalogItemPayload"} {
		t.Run("Should keep a plain string kind on "+name, func(t *testing.T) {
			t.Parallel()

			ref := schemas[name]
			if ref == nil || ref.Value == nil || ref.Value.Properties["kind"] == nil {
				t.Fatalf("%s.kind is missing", name)
			}
			kind := ref.Value.Properties["kind"].Value
			if len(kind.Enum) != 0 || !kind.Type.Is("string") {
				t.Fatalf("%s.kind = %v %v, want a plain string", name, kind.Type, kind.Enum)
			}
		})
	}
}

func assertAlwaysOnHardeningFields(t *testing.T, current map[string]any) {
	t.Helper()
	for _, addition := range alwaysOnHardeningAdditions {
		for _, field := range addition.keys {
			found := false
			seenRefs := map[string]bool{}
			var visit func(any, string)
			visit = func(value any, pointer string) {
				switch node := value.(type) {
				case map[string]any:
					if ref, ok := node["$ref"].(string); ok && strings.HasPrefix(pointer, addition.pathPrefix) &&
						!seenRefs[ref] {
						seenRefs[ref] = true
						components := current["components"].(map[string]any)["schemas"].(map[string]any)
						visit(components[strings.TrimPrefix(ref, "#/components/schemas/")], pointer)
					}
					if properties, ok := node["properties"].(map[string]any); ok &&
						strings.HasPrefix(pointer, addition.pathPrefix) {
						if _, exists := properties[field]; exists {
							found = true
						}
					}
					for key, child := range node {
						visit(child, pointer+"/"+escapePointerToken(key))
					}
				case []any:
					for _, child := range node {
						visit(child, pointer)
					}
				}
			}
			visit(current, "#")
			if !found {
				t.Errorf("approved field %s missing under %s", field, addition.pathPrefix)
			}
		}
	}
}
