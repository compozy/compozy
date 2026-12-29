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
	item := &worktree.Worktree{CreatedBranch: true, State: worktree.StateReady, Branch: "task", Path: "/workspace/task"}
	answers := map[string]string{
		"remote get-url --push --all origin":            "https://user:token@example.org/Team/Repo.git",
		"rev-parse --show-toplevel":                     item.Path,
		"symbolic-ref --quiet --short HEAD":             "task",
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
				Repository: func(remote string) (string, string, string) {
					return actionPushFacts(t.Context(), read, item, remote)
				},
			},
		)
	}
	if got := classify("git merge main"); got.Class != actiongate.ClassChange {
		t.Fatalf("merge into the active task branch: %+v", got)
	}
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
	if classify(push).Class != actiongate.ClassPersonOnly {
		t.Fatal("A borrowed branch needs a person.")
	}
	item.CreatedBranch = true
	answers["symbolic-ref --quiet refs/remotes/origin/HEAD"] = "refs/remotes/origin/task"
	if classify(push).Class != actiongate.ClassPersonOnly {
		t.Fatal("The default branch needs a person.")
	}
}
