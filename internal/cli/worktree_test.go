package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestWorktreeListCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should explicitly request removed records", func(t *testing.T) {
		t.Parallel()
		called := false
		client := withWorkspaceResolution(
			&stubClient{
				listWorktreesFn: func(_ context.Context, _ string, _ bool, includeRemoved bool) (WorktreeListRecord, error) {
					called = true
					if !includeRemoved {
						t.Fatal("include-removed flag was lost")
					}
					return WorktreeListRecord{}, nil
				},
			},
		)
		_, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree",
			"list",
			"--workspace",
			"workspace-a",
			"--include-removed",
			"-o",
			"json",
		)
		if err != nil || !called {
			t.Fatalf("called=%v error=%v", called, err)
		}
	})

	t.Run("Should preserve the HTTP worktree fields and states in JSON output", func(t *testing.T) {
		t.Parallel()

		dirty, ahead, behind := true, 2, 1
		items := []WorktreeRecord{
			{
				ID:            "wt-pending",
				ProfileName:   "default",
				WorkspaceID:   "workspace-a",
				Name:          "pending",
				Branch:        "feature/pending",
				Path:          "/repo/.compozy/worktrees/pending",
				State:         "pending",
				Origin:        "manual",
				Dirty:         nil,
				Ahead:         nil,
				Behind:        nil,
				AgentActivity: "idle",
			},
			{
				ID:            "wt-missing",
				ProfileName:   "default",
				WorkspaceID:   "workspace-a",
				Name:          "missing",
				Branch:        "feature/missing",
				Path:          "/repo/.compozy/worktrees/missing",
				State:         "missing",
				Origin:        "adopted",
				Dirty:         &dirty,
				Ahead:         &ahead,
				Behind:        &behind,
				AgentActivity: "running",
			},
			{
				ID:            "wt-failed",
				ProfileName:   "default",
				WorkspaceID:   "workspace-a",
				Name:          "failed",
				Branch:        "feature/failed",
				Path:          "/repo/.compozy/worktrees/failed",
				State:         "failed",
				Origin:        "manual",
				SetupError:    "setup failed",
				AgentActivity: "idle",
			},
		}
		client := withWorkspaceResolution(&stubClient{listWorktreesFn: func(
			_ context.Context,
			workspaceID string,
			refresh bool,
			includeRemoved bool,
		) (WorktreeListRecord, error) {
			if workspaceID != "workspace-a" || refresh || includeRemoved {
				t.Fatalf("ListWorktrees() args = %q, %t", workspaceID, refresh)
			}
			return WorktreeListRecord{Worktrees: items}, nil
		}})
		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "list", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree list error = %v", err)
		}
		var got []WorktreeRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("json.Unmarshal(worktree list) error = %v; output=%s", err, stdout)
		}
		if len(got) != len(items) {
			t.Fatalf("worktree list count = %d, want %d", len(got), len(items))
		}
		for index := range items {
			if got[index].ID != items[index].ID ||
				got[index].ProfileName != items[index].ProfileName ||
				got[index].Name != items[index].Name ||
				got[index].Branch != items[index].Branch ||
				got[index].Path != items[index].Path ||
				got[index].State != items[index].State ||
				got[index].Origin != items[index].Origin ||
				got[index].AgentActivity != items[index].AgentActivity {
				t.Fatalf("worktree[%d] = %#v, want HTTP item %#v", index, got[index], items[index])
			}
		}

		human, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "list", "--workspace", "workspace-a", "-o", "human",
		)
		if err != nil {
			t.Fatalf("worktree human list error = %v", err)
		}
		if !strings.Contains(human, "Profile") || !strings.Contains(human, "default") {
			t.Fatalf("worktree human list = %q, want profile column and value", human)
		}

		toon, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "list", "--workspace", "workspace-a", "-o", "toon",
		)
		if err != nil {
			t.Fatalf("worktree TOON list error = %v", err)
		}
		if !strings.Contains(toon, "worktrees[3]{id,profile_name") || !strings.Contains(toon, "default") {
			t.Fatalf("worktree TOON list = %q, want profile_name column and value", toon)
		}
	})

	t.Run("Should return an empty JSON array with exit zero", func(t *testing.T) {
		t.Parallel()

		client := withWorkspaceResolution(&stubClient{listWorktreesFn: func(
			context.Context,
			string,
			bool,
			bool,
		) (WorktreeListRecord, error) {
			return WorktreeListRecord{}, nil
		}})
		exitCode, stdout, stderr := executeRootCommandWithExit(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "list", "--workspace", "workspace-a", "-o", "json",
		)
		if exitCode != 0 || strings.TrimSpace(stdout) != "[]" || stderr != "" {
			t.Fatalf("empty list exit/stdout/stderr = %d/%q/%q, want 0/[]/empty", exitCode, stdout, stderr)
		}
	})

	t.Run("Should return worktree_not_found without a root fallback message", func(t *testing.T) {
		t.Parallel()

		client := withWorkspaceResolution(&stubClient{listWorktreesFn: func(
			context.Context,
			string,
			bool,
			bool,
		) (WorktreeListRecord, error) {
			return WorktreeListRecord{}, &daemonAPIError{
				statusCode: http.StatusNotFound,
				status:     "404 Not Found",
				payload: contract.ErrorPayload{
					Code: "worktree_not_found", Error: "worktree_not_found",
				},
			}
		}})
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "list", "--workspace", "workspace-a", "-o", "json",
		)
		if exitCode == 0 {
			t.Fatal("worktree_not_found exit code = 0, want non-zero")
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(worktree error) error = %v; stderr=%s", err, stderr)
		}
		if payload.Code != "worktree_not_found" || strings.Contains(stderr, "root fallback") {
			t.Fatalf("structured error = %#v; stderr=%q", payload, stderr)
		}
	})
}

