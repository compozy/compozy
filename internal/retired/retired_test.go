package retired

import (
	"slices"
	"strings"
	"testing"
)

func TestLookup(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve retired tools and toolsets with replacements", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			surface     Surface
			name        string
			wantFound   bool
			wantReplace string
		}{
			{Tool, "compozy__task_list", true, "compozy__loop_executions"},
			{Tool, " compozy__task_run_result ", true, "compozy__loop_execution_result"},
			{Tool, "compozy__task_create", true, "compozy__session_create"},
			{Tool, "compozy__task_run_heartbeat", true, ""},
			{Tool, "compozy__session_list", false, ""},
			{Tool, "compozy__task_typo", false, ""},
			{Toolset, "compozy__tasks", true, "compozy__loops"},
			{Toolset, "compozy__autonomy", true, "compozy__loops"},
			{Toolset, "compozy__gateway", true, ""},
			{Toolset, "compozy__coordination", true, "compozy__sessions"},
			{Toolset, "compozy__loops", false, ""},
		}
		for _, tc := range cases {
			t.Run("Should classify "+string(tc.surface)+" "+strings.TrimSpace(tc.name), func(t *testing.T) {
				t.Parallel()
				gotReplace, gotFound := Lookup(tc.surface, tc.name)
				if gotFound != tc.wantFound || gotReplace != tc.wantReplace {
					t.Errorf(
						"Lookup(%q, %q) = (%q, %v), want (%q, %v)",
						tc.surface, tc.name, gotReplace, gotFound, tc.wantReplace, tc.wantFound,
					)
				}
			})
		}
	})

	t.Run("Should resolve retired hook events, watch events, and watch fields", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			surface     Surface
			name        string
			wantFound   bool
			wantReplace string
		}{
			{HookEvent, "task.run.pre_claim", true, "loop.execution.pre_claim"},
			{HookEvent, "task.run.post_claim", true, "loop.execution.claimed"},
			{HookEvent, "task.run.completed", true, "loop.execution.completed"},
			{HookEvent, "task.run.lease_expired", true, "loop.execution.lease_expired"},
			{HookEvent, "task.run.lease_recovered", true, "loop.execution.lease_recovered"},
			{HookEvent, "coordinator.spawned", true, ""},
			{HookEvent, "window_manager.stack.grouped", true, "window_manager.tab.split"},
			{HookEvent, "window_manager.stack.ungrouped", true, "window_manager.tab.unsplit"},
			{HookEvent, "window_manager.stack.activated", true, "window_manager.tab.activated"},
			{HookEvent, "window_manager.tab.split", false, ""},
			{HookEvent, "window_manager.tab.unsplit", false, ""},
			{HookEvent, "window_manager.tab.activated", false, ""},
			{HookEvent, "loop.execution.completed", false, ""},
			{WatchEvent, "task.run.failed", true, "loop.execution.failed"},
			{WatchEvent, "loop.node.terminal", false, ""},
			{WatchField, "event.task_id", true, "event.execution_id"},
			{WatchField, "event.payload.task_id", true, "event.execution_id"},
			{WatchField, "event.payload.task_run_id", true, "event.execution_id"},
			{WatchField, "event.run_id", false, ""},
		}
		for _, tc := range cases {
			gotReplace, gotFound := Lookup(tc.surface, tc.name)
			if gotFound != tc.wantFound || gotReplace != tc.wantReplace {
				t.Errorf(
					"Lookup(%q, %q) = (%q, %v), want (%q, %v)",
					tc.surface, tc.name, gotReplace, gotFound, tc.wantReplace, tc.wantFound,
				)
			}
		}
	})

	t.Run("Should resolve retired Host API methods and manifest permissions", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			surface     Surface
			name        string
			wantFound   bool
			wantReplace string
		}{
			{HostMethod, "tasks", true, "loops/executions/list"},
			{HostMethod, "tasks/get", true, "loops/executions/get"},
			{HostMethod, "tasks/runs/result", true, "loops/executions/result"},
			{HostMethod, "tasks/create", true, ""},
			{HostMethod, "loops/executions/list", false, ""},
			{Permission, "task.read", true, ""},
			{Permission, "task.write", true, ""},
			{Permission, "tasks/get", true, "loops/executions/get"},
			{Permission, "tasks/runs/cancel", true, ""},
			{Permission, "loop.read", false, ""},
		}
		for _, tc := range cases {
			gotReplace, gotFound := Lookup(tc.surface, tc.name)
			if gotFound != tc.wantFound || gotReplace != tc.wantReplace {
				t.Errorf(
					"Lookup(%q, %q) = (%q, %v), want (%q, %v)",
					tc.surface, tc.name, gotReplace, gotFound, tc.wantReplace, tc.wantFound,
				)
			}
		}
	})

	t.Run("Should resolve retired config keys, apps, hook matchers, and automation targets", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			surface     Surface
			name        string
			wantFound   bool
			wantReplace string
		}{
			{ConfigKey, LegacyMaxActiveRunsConfigPath, true, LoopsMaxActiveExecutionsConfigPath},
			{ConfigKey, "task", true, ""},
			{ConfigKey, "task.orchestration.summary_max_bytes", true, ""},
			{ConfigKey, "autonomy.scheduler.min_queued_age", true, ""},
			{ConfigKey, "roles.coordinator", true, ""},
			{ConfigKey, "roles.coordinator.model", true, ""},
			{ConfigKey, "roles.auto_title.model", false, ""},
			{ConfigKey, "tasks.something", false, ""},
			{App, "tasks", true, "session"},
			{App, "scheduler", true, "session"},
			{App, "sessions", false, ""},
			{HookMatcher, "task_id", true, ""},
			{HookMatcher, "run_id", true, ""},
			{HookMatcher, "workflow_id", true, ""},
			{HookMatcher, "coordinator_session_id", true, ""},
			{HookMatcher, "autonomy", true, ""},
			{HookMatcher, "loop_run_id", false, ""},
			{AutomationTarget, "task", true, "loop"},
			{AutomationTarget, "loop", false, ""},
			{ConfigKey, "", false, ""},
		}
		for _, tc := range cases {
			gotReplace, gotFound := Lookup(tc.surface, tc.name)
			if gotFound != tc.wantFound || gotReplace != tc.wantReplace {
				t.Errorf(
					"Lookup(%q, %q) = (%q, %v), want (%q, %v)",
					tc.surface, tc.name, gotReplace, gotFound, tc.wantReplace, tc.wantFound,
				)
			}
		}
	})

	t.Run("Should lookup segmented config paths and expose sorted catalog names", func(t *testing.T) {
		t.Parallel()

		replacement, found := LookupConfigPath([]string{"task", "orchestration", "max_active_runs_per_workspace"})
		if !found || replacement != LoopsMaxActiveExecutionsConfigPath {
			t.Fatalf(
				"LookupConfigPath(cap) = (%q, %v), want (%q, true)",
				replacement, found, LoopsMaxActiveExecutionsConfigPath,
			)
		}
		if _, found := LookupConfigPath([]string{"roles", "auto_title"}); found {
			t.Fatal("LookupConfigPath(roles.auto_title) = true, want false")
		}
		if _, found := LookupConfigPath(nil); found {
			t.Fatal("LookupConfigPath(nil) = true, want false")
		}
		if _, found := LookupConfigPath([]string{"task", ""}); found {
			t.Fatal("LookupConfigPath(empty segment) = true, want false")
		}
		if RemovalVersion != "v0.8.5" {
			t.Fatalf("RemovalVersion = %q, want %q", RemovalVersion, "v0.8.5")
		}
		if len(Names(Tool)) != 26 {
			t.Fatalf("len(Names(Tool)) = %d, want 26", len(Names(Tool)))
		}
		if len(Names(HookEvent)) != 22 {
			t.Fatalf("len(Names(HookEvent)) = %d, want 22", len(Names(HookEvent)))
		}
		if len(Names(HostMethod)) != 18 {
			t.Fatalf("len(Names(HostMethod)) = %d, want 18", len(Names(HostMethod)))
		}
		if !slices.IsSorted(Names(Permission)) || len(Names(Permission)) != 20 {
			t.Fatalf("Names(Permission) = %v, want 20 sorted entries", Names(Permission))
		}
		if !IsRetired(WatchEvent, "task.run.completed") {
			t.Fatal("IsRetired(WatchEvent, task.run.completed) = false, want true")
		}
	})
}
