package toolmeta_test

import (
	"testing"

	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools/builtin"
)

func TestNativeEntryMatchesBuiltinDescriptorInventory(t *testing.T) {
	t.Parallel()

	wantEntries := expectedNativeEntries()
	registeredEntries := toolmeta.NativeEntriesForTest()
	descriptorIDs := make(map[string]struct{}, len(wantEntries))
	for _, descriptor := range builtin.NativeDescriptors() {
		toolID := descriptor.ID.String()
		if _, duplicate := descriptorIDs[toolID]; duplicate {
			t.Fatalf("builtin descriptor inventory contains duplicate %q", toolID)
		}
		descriptorIDs[toolID] = struct{}{}
	}

	if len(descriptorIDs) != len(wantEntries) || len(registeredEntries) != len(wantEntries) {
		t.Fatalf(
			"native inventory sizes: builtin=%d registry=%d expectations=%d",
			len(descriptorIDs),
			len(registeredEntries),
			len(wantEntries),
		)
	}

	for toolID, wantEntry := range wantEntries {
		t.Run("Should expose exact metadata for "+toolID, func(t *testing.T) {
			t.Parallel()

			if _, exists := descriptorIDs[toolID]; !exists {
				t.Fatalf("builtin descriptor inventory is missing %q", toolID)
			}
			registeredEntry, exists := registeredEntries[toolID]
			if !exists {
				t.Fatalf("presentation registry is missing %q", toolID)
			}
			if registeredEntry != wantEntry {
				t.Fatalf("registered metadata for %q = %#v, want %#v", toolID, registeredEntry, wantEntry)
			}
			gotEntry, ok := toolmeta.NativeEntry(toolID)
			if !ok {
				t.Fatalf("NativeEntry(%q) ok = false", toolID)
			}
			if gotEntry != wantEntry {
				t.Fatalf("NativeEntry(%q) = %#v, want %#v", toolID, gotEntry, wantEntry)
			}
		})
	}

	for toolID := range descriptorIDs {
		if _, exists := wantEntries[toolID]; !exists {
			t.Fatalf("builtin descriptor %q has no exact metadata expectation", toolID)
		}
	}
	for toolID := range registeredEntries {
		if _, exists := descriptorIDs[toolID]; !exists {
			t.Fatalf("presentation registry contains stale native ID %q", toolID)
		}
	}

	t.Run("Should reject IDs outside the exact native inventory", func(t *testing.T) {
		t.Parallel()

		for _, toolID := range []string{"custom__task_create", "compozy__task_future", "compozy__"} {
			if _, ok := toolmeta.NativeEntry(toolID); ok {
				t.Fatalf("NativeEntry(%q) ok = true, want external fallback", toolID)
			}
		}
	})
}