func TestWorktreeRemovalRefusalOutput(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"human", "toon"} {
		t.Run("Should report kept and deleted branches in batch "+format+" output", func(t *testing.T) {
			t.Parallel()
			client := withWorkspaceResolution(&stubClient{removeWorktreesFn: func(
				_ context.Context, _ string, request contract.RemoveWorktreesRequest,
			) (contract.RemoveWorktreesResponse, error) {
				if !request.DeleteBranch || len(request.Targets) != 2 {
					t.Fatalf("request = %#v", request)
				}
				return contract.RemoveWorktreesResponse{Results: []contract.WorktreeRemovalResult{
					{Target: request.Targets[0], State: "removed", Branch: &contract.WorktreeBranchOutcomePayload{
						Name: "main", Reason: "protected",
					}},
					{Target: request.Targets[1], State: "removed", Branch: &contract.WorktreeBranchOutcomePayload{
						Name: "topic", Deleted: true,
					}},
				}}, nil
			}})
			code, stdout, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, client),
				"worktree", "remove", "one", "two", "--workspace", "workspace-a", "--delete-branch", "-o", format)
			if code != 0 || !strings.Contains(stdout, "main kept (protected)") ||
				!strings.Contains(stdout, "topic deleted") {
				t.Fatalf("branch output = %d %q %q", code, stdout, stderr)
			}
		})
	}

	for _, dryRun := range []bool{true, false} {
		t.Run("Should preserve per-target batch output with dry-run "+strconv.FormatBool(dryRun), func(t *testing.T) {
			t.Parallel()
			client := withWorkspaceResolution(
				&stubClient{
					removeWorktreesFn: func(_ context.Context, workspace string, request contract.RemoveWorktreesRequest) (contract.RemoveWorktreesResponse, error) {
						if workspace != "workspace-a" || request.DryRun != dryRun || !request.Force ||
							len(request.Targets) != 2 ||
							request.Targets[0].Ref != "one" ||
							request.Targets[1].Ref != "two" {
							t.Fatalf("request = %s %#v", workspace, request)
						}
						return contract.RemoveWorktreesResponse{
							DryRun: dryRun,
							Results: []contract.WorktreeRemovalResult{
								{Target: request.Targets[0], State: "refused", Code: "worktree_session_active"},
								{Target: request.Targets[1], State: "removed"},
							},
						}, nil
					},
				},
			)
			args := []string{
				"worktree",
				"remove",
				" one ",
				"two",
				"--workspace",
				"workspace-a",
				"--force",
				"-o",
				"json",
			}
			if dryRun {
				args = append(args, "--dry-run")
			}
			code, stdout, _ := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, client), args...)
			var response contract.RemoveWorktreesResponse
			if err := json.Unmarshal([]byte(stdout), &response); err != nil {
				t.Fatalf("decode %s: %v", stdout, err)
			}
			if len(response.Results) != 2 || response.Results[0].Code != "worktree_session_active" ||
				(code == 0) != dryRun {
				t.Fatalf("output=%s exit=%d", stdout, code)
			}
		})
	}

	t.Run("Should preserve the API refusal payload in CLI JSON", func(t *testing.T) {
		t.Parallel()

		const body = `{"code":"worktree_dirty_requires_force","error":"The worktree has uncommitted changes. Force removal discards them.","risk":{"changed_files":2,"insertions":4,"deletions":1,"unpushed_commits":3,"exists_on_remote":false,"leftover_files":0},"downgrade":false}`
		apiErr := readAPIErrorBody(http.StatusConflict, "409 Conflict", []byte(body))
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: func(
			_ context.Context,
			workspaceID, ref string,
		) (WorktreeInspectRecord, error) {
			if workspaceID != "workspace-a" || ref != "feature-a" {
				t.Fatalf("InspectWorktree() args = %q, %q", workspaceID, ref)
			}
			return WorktreeInspectRecord{Worktree: WorktreeRecord{ID: "wt-a", Name: ref}}, nil
		}, removeWorktreeFn: func(
			_ context.Context,
			workspaceID string,
			ref string,
			opts WorktreeCleanupOptions,
		) (*contract.WorktreeBranchOutcomePayload, error) {
			if workspaceID != "workspace-a" || ref != "wt-a" || opts != (WorktreeCleanupOptions{}) {
				t.Fatalf("RemoveWorktree() args = %q, %q, %#v", workspaceID, ref, opts)
			}
			return nil, apiErr
		}})
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			newWorkspaceTestDeps(t, client),
			"worktree", "remove", "feature-a", "--workspace", "workspace-a", "-o", "json",
		)
		if exitCode == 0 {
			t.Fatal("removal refusal exit code = 0, want non-zero")
		}
		if got := strings.TrimSpace(stderr); got != body {
			t.Fatalf("removal refusal = %s, want %s", got, body)
		}
	})

	t.Run("Should remove a discovered path without resolving a ref and keep its refusal", func(t *testing.T) {
		t.Parallel()

		const body = `{"code":"worktree_checkout_orphaned","error":"The checkout's Git metadata (.git) is missing; the directory is left over from an interrupted removal. Force removal deletes the leftover files and clears Git's entry.","risk":{"changed_files":0,"insertions":0,"deletions":0,"unpushed_commits":1,"exists_on_remote":false,"leftover_files":12},"downgrade":false}`
		calls := 0
		client := withWorkspaceResolution(&stubClient{removeDiscoveredFn: func(
			_ context.Context,
			workspaceID, path string,
			force bool,
		) error {
			calls++
			if workspaceID != "workspace-a" || path != "/private/tmp/detached-a" {
				t.Fatalf("RemoveDiscoveredWorktree() args = %q, %q", workspaceID, path)
			}
			if !force {
				return readAPIErrorBody(http.StatusConflict, "409 Conflict", []byte(body))
			}
			return nil
		}})
		deps := newWorkspaceTestDeps(t, client)
		exitCode, _, stderr := executeRootCommandWithExit(
			t,
			deps,
			"worktree",
			"remove",
			"--path",
			"/private/tmp/detached-a",
			"--workspace",
			"workspace-a",
			"-o",
			"json",
		)
		if exitCode == 0 || strings.TrimSpace(stderr) != body {
			t.Fatalf("unforced discovered removal = (%d, %s), want refusal %s", exitCode, stderr, body)
		}
		exitCode, stdout, stderr := executeRootCommandWithExit(
			t, deps, "worktree", "remove", "--path", "/private/tmp/detached-a", "--force",
			"--workspace", "workspace-a", "-o", "json",
		)
		var removed struct {
			Worktree WorktreeRecord `json:"worktree"`
		}
		if exitCode != 0 || json.Unmarshal([]byte(stdout), &removed) != nil ||
			removed.Worktree.Path != "/private/tmp/detached-a" || removed.Worktree.State != "removed" {
			t.Fatalf("forced discovered removal = (%d, %s, %s), want removed path", exitCode, stdout, stderr)
		}
		exitCode, _, _ = executeRootCommandWithExit(
			t, deps, "worktree", "remove", "feature-a", "--path", "/private/tmp/detached-a",
			"--workspace", "workspace-a",
		)
		if exitCode == 0 || calls != 2 {
			t.Fatalf("ref plus --path = exit %d after %d calls, want usage failure without a call", exitCode, calls)
		}
	})
}

