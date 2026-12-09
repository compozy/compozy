//go:build integration

package extensionpkg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

const childTestExtension = "child-provider"

func TestHostAPIIntegrationChildSessionIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should create a provenance child and replay only the same scoped intent", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostTestParams(t, env, parent)
		created := mustCreateHostTestChild(t, env, t.Context(), params)
		info, err := env.sessions.Status(t.Context(), created.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		if !created.Created || created.ParentSessionID != parent || info.Lineage.ParentSessionID != parent ||
			info.Type != session.SessionTypeUser || info.Lineage.Kind != store.LineageKindProvenance ||
			info.Lineage.PermissionPolicy.ToolsMode != store.PermissionInherit || info.Name != params.Name ||
			info.Annotation == nil || *info.Annotation != store.SessionAnnotation(params.Annotation) {
			t.Fatalf("unexpected created session: result=%#v info=%#v", created, info)
		}
		replay := mustCreateHostTestChild(t, env, t.Context(), params)
		created.Created = false
		if replay != created {
			t.Fatalf("replay = %#v, want %#v", replay, created)
		}

		for _, conflict := range []extensioncontract.SessionsChildCreateParams{
			{InvocationID: params.InvocationID, Agent: "other", Annotation: params.Annotation},
			{InvocationID: childInvocation(t, env, t.Context(), childHostTestParent(t, env, store.DefaultProfileID)),
				Agent: params.Agent, Annotation: params.Annotation},
			{InvocationID: params.InvocationID, Agent: params.Agent, Annotation: params.Annotation,
				Worktree: &extensioncontract.SessionChildWorktree{ID: "different", Name: "other", Branch: "other", Base: "HEAD"}},
		} {
			_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", conflict)
			assertChildHostCode(t, err, "annotation_conflict")
		}

		profileCtx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey(childTestExtension, env.marketingID, ""))
		params.InvocationID = childInvocation(t, env, profileCtx, childHostTestParent(t, env, env.marketingID))
		other := mustCreateHostTestChild(t, env, profileCtx, params)
		if !other.Created || other.SessionID == created.SessionID {
			t.Fatalf("other profile result = %#v", other)
		}
	})

	t.Run("Should keep sessions create as a standalone system session", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		result, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/create",
			extensioncontract.SessionsCreateParams{Agent: "coder", Workspace: env.workspaceID})
		if err != nil {
			t.Fatal(err)
		}
		var created extensioncontract.SessionCreateResult
		decodeResult(t, result, &created)
		info, err := env.sessions.Status(t.Context(), created.SessionID)
		if err != nil || info.Type != session.SessionTypeSystem || info.Lineage.ParentSessionID != "" ||
			info.Annotation != nil {
			t.Fatalf("legacy create = %#v, %v", info, err)
		}
	})

	t.Run("Should distinguish sessionless, foreign, and finished invocations", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		params := childHostTestParams(t, env, "")
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "parent_required")

		params.InvocationID = "unknown"
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "invocation_not_found")
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		operatorID, finishOperator, err := env.handler.BeginExtensionToolCall(
			t.Context(), GlobalInstanceKey(childTestExtension), toolspkg.ExtensionToolCallRequest{
				SessionID: parent, Caller: toolspkg.ToolCaller{Kind: string(workspaceaccess.ActorHuman)},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer finishOperator()
		params.InvocationID = operatorID
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "parent_required")

		foreignID, finishForeign, err := env.handler.BeginExtensionToolCall(
			t.Context(), GlobalInstanceKey("different-provider"), toolspkg.ExtensionToolCallRequest{SessionID: parent},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer finishForeign()
		params.InvocationID = foreignID
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "invocation_not_found")

		id, finish, err := env.handler.BeginExtensionToolCall(
			t.Context(), GlobalInstanceKey(childTestExtension), toolspkg.ExtensionToolCallRequest{SessionID: parent},
		)
		if err != nil {
			t.Fatal(err)
		}
		finish()
		params.InvocationID = id
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "invocation_not_found")
		if rows := childHostTestRows(t, env); len(rows) != 0 {
			t.Fatalf("refused calls created children: %#v", rows)
		}
	})
}

