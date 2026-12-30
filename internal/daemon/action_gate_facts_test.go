package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type actionJobRuntime struct {
	automationRuntime
	job automation.Job
}

func (r *actionJobRuntime) GetJob(context.Context, string) (automation.Job, error) { return r.job, nil }

func TestActionJobFacts(t *testing.T) {
	t.Parallel()
	owner := &session.Info{
		ID:                   "caller",
		ProfileID:            "p",
		WorkspaceID:          "w",
		AgentName:            "worker",
		EffectivePermissions: "auto",
	}
	runtime := &actionJobRuntime{
		job: automation.Job{
			ID:          "j",
			ProfileID:   "p",
			WorkspaceID: "w",
			AgentName:   "worker",
			Source:      automation.JobSourceDynamic,
			CreatedAt:   time.Unix(10, 0),
		},
	}
	state := &bootState{automation: runtime}
	classify := func(tool, input string) actiongate.Class {
		c := actiongate.Call{
			Tool:  "compozy__automation_jobs_" + tool,
			Agent: owner.AgentName,
			Input: json.RawMessage(input),
		}
		collectActionFacts(t.Context(), state, owner, &c)
		return actiongate.Classify(c).Class
	}
	const job = `{"job_id":"j"}`
	if classify("create", `{"agent_name":"worker","workspace":"w"}`) != actiongate.ClassChange ||
		classify("create", `{"agent_name":"worker","workspace":"other"}`) != actiongate.ClassPersonOnly {
		t.Fatal("A schedule must stay in the caller workspace.")
	}
	if classify("delete", job) != actiongate.ClassPersonOnly {
		t.Fatal("A matching target agent does not prove creation.")
	}
	ctx := workspaceaccess.WithOrigin(
		t.Context(),
		workspaceaccess.Origin{Kind: workspaceaccess.ActorAgentSession, ID: owner.ID},
	)
	state.actionAuthors.record(ctx, runtime.job)
	if classify("delete", job) != actiongate.ClassChange {
		t.Fatal("The creator can submit its job deletion for review.")
	}
	runtime.job.AuthorLevel = "approve-all"
	if classify("enable", job) != actiongate.ClassPersonOnly {
		t.Fatal("An increase in permissions needs a person.")
	}
	runtime.job.AuthorLevel = "auto"
	runtime.job.GrantCeiling = workspaceaccess.Unrestricted
	if classify("update", job) != actiongate.ClassPersonOnly {
		t.Fatal("An increase in workspace access needs a person.")
	}
	runtime.job.GrantCeiling = ""
	runtime.job.CreatedAt = runtime.job.CreatedAt.Add(time.Hour)
	if classify("delete", job) != actiongate.ClassPersonOnly {
		t.Fatal("A replacement job cannot inherit the creator.")
	}
}

func TestActionSessionFacts(t *testing.T) {
	t.Parallel()
	owner := &session.Info{ID: "caller", ProfileID: "p", WorkspaceID: "w"}
	side := &session.Info{
		ID:          "side",
		ProfileID:   "p",
		WorkspaceID: "w",
		Lineage:     &store.SessionLineage{Kind: store.LineageKindSide, ParentSessionID: owner.ID},
	}
	var authors actionAuthors
	if authors.ownsSession(owner, side) {
		t.Fatal("A shared parent does not prove creation.")
	}
	ctx := workspaceaccess.WithOrigin(
		t.Context(),
		workspaceaccess.Origin{Kind: workspaceaccess.ActorAgentSession, ID: owner.ID},
	)
	authors.recordSide(ctx, side.ID)
	if !authors.ownsSession(owner, side) {
		t.Fatal("The daemon knows the creator.")
	}
	authors.forgetSide(side.ID)
	side.StartedBy.SessionID = owner.ID
	if !authors.ownsSession(owner, side) {
		t.Fatal("The session has a durable creator.")
	}
	side.ProfileID = "other"
	if authors.ownsSession(owner, side) {
		t.Fatal("Session creation cannot grant cross-profile access.")
	}
}