// Invariant: every CLI mutation resolves a name once, forwards the canonical
// ID, and reports that same identity. Owning layer: worktree CLI. Canonical suite: this file.
func TestWorktreeMutationNameReferences(t *testing.T) {
	t.Parallel()

	inspect := func(t *testing.T, state string) func(context.Context, string, string) (WorktreeInspectRecord, error) {
		t.Helper()
		calls := 0
		t.Cleanup(func() {
			if calls != 1 {
				t.Errorf("InspectWorktree() calls = %d, want one", calls)
			}
		})
		return func(_ context.Context, workspaceID, ref string) (WorktreeInspectRecord, error) {
			calls++
			if workspaceID != "workspace-a" || ref != "feature-a" {
				t.Fatalf("InspectWorktree() args = %q, %q", workspaceID, ref)
			}
			return WorktreeInspectRecord{Worktree: WorktreeRecord{
				ID: "wt-a", WorkspaceID: workspaceID, Name: ref, State: state,
			}}, nil
		}
	}
	assertMutation := func(t *testing.T, stdout, action, state string) {
		t.Helper()
		var got struct {
			Action   string         `json:"action"`
			Worktree WorktreeRecord `json:"worktree"`
		}
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("decode mutation output: %v; output=%s", err, stdout)
		}
		if got.Action != action || got.Worktree.ID != "wt-a" || got.Worktree.Name != "feature-a" ||
			got.Worktree.State != state {
			t.Fatalf("mutation output = %#v, want %s wt-a feature-a %s", got, action, state)
		}
	}

	t.Run("Should resolve a name when canceling creation", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: inspect(t, "pending"), cancelWorktreeFn: func(
			_ context.Context,
			workspaceID string,
			ref string,
		) error {
			if workspaceID != "workspace-a" || ref != "wt-a" {
				t.Fatalf("CancelWorktreeCreate() args = %q, %q", workspaceID, ref)
			}
			return nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "cancel", "feature-a", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree cancel by name error = %v", err)
		}
		assertMutation(t, stdout, "canceled", "pending")
	})

	t.Run("Should resolve a name when removing a ready worktree", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: inspect(t, "ready"), removeWorktreeFn: func(
			_ context.Context,
			workspaceID, ref string,
			opts WorktreeCleanupOptions,
		) (*contract.WorktreeBranchOutcomePayload, error) {
			if workspaceID != "workspace-a" || ref != "wt-a" || opts != (WorktreeCleanupOptions{Force: true}) {
				t.Fatalf("RemoveWorktree() args = %q, %q, %#v", workspaceID, ref, opts)
			}
			return nil, nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "remove", "feature-a", "--force", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree remove by name error = %v", err)
		}
		assertMutation(t, stdout, "removed", "removed")
	})

	t.Run("Should resolve a name when dismissing a tombstone", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: inspect(t, "removed"), dismissWorktreeFn: func(
			_ context.Context,
			workspaceID string,
			ref string,
			opts WorktreeCleanupOptions,
		) (*contract.WorktreeBranchOutcomePayload, error) {
			if workspaceID != "workspace-a" || ref != "wt-a" || opts != (WorktreeCleanupOptions{}) {
				t.Fatalf("DismissWorktree() args = %q, %q, %#v", workspaceID, ref, opts)
			}
			return nil, nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "dismiss", "feature-a", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree dismiss by name error = %v", err)
		}
		assertMutation(t, stdout, "dismissed", "dismissed")
	})

	t.Run("Should forward the delete-branch opt-in and report the kept branch reason", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: inspect(t, "missing"), dismissWorktreeFn: func(
			_ context.Context,
			workspaceID string,
			ref string,
			opts WorktreeCleanupOptions,
		) (*contract.WorktreeBranchOutcomePayload, error) {
			want := WorktreeCleanupOptions{DeleteBranch: true}
			if workspaceID != "workspace-a" || ref != "wt-a" || opts != want {
				t.Fatalf("DismissWorktree() args = %q, %q, %#v", workspaceID, ref, opts)
			}
			return &contract.WorktreeBranchOutcomePayload{Name: "fix/a", Reason: "not_fully_merged"}, nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "dismiss", "feature-a", "--delete-branch", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree dismiss --delete-branch error = %v", err)
		}
		assertMutation(t, stdout, "dismissed", "dismissed")
		var got struct {
			Branch *contract.WorktreeBranchOutcomePayload `json:"branch"`
		}
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("decode branch outcome: %v", err)
		}
		if got.Branch == nil || got.Branch.Name != "fix/a" || got.Branch.Deleted ||
			got.Branch.Reason != "not_fully_merged" {
			t.Fatalf("branch outcome = %#v, want kept fix/a not_fully_merged", got.Branch)
		}
	})

	t.Run("Should report a deleted branch in human removal output", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: inspect(t, "ready"), removeWorktreeFn: func(
			_ context.Context,
			_, _ string,
			opts WorktreeCleanupOptions,
		) (*contract.WorktreeBranchOutcomePayload, error) {
			if opts != (WorktreeCleanupOptions{Force: true, DeleteBranch: true}) {
				t.Fatalf("RemoveWorktree() opts = %#v", opts)
			}
			return &contract.WorktreeBranchOutcomePayload{Name: "fix/a", Deleted: true}, nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "remove", "feature-a", "--force", "--delete-branch", "--workspace", "workspace-a",
		)
		if err != nil {
			t.Fatalf("worktree remove --delete-branch error = %v", err)
		}
		if !strings.Contains(stdout, "fix/a deleted") {
			t.Fatalf("human output = %q, want deleted branch summary", stdout)
		}
	})
}

func TestWorktreeExitCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the exit plan in JSON output", func(t *testing.T) {
		t.Parallel()
		client := withWorkspaceResolution(&stubClient{worktreeExitPlanFn: func(
			_ context.Context,
			workspaceID, ref string,
		) (WorktreeExitPlanRecord, error) {
			if workspaceID != "workspace-a" || ref != "feature-a" {
				t.Fatalf("GetWorktreeExitPlan() args = %q, %q", workspaceID, ref)
			}
			return WorktreeExitPlanRecord{
				WorktreeID: "wt-a", Primary: "commit_push", Base: "main",
				Actions: []contract.WorktreeExitActionPlan{{
					Action: "commit_push", Label: "Commit and push", Enabled: true, Publish: true,
				}},
				CommitScope: contract.WorktreeExitCommitScope{
					ChangedFiles: 2, UntrackedFiles: []string{"new.txt"}, UntrackedTotal: 1,
				},
			}, nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "exit", "feature-a", "--workspace", "workspace-a", "-o", "json",
		)
		if err != nil {
			t.Fatalf("worktree exit error = %v", err)
		}
		var got WorktreeExitPlanRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("decode exit output: %v; output=%s", err, stdout)
		}
		if got.WorktreeID != "wt-a" || got.Primary != "commit_push" || len(got.Actions) != 1 ||
			got.CommitScope.UntrackedTotal != 1 {
			t.Fatalf("worktree exit output = %#v", got)
		}
	})

	for _, testCase := range []struct {
		name string
		args []string
		want WorktreeExitActionRequest
	}{
		{
			name: "commit and push flags",
			args: []string{"commit", "feature-a", "--message", "Ready", "--push"},
			want: WorktreeExitActionRequest{Action: "commit_push", Message: "Ready"},
		},
		{
			name: "selective commit and push flags",
			args: []string{"commit", "feature-a", "--message", "Reviewed", "--push", "--include", "src/change.go", "--include", "docs/change.md", "--expected-scope", "reviewed-fingerprint"},
			want: WorktreeExitActionRequest{Action: "commit_push", Message: "Reviewed", IncludePaths: []string{"src/change.go", "docs/change.md"}, ExpectedScope: "reviewed-fingerprint"},
		},
		{
			name: "push action",
			args: []string{"push", "feature-a"},
			want: WorktreeExitActionRequest{Action: "push"},
		},
		{
			name: "pull request flags",
			args: []string{"pr", "feature-a", "--title", "Exit", "--body", "Ready", "--draft", "--base", "trunk"},
			want: WorktreeExitActionRequest{
				Action: "open_pr", Title: "Exit", Body: "Ready", Draft: true, Base: "trunk",
			},
		},
	} {
		t.Run("Should send "+testCase.name, func(t *testing.T) {
			t.Parallel()
			var got WorktreeExitActionRequest
			client := withWorkspaceResolution(&stubClient{runWorktreeExitFn: func(
				_ context.Context,
				workspaceID, ref string,
				request WorktreeExitActionRequest,
			) (WorktreeExitOperationRecord, error) {
				if workspaceID != "workspace-a" || ref != "feature-a" {
					t.Fatalf("RunWorktreeExitAction() args = %q, %q", workspaceID, ref)
				}
				got = request
				return WorktreeExitOperationRecord{OperationID: "op-exit"}, nil
			}})
			args := append([]string{"worktree"}, testCase.args...)
			args = append(args, "--workspace", "workspace-a", "-o", "json")
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			var operation WorktreeExitOperationRecord
			if decodeErr := json.Unmarshal([]byte(stdout), &operation); decodeErr != nil {
				t.Fatalf("decode operation output: %v; output=%s", decodeErr, stdout)
			}
			if err != nil || !reflect.DeepEqual(got, testCase.want) || operation.OperationID != "op-exit" {
				t.Fatalf("command error/request/output = %v/%#v/%s", err, got, stdout)
			}
		})
	}

	t.Run("Should cancel only the named exit operation", func(t *testing.T) {
		t.Parallel()
		var gotWorkspace, gotRef, gotOperation string
		client := withWorkspaceResolution(&stubClient{inspectWorktreeFn: func(
			_ context.Context,
			workspaceID, ref string,
		) (WorktreeInspectRecord, error) {
			if workspaceID != "workspace-a" || ref != "feature-a" {
				t.Fatalf("InspectWorktree() args = %q, %q", workspaceID, ref)
			}
			return WorktreeInspectRecord{Worktree: WorktreeRecord{ID: "wt-a", Name: ref}}, nil
		}, cancelWorktreeExitFn: func(
			_ context.Context,
			workspaceID, ref, opID string,
		) error {
			gotWorkspace, gotRef, gotOperation = workspaceID, ref, opID
			return nil
		}})
		stdout, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "exit-cancel", "feature-a", "--op", " op-exit ",
			"--workspace", "workspace-a", "-o", "json",
		)
		var output struct {
			OperationID string `json:"op_id"`
			State       string `json:"state"`
		}
		if decodeErr := json.Unmarshal([]byte(stdout), &output); decodeErr != nil {
			t.Fatalf("decode cancel output: %v; output=%s", decodeErr, stdout)
		}
		if err != nil || gotWorkspace != "workspace-a" || gotRef != "wt-a" || gotOperation != "op-exit" ||
			output.OperationID != "op-exit" || output.State != "cancel_requested" {
			t.Fatalf("cancel error/args/output = %v/%q/%q/%q/%s", err, gotWorkspace, gotRef, gotOperation, stdout)
		}
	})

	t.Run("Should require an operation ID before canceling", func(t *testing.T) {
		t.Parallel()
		called := false
		client := withWorkspaceResolution(&stubClient{cancelWorktreeExitFn: func(
			context.Context,
			string, string, string,
		) error {
			called = true
			return nil
		}})
		_, _, err := executeRootCommand(
			t, newWorkspaceTestDeps(t, client),
			"worktree", "exit-cancel", "wt-a", "--workspace", "workspace-a",
		)
		if err == nil || !strings.Contains(err.Error(), "--op is required") || called {
			t.Fatalf("exit-cancel error/called = %v/%t, want missing --op", err, called)
		}
	})
}

