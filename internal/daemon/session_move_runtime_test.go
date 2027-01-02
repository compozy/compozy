package daemon

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func TestSessionMoveWriters(t *testing.T) {
	t.Parallel()

	t.Run("Should include a retained child terminal only in the source checkout and owner scope", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{ID: "root", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic"}
		now := time.Now()
		children := []store.SessionInfo{
			{ID: "child", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "topic", ArchivedAt: &now},
			{ID: "other", WorkspaceID: "project", ProfileID: "personal", WorktreeID: "independent"},
		}
		process := func(id, profile, workspace string) sessionprocess.Process {
			return sessionprocess.Process{
				Owner: sessionprocess.Owner{SessionID: id, ProfileID: profile, WorkspaceID: workspace},
			}
		}
		terminal := process("child", "personal", "project")
		terminal.TerminalID, terminal.PID, terminal.StartedAt = "term-1", 17, now
		writers := sessionMoveWriters(info, children, []sessionprocess.Process{
			process("root", "personal", "project"), terminal,
			process("other", "personal", "project"), process("unrelated", "personal", "project"),
			process("child", "personal", "elsewhere"), process("child", "office", "project"),
		})
		if len(writers) != 2 || writers[0].OwnerSessionID != info.ID || writers[1].OwnerSessionID != "child" ||
			writers[1].Kind != "terminal" || writers[1].ID != terminal.TerminalID ||
			writers[1].PID != terminal.PID || !writers[1].StartedAt.Equal(now) {
			t.Fatalf("unexpected move writers: %+v", writers)
		}
	})
}