func TestHostAPIIntegrationSessionAnnotationCAS(t *testing.T) {
	t.Parallel()

	t.Run("Should scope compare-and-set to the invocation and extension namespace", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		invocation := childInvocation(t, env, t.Context(), parent)
		first := &apicontract.SessionAnnotationPayload{
			Namespace: childTestExtension, Key: "one", Kind: "lead", Name: "lead",
		}
		params := extensioncontract.SessionsAnnotateParams{InvocationID: invocation, Annotation: first}
		mustAnnotateHostTestSession(t, env, parent, params)
		replacement := *first
		replacement.Key = "two"
		params.Annotation, params.ExpectKey = &replacement, new("wrong")
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/annotate", params)
		assertChildHostCode(t, err, "annotation_conflict")
		info, err := env.sessions.Status(t.Context(), parent)
		if err != nil || info.Annotation == nil || info.Annotation.Key != first.Key {
			t.Fatalf("mismatch changed annotation: %#v, %v", info, err)
		}
		params.ExpectKey = &first.Key
		mustAnnotateHostTestSession(t, env, parent, params)
		foreign := replacement
		foreign.Namespace = "foreign"
		params.Annotation = &foreign
		_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/annotate", params)
		assertChildHostCode(t, err, "capability_denied")

		env.grant(foreign.Namespace, []string{"sessions/annotate"}, nil)
		foreignInvocation, done, err := env.handler.BeginExtensionToolCall(
			t.Context(), GlobalInstanceKey(foreign.Namespace), toolspkg.ExtensionToolCallRequest{SessionID: parent},
		)
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		params.InvocationID, params.ExpectKey = foreignInvocation, &replacement.Key
		_, err = callChildHost(t, env, t.Context(), foreign.Namespace, "sessions/annotate", params)
		assertChildHostCode(t, err, "annotation_conflict")
		mustAnnotateHostTestSession(t, env, parent, extensioncontract.SessionsAnnotateParams{
			InvocationID: invocation, Clear: true, ExpectKey: &replacement.Key,
		})
		info, err = env.sessions.Status(t.Context(), parent)
		if err != nil || info.Annotation != nil {
			t.Fatalf("clear left annotation: %#v, %v", info, err)
		}
	})
}

func TestHostAPIIntegrationAnnotatedSessionPages(t *testing.T) {
	t.Parallel()

	t.Run("Should include archived sessions and mark only the last page complete", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostTestParams(t, env, parent)
		first := mustCreateHostTestChild(t, env, t.Context(), params)
		params.Annotation.Name = "second"
		second := mustCreateHostTestChild(t, env, t.Context(), params)
		events, err := env.sessions.Prompt(t.Context(), second.SessionID, "Record a turn before archiving")
		if err != nil {
			t.Fatal(err)
		}
		drainAgentEvents(events)
		if _, err := env.sessions.ArchiveWithStop(t.Context(), env.workspaceID, second.SessionID); err != nil {
			t.Fatal(err)
		}
		query := extensioncontract.SessionsListParams{
			Workspace: env.workspaceID,
			Archive:   "include",
			Limit:     1,
			Annotation: &extensioncontract.SessionAnnotationFilter{
				Namespace: childTestExtension,
				Key:       params.Annotation.Key,
			},
		}
		page := childHostListPage(t, env, query)
		if page.Complete || page.NextCursor == "" || len(page.Sessions) != 1 {
			t.Fatalf("first page = %#v", page)
		}
		query.Cursor = page.NextCursor
		last := childHostListPage(t, env, query)
		if !last.Complete || last.NextCursor != "" || len(last.Sessions) != 1 {
			t.Fatalf("last page = %#v", last)
		}
		items := map[string]extensioncontract.AnnotatedSessionSummary{
			page.Sessions[0].ID: page.Sessions[0], last.Sessions[0].ID: last.Sessions[0],
		}
		archived := items[second.SessionID]
		if active, ok := items[first.SessionID]; !ok || active.Archived || !archived.Archived {
			t.Fatalf("archive projection = %#v", items)
		}
		if archived.StoppedBy != "human" || archived.StopSeq != 1 || archived.Activity != "stopped" ||
			archived.Turn == nil || archived.Turn.ID == "" || archived.Turn.State != "completed" {
			t.Fatalf("archived annotation facts = %#v", archived)
		}
	})
}