func TestWorktreeInventoryLanguage(t *testing.T) {
	t.Run("Should keep names and branches while translating state, activity and divergence", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		item := WorktreeRecord{ID: "wt-1", Name: "failed", Branch: "active", State: "ready", Origin: "per_run",
			Dirty: new(true), Ahead: new(1234), AgentActivity: "idle",
		}
		list := worktreeListBundle([]WorktreeRecord{item})
		got, err := list.human()
		if err != nil || !strings.Contains(got, "pronta") || !strings.Contains(got, "1.234") ||
			!strings.Contains(got, "ocioso") || !strings.Contains(got, "active") ||
			!strings.Contains(got, "failed") || !strings.Contains(got, "sim") {
			t.Fatalf("worktrees = %q, %v", got, err)
		}
		toon, err := list.toon()
		if err != nil || !strings.Contains(toon, "ready,per_run,true,1234,-,idle") {
			t.Fatalf("worktrees TOON = %q, %v", toon, err)
		}
		item.PendingPhase = "copy"
		item.CreateError = "running"
		inspect := worktreeInspectBundle(WorktreeInspectRecord{Worktree: item})
		got, err = inspect.human()
		if err != nil || !strings.Contains(got, "por execução") || !strings.Contains(got, "cópia") ||
			!strings.Contains(got, "running") {
			t.Fatalf("inspection = %q, %v", got, err)
		}
	})
	t.Run("Should name the empty submodule folders and the command that fills them", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		got, err := worktreeInspectBundle(WorktreeInspectRecord{Worktree: WorktreeRecord{
			ID: "wt-1", Name: "payments", State: "ready", EmptySubmodules: []string{"libs/shared", "vendor/sdk"},
		}}).human()
		if err != nil || !strings.Contains(got, "Submódulos vazios") ||
			!strings.Contains(got, "libs/shared, vendor/sdk") ||
			!strings.Contains(got, "git submodule update --init --recursive") {
			t.Fatalf("inspection = %q, %v", got, err)
		}
	})
	t.Run("Should preserve unavailable counters and external Git diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		status := worktreeStatusBundle(WorktreeStatusRecord{
			WorktreeID: "wt-1", Status: contract.WorktreeStatusPayload{DirtyFiles: new(2345), ReadError: "active"},
		})
		got, err := status.human()
		if err != nil || !strings.Contains(got, "2.345") || !strings.Contains(got, "active") ||
			OutputHuman.optionalCount(nil) != "-" {
			t.Fatalf("status = %q, %v", got, err)
		}
		toon, err := status.toon()
		if err != nil || !strings.Contains(toon, "2345,-,-,active") {
			t.Fatalf("status TOON = %q, %v", toon, err)
		}
	})
}