func TestActionDeleteFacts(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "caller", "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"owned", "other"} {
		if err := os.WriteFile(filepath.Join(tmp, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dir, filepath.Join(tmp, "escape")); err != nil {
		t.Fatal(err)
	}
	state := &bootState{}
	state.deps.HomePaths.SessionsDir = dir
	owner := &session.Info{ID: "caller"}
	for _, tc := range []struct {
		command string
		want    actiongate.Class
	}{
		{"rm owned other", actiongate.ClassChange},
		{"rm owned escape", actiongate.ClassPersonOnly},
		{"rm ../other", actiongate.ClassPersonOnly},
		{"rm $file", actiongate.ClassPersonOnly},
	} {
		c := actiongate.Call{Kind: "execute", Tool: "acp__execute", Cwd: tmp, Command: tc.command}
		collectActionFacts(t.Context(), state, owner, &c)
		if got := actiongate.Classify(c); got.Class != tc.want {
			t.Errorf("%s = %s, want %s", tc.command, got.Class, tc.want)
		}
	}
}

func TestActionMergeFacts(t *testing.T) {
	t.Parallel()
	owner := &session.Info{PermissionRules: []store.SessionPermissionRule{{Kind: "execute", Decision: "allow"}}}
	classify := func(tool string) actiongate.Class {
		c := actiongate.Call{Kind: "execute", Tool: tool, Command: "git merge topic"}
		collectActionFacts(t.Context(), &bootState{}, owner, &c)
		return actiongate.Classify(c).Class
	}
	if classify("acp__execute") != actiongate.ClassChange ||
		classify("compozy__terminal_exec") != actiongate.ClassPersonOnly {
		t.Fatal("Provider rules apply only to the provider request.")
	}
	owner.PermissionRules = append(
		owner.PermissionRules,
		store.SessionPermissionRule{Kind: "execute", Decision: "deny"},
	)
	if classify("acp__execute") != actiongate.ClassPersonOnly {
		t.Fatal("A denial overrides an allow rule.")
	}
}

func TestActionPushFacts(t *testing.T) {
	t.Parallel()
	item := &worktree.Worktree{CreatedBranch: true, State: worktree.StateReady, Branch: "task", Path: t.TempDir()}
	answers := map[string]string{
		"remote get-url --push --all origin":            "https://user:token@example.org/Team/Repo.git",
		"rev-parse --show-toplevel":                     item.Path,
		"symbolic-ref --quiet HEAD":                     "refs/heads/task",
		"symbolic-ref --quiet refs/remotes/origin/HEAD": "refs/remotes/origin/main",
	}
	read := func(_ context.Context, args ...string) ([]byte, error) {
		return []byte(answers[strings.Join(args, " ")]), nil
	}
	classify := func(command string) actiongate.Classification {
		return actiongate.Classify(
			actiongate.Call{
				Kind:    "execute",
				Command: command,
				Cwd:     item.Path,
				PushDefaults: func(_, remote string) (string, string, string) {
					return actionPushDefaults(t.Context(), read, item, remote)
				},
				Repository: func(_, remote string) (string, string, string) {
					return actionPushFacts(t.Context(), read, item, remote)
				},
			},
		)
	}
	for _, tc := range []struct {
		name, ref, base string
		want            actiongate.Class
	}{
		{"Should review a normal checkout on a feature branch", "refs/heads/feature/login", "main", actiongate.ClassChange},
		{"Should ask on the remote default branch", "refs/heads/trunk", "trunk", actiongate.ClassPersonOnly},
		{"Should use conventional defaults without a remote HEAD", "refs/heads/master", "", actiongate.ClassPersonOnly},
		{"Should review a feature branch without a remote HEAD", "refs/heads/feature", "", actiongate.ClassChange},
		{"Should ask for a detached HEAD", "", "main", actiongate.ClassPersonOnly},
		{"Should ask for a symbolic ref outside local branches", "refs/tags/feature", "main", actiongate.ClassPersonOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ordinary := func(_ context.Context, args ...string) ([]byte, error) {
				switch strings.Join(args, " ") {
				case "symbolic-ref --quiet HEAD":
					return []byte(tc.ref + "\n"), nil
				case "symbolic-ref --quiet refs/remotes/origin/HEAD":
					if tc.base != "" {
						return []byte("refs/remotes/origin/" + tc.base), nil
					}
				case "remote":
					return []byte("origin"), nil
				case "remote get-url --push --all origin":
					return []byte("https://example.org/team/repo.git"), nil
				default:
					t.Fatalf("unexpected Git read: %q", args)
				}
				return nil, nil
			}
			call := actiongate.Call{Kind: "execute", Cwd: "/workspace/checkout", Command: "git merge origin/main",
				Repository: func(_, remote string) (string, string, string) {
					return actionPushFacts(t.Context(), ordinary, nil, remote)
				},
			}
			if got := actiongate.Classify(call); got.Class != tc.want {
				t.Fatalf("ordinary merge=%+v, want %s", got, tc.want)
			}
			call.Command = "git push --force-with-lease origin HEAD"
			if got := actiongate.Classify(call); got.Class != actiongate.ClassPersonOnly {
				t.Fatalf("ordinary force push=%+v", got)
			}
		})
	}
	if got := classify("git merge main"); got.Class != actiongate.ClassChange {
		t.Fatalf("merge into the active task branch: %+v", got)
	}
	const routing = "config --null --get-regexp " + pushRoutingKeys
	const simple = "branch.task.remote\norigin\x00branch.task.merge\nrefs/heads/task\x00"
	answers[routing] = simple
	for _, cmd := range []string{"git push", "git push --force-with-lease", "git push -f origin"} {
		if got := classify(cmd); got.Class != actiongate.ClassOutward || got.Target != "example.org/team/repo" {
			t.Fatalf("implicit push %q: %+v", cmd, got)
		}
	}
	answers[routing] = "push.default\ncurrent\x00remote.origin.fetch\n+refs/heads/*:refs/remotes/origin/*\x00"
	answers["remote"] = "origin"
	if got := classify(
		"git push --force-with-lease",
	); got.Class != actiongate.ClassOutward ||
		got.Target != "example.org/team/repo" {
		t.Fatalf("current task branch: %+v", got)
	}
	for _, cfg := range []string{"push.default\nmatching", "remote.origin.push\nHEAD:main", "remote.origin.mirror\ntrue", "branch.task.merge\nrefs/heads/main", "remote.pushdefault\nupstream", "branch.task.pushremote\nupstream"} {
		answers[routing] = simple + cfg + "\x00"
		if got := classify("git push --force-with-lease"); got.Class != actiongate.ClassPersonOnly {
			t.Fatalf("unverified routing %q: %+v", cfg, got)
		}
	}
	answers[routing] = simple
	for _, cmd := range []string{"git push -f --all", "git push --force-with-lease --tags", "git config push.default matching && git push -f"} {
		if classify(cmd).Class != actiongate.ClassPersonOnly {
			t.Fatalf("expected a person for %q", cmd)
		}
	}
	t.Run("Should compare the physical worktree when a path is a link", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "linked")
		if err := os.Symlink(item.Path, link); err != nil {
			t.Fatal(err)
		}
		if !sameActionWorktree(link, item.Path) || sameActionWorktree(link, t.TempDir()) {
			t.Fatal("wrong worktree identity")
		}
	})
	const push = "git push --force-with-lease origin HEAD"
	if got := classify(push); got.Class != actiongate.ClassOutward || got.Target != "example.org/team/repo" {
		t.Fatalf("Task push = %+v", got)
	}
	for _, command := range []string{"git push -f origin main", "git push -f origin another", "git -C elsewhere push -f origin HEAD", "git push -f upstream task", "cd elsewhere && " + push} {
		if classify(command).Class != actiongate.ClassPersonOnly {
			t.Errorf("The command needs a person: %s", command)
		}
	}
	item.CreatedBranch = false
	if classify(push).Class != actiongate.ClassPersonOnly ||
		classify("git push -f").Class != actiongate.ClassPersonOnly {
		t.Fatal("A borrowed branch needs a person.")
	}
	item.CreatedBranch = true
	answers["symbolic-ref --quiet refs/remotes/origin/HEAD"] = "refs/remotes/origin/task"
	if classify(push).Class != actiongate.ClassPersonOnly {
		t.Fatal("The default branch needs a person.")
	}
}

func TestActionCredentialFacts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value  string
		retain bool
	}{
		{"null", true}, {"[]", true}, {"{}", true}, {`[{"id":"credential"}]`, false}, {`{"id":"credential"}`, false},
	} {
		call := actiongate.Call{Kind: "execute", Cwd: "/project", Input: []byte(`{"credentials":` + tc.value + `}`)}
		collectActionFacts(t.Context(), &bootState{}, &session.Info{ID: "session"}, &call)
		if (call.Cwd != "") != tc.retain {
			t.Fatalf("credentials=%s cwd=%q", tc.value, call.Cwd)
		}
	}
}