func TestHostAPIIntegrationChildSessionParentCeilings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		mutate func(*session.Info)
	}{
		{"Should refuse a spawned parent", func(info *session.Info) { info.Type = session.SessionTypeSpawned }},
		{"Should refuse a coordinator parent", func(info *session.Info) { info.Type = session.SessionTypeCoordinator }},
		{"Should refuse a parent with a spawn budget", func(info *session.Info) {
			info.Lineage.SpawnBudget = store.SessionSpawnBudget{MaxChildren: 1}
		}},
		{"Should refuse an instance parent", func(info *session.Info) { info.InstanceID = "instance" }},
		{"Should refuse an enforced tool list", func(info *session.Info) {
			info.Lineage.PermissionPolicy.ToolsMode = store.PermissionList
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := newChildHostAPITestEnv(t, nil)
			parent := childHostTestParent(t, env, store.DefaultProfileID)
			env.handler.sessions = childTestCeilingManager{Manager: env.sessions, parent: parent, mutate: tc.mutate}
			params := childHostTestParams(t, env, parent)
			_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
			assertChildHostCode(t, err, "parent_policy_restricted")
			_, err = callChildHost(t, env, t.Context(), childTestExtension, "sessions/annotate",
				extensioncontract.SessionsAnnotateParams{
					InvocationID: params.InvocationID, Annotation: &params.Annotation, RequireChildEligible: true,
				})
			assertChildHostCode(t, err, "parent_policy_restricted")
			info, err := env.sessions.Status(t.Context(), parent)
			if err != nil || info.Annotation != nil {
				t.Fatalf("restricted parent annotation = %#v, error = %v", info, err)
			}
			if rows := childHostTestRows(t, env); len(rows) != 0 {
				t.Fatalf("restricted parent created children: %#v", rows)
			}
		})
	}
}

type childTestCeilingManager struct {
	*session.Manager
	parent string
	mutate func(*session.Info)
}

func (m childTestCeilingManager) Status(ctx context.Context, id string) (*session.Info, error) {
	info, err := m.Manager.Status(ctx, id)
	if err == nil && info != nil && id == m.parent {
		m.mutate(info)
	}
	return info, err
}

func newChildHostAPITestEnv(t *testing.T, trees *childHostTestTrees) *hostAPITestEnv {
	t.Helper()
	env := newHostAPITestEnv(t, func(cfg *hostAPITestEnvConfig) {
		if trees != nil {
			cfg.sessionOpts = append(cfg.sessionOpts, session.WithWorktreeResolver(trees))
		}
	})
	if trees == nil {
		WithHostAPISessionChildren(env.registry, env.sessions, nil)(env.handler)
	} else {
		trees.initialize(t, env)
		WithHostAPISessionChildren(env.registry, env.sessions, trees.service)(env.handler)
	}
	env.grant(
		childTestExtension,
		[]string{"sessions/children/create", "sessions/annotate", "sessions/list", "sessions/create"},
		nil,
	)
	return env
}