func TestWorktreeRemovalLanguage(t *testing.T) {
	t.Run("Should warn about concurrent writes before forcing submodule removal", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const message = "This worktree contains populated submodules. Stop all writes before forced removal. " +
			"You can lose files and submodule commits written after inspection."
		const code = "worktree_submodules_require_confirmation"
		refusal := &worktreeRemovalAPIError{
			payload: contract.WorktreeRemovalRefusalPayload{Code: code, Error: message},
		}
		got, ok := renderHumanExecutionError(refusal)
		if !ok || !strings.Contains(got, code) || !strings.Contains(got, "Pare as gravações") ||
			!strings.Contains(got, "commits de submódulos") || refusal.Error() != code+": "+message {
			t.Fatalf("submodule refusal = %q, %v", got, refusal)
		}
	})
	t.Run(
		"Should describe lost changes in both single and batch refusals without mutating the error",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			const message = "The worktree has uncommitted changes. Force removal discards them."
			const code = "worktree_dirty_requires_force"
			refusal := &worktreeRemovalAPIError{
				payload: contract.WorktreeRemovalRefusalPayload{Code: code, Error: message},
			}
			got, ok := renderHumanExecutionError(refusal)
			if !ok || !strings.Contains(got, code) || !strings.Contains(got, "remoção forçada descarta") ||
				refusal.Error() != code+": "+message {
				t.Fatalf("refusal = %q, %v", got, refusal)
			}
			bundle := worktreeRemovalBatchBundle(
				contract.RemoveWorktreesResponse{Results: []contract.WorktreeRemovalResult{{
					Target: contract.WorktreeRemovalTarget{Ref: "active"}, State: "refused", Code: code, Error: message,
					Risk: &contract.WorktreeRemovalRiskPayload{ChangedFiles: 1234},
				}}},
			)
			got, err := bundle.human()
			if err != nil || !strings.Contains(got, "recusada") || !strings.Contains(got, "1.234") ||
				!strings.Contains(got, "alterações sem commit") {
				t.Fatalf("removal = %q, %v", got, err)
			}
			toon, err := bundle.toon()
			if err != nil || !strings.Contains(toon, "active,refused,1234") || !strings.Contains(toon, message) {
				t.Fatalf("removal TOON = %q, %v", toon, err)
			}
		},
	)
	t.Run("Should preserve branch names and Git details when a branch stays", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		branch := &contract.WorktreeBranchOutcomePayload{Name: "active", Reason: "default_branch", Detail: "running"}
		bundle := worktreeMutationBundle("removed", WorktreeRecord{State: "removed"}, branch)
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "active mantida (branch padrão): running") ||
			!strings.Contains(got, "removida") {
			t.Fatalf("branch outcome = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "active kept (default_branch): running") {
			t.Fatalf("branch TOON = %q, %v", toon, err)
		}
	})
}