// IT-018. Admission compares names through metadata. The message and journal exclude credentials.
func TestInstanceMoveAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse an escaped secret before the move encodes a skill file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		skills := filepath.Join(dir, "skills")
		if err := os.Mkdir(skills, 0o700); err != nil {
			t.Fatal(err)
		}
		const body = `{"note":"private\u0026skill-data"}`
		if err := os.WriteFile(filepath.Join(skills, "input.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		d := moveDefinition{files: map[string][]byte{}}
		if err := d.readFiles(dir, 1024); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(redact.RegisterDynamicSecret("private&skill-data"))
		if err := d.readFiles(dir, 1024); instancemove.Code(err) != instancemove.Blocked {
			t.Fatalf("skill file with a secret = %v", err)
		}
	})
	t.Run("Should check the main project checkout once and repeat the check after freeze", func(t *testing.T) {
		t.Parallel()
		testProjectMoveCheckout(t, "")
	})
	t.Run(
		"Should check only the registered directory in a parent repository before and after freeze",
		func(t *testing.T) {
			t.Parallel()
			testProjectMoveCheckout(t, "package")
		},
	)
	t.Run("Should include only shared servers admitted to the main session", func(t *testing.T) {
		t.Parallel()
		manager := new(session.Manager)
		manager.SetMCPAuthorityResolver(sessionMCPAuthorityStub{servers: []string{"shared"}})
		auth := &nativeMCPAuthStatusProvider{status: tools.MCPAuthStatus{Status: "authenticated"}}
		boot := &bootState{sessions: manager, mcpAuthStatus: auth}
		boot.cfg.MCPServers = []config.MCPServer{
			{Name: "shared", SecretEnv: map[string]string{"TOKEN": "vault:mcp/shared/token"}},
			{Name: "other", SecretEnv: map[string]string{"TOKEN": "vault:mcp/other/token"}},
		}
		state := instanceMoveState{state: boot}
		res := globaldb.MoveResources{Main: "main"}
		var plan instancemove.Plan
		state.moveAccessNames(t.Context(), instancemove.Endpoint{}, &config.AgentDef{}, &res, &plan)
		if !slices.Equal(plan.Definition.MCPLogins, []string{"shared"}) ||
			!slices.Equal(plan.Definition.VaultNames, []string{"mcp/shared/token"}) || len(plan.Missing) != 0 {
			t.Fatalf("shared server plan = %+v", plan)
		}
	})
	t.Run("Should keep declared connections when the main session authority is unavailable", func(t *testing.T) {
		t.Parallel()
		state := instanceMoveState{
			state: &bootState{sessions: new(session.Manager), mcpAuthStatus: &nativeMCPAuthStatusProvider{}},
		}
		agent := config.AgentDef{MCPServers: []config.MCPServer{{Name: "declared"}}}
		res := globaldb.MoveResources{Main: "main"}
		var plan instancemove.Plan
		state.moveAccessNames(t.Context(), instancemove.Endpoint{}, &agent, &res, &plan)
		want := []instancemove.Item{{Code: "mcp_logins", Detail: "check_on_target"}}
		if !slices.Equal(plan.Definition.MCPLogins, []string{"declared"}) || !slices.Equal(plan.Missing, want) {
			t.Fatalf("incomplete authority plan = %+v", plan)
		}
	})
	ctx := t.Context()
	target := instancemove.Endpoint{ProfileID: "personal", WorkspaceID: "target"}
	auth := &nativeMCPAuthStatusProvider{status: tools.MCPAuthStatus{Status: "authenticated"}}
	state := instanceMoveState{state: &bootState{mcpAuthStatus: auth}}
	agent := config.AgentDef{
		SessionEnv: config.SessionEnv{"TOKEN": {Ref: "vault:sessions/present"}},
		MCPServers: []config.MCPServer{{
			Name: "linear", SecretHeaders: map[string]string{"Authorization": "vault:sessions/present"},
			Headers: map[string]string{"local": "source-secret"},
		}},
	}
	res := globaldb.MoveResources{VaultRefs: []string{"vault:automation/missing", "env:HOME"}}
	m := instancemove.Message{Operation: "admit"}
	var plan instancemove.Plan
	state.moveAccessNames(ctx, instancemove.Endpoint{}, &agent, &res, &plan)
	m.Definition = plan.Definition
	if !slices.Equal(m.Definition.VaultNames, []string{"automation/missing", "sessions/present"}) ||
		!slices.Equal(m.Definition.MCPLogins, []string{"linear"}) {
		t.Fatal("The request must contain only the referenced names.")
	}
	db := newExtensionSecretVaultFake()
	db.values["vault:sessions/present"] = "target-secret"
	journal := instancemove.Journal{
		Missing: missingMoveAccess(ctx, target, &m.Definition, db.GetMetadata, auth),
	}
	want := []instancemove.Item{{Code: "vault", Name: "automation/missing"}}
	if !slices.Equal(journal.Missing, want) || db.resolveCalls != 0 || db.metadataCalls != 2 ||
		auth.source.ProfileID != target.ProfileID || auth.source.WorkspaceID != target.WorkspaceID {
		t.Fatal("The destination must request only the absent entry and use metadata.")
	}
	for _, record := range []any{&m, &journal} {
		raw, err := json.Marshal(record)
		if err != nil || bytes.Contains(raw, []byte("source-secret")) || bytes.Contains(raw, []byte("target-secret")) {
			t.Fatal("A move record failed to encode without credentials.")
		}
	}
	auth.status.Status = "needs_login"
	want = append(want, instancemove.Item{Code: "mcp_logins", Name: "linear"})
	if !slices.Equal(missingMoveAccess(ctx, target, &m.Definition, db.GetMetadata, auth), want) {
		t.Fatal("The destination must list the server that needs a sign-in.")
	}
	unknown := missingMoveAccess(ctx, target, &m.Definition, nil, nil)
	if len(unknown) != 3 {
		t.Fatal("The destination must retain all unknown names.")
	}
	for _, item := range unknown {
		if item.Detail != "check_on_target" || item.Name == "" {
			t.Fatalf("unresolved item = %+v", item)
		}
	}
}

func testProjectMoveCheckout(t *testing.T, subdir string) {
	t.Helper()
	ctx := t.Context()
	root := t.TempDir()
	runner, err := worktree.NewRealGitRunner(10 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		if _, stderr, err := runner.Run(ctx, root, args...); err != nil {
			t.Fatalf("git %v: %v, %s", args, err, stderr)
		}
	}
	project := filepath.Join(root, subdir)
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	state, x := projectMoveFixture(t, project, runner)
	check := func(code string) {
		t.Helper()
		plan, err := state.Preflight(ctx, &x)
		if err != nil {
			t.Fatal(err)
		}
		if code == "" && len(plan.Blockers) == 0 {
			return
		}
		want := instancemove.Item{Code: code, Count: 1, SessionID: "source-main"}
		if len(plan.Blockers) != 1 || plan.Blockers[0] != want {
			t.Fatalf("project blockers = %+v, want %q", plan.Blockers, code)
		}
	}
	check("")
	git("init", "-b", "main")
	git("config", "user.name", "Move Test")
	git("config", "user.email", "move@example.test")
	git("config", "commit.gpgsign", "false")
	git("remote", "add", "origin", "https://example.test/project.git")
	file := filepath.Join(subdir, "project.txt")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if subdir != "" {
		write(file, "initial")
	}
	git("add", "-A")
	git("commit", "--allow-empty", "-m", "initial")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("branch", "--set-upstream-to=origin/main", "main")
	if subdir != "" {
		write("sibling.txt", "outside the registered project")
	}
	// CompozyOS writes this file in each registered project. It must not block the move.
	if _, err := workspace.EnsureIdentity(ctx, project); err != nil {
		t.Fatal(err)
	}
	check("")
	write(file, "local")
	check("uncommitted_work")
	git("add", file)
	git("commit", "-m", "local")
	check("unpushed_work")
	git("branch", "local-base", "HEAD")
	git("branch", "--set-upstream-to=local-base", "main")
	check("unpushed_work")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	check("")
	export := frozenProjectExport(t, state, &x)
	export("")
	write(file, "changed during freeze")
	export(instancemove.Blocked)
	git("add", file)
	git("commit", "-m", "late commit")
	git("update-ref", "refs/heads/local-base", "HEAD")
	export(instancemove.Blocked)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	export("")
}