func childHostTestParent(t *testing.T, env *hostAPITestEnv, profileID string) string {
	t.Helper()
	info, err := env.sessions.CreateAccepted(t.Context(), &session.CreateAcceptedOpts{Session: session.CreateOpts{
		ProfileID: profileID, Workspace: env.workspaceID, AgentName: "coder", Type: session.SessionTypeUser,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return info.ID
}

func childHostTestParams(
	t *testing.T,
	env *hostAPITestEnv,
	sessionID string,
) extensioncontract.SessionsChildCreateParams {
	t.Helper()
	return extensioncontract.SessionsChildCreateParams{
		InvocationID: childInvocation(t, env, t.Context(), sessionID), Agent: "coder", Name: "Member",
		Annotation: apicontract.SessionAnnotationPayload{
			Namespace: childTestExtension, Key: "group", Kind: "member", Name: "member", Fold: true,
		},
	}
}

func childInvocation(t *testing.T, env *hostAPITestEnv, ctx context.Context, sessionID string) string {
	t.Helper()
	key, bound := hostAPIInstanceKeyFromContext(ctx)
	if !bound {
		key = GlobalInstanceKey(childTestExtension)
	}
	id, finish, err := env.handler.BeginExtensionToolCall(
		ctx,
		key,
		toolspkg.ExtensionToolCallRequest{SessionID: sessionID},
	)
	if err != nil || id == "" {
		t.Fatalf("track invocation = %q, %v", id, err)
	}
	t.Cleanup(finish)
	return id
}

func callChildHost(
	t *testing.T, env *hostAPITestEnv, ctx context.Context, extensionName, method string, params any,
) (any, error) {
	t.Helper()
	data, err := marshalParams(params)
	if err != nil {
		t.Fatal(err)
	}
	return env.handler.Handle(ctx, extensionName, method, data)
}

func assertChildHostCode(t *testing.T, err error, want string) {
	t.Helper()
	rpcErr, ok := errors.AsType[*subprocess.RPCError](err)
	if !ok {
		t.Fatalf("error = %v, want RPC error %q", err, want)
	}
	var data map[string]string
	decodeResult(t, rpcErr.Data, &data)
	if data["code"] != want {
		t.Fatalf("RPC error = %#v, want %q", rpcErr, want)
	}
}

func mustCreateHostTestChild(
	t *testing.T, env *hostAPITestEnv, ctx context.Context, params extensioncontract.SessionsChildCreateParams,
) extensioncontract.SessionsChildCreateResult {
	t.Helper()
	result, err := callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", params)
	if err != nil {
		t.Fatal(err)
	}
	var receipt extensioncontract.SessionsChildCreateResult
	decodeResult(t, result, &receipt)
	return receipt
}

func mustAnnotateHostTestSession(
	t *testing.T, env *hostAPITestEnv, sessionID string, params extensioncontract.SessionsAnnotateParams,
) {
	t.Helper()
	result, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/annotate", params)
	if err != nil {
		t.Fatal(err)
	}
	var annotated extensioncontract.SessionsAnnotateResult
	decodeResult(t, result, &annotated)
	if annotated.SessionID != sessionID || (annotated.Annotation == nil) != (params.Annotation == nil) ||
		(annotated.Annotation != nil && *annotated.Annotation != *params.Annotation) {
		t.Fatalf("annotation result = %#v, params = %#v", annotated, params)
	}
}

func childHostListPage(t *testing.T, env *hostAPITestEnv, params extensioncontract.SessionsListParams,
) extensioncontract.SessionsAnnotatedListResult {
	t.Helper()
	result, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/list", params)
	if err != nil {
		t.Fatal(err)
	}
	var page extensioncontract.SessionsAnnotatedListResult
	decodeResult(t, result, &page)
	return page
}

func childHostTestRows(t *testing.T, env *hostAPITestEnv) []store.SessionInfo {
	t.Helper()
	rows, err := env.registry.ListSessions(t.Context(), store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: env.workspaceID, Limit: 100,
		AnnotationFilter: &store.SessionAnnotationFilter{Namespace: childTestExtension},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestHostAPIIntegrationChildWorktreeProvisioning(t *testing.T) {
	t.Parallel()

	t.Run("Should pin caller HEAD and adopt the same checkout on retry", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostWorktreeParams(t, env, parent)

		base := trees.git(t, "rev-parse", "HEAD")
		adopted, err := trees.service.Create(t.Context(), env.workspaceID, worktree.CreateOptions{
			ID: params.Worktree.ID, Name: params.Worktree.Name, Branch: params.Worktree.Branch,
			BaseRef: base, ProfileID: store.DefaultProfileID,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"tracked.txt", "untracked.txt"} {
			if err := os.WriteFile(filepath.Join(trees.workspace.Root, name), []byte("dirty"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		created := mustCreateHostTestChild(t, env, t.Context(), params)
		if created.Worktree == nil || created.Worktree.Path != adopted.Path || created.Worktree.BaseCommit != base ||
			created.Worktree.Branch != params.Worktree.Branch || created.UncommittedInCaller != 2 {
			t.Fatalf("worktree receipt = %#v, worktree = %#v", created, created.Worktree)
		}
		if sha := trees.git(t, "rev-parse", params.Worktree.Branch); sha != base {
			t.Fatalf("member branch = %q, want %q", sha, base)
		}
		replay := mustCreateHostTestChild(t, env, t.Context(), params)
		if replay.Created || replay.SessionID != created.SessionID || replay.Worktree == nil ||
			*replay.Worktree != *created.Worktree || replay.UncommittedInCaller != created.UncommittedInCaller {
			t.Fatalf("worktree replay = %#v, worktree = %#v", replay, replay.Worktree)
		}
		if rows := childHostTestRows(t, env); len(rows) != 1 || rows[0].WorktreeID != adopted.ID {
			t.Fatalf("adopted checkout binding = %#v", rows)
		}
	})

	t.Run("Should create a new checkout from detached caller HEAD without copying changes", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostWorktreeParams(t, env, parent)
		trees.git(t, "switch", "--detach", "feature-x")
		base := trees.git(t, "rev-parse", "HEAD")
		for name, content := range map[string]string{"tracked.txt": "modified", "untracked.txt": "untracked"} {
			if err := os.WriteFile(filepath.Join(trees.workspace.Root, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		result := mustCreateHostTestChild(t, env, t.Context(), params)
		if result.Worktree == nil || result.Worktree.BaseCommit != base || result.UncommittedInCaller != 2 {
			t.Fatalf("new checkout = %#v, receipt = %#v", result.Worktree, result)
		}
		info, err := env.sessions.Status(t.Context(), result.SessionID)
		if err != nil || info.WorktreeID != result.Worktree.ID {
			t.Fatalf("new child binding = %#v, %v", info, err)
		}
		tracked, err := os.ReadFile(filepath.Join(result.Worktree.Path, "tracked.txt"))
		if err != nil || string(tracked) != "initial" {
			t.Fatalf("new checkout tracked file = %q, %v", tracked, err)
		}
		if _, err := os.Stat(filepath.Join(result.Worktree.Path, "untracked.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("untracked file copied to child checkout: %v", err)
		}
	})

	t.Run("Should refuse unavailable runtime before creating any artifacts", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		params.Runtime = &apicontract.PromptRuntimeSelectionPayload{Provider: "fake", Model: "unavailable-model"}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "runtime_unavailable")
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
	})

	t.Run("Should undo a new checkout and branch when logical acceptance fails", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		params := childHostWorktreeParams(t, env, childHostTestParent(t, env, store.DefaultProfileID))
		failure := errors.New("injected child accept failure")
		env.handler.sessions = childTestFailingAccept{Manager: env.sessions, err: failure}
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		if !errors.Is(err, failure) {
			t.Fatalf("create error = %v, want %v", err, failure)
		}
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
		env.handler.sessions = env.sessions
		created := mustCreateHostTestChild(t, env, t.Context(), params)
		if !created.Created || created.Worktree == nil || created.Worktree.ID != params.Worktree.ID {
			t.Fatalf("same ID could not retry after rollback: %#v", created)
		}
	})
}

type childTestFailingAccept struct {
	*session.Manager
	err error
}

func (m childTestFailingAccept) CreateAccepted(context.Context, *session.CreateAcceptedOpts) (*session.Info, error) {
	return nil, m.err
}

type childHostTestTrees struct {
	service   *worktree.Service
	runner    *worktree.RealGitRunner
	workspace worktree.Workspace
}

func (f *childHostTestTrees) initialize(t *testing.T, env *hostAPITestEnv) {
	t.Helper()
	var err error
	f.runner, err = worktree.NewRealGitRunner(0)
	if err != nil {
		t.Fatal(err)
	}
	f.workspace = worktree.Workspace{ID: env.workspaceID, Name: "fixture", Root: env.workspace.RootDir}
	f.git(t, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(f.workspace.Root, "tracked.txt"), []byte("initial"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.git(t, "add", "-A")
	f.git(t, "-c", "user.name=Host API Test", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false",
		"commit", "-m", "initial")
	f.git(t, "switch", "-c", "feature-x")
	f.git(t, "-c", "user.name=Host API Test", "-c", "user.email=fixture@example.com", "-c", "commit.gpgsign=false",
		"commit", "--allow-empty", "-m", "feature")
	f.service = worktree.NewService(env.registry.Worktrees, f.runner, worktree.WithWorkspaceResolver(f),
		worktree.WithConfig(compozyconfig.DefaultWorktreesConfig(), t.TempDir()))
	t.Cleanup(f.service.Close)
}

func (f *childHostTestTrees) git(t *testing.T, args ...string) string {
	t.Helper()
	out, stderr, err := f.runner.Run(t.Context(), f.workspace.Root, args...)
	if err != nil {
		t.Fatalf("git %v = %v: %s", args, err, stderr)
	}
	return strings.TrimSpace(string(out))
}

func (f *childHostTestTrees) ResolveWorktreeWorkspace(context.Context, string, string) (worktree.Workspace, error) {
	return f.workspace, nil
}

func (f *childHostTestTrees) ListWorktreeWorkspaces(context.Context) ([]worktree.Workspace, error) {
	return []worktree.Workspace{f.workspace}, nil
}

func (f *childHostTestTrees) ResolveSessionWorktree(
	ctx context.Context,
	workspaceID, ref string,
) (string, string, error) {
	item, err := f.service.Resolve(ctx, workspaceID, ref)
	if err != nil {
		return "", "", err
	}
	return item.ID, item.Path, nil
}

func childHostWorktreeParams(
	t *testing.T,
	env *hostAPITestEnv,
	parent string,
) extensioncontract.SessionsChildCreateParams {
	t.Helper()
	params := childHostTestParams(t, env, parent)
	params.Worktree = &extensioncontract.SessionChildWorktree{
		ID: "wt-child", Name: "child", Branch: "swarm/group/member", Base: "caller_head",
	}
	return params
}

func assertNoHostTestChildWorktree(
	t *testing.T, env *hostAPITestEnv, trees *childHostTestTrees, request *extensioncontract.SessionChildWorktree,
) {
	t.Helper()
	if rows := childHostTestRows(t, env); len(rows) != 0 {
		t.Fatalf("failed creation left sessions: %#v", rows)
	}
	if item, err := trees.service.Get(t.Context(), env.workspaceID, request.ID); !errors.Is(err, worktree.ErrNotFound) {
		t.Fatalf("failed creation left checkout: %#v, %v", item, err)
	}
	if branch := trees.git(t, "branch", "--list", request.Branch); branch != "" {
		t.Fatalf("failed creation left branch: %q", branch)
	}
	if checkouts := trees.git(t, "worktree", "list", "--porcelain"); strings.Contains(checkouts, request.Branch) {
		t.Fatalf("failed creation left a Git checkout: %q", checkouts)
	}
}