func TestWorktreeExitLanguage(t *testing.T) {
	t.Run("Should translate the action and pause reason without changing the base branch", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const reason = "Git actions are paused while a bound session is running."
		bundle := worktreeExitPlanBundle(WorktreeExitPlanRecord{
			WorktreeID: "wt-1", Primary: "open_pr", Base: "active", GlobalPauseCause: reason,
		})
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "abrir PR") || !strings.Contains(got, "active") ||
			!strings.Contains(got, "uma sessão vinculada") {
			t.Fatalf("exit plan = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "open_pr,active") || !strings.Contains(toon, reason) {
			t.Fatalf("exit TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should identify the registered branch in a translated pause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const reason = "Switch to the registered worktree branch before continuing."
		bundle := worktreeExitPlanBundle(WorktreeExitPlanRecord{WorktreeID: "wt-1", GlobalPauseCause: reason})
		if got, err := bundle.human(); err != nil || !strings.Contains(got, "branch registrada da worktree") {
			t.Fatalf("exit pause = %q, %v", got, err)
		}
		if got, err := bundle.toon(); err != nil || !strings.Contains(got, reason) {
			t.Fatalf("exit TOON = %q, %v", got, err)
		}
	})
	t.Run("Should translate only the cancellation status for humans", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := worktreeExitCancelBundle("wt-1", "running")
		got, err := bundle.human()
		if err != nil || !strings.Contains(got, "cancelamento solicitado") || !strings.Contains(got, "running") {
			t.Fatalf("exit cancellation = %q, %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "wt-1,running,cancel_requested") {
			t.Fatalf("cancellation TOON = %q, %v", toon, err)
		}
	})
}
