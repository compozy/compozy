package worktree

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Canonical suite: daemon-owned exit ladder, refusal copy, scope, and cleanup evidence.
func TestExitPlan(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name     string
		response gitResponse
		want     string
	}{
		{
			name: "a missing object", response: gitResponse{err: errors.New("unknown revision")},
			want: reasonBaseUnavailable,
		},
		{
			name: "invalid comparison output", response: gitResponse{stdout: []byte("invalid")},
			want: reasonBaseUnavailable,
		},
		{name: "a negative count", response: gitResponse{stdout: []byte("-1")}, want: reasonBaseUnavailable},
		{name: "an empty comparison", response: gitResponse{stdout: []byte("0\n")}, want: reasonNoPRChanges},
		{name: "a branch with changes", response: gitResponse{stdout: []byte("2\n")}},
	} {
		t.Run("Should select the correct PR action for "+testCase.name, func(t *testing.T) {
			t.Parallel()
			runner := &recordingGitRunner{responses: []gitResponse{testCase.response}}
			service := NewService(newMemoryWorktreeStore(), runner)
			ahead := service.countCommitsAhead(t.Context(), "/repo", "main")
			if got := openPRBlockReason(false, false, true, true, 0, 0, ahead); got != testCase.want {
				t.Fatalf("PR block reason = %q, want %q", got, testCase.want)
			}
		})
	}

	t.Run("Should keep the push origin first and pass the selected parent without credentials", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("git@github.com:alice/repo.git\n")},
			{stdout: []byte("remote.other.url gh:other/repo.git\nremote.upstream.url gh:acme/repo.git\n" +
				"remote.upstream.gh-resolved base\n")},
			{stdout: []byte("https://github.com/other/repo.git\n")},
			{stdout: []byte("https://private@github.com/acme/repo.git?access_token=secret#fragment\n")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner, WithCapabilityGate(readyCapabilityGate()))
		urls, err := service.readOriginRemoteURLs(t.Context(), "/repo")
		if err != nil ||
			!slices.Equal(urls, []string{"git@github.com:alice/repo.git", "https://github.com/acme/repo.git"}) {
			t.Fatalf("remotes = %v, %v", urls, err)
		}
	})
	t.Run("Should honor origin as the explicit GitHub CLI base", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("https://github.com/alice/repo.git\n")},
			{stdout: []byte("remote.source.url gh:acme/repo.git\nremote.origin.gh-resolved base\n")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		remotes, err := service.readExitRemotes(t.Context(), "/repo")
		if err != nil || !slices.Equal(remotes.urls, []string{"https://github.com/alice/repo.git"}) ||
			len(remotes.parents) != 0 || len(runner.invocations()) != 2 {
			t.Fatalf("pinned origin = %#v, %v, commands %#v", remotes, err, runner.invocations())
		}
	})

	t.Run("Should ignore rewritten parent URLs outside GitHub and duplicate or unreadable remotes", func(t *testing.T) {
		t.Parallel()
		runner := &recordingGitRunner{responses: []gitResponse{
			{stdout: []byte("https://github.com/alice/repo.git\n")},
			{stdout: []byte("remote.other.url gh:other/repo.git\nremote.same.url gh:alice/repo.git\n" +
				"remote.unreadable.url gh:secret/repo.git\nremote.-bad.url gh:bad/repo.git\n" +
				"remote.local.url gh:local/repo.git\nremote.primary.url gh:acme/repo.git\n" +
				"remote.duplicate.url gh:acme/repo.git\n")},
			{stdout: []byte("https://other.example/other/repo.git\n")},
			{stdout: []byte("https://github.com/alice/repo.git\n")},
			{err: context.Canceled},
			{stdout: []byte("/private/repo\n")},
			{stdout: []byte("https://github.com/acme/repo.git\n")},
			{stdout: []byte("https://github.com/acme/repo.git\n")},
		}}
		service := NewService(newMemoryWorktreeStore(), runner)
		remotes, err := service.readExitRemotes(t.Context(), "/repo")
		want := []string{"https://github.com/alice/repo.git", "https://github.com/acme/repo.git"}
		if err != nil || !slices.Equal(remotes.urls, want) {
			t.Fatalf("remotes = %#v, %v", remotes, err)
		}
		forge := &ForgeCapabilities{BaseRepository: "Acme/Repo", HeadOwner: "alice"}
		if got := remotes.parentName(forge); got != "primary" {
			t.Fatalf("selected parent = %q", got)
		}
		forge.HeadOwner = ""
		if got := remotes.parentName(forge); got != "" {
			t.Fatalf("selected an unconfirmed parent %q", got)
		}
	})

	t.Run("Should return a blocked plan when Git status is unreadable", func(t *testing.T) {
		t.Parallel()
		store := newMemoryWorktreeStore()
		item := Worktree{
			ID: "wt-unreadable", WorkspaceID: "ws-a", Name: "unreadable",
			Branch: "feature/unreadable", Path: "/repo/unreadable", State: StateReady,
		}
		if err := store.Insert(t.Context(), item); err != nil {
			t.Fatalf("seed worktree: %v", err)
		}
		runner := &recordingGitRunner{responses: []gitResponse{{
			stderr: []byte("fatal: cannot read index"), err: errors.New("git status failed"),
		}}}
		service := NewService(store, runner, WithCapabilityGate(readyCapabilityGate()))

		plan, err := service.ExitPlan(t.Context(), item.WorkspaceID, item.Name)
		if err != nil {
			t.Fatalf("ExitPlan() error = %v", err)
		}
		if plan.GlobalPauseCause != reasonStatusUnreadable || plan.Cleanup.Blocker != reasonStatusUnreadable {
			t.Fatalf("blocked plan = %#v, want unreadable status reason", plan)
		}
		if len(plan.Actions) == 0 {
			t.Fatal("blocked plan actions = empty, want disabled ladder")
		}
		for _, action := range plan.Actions {
			if action.Enabled || action.BlockedReason != reasonStatusUnreadable {
				t.Fatalf("action = %#v, want globally blocked", action)
			}
		}
		if got := len(runner.invocations()); got != 1 {
			t.Fatalf("Git calls = %d, want only the failed status read", got)
		}
	})

	t.Run("Should refresh status for the plan without announcing it on the stream", func(t *testing.T) {
		t.Parallel()
		store := newMemoryWorktreeStore()
		item := Worktree{
			ID: "wt-quiet", WorkspaceID: "ws-a", Name: "quiet",
			Branch: "feature/quiet", Path: "/repo/quiet", State: StateReady,
		}
		if err := store.Insert(t.Context(), item); err != nil {
			t.Fatalf("seed worktree: %v", err)
		}
		runner := &recordingGitRunner{run: func(call gitInvocation) gitResponse {
			switch strings.Join(call.args, " ") {
			case "status --porcelain=v2 --branch --untracked-files=all -z":
				return gitResponse{stdout: []byte("# branch.oid abc\x00# branch.head feature/quiet\x00" +
					"# branch.upstream origin/feature/quiet\x00# branch.ab +1 -0\x001 M. N... a.txt\x00? src/new.go\x00")}
			case "diff --numstat -z", "diff --cached --numstat -z":
				return gitResponse{stdout: []byte("1\t0\ta.txt\x00")}
			default:
				return gitResponse{}
			}
		}}
		events := &recordingEventSink{}
		service := NewService(store, runner, WithCapabilityGate(readyCapabilityGate()), WithEvents(events))

		plan, err := service.ExitPlan(t.Context(), item.WorkspaceID, item.Name)
		if err != nil {
			t.Fatalf("ExitPlan() error = %v", err)
		}
		if plan.WorktreeID != item.ID {
			t.Fatalf("plan worktree = %q, want %q", plan.WorktreeID, item.ID)
		}
		persisted, err := store.GetStatus(t.Context(), item.WorkspaceID, item.ID)
		if err != nil || persisted == nil || persisted.RefreshedAt == nil || valueOrZero(persisted.DirtyFiles) != 2 {
			t.Fatalf("persisted status = %#v, %v, want the plan's fresh status cached", persisted, err)
		}
		statusCalls := 0
		for _, call := range runner.invocations() {
			if call.args[0] == "status" {
				statusCalls++
			}
		}
		if statusCalls != 1 || plan.CommitScope.UntrackedTotal != 1 ||
			plan.CommitScope.UntrackedFiles[0] != "src/new.go" {
			t.Fatalf("status calls = %d, scope = %+v", statusCalls, plan.CommitScope)
		}
		if got := events.count(EventStatusRefreshed); got != 0 {
			t.Fatalf("status refreshed events = %d, want none: the Web ladder rereads the plan on that frame", got)
		}
		if commit := exitActionRow(t, plan.Actions, ExitActionCommit); !commit.Enabled {
			t.Fatalf("commit row = %#v, want enabled: the plan must come from the freshly read dirty status", commit)
		}
	})

	forge := &ForgeCapabilities{Provider: "github", OpenActionLabel: "Open PR", ViewActionLabel: "View PR"}
	openState, prNumber := "open", 42
	cases := []struct {
		name       string
		status     Status
		forge      *ForgeCapabilities
		forgeState *ForgeStatus
		baseAhead  int
		browserURL string
		pause      string
		primary    ExitAction
		blocked    map[ExitAction]string
		viewLabel  string
	}{
		{
			name: "dirty worktree starts at commit", status: exitStatus(2, true, 0, 0), forge: forge,
			baseAhead: 1, primary: ExitActionCommit,
			blocked: map[ExitAction]string{ExitActionPush: reasonCommitFirst, ExitActionOpenPR: reasonCommitFirst},
		},
		{
			name: "unpublished clean branch advances to push", status: exitStatus(0, false, 0, 0), forge: forge,
			baseAhead: 1, primary: ExitActionPush,
			blocked: map[ExitAction]string{ExitActionOpenPR: reasonPushFirst},
		},
		{
			name: "pushed branch advances to open PR", status: exitStatus(0, true, 0, 0), forge: forge,
			baseAhead: 1, primary: ExitActionOpenPR,
		},
		{
			name:   "cached PR advances to view PR",
			status: exitStatus(0, true, 0, 0),
			forge:  forge,
			forgeState: &ForgeStatus{
				PRState:  &openState,
				PRNumber: &prNumber,
				PRURL:    "https://github.com/acme/repo/pull/42",
			},
			baseAhead: 1,
			primary:   ExitActionViewPR,
			viewLabel: "View PR",
		},
		{
			name:   "cached PR remains visible without an available provider",
			status: exitStatus(0, true, 0, 0),
			forgeState: &ForgeStatus{
				PRState:  &openState,
				PRNumber: &prNumber,
				PRURL:    "https://github.com/acme/repo/pull/42",
			},
			baseAhead: 1,
			primary:   ExitActionViewPR,
			viewLabel: "View in browser",
		},
		{
			name: "diverged branch refuses publish actions", status: exitStatus(0, true, 2, 1), forge: forge,
			baseAhead: 2,
			blocked:   map[ExitAction]string{ExitActionPush: reasonDiverged, ExitActionOpenPR: reasonDiverged},
		},
		{
			name: "behind branch refuses publish actions", status: exitStatus(0, true, 0, 1), forge: forge,
			baseAhead: 1,
			blocked:   map[ExitAction]string{ExitActionPush: reasonBehind, ExitActionOpenPR: reasonBehind},
		},
		{
			name: "zero base delta refuses PR", status: exitStatus(0, true, 0, 0), forge: forge,
			blocked: map[ExitAction]string{ExitActionOpenPR: reasonNoPRChanges},
		},
		{
			name: "browser tier remains actionable without forge fields", status: exitStatus(0, true, 0, 0),
			baseAhead: 1, browserURL: "https://github.com/acme/repo/compare/main...feature", primary: ExitActionOpenPR,
		},
		{
			name: "global pause disables every action", status: exitStatus(1, true, 0, 0), forge: forge,
			baseAhead: 1, pause: reasonSessionRunning, primary: ExitActionCommit,
			blocked: map[ExitAction]string{
				ExitActionCommit: reasonSessionRunning, ExitActionCommitPush: reasonSessionRunning,
				ExitActionPush: reasonSessionRunning, ExitActionOpenPR: reasonSessionRunning,
			},
		},
	}
	for _, testCase := range cases {
		t.Run("Should "+testCase.name, func(t *testing.T) {
			t.Parallel()
			rows := buildExitActions(
				&testCase.status, testCase.forge, testCase.forgeState, testCase.baseAhead,
				true, testCase.browserURL, testCase.pause,
			)
			if got := selectExitPrimary(rows, &testCase.status); got != testCase.primary {
				t.Fatalf("primary = %q, want %q; rows=%#v", got, testCase.primary, rows)
			}
			for action, reason := range testCase.blocked {
				row := exitActionRow(t, rows, action)
				if row.Enabled || row.BlockedReason != reason {
					t.Fatalf("%s row = %#v, want disabled %q", action, row, reason)
				}
			}
			if testCase.browserURL != "" {
				row := exitActionRow(t, rows, ExitActionOpenPR)
				if row.URL != testCase.browserURL || row.Label != "Open in browser" {
					t.Fatalf("browser row = %#v, want neutral browser action", row)
				}
			}
			if testCase.viewLabel != "" {
				row := exitActionRow(t, rows, ExitActionViewPR)
				if row.Label != testCase.viewLabel || row.URL != testCase.forgeState.PRURL {
					t.Fatalf("cached PR row = %#v, want label %q", row, testCase.viewLabel)
				}
			}
		})
	}

	t.Run("Should expose only commit when origin is absent", func(t *testing.T) {
		t.Parallel()
		status := exitStatus(1, false, 0, 0)
		rows := buildExitActions(&status, forge, nil, 1, false, "", "")
		if len(rows) != 1 || rows[0].Action != ExitActionCommit || !rows[0].Enabled {
			t.Fatalf("no-remote rows = %#v, want enabled commit only", rows)
		}
	})

	t.Run("Should distinguish an absent origin from an unreadable remote configuration", func(t *testing.T) {
		t.Parallel()
		absent := NewService(newMemoryWorktreeStore(), &recordingGitRunner{responses: []gitResponse{{
			err: gitExitCodeError(2),
		}}})
		urls, err := absent.readOriginRemoteURLs(t.Context(), "/repo")
		if err != nil || len(urls) != 0 {
			t.Fatalf("absent origin = %#v, %v, want empty success", urls, err)
		}

		unreadable := NewService(newMemoryWorktreeStore(), &recordingGitRunner{responses: []gitResponse{{
			stderr: []byte("credential=secret"), err: gitExitCodeError(128),
		}}})
		_, err = unreadable.readOriginRemoteURLs(t.Context(), "/repo")
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unreadable origin error = %v, want redacted failure", err)
		}
	})

	t.Run("Should bound named untracked scope without counting ignored entries", func(t *testing.T) {
		t.Parallel()
		var fixture strings.Builder
		fixture.WriteString("# branch.oid abc\x00# branch.head topic\x00")
		for index := exitUntrackedFileLimit + 4; index >= 0; index-- {
			fmt.Fprintf(&fixture, "? file-%03d.txt\x00", index)
		}
		fixture.WriteString("! ignored.txt\x002 R. N... renamed.txt\x00? 000-old-name\x00")
		runner := &recordingGitRunner{responses: []gitResponse{{stdout: []byte(fixture.String())}}}
		service := NewService(newMemoryWorktreeStore(), runner)
		var preview untrackedPreview
		parsed, _, err := service.readCheckoutStatus(t.Context(), "/repo", preview.add)
		if err != nil || parsed.DirtyFiles != exitUntrackedFileLimit+6 {
			t.Fatalf("readCheckoutStatus() = %#v, %v", parsed, err)
		}
		scope := preview.commitScope(&Status{DirtyFiles: &parsed.DirtyFiles})
		if len(scope.UntrackedFiles) != exitUntrackedFileLimit || scope.UntrackedTotal != exitUntrackedFileLimit+5 ||
			!scope.UntrackedTruncated || scope.Complete || scope.UntrackedFiles[0] != "file-000.txt" ||
			scope.UntrackedFiles[exitUntrackedFileLimit-1] != fmt.Sprintf("file-%03d.txt", exitUntrackedFileLimit-1) ||
			strings.Contains(strings.Join(scope.UntrackedFiles, "\n"), "ignored.txt") {
			t.Fatalf("scope = %#v, want bounded non-ignored names", scope)
		}
	})

	t.Run(
		"Should prefer local and remote cleanup evidence without claiming unique commits are safe",
		func(t *testing.T) {
			t.Parallel()
			for _, testCase := range []struct {
				name      string
				responses []gitResponse
				want      ExitCleanupEvidence
			}{
				{name: "no unique commits", responses: []gitResponse{{stdout: []byte("0\n")}},
					want: ExitCleanupEvidence{Safe: true, Source: "local", Summary: "No commits unique to this branch."}},
				{name: "a remote branch that is two commits behind", responses: []gitResponse{{stdout: []byte("2\n")}, {stdout: []byte("origin/feature\n")}},
					want: ExitCleanupEvidence{Source: "local", Blocker: "2 commits are not pushed yet."}},
				{name: "one commit that no remote has", responses: []gitResponse{{stdout: []byte("1\n")}},
					want: ExitCleanupEvidence{Source: "local", Blocker: "1 commit is not pushed yet."}},
			} {
				t.Run("Should report "+testCase.name, func(t *testing.T) {
					t.Parallel()
					service := NewService(newMemoryWorktreeStore(), &recordingGitRunner{responses: testCase.responses})
					got := service.exitCleanupEvidence(
						t.Context(),
						Worktree{Path: "/repo", Branch: "feature"},
						nil,
					)
					if got != testCase.want {
						t.Fatalf("cleanup = %#v, want %#v", got, testCase.want)
					}
				})
			}
		},
	)

	t.Run("Should apply merged evidence freshness before local cleanup evidence", func(t *testing.T) {
		t.Parallel()
		fetchedAt := time.Date(2026, time.August, 12, 12, 0, 0, 0, time.UTC)
		merged, closed := "merged", "closed"
		for _, testCase := range []struct {
			name      string
			forge     *ForgeStatus
			responses []gitResponse
			want      ExitCleanupEvidence
		}{
			{
				name:      "fresh merged forge verdict",
				forge:     &ForgeStatus{Provider: "github", PRState: &merged, FetchedAt: &fetchedAt},
				responses: []gitResponse{{stdout: []byte("  origin/feature\n")}},
				want: ExitCleanupEvidence{
					ForgeState: "merged", Safe: true, Source: "forge", Summary: "Merged on github",
				},
			},
			{
				name:  "current head absent from every remote",
				forge: &ForgeStatus{Provider: "github", PRState: &merged, FetchedAt: &fetchedAt},
				responses: []gitResponse{
					{}, {stdout: []byte("1\n")},
				},
				want: ExitCleanupEvidence{
					ForgeState: "merged", Stale: true, Source: "local",
					Blocker: "1 commit is not pushed yet.",
				},
			},
			{
				name:      "closed but not merged verdict",
				forge:     &ForgeStatus{Provider: "github", PRState: &closed, FetchedAt: &fetchedAt},
				responses: []gitResponse{{stdout: []byte("1\n")}},
				want: ExitCleanupEvidence{
					ForgeState: "closed", Source: "local", Blocker: "1 commit is not pushed yet.",
				},
			},
			{
				name:      "merged verdict without a timestamp",
				forge:     &ForgeStatus{Provider: "github", PRState: &merged},
				responses: []gitResponse{{stdout: []byte("1\n")}},
				want: ExitCleanupEvidence{
					ForgeState: "merged", Stale: true, Source: "local",
					Blocker: "1 commit is not pushed yet.",
				},
			},
			{
				name:      "merged verdict with unreadable local commit time",
				forge:     &ForgeStatus{Provider: "github", PRState: &merged, FetchedAt: &fetchedAt},
				responses: []gitResponse{{err: context.Canceled}, {stdout: []byte("1\n")}},
				want: ExitCleanupEvidence{
					ForgeState: "merged", Stale: true, Source: "local",
					Blocker: "1 commit is not pushed yet.",
				},
			},
		} {
			t.Run("Should prefer "+testCase.name, func(t *testing.T) {
				t.Parallel()
				service := NewService(
					newMemoryWorktreeStore(),
					&recordingGitRunner{responses: testCase.responses},
					WithClock(func() time.Time { return fetchedAt.Add(29 * time.Second) }),
				)
				got := service.exitCleanupEvidence(
					t.Context(), Worktree{Path: "/repo", Branch: "feature"}, testCase.forge,
				)
				if got != testCase.want {
					t.Fatalf("cleanup = %#v, want %#v", got, testCase.want)
				}
			})
		}
	})

	t.Run("Should downgrade stale forge evidence to current local evidence", func(t *testing.T) {
		t.Parallel()
		fetchedAt := time.Date(2026, time.August, 12, 12, 0, 0, 0, time.UTC)
		merged := "merged"
		service := NewService(
			newMemoryWorktreeStore(),
			&recordingGitRunner{responses: []gitResponse{{stdout: []byte("1\n")}}},
			WithClock(func() time.Time { return fetchedAt.Add(exitForgeFreshness) }),
		)
		got := service.exitCleanupEvidence(
			t.Context(),
			Worktree{Path: "/repo", Branch: "feature"},
			&ForgeStatus{Provider: "github", PRState: &merged, FetchedAt: &fetchedAt},
		)
		want := ExitCleanupEvidence{
			ForgeState: "merged", Stale: true, Source: "local",
			Blocker: "1 commit is not pushed yet.",
		}
		if got != want {
			t.Fatalf("cleanup = %#v, want %#v", got, want)
		}
	})

	t.Run("Should resolve PR base from merge base then upstream then provider default", func(t *testing.T) {
		t.Parallel()
		statusWithUpstream := exitStatus(0, true, 0, 0)
		const commit = "2f1c4d8e5a6b7c9d0e1f2a3b4c5d6e7f8091a2b3"
		for _, testCase := range []struct {
			name      string
			status    *Status
			forge     *ForgeCapabilities
			baseRef   string
			parent    string
			responses []gitResponse
			want      string
		}{
			{
				name: "recorded gh merge base", status: &statusWithUpstream,
				responses: []gitResponse{{stdout: []byte("release\n")}, {stdout: []byte("refs/heads/release \n")}},
				want:      "release",
			},
			{
				name: "the branch of a recorded remote base", status: &Status{},
				forge: &ForgeCapabilities{DefaultBranch: "develop"},
				responses: []gitResponse{
					{stdout: []byte("origin/release\n")},
					{stdout: []byte("refs/remotes/origin/release \nrefs/remotes/origin/release/next \n")},
				},
				want: "release",
			},
			{
				name: "the target of a recorded remote HEAD", status: &Status{},
				responses: []gitResponse{
					{stdout: []byte("origin/HEAD\n")},
					{stdout: []byte("refs/remotes/origin/HEAD refs/remotes/origin/trunk\n")},
				},
				want: "trunk",
			},
			{
				name: "a recorded branch that only the remote has", status: &Status{},
				responses: []gitResponse{
					{stdout: []byte("release\n")}, {stdout: []byte("refs/remotes/origin/release \n")},
				},
				want: "release",
			},
			{
				name: "provider default for a recorded commit", status: &Status{},
				forge:     &ForgeCapabilities{DefaultBranch: "develop"},
				responses: []gitResponse{{stdout: []byte(commit + "\n")}, {}}, want: "develop",
			},
			{
				name: "remote default for a commit without a provider", status: &Status{}, baseRef: commit,
				responses: []gitResponse{{stdout: []byte(commit + "\n")}, {}, {}, {stdout: []byte("origin/trunk\n")}},
				want:      "trunk",
			},
			{
				name: "different branch tracked on the selected parent", status: &statusWithUpstream,
				forge: &ForgeCapabilities{DefaultBranch: "main", HeadOwner: "alice"}, parent: "source",
				responses: []gitResponse{{err: context.Canceled}, {stdout: []byte("source/release\n")}}, want: "release",
			},
			{
				name: "parent default when another remote is tracked", status: &statusWithUpstream,
				forge: &ForgeCapabilities{DefaultBranch: "main", HeadOwner: "alice"}, parent: "source",
				responses: []gitResponse{{err: context.Canceled}, {stdout: []byte("origin/release\n")}}, want: "main",
			},
			{
				name: "recorded base on the parent before the tracked upstream", status: &statusWithUpstream,
				forge: &ForgeCapabilities{DefaultBranch: "main", HeadOwner: "alice"}, parent: "source",
				responses: []gitResponse{{stdout: []byte("stable\n")}, {}, {}}, want: "stable",
			},
			{
				name: "different upstream branch", status: &statusWithUpstream,
				responses: []gitResponse{{err: context.Canceled}, {stdout: []byte("origin/trunk\n")}}, want: "trunk",
			},
			{
				name: "provider default", status: &Status{}, forge: &ForgeCapabilities{DefaultBranch: "develop"},
				responses: []gitResponse{{err: context.Canceled}}, want: "develop",
			},
		} {
			t.Run("Should use "+testCase.name, func(t *testing.T) {
				t.Parallel()
				baseRef := testCase.baseRef
				if baseRef == "" {
					baseRef = "main"
				}
				service := NewService(newMemoryWorktreeStore(), &recordingGitRunner{responses: testCase.responses})
				got := service.resolveExitBase(
					t.Context(), Worktree{Path: "/repo", Branch: "feature", BaseRef: baseRef},
					testCase.status, testCase.forge, testCase.parent,
				)
				if got != testCase.want {
					t.Fatalf("resolveExitBase() = %q, want %q", got, testCase.want)
				}
			})
		}
	})

	t.Run("Should prepare native PR creation from a cold clean pushed branch", func(t *testing.T) {
		t.Parallel()
		item := Worktree{
			ID: "wt-prefill", WorkspaceID: "ws-prefill", Path: "/repo", Name: "prefill",
			Branch: "feature/prefill", BaseRef: "main", State: StateReady,
			CreatedAt: statusTestClock(), UpdatedAt: statusTestClock(),
		}
		newRunner := func(remote string) *recordingGitRunner {
			return &recordingGitRunner{run: func(call gitInvocation) gitResponse {
				command := strings.Join(call.args, " ")
				switch command {
				case "status --porcelain=v2 --branch --untracked-files=all -z":
					return gitResponse{stdout: []byte("# branch.oid abc\x00# branch.head feature/prefill\x00" +
						"# branch.upstream origin/feature/prefill\x00# branch.ab +0 -0\x00")}
				case "diff --numstat -z",
					"diff --cached --numstat -z":
					return gitResponse{}
				case "remote get-url --all origin":
					return gitResponse{stdout: []byte(remote + "\n")}
				case "config --get branch.feature/prefill.gh-merge-base":
					return gitResponse{stdout: []byte("main\n")}
				case "rev-list --count main..HEAD",
					"rev-list --count HEAD --not --remotes --exclude=feature/prefill --branches":
					return gitResponse{stdout: []byte("1\n")}
				case "ls-tree -z main":
					return gitResponse{stdout: []byte("100644 blob abc\t.github/pull_request_template.md\x00")}
				case "show main:.github/pull_request_template.md":
					return gitResponse{stdout: []byte("## Summary\nDescribe the change.\n")}
				default:
					return gitResponse{err: fmt.Errorf("unexpected Git call: %s", command)}
				}
			}}
		}
		newStore := func() *memoryWorktreeStore {
			store := newMemoryWorktreeStore()
			if err := store.Insert(t.Context(), item); err != nil {
				t.Fatalf("seed worktree: %v", err)
			}
			return store
		}
		capabilities := &ForgeCapabilities{
			Provider: "github", OpenActionLabel: "Open PR", ViewActionLabel: "View PR",
			TemplatePaths: []string{".github/pull_request_template.md"},
		}
		provider := &recordingExitForge{capabilities: capabilities}
		withForge := NewService(
			newStore(), newRunner("git@github.com:acme/repo.git"), WithCapabilityGate(readyCapabilityGate()),
			WithForge(provider),
		)
		cold, err := withForge.ExitPlan(t.Context(), item.WorkspaceID, item.ID)
		if err != nil || cold.PRPrefill != nil || provider.capabilityCalls != 0 || provider.statusCalls != 0 {
			t.Fatalf("cold plan=%#v, %v; provider=%#v", cold, err, provider)
		}
		prepared, err := withForge.PrepareExitPlan(t.Context(), item.WorkspaceID, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		open := exitActionRow(t, prepared.Actions, ExitActionOpenPR)
		if !open.Enabled || open.URL != "" || prepared.PRPrefill == nil {
			t.Fatalf("prepared native PR action=%#v, prefill=%#v", open, prepared.PRPrefill)
		}
		for _, action := range []ExitAction{ExitActionCommit, ExitActionPush} {
			if exitActionRow(t, prepared.Actions, action).Enabled {
				t.Fatalf("unrelated mutation %s enabled", action)
			}
		}
		plan, err := withForge.ExitPlan(t.Context(), item.WorkspaceID, item.ID)
		if err != nil {
			t.Fatalf("ExitPlan() error = %v", err)
		}
		if provider.capabilityCalls != 1 || provider.statusCalls != 0 || plan.PRPrefill == nil ||
			plan.PRPrefill.Title != item.Branch ||
			plan.PRPrefill.Body != "## Summary\nDescribe the change." {
			t.Fatalf("PR prefill = %#v, want branch title and base template", plan.PRPrefill)
		}

		withoutForge := NewService(
			newStore(), newRunner("git@github.com-work:acme/repo.git"), WithCapabilityGate(readyCapabilityGate()),
		)
		withoutForge.hosts.lookup = func(context.Context, string) (string, error) { return "github.com", nil }
		plan, err = withoutForge.ExitPlan(t.Context(), item.WorkspaceID, item.ID)
		if err != nil {
			t.Fatalf("ExitPlan(without forge) error = %v", err)
		}
		if plan.PRPrefill != nil {
			t.Fatalf("PR prefill without forge = %#v, want nil", plan.PRPrefill)
		}
		// The browser opens the forge of an SSH host alias. The plan keeps the remote that Git uses.
		if plan.BrowserURL != "https://github.com/acme/repo/compare/main...feature%2Fprefill?expand=1" ||
			!slices.Equal(plan.RemoteURLs, []string{"git@github.com-work:acme/repo.git"}) {
			t.Fatalf("browser URL = %q, remotes = %q", plan.BrowserURL, plan.RemoteURLs)
		}
	})
}

type gitExitCodeError int

func (e gitExitCodeError) Error() string { return fmt.Sprintf("git exited with status %d", e) }
func (e gitExitCodeError) ExitCode() int { return int(e) }

func exitStatus(dirty int, upstream bool, ahead, behind int) Status {
	detached := false
	return Status{
		DirtyFiles: &dirty, Detached: &detached, HasUpstream: &upstream, Ahead: &ahead, Behind: &behind,
	}
}

func exitActionRow(t *testing.T, rows []ExitActionPlan, action ExitAction) ExitActionPlan {
	t.Helper()
	for _, row := range rows {
		if row.Action == action {
			return row
		}
	}
	t.Fatalf("action %q missing from %#v", action, rows)
	return ExitActionPlan{}
}