func expectedNativeEntries() map[string]toolmeta.Entry {
	return map[string]toolmeta.Entry{
		"compozy__account_device_list":               expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__account_device_rename":             expectedNativeEntry("Renaming", " ", false, "🖥️", "auto"),
		"compozy__account_status":                    expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__agent_activity":                    expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_deliveries":                  expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_draft_instructions":          expectedNativeEntry("Drafting", " ", false, "🤖", "auto"),
		"compozy__agent_instance_archive":            expectedNativeEntry("Archiving", " ", false, "🤖", "auto"),
		"compozy__agent_instance_unarchive":          expectedNativeEntry("Restoring", " ", false, "🤖", "auto"),
		"compozy__agent_instance_away":               expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_check":              expectedNativeEntry("Checking", " ", false, "🤖", "auto"),
		"compozy__agent_instance_check_ins":          expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_quiet_check_ins":    expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__credential_list":                   expectedNativeEntry("Reading", " ", false, "🔑", "auto"),
		"compozy__credential_request":                expectedNativeEntry("Requesting", " ", false, "🔑", "auto"),
		"compozy__credential_status":                 expectedNativeEntry("Reading", " ", false, "🔑", "auto"),
		"compozy__credential_cancel":                 expectedNativeEntry("Canceling", " ", false, "🔑", "auto"),
		"compozy__case_list":                         expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__case_get":                          expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__case_events":                       expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_skill_auto_approve": expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__agent_instance_checks":             expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__agent_instance_clear_main":         expectedNativeEntry("Clearing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_create":             expectedNativeEntry("Creating", " ", false, "🤖", "auto"),
		"compozy__agent_instance_ensure_main":        expectedNativeEntry("Starting", " ", false, "🤖", "auto"),
		"compozy__agent_instance_get":                expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_list":               expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_mark_seen":          expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__agent_instance_occurrence":         expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_proposal_dismiss":   expectedNativeEntry("Dismissing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_decisions":          expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_always_ask":         expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_proposal_kinds":     expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__operation_list":                    expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__operation_resolve":                 expectedNativeEntry("Resolving", " ", false, "🤖", "auto"),
		"compozy__follow_up_list":                    expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__follow_up_add":                     expectedNativeEntry("Saving", " ", false, "🤖", "auto"),
		"compozy__follow_up_update":                  expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__agent_instance_proposal_pick":      expectedNativeEntry("Picking", " ", false, "🤖", "auto"),
		"compozy__agent_instance_proposal_snooze":    expectedNativeEntry("Snoozing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_proposal_unsnooze":  expectedNativeEntry("Unsnoozing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_pause":              expectedNativeEntry("Pausing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_day_cards":          expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_goals":              expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_move_propose":       expectedNativeEntry("Proposing", " ", false, "🤖", "auto"),
		"compozy__agent_instance_move_status":        expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_reports":            expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_instance_resume":             expectedNativeEntry("Resuming", " ", false, "🤖", "auto"),
		"compozy__case_conclude":                     expectedNativeEntry("Concluding", " ", false, "🤖", "auto"),
		"compozy__agent_memory_add":                  expectedNativeEntry("Saving", " ", false, "🤖", "auto"),
		"compozy__agent_memory_remove":               expectedNativeEntry("Removing", " ", false, "🤖", "auto"),
		"compozy__agent_memory_replace":              expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__agent_memory_changes":              expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_memory_search":               expectedNativeEntry("Searching", " ", false, "🤖", "auto"),
		"compozy__agent_skill_propose":               expectedNativeEntry("Proposing", " ", false, "🧰", "auto"),
		"compozy__agent_skill_reviews":               expectedNativeEntry("Reading", " ", false, "🧰", "auto"),
		"compozy__session_pending_interactions":      expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__subagent_capabilities":             expectedNativeEntry("Checking", " ", false, "🤖", "auto"),
		"compozy__subagent_delegate":                 expectedNativeEntry("Delegating", " ", false, "🤖", "auto"),
		"compozy__subagent_status":                   expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__subagent_cancel":                   expectedNativeEntry("Canceling", " ", false, "🤖", "auto"),
		"compozy__subagent_delete":                   expectedNativeEntry("Deleting", " ", false, "🤖", "auto"),
		"compozy__subagent_archive":                  expectedNativeEntry("Archiving", " ", false, "🤖", "auto"),
		"compozy__subagent_unarchive":                expectedNativeEntry("Unarchiving", " ", false, "🤖", "auto"),
		"compozy__subagent_rename":                   expectedNativeEntry("Renaming", " ", false, "🤖", "auto"),
		"compozy__agent_create":                      expectedNativeEntry("Creating", " ", false, "🤖", "auto"),
		"compozy__agent_heartbeat_sources":           expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_heartbeat_status":            expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__agent_heartbeat_wake":              expectedNativeEntry("Running", " ", false, "🤖", "auto"),
		"compozy__agent_list":                        expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__automation_discarded_events":       expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_precheck_test":          expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_trigger_templates":      expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_create":            expectedNativeEntry("Creating", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_delete":            expectedNativeEntry("Deleting", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_disable":           expectedNativeEntry("Disabling", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_enable":            expectedNativeEntry("Enabling", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_get":               expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_history":           expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_list":              expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_trigger":           expectedNativeEntry("Running", " ", false, "⏱️", "auto"),
		"compozy__automation_jobs_update":            expectedNativeEntry("Updating", " ", false, "⏱️", "auto"),
		"compozy__automation_runs_cancel":            expectedNativeEntry("Canceling", " ", false, "⏱️", "auto"),
		"compozy__automation_runs_get":               expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_runs_list":              expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_suggestions_accept":     expectedNativeEntry("Creating", " ", false, "⏱️", "auto"),
		"compozy__automation_suggestions_dismiss":    expectedNativeEntry("Dismissing", " ", false, "⏱️", "auto"),
		"compozy__automation_suggestions_list":       expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_create":        expectedNativeEntry("Creating", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_delete":        expectedNativeEntry("Deleting", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_disable":       expectedNativeEntry("Disabling", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_enable":        expectedNativeEntry("Enabling", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_get":           expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_history":       expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_list":          expectedNativeEntry("Reading", " ", false, "⏱️", "auto"),
		"compozy__automation_triggers_update":        expectedNativeEntry("Updating", " ", false, "⏱️", "auto"),

		"compozy__native_app_act":          expectedNativeEntry("Interacting", " ", true, "🖥️", "auto"),
		"compozy__native_app_list":         expectedNativeEntry("Listing", " ", true, "🖥️", "auto"),
		"compozy__native_app_open":         expectedNativeEntry("Opening", " ", true, "🖥️", "auto"),
		"compozy__native_app_snapshot":     expectedNativeEntry("Inspecting", " ", true, "🖥️", "auto"),
		"compozy__native_app_status":       expectedNativeEntry("Reading", " ", true, "🖥️", "auto"),
		"compozy__native_app_windows":      expectedNativeEntry("Listing", " ", true, "🖥️", "auto"),
		"compozy__browser_act":             expectedNativeEntry("Interacting", " ", false, "🌐", "auto"),
		"compozy__browser_close":           expectedNativeEntry("Closing", " ", false, "🌐", "auto"),
		"compozy__browser_reopen":          expectedNativeEntry("Reopening", " ", false, "🌐", "auto"),
		"compozy__browser_control":         expectedNativeEntry("Controlling", " ", false, "🌐", "auto"),
		"compozy__browser_evaluate":        expectedNativeEntry("Evaluating", " ", false, "🌐", "auto"),
		"compozy__browser_get":             expectedNativeEntry("Reading", " ", false, "🌐", "auto"),
		"compozy__browser_journal":         expectedNativeEntry("Reading", " ", false, "🌐", "auto"),
		"compozy__browser_list":            expectedNativeEntry("Listing", " ", false, "🌐", "auto"),
		"compozy__browser_logs":            expectedNativeEntry("Reading", " ", false, "🌐", "auto"),
		"compozy__browser_navigate":        expectedNativeEntry("Navigating", " ", false, "🌐", "auto"),
		"compozy__browser_open":            expectedNativeEntry("Opening", " ", false, "🌐", "auto"),
		"compozy__browser_profiles":        expectedNativeEntry("Listing browser profiles", " ", true, "🌐", "auto"),
		"compozy__browser_request_login":   expectedNativeEntry("Requesting", " ", false, "🌐", "auto"),
		"compozy__browser_save_screenshot": expectedNativeEntry("Saving", " ", false, "🌐", "auto"),
		"compozy__browser_snapshot":        expectedNativeEntry("Inspecting", " ", false, "🌐", "auto"),
		"compozy__browser_status":          expectedNativeEntry("Reading", " ", false, "🌐", "auto"),
		"compozy__browser_wait":            expectedNativeEntry("Waiting", " ", false, "🌐", "auto"),

		"compozy__clarify":               expectedNativeEntry("Asking", " ", false, "💬", "auto"),
		"compozy__cmd_palette_invoke":    expectedNativeEntry("Running", " ", false, "💬", "auto"),
		"compozy__cmd_palette_list":      expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__command_list":          expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__computer_add":          expectedNativeEntry("Adding", " ", false, "🖥️", "auto"),
		"compozy__computer_list":         expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__computer_remove":       expectedNativeEntry("Removing", " ", false, "🖥️", "auto"),
		"compozy__computer_rename":       expectedNativeEntry("Renaming", " ", false, "🖥️", "auto"),
		"compozy__computer_setup_answer": expectedNativeEntry("Answering", " ", false, "🖥️", "auto"),
		"compozy__computer_setup_cancel": expectedNativeEntry("Canceling", " ", false, "🖥️", "auto"),
		"compozy__computer_setup_status": expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__computer_status":       expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__config_diff":           expectedNativeEntry("Reading", " ", false, "⚙️", "auto"),
		"compozy__config_get":            expectedNativeEntry("Reading", " ", false, "⚙️", "auto"),
		"compozy__config_list":           expectedNativeEntry("Reading", " ", false, "⚙️", "auto"),
		"compozy__config_path":           expectedNativeEntry("Reading", " ", false, "⚙️", "auto"),
		"compozy__config_set":            expectedNativeEntry("Updating", " ", false, "⚙️", "auto"),
		"compozy__config_show":           expectedNativeEntry("Reading", " ", true, "⚙️", "none"),
		"compozy__config_unset":          expectedNativeEntry("Removing", " ", false, "⚙️", "auto"),
		"compozy__desktop_clients":       expectedNativeEntry("Reading", " ", false, "🪟", "auto"),
		"compozy__desktop_create":        expectedNativeEntry("Creating", " ", false, "🪟", "auto"),
		"compozy__desktop_delete":        expectedNativeEntry("Deleting", " ", false, "🪟", "auto"),
		"compozy__desktop_list":          expectedNativeEntry("Reading", " ", false, "🪟", "auto"),
		"compozy__desktop_reorder":       expectedNativeEntry("Reordering", " ", false, "🪟", "auto"),
		"compozy__desktop_switch":        expectedNativeEntry("Switching", " ", false, "🪟", "auto"),
		"compozy__desktop_update":        expectedNativeEntry("Updating", " ", false, "🪟", "auto"),
		"compozy__extensions_build":      expectedNativeEntry("Building", " ", false, "🧩", "auto"),
		"compozy__extensions_dev":        expectedNativeEntry("Linking", " ", false, "🧩", "auto"),
		"compozy__extensions_disable":    expectedNativeEntry("Disabling", " ", false, "🧩", "auto"),
		"compozy__extensions_enable":     expectedNativeEntry("Enabling", " ", false, "🧩", "auto"),
		"compozy__extensions_info":       expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_init":       expectedNativeEntry("Creating", " ", false, "🧩", "auto"),
		"compozy__extensions_install":    expectedNativeEntry("Installing", " ", false, "🧩", "auto"),
		"compozy__extensions_inventory":  expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_list":       expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_logs":       expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_provenance": expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_publish":    expectedNativeEntry("Publishing", " ", false, "🧩", "auto"),
		"compozy__extensions_reload":     expectedNativeEntry("Reloading", " ", false, "🧩", "auto"),
		"compozy__extensions_remove":     expectedNativeEntry("Removing", " ", false, "🧩", "auto"),

		"compozy__extensions_restore":      expectedNativeEntry("Restoring", " ", false, "🧩", "auto"),
		"compozy__extensions_removed_list": expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__extensions_search":       expectedNativeEntry("Searching", " for ", false, "🧩", "query"),
		"compozy__extensions_setup":        expectedNativeEntry("Configuring", " ", false, "🧩", "auto"),
		"compozy__extensions_update":       expectedNativeEntry("Updating", " ", false, "🧩", "auto"),
		"compozy__extensions_validate":     expectedNativeEntry("Validating", " ", false, "🧩", "auto"),
		"compozy__goal_control":            expectedNativeEntry("Updating", " ", false, "🎯", "auto"),
		"compozy__goal_get":                expectedNativeEntry("Reading", " ", false, "🎯", "auto"),
		"compozy__goal_report":             expectedNativeEntry("Reporting", " ", false, "🎯", "auto"),
		"compozy__hooks_create":            expectedNativeEntry("Creating", " ", false, "🪝", "auto"),
		"compozy__hooks_delete":            expectedNativeEntry("Deleting", " ", false, "🪝", "auto"),
		"compozy__hooks_disable":           expectedNativeEntry("Disabling", " ", false, "🪝", "auto"),
		"compozy__hooks_enable":            expectedNativeEntry("Enabling", " ", false, "🪝", "auto"),
		"compozy__hooks_events":            expectedNativeEntry("Reading", " ", false, "🪝", "auto"),
		"compozy__hooks_info":              expectedNativeEntry("Reading", " ", false, "🪝", "auto"),
		"compozy__hooks_list":              expectedNativeEntry("Reading", " ", false, "🪝", "auto"),
		"compozy__hooks_runs":              expectedNativeEntry("Reading", " ", false, "🪝", "auto"),
		"compozy__hooks_update":            expectedNativeEntry("Updating", " ", false, "🪝", "auto"),
		"compozy__layout_apply":            expectedNativeEntry("Applying", " ", false, "🪟", "auto"),
		"compozy__layout_arrange":          expectedNativeEntry("Arranging", " ", false, "🪟", "auto"),
		"compozy__layout_balance":          expectedNativeEntry("Balancing", " ", false, "🪟", "auto"),
		"compozy__layout_export":           expectedNativeEntry("Exporting", " ", false, "🪟", "auto"),
		"compozy__layout_get":              expectedNativeEntry("Reading", " ", false, "🪟", "auto"),
		"compozy__layout_preview":          expectedNativeEntry("Previewing", " ", false, "🪟", "auto"),
		"compozy__layout_redo":             expectedNativeEntry("Redoing", " ", false, "🪟", "auto"),
		"compozy__layout_resize":           expectedNativeEntry("Resizing", " ", false, "🪟", "auto"),
		"compozy__layout_undo":             expectedNativeEntry("Undoing", " ", false, "🪟", "auto"),
		"compozy__layout_validate":         expectedNativeEntry("Validating", " ", false, "🪟", "auto"),
		"compozy__logs":                    expectedNativeEntry("Reading", " ", false, "📜", "query"),
		"compozy__marketplace_categories":  expectedNativeEntry("Listing", " categories for ", false, "🧩", "query"),
		"compozy__marketplace_search":      expectedNativeEntry("Searching", " for ", false, "🧩", "query"),
		"compozy__marketplace_sources":     expectedNativeEntry("Reading", " ", false, "🧩", "auto"),
		"compozy__loop_approve":            expectedNativeEntry("Approving", " ", false, "🔁", "auto"),
		"compozy__loop_cancel":             expectedNativeEntry("Canceling", " ", false, "🔁", "auto"),
		"compozy__loop_configure":          expectedNativeEntry("Updating", " ", false, "🔁", "auto"),
		"compozy__loop_create":             expectedNativeEntry("Creating", " ", false, "🔁", "auto"),
		"compozy__loop_delete":             expectedNativeEntry("Deleting", " ", false, "🔁", "auto"),
		"compozy__loop_diff":               expectedNativeEntry("Comparing", " ", false, "🔁", "auto"),
		"compozy__loop_execution_result":   expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_executions":         expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_fork":               expectedNativeEntry("Forking", " ", false, "🔁", "auto"),
		"compozy__loop_inspect":            expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_list":               expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_node_amend":         expectedNativeEntry("Amending", " ", false, "🔁", "auto"),
		"compozy__loop_node_cancel":        expectedNativeEntry("Canceling", " ", false, "🔁", "auto"),
		"compozy__loop_node_pause":         expectedNativeEntry("Pausing", " ", false, "🔁", "auto"),
		"compozy__loop_node_requeue":       expectedNativeEntry("Requeuing", " ", false, "🔁", "auto"),
		"compozy__loop_node_resume":        expectedNativeEntry("Resuming", " ", false, "🔁", "auto"),
		"compozy__loop_nodes":              expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_nodes_amend":        expectedNativeEntry("Amending", " ", false, "🔁", "auto"),
		"compozy__loop_nodes_cancel":       expectedNativeEntry("Canceling", " ", false, "🔁", "auto"),
		"compozy__loop_nodes_requeue":      expectedNativeEntry("Requeuing", " ", false, "🔁", "auto"),
		"compozy__loop_pause":              expectedNativeEntry("Pausing", " ", false, "🔁", "auto"),
		"compozy__loop_request":            expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_requests":           expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_respond":            expectedNativeEntry("Responding", " ", false, "🔁", "auto"),
		"compozy__loop_resume":             expectedNativeEntry("Resuming", " ", false, "🔁", "auto"),
		"compozy__loop_rerun":              expectedNativeEntry("Rerunning", " ", false, "🔁", "auto"),
		"compozy__loop_run":                expectedNativeEntry("Running", " ", false, "🔁", "auto"),
		"compozy__loop_runs":               expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_status":             expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_turns":              expectedNativeEntry("Reading", " ", false, "🔁", "auto"),
		"compozy__loop_validate":           expectedNativeEntry("Validating", " ", false, "🔁", "auto"),
		"compozy__mcp_list":                expectedNativeEntry("Reading", " ", true, "🔌", "none"),
		"compozy__mcp_allow":               expectedNativeEntry("Updating", " ", false, "🔌", "auto"),
		"compozy__mcp_import":              expectedNativeEntry("Copying", " ", false, "🔌", "auto"),
		"compozy__session_mcp_list":        expectedNativeEntry("Reading", " ", true, "🔌", "none"),
		"compozy__mcp_auth_status":         expectedNativeEntry("Reading", " ", true, "🔌", "none"),
		"compozy__mcp_status":              expectedNativeEntry("Reading", " ", false, "🔌", "auto"),

		"compozy__monitor_cancel":                expectedNativeEntry("Canceling", " ", false, "⏰", "auto"),
		"compozy__monitor_create":                expectedNativeEntry("Monitoring", " ", false, "⏰", "auto"),
		"compozy__monitor_list":                  expectedNativeEntry("Reading", " ", false, "⏰", "auto"),
		"compozy__notify":                        expectedNativeEntry("Notifying", " ", false, "🔔", "auto"),
		"compozy__observe_metrics":               expectedNativeEntry("Reading", " ", false, "🔭", "auto"),
		"compozy__observe_search":                expectedNativeEntry("Searching", " for ", false, "🔭", "query"),
		"compozy__profile_current":               expectedNativeEntry("Reading", " ", false, "👤", "auto"),
		"compozy__profile_list":                  expectedNativeEntry("Reading", " ", false, "👤", "auto"),
		"compozy__provider_adapter_status":       expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__provider_adapter_manage":       expectedNativeEntry("Updating", " ", false, "🤖", "auto"),
		"compozy__provider_models_curate":        expectedNativeEntry("Curating", " ", false, "🤖", "auto"),
		"compozy__provider_proxy_status":         expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__provider_usage_list":           expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__provider_usage_refresh":        expectedNativeEntry("Refreshing", " ", false, "🤖", "auto"),
		"compozy__provider_models_list":          expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__provider_models_refresh":       expectedNativeEntry("Refreshing", " ", false, "🤖", "auto"),
		"compozy__provider_models_status":        expectedNativeEntry("Reading", " ", false, "🤖", "auto"),
		"compozy__remote_push_test":              expectedNativeEntry("Sending", " ", false, "🖥️", "auto"),
		"compozy__remote_status":                 expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__resources_info":                expectedNativeEntry("Reading", " ", false, "📚", "auto"),
		"compozy__resources_list":                expectedNativeEntry("Reading", " ", false, "📚", "auto"),
		"compozy__resources_snapshot":            expectedNativeEntry("Reading", " ", false, "📚", "auto"),
		"compozy__approval_list":                 expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__approval_cancel":               expectedNativeEntry("Canceling", " ", false, "💬", "auto"),
		"compozy__session_approve":               expectedNativeEntry("Approving", " ", false, "💬", "auto"),
		"compozy__session_archive":               expectedNativeEntry("Archiving", " ", false, "💬", "auto"),
		"compozy__session_archive_stopped":       expectedNativeEntry("Archiving", " ", false, "💬", "auto"),
		"compozy__session_cleanup":               expectedNativeEntry("Cleaning up", " ", false, "💬", "auto"),
		"compozy__session_clarify_answer":        expectedNativeEntry("Answering", " ", false, "💬", "auto"),
		"compozy__session_create":                expectedNativeEntry("Creating", " ", false, "💬", "auto"),
		"compozy__session_describe":              expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_events":                expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_folder_create":         expectedNativeEntry("Creating", " ", false, "💬", "auto"),
		"compozy__session_folder_delete":         expectedNativeEntry("Deleting", " ", false, "💬", "auto"),
		"compozy__session_folder_list":           expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_folder_rename":         expectedNativeEntry("Renaming", " ", false, "💬", "auto"),
		"compozy__session_folder_reorder":        expectedNativeEntry("Reordering", " ", false, "💬", "auto"),
		"compozy__session_fork":                  expectedNativeEntry("Forking", " ", false, "💬", "auto"),
		"compozy__session_side_open":             expectedNativeEntry("Opening", " ", false, "💬", "auto"),
		"compozy__session_side_promote":          expectedNativeEntry("Promoting", " ", false, "💬", "auto"),
		"compozy__session_side_delete":           expectedNativeEntry("Deleting", " ", false, "💬", "auto"),
		"compozy__session_side_list":             expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_link":                  expectedNativeEntry("Linking", " ", false, "💬", "auto"),
		"compozy__session_unlink":                expectedNativeEntry("Unlinking", " ", false, "💬", "auto"),
		"compozy__session_worktree_bind":         expectedNativeEntry("Binding", " ", false, "💬", "auto"),
		"compozy__session_worktree_unbind":       expectedNativeEntry("Unbinding", " ", false, "💬", "auto"),
		"compozy__session_health":                expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_checkpoints":           expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_checkpoints_recover":   expectedNativeEntry("Recovering", " ", false, "💬", "auto"),
		"compozy__session_history":               expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_input_cancel":          expectedNativeEntry("Canceling", " ", false, "💬", "auto"),
		"compozy__session_input_promote":         expectedNativeEntry("Promoting", " ", false, "💬", "auto"),
		"compozy__session_input_replace":         expectedNativeEntry("Replacing", " ", false, "💬", "auto"),
		"compozy__session_inputs_clear":          expectedNativeEntry("Clearing", " ", false, "💬", "auto"),
		"compozy__session_inputs_list":           expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_label_catalog":         expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_label_manage":          expectedNativeEntry("Editing", " ", false, "💬", "auto"),
		"compozy__session_labels_get":            expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_labels_update":         expectedNativeEntry("Editing", " ", false, "💬", "auto"),
		"compozy__session_list":                  expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_messages":              expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_move":                  expectedNativeEntry("Moving", " ", false, "💬", "auto"),
		"compozy__session_outline":               expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_trace":                 expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_panel_list":            expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_panel_read":            expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_processes_list":        expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_processes_terminate":   expectedNativeEntry("Stopping", " ", false, "💬", "auto"),
		"compozy__session_prompt":                expectedNativeEntry("Sending", " ", false, "💬", "auto"),
		"compozy__session_compact":               expectedNativeEntry("Compacting", " ", false, "💬", "auto"),
		"compozy__session_prompt_cancel":         expectedNativeEntry("Canceling", " ", false, "💬", "auto"),
		"compozy__session_rename":                expectedNativeEntry("Renaming", " ", false, "💬", "auto"),
		"compozy__session_reorder":               expectedNativeEntry("Reordering", " ", false, "💬", "auto"),
		"compozy__session_reparent":              expectedNativeEntry("Reparenting", " ", false, "💬", "auto"),
		"compozy__session_move_to_profile":       expectedNativeEntry("Moving to profile", " ", false, "💬", "auto"),
		"compozy__session_rewind":                expectedNativeEntry("Rewinding", " ", false, "💬", "auto"),
		"compozy__session_rewind_preview":        expectedNativeEntry("Previewing", " ", false, "💬", "auto"),
		"compozy__session_computer_move_cancel":  expectedNativeEntry("Canceling", " ", false, "💬", "auto"),
		"compozy__session_computer_move_confirm": expectedNativeEntry("Confirming", " ", false, "💬", "auto"),
		"compozy__session_computer_move_propose": expectedNativeEntry("Proposing", " ", false, "💬", "auto"),
		"compozy__session_computer_move_release_checkout": expectedNativeEntry(
			"Removing worktree",
			" ",
			false,
			"💬",
			"auto",
		),
		"compozy__session_computer_move_start":  expectedNativeEntry("Moving", " ", false, "💬", "auto"),
		"compozy__session_computer_move_status": expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_continue":             expectedNativeEntry("Continuing", " ", false, "💬", "auto"),
		"compozy__session_runtime_clear":        expectedNativeEntry("Clearing", " ", false, "💬", "auto"),
		"compozy__session_runtime_set":          expectedNativeEntry("Selecting", " ", false, "💬", "auto"),
		"compozy__session_changes":              expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_search":               expectedNativeEntry("Searching", " for ", false, "💬", "arg:q"),
		"compozy__session_search_all":           expectedNativeEntry("Searching", " for ", false, "💬", "arg:q"),
		"compozy__session_spawn":                expectedNativeEntry("Spawning", " ", false, "💬", "auto"),
		"compozy__session_status":               expectedNativeEntry("Reading", " ", false, "💬", "auto"),
		"compozy__session_stop":                 expectedNativeEntry("Stopping", " ", false, "💬", "auto"),
		"compozy__session_tool_grant_list":      expectedNativeEntry("Reading", " ", false, "🔧", "auto"),
		"compozy__session_tool_grant_revoke":    expectedNativeEntry("Revoking", " ", false, "🔧", "auto"),
		"compozy__session_unarchive":            expectedNativeEntry("Unarchiving", " ", false, "💬", "auto"),
		"compozy__session_later":                expectedNativeEntry("Moving to Later", " ", false, "💬", "auto"),
		"compozy__session_resume_later":         expectedNativeEntry("Bringing back", " ", false, "💬", "auto"),
		"compozy__session_mark_seen":            expectedNativeEntry("Marking as seen", " ", false, "💬", "auto"),
		"compozy__session_mark_seen_batch":      expectedNativeEntry("Marking as seen", " ", false, "💬", "auto"),
		"compozy__session_unpin":                expectedNativeEntry("Unpinning", " ", false, "💬", "auto"),
		"compozy__session_pin":                  expectedNativeEntry("Pinning", " ", false, "💬", "auto"),
		"compozy__session_wait":                 expectedNativeEntry("Waiting", " ", false, "💬", "auto"),
		"compozy__skill_list":                   expectedNativeEntry("Reading", " ", false, "🧰", "auto"),
		"compozy__skill_search":                 expectedNativeEntry("Searching", " for ", false, "🧰", "query"),
		"compozy__skill_view":                   expectedNativeEntry("Reading", " ", false, "🧰", "auto"),
		"compozy__terminal_close":               expectedNativeEntry("Closing", " ", false, "🖥️", "auto"),
		"compozy__terminal_exec":                expectedNativeEntry("Running", " ", false, "🖥️", "auto"),
		"compozy__terminal_list":                expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__terminal_open":                expectedNativeEntry("Opening", " ", false, "🖥️", "auto"),
		"compozy__terminal_read":                expectedNativeEntry("Reading", " ", false, "🖥️", "auto"),
		"compozy__terminal_request_input":       expectedNativeEntry("Requesting input", " ", false, "🖥️", "auto"),
		"compozy__terminal_signal":              expectedNativeEntry("Signaling", " ", false, "🖥️", "auto"),
		"compozy__terminal_wait":                expectedNativeEntry("Waiting", " ", false, "🖥️", "auto"),
		"compozy__terminal_write":               expectedNativeEntry("Writing", " ", false, "🖥️", "auto"),
		"compozy__tool_approvals_set":           expectedNativeEntry("Setting", " ", false, "🔧", "auto"),
		"compozy__tool_approvals_list":          expectedNativeEntry("Reading", " ", false, "🔧", "auto"),
		"compozy__tool_approvals_revoke":        expectedNativeEntry("Revoking", " ", false, "🔧", "auto"),
		"compozy__tool_artifact_read":           expectedNativeEntry("Reading", " ", false, "🔧", "auto"),
		"compozy__tool_call":                    expectedNativeEntry("Calling", " ", false, "🔧", "auto"),
		"compozy__tool_info":                    expectedNativeEntry("Reading", " ", false, "🔧", "auto"),
		"compozy__tool_list":                    expectedNativeEntry("Reading", " ", false, "🔧", "auto"),
		"compozy__tool_search":                  expectedNativeEntry("Searching", " for ", false, "🔧", "query"),
		"compozy__vault_list":                   expectedNativeEntry("Reading", " ", false, "🔐", "auto"),
		"compozy__window_activate":              expectedNativeEntry("Activating", " ", false, "🪟", "auto"),
		"compozy__window_close":                 expectedNativeEntry("Closing", " ", false, "🪟", "auto"),
		"compozy__window_focus":                 expectedNativeEntry("Focusing", " ", false, "🪟", "auto"),
		"compozy__window_list":                  expectedNativeEntry("Reading", " ", false, "🪟", "auto"),
		"compozy__window_move":                  expectedNativeEntry("Moving", " ", false, "🪟", "auto"),
		"compozy__window_navigate":              expectedNativeEntry("Navigating", " ", false, "🪟", "auto"),
		"compozy__window_open":                  expectedNativeEntry("Opening", " ", false, "🪟", "auto"),
		"compozy__window_pin":                   expectedNativeEntry("Pinning", " ", false, "🪟", "auto"),
		"compozy__window_reopen":                expectedNativeEntry("Reopening", " ", false, "🪟", "auto"),
		"compozy__window_reorder":               expectedNativeEntry("Reordering", " ", false, "🪟", "auto"),
		"compozy__window_swap":                  expectedNativeEntry("Swapping", " ", false, "🪟", "auto"),
		"compozy__worktree_create":              expectedNativeEntry("Creating", " ", false, "🗂️", "auto"),
		"compozy__worktree_inspect":             expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__worktree_list":                expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__worktree_remove":              expectedNativeEntry("Removing", " ", false, "🗂️", "auto"),
		"compozy__workspace_describe":           expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__workspace_info":               expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__workspace_archive":            expectedNativeEntry("Archiving", " ", false, "🗂️", "auto"),
		"compozy__workspace_unarchive":          expectedNativeEntry("Restoring", " ", false, "🗂️", "auto"),
		"compozy__workspace_list":               expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__workspace_folder_list":        expectedNativeEntry("Reading", " ", false, "🗂️", "auto"),
		"compozy__workspace_folder_create":      expectedNativeEntry("Creating", " ", false, "🗂️", "auto"),
		"compozy__workspace_folder_rename":      expectedNativeEntry("Renaming", " ", false, "🗂️", "auto"),
		"compozy__workspace_folder_delete":      expectedNativeEntry("Deleting", " ", false, "🗂️", "auto"),
		"compozy__workspace_folder_reorder":     expectedNativeEntry("Reordering", " ", false, "🗂️", "auto"),
		"compozy__workspace_move":               expectedNativeEntry("Moving", " ", false, "🗂️", "auto"),
		"compozy__workspace_reorder":            expectedNativeEntry("Reordering", " ", false, "🗂️", "auto"),
	}
}

func expectedNativeEntry(
	verb string,
	connector string,
	dropsPreview bool,
	emoji string,
	preview string,
) toolmeta.Entry {
	return toolmeta.Entry{
		Verb:         verb,
		Connector:    connector,
		DropsPreview: dropsPreview,
		Emoji:        emoji,
		Preview:      preview,
	}
}

func TestHostedNativeToolNames(t *testing.T) {
	t.Run("Should normalize only Compozy hosted server wrappers", func(t *testing.T) {
		t.Parallel()
		for _, prefix := range []string{
			"", "mcp__compozy-hosted-tools__", "mcp.compozy-hosted-tools.", "compozy-hosted-tools.",
			"Run mcp_compozy-hosted-tools_", "mcp_compozy-hosted-tools_",
		} {
			name := prefix + "compozy__subagent_delegate"
			if got := toolmeta.NormalizeHostedToolName(name); got != "compozy__subagent_delegate" {
				t.Fatal(got)
			}
			if _, ok := toolmeta.NativeEntry(name); !ok {
				t.Fatalf("native metadata missing for %s", name)
			}
		}
		foreign := "mcp__other__compozy__subagent_delegate"
		if got := toolmeta.NormalizeHostedToolName(foreign); got != foreign {
			t.Fatal(got)
		}
	})
	t.Run("Should preserve ambiguous and foreign agy server names", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{
			"Run mcp_other_server_compozy__notify", "Run mcp_compozy-hosted-tools_extra_compozy__notify",
			"Run mcp_compozy-hosted-tools-extra_compozy__notify", "Running compozy__notify",
			"MCP Tool compozy__notify",
		} {
			if got := toolmeta.NormalizeHostedToolName(name); got != name {
				t.Fatalf("NormalizeHostedToolName(%q) = %q", name, got)
			}
		}
	})
	t.Run("Should normalize a hosted permission title suffix", func(t *testing.T) {
		t.Parallel()
		if got := toolmeta.NormalizeHostedToolName(
			"Run mcp_compozy-hosted-tools_compozy__notify?",
		); got != "compozy__notify" {
			t.Fatalf("hosted name = %q", got)
		}
	})
}