func frozenProjectExport(t *testing.T, state *instanceMoveState, x *instancemove.Transfer) func(string) {
	t.Helper()
	ctx := t.Context()
	journal := &instancemove.Journal{Transfer: *x, Role: instancemove.Source, Phase: instancemove.Freeze, Attempt: 1}
	if err := state.repo.InsertMove(ctx, journal); err != nil {
		t.Fatal(err)
	}
	snap, err := state.repo.FreezeMove(ctx, x, "user")
	if err != nil {
		t.Fatal(err)
	}
	return func(want string) {
		t.Helper()
		payload, err := state.Export(ctx, x, snap)
		if instancemove.Code(err) != want || (len(payload.Data) == 0) != (want != "") {
			t.Fatalf("export after freeze = %v, %d bytes, want code %q", err, len(payload.Data), want)
		}
	}
}

func projectMoveFixture(
	t *testing.T, root string, runner worktree.GitRunner,
) (*instanceMoveState, instancemove.Transfer) {
	t.Helper()
	ctx := t.Context()
	db := openDaemonTestGlobalDB(t)
	home := testHomePaths(t)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	const project = "ws-move"
	if err := db.InsertWorkspace(ctx, workspace.Workspace{ID: project, Name: "move", RootDir: root,
		CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	resolver, err := workspace.NewResolver(db, workspace.WithHomePaths(home), workspace.WithProfileConfigLoader(
		func(string, string) (config.Config, error) { return config.DefaultWithHome(home), nil }))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := profile.NewManager(profile.WithStore(db), profile.WithHomePaths(home))
	if err != nil {
		t.Fatal(err)
	}
	manager, err := session.NewManager(session.WithHomePaths(home))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	trees := worktree.NewService(nil, runner)
	t.Cleanup(trees.Close)
	catalog := newResourceCatalog(cloneAgentDef)
	catalog.Replace(1, []resources.Record[config.AgentDef]{{
		Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
		Spec: config.AgentDef{
			Name: "reviewer", Kind: config.AgentKindAlwaysOn, Provider: "claude", Prompt: "Review work.",
		},
	}})
	// The second session shares the checkout. It is stopped, because running work is a blocker of its own.
	for id, status := range map[string]string{"source-main": "active", "another-session": "stopped"} {
		if err := db.RegisterSession(
			ctx,
			&store.SessionInfo{ID: id, ProfileID: store.DefaultProfileID, AgentName: "reviewer",
				Provider: "claude", RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: project, State: status,
				CreatedAt: now, UpdatedAt: now},
		); err != nil {
			t.Fatal(err)
		}
	}
	instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
		ProfileID:         store.DefaultProfileID,
		AgentName:         "reviewer",
		WorkspaceID:       project,
		PermissionCeiling: "{}",
		CreatedByKind:     "human",
	}, "source-main", 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx, `UPDATE sessions SET spend_instance_id=? WHERE id='another-session'`,
		instance.ID); err != nil {
		t.Fatal(err)
	}
	state := &instanceMoveState{repo: db.Instances(), state: &bootState{profiles: profiles, workspaceResolver: resolver,
		agentCatalog: catalog, agentMemory: agentmemory.NewStore(home.HomeDir), worktrees: trees, sessions: manager}}
	return state, instancemove.Transfer{MoveID: "move", InstanceID: instance.ID, AgentName: instance.AgentName,
		Generation: 1, MaxPayloadBytes: 1 << 20,
		Source: instancemove.Endpoint{ComputerID: "A", WorkspaceID: project, ProfileID: store.DefaultProfileID},
		Target: instancemove.Endpoint{ComputerID: "B", WorkspaceID: "target", ProfileID: store.DefaultProfileID}}
}
