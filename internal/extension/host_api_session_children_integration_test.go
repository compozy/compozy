//go:build integration

package extensionpkg

import (
	"context"
	"errors"
	"os"
	"testing"

	apicontract "github.com/compozy/compozy/internal/api/contract"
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

	t.Run("Should refuse repair of an unrelated session in the bound workspace [IT-003]", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		target := childHostTestParent(t, env, store.DefaultProfileID)
		ctx := withHostAPIInstanceKey(t.Context(), ProfileInstanceKey(childTestExtension, store.DefaultProfileID, ""))
		annotation := &apicontract.SessionAnnotationPayload{
			Namespace: childTestExtension, Key: "group", Kind: "lead", Name: "lead",
		}
		params := extensioncontract.SessionsAnnotateParams{
			WorkspaceID: env.workspaceID, SessionID: target, Annotation: annotation,
		}
		_, err := callChildHost(t, env, ctx, childTestExtension, "sessions/annotate", params)
		assertChildHostCode(t, err, "capability_denied")
		info, err := env.sessions.Status(ctx, target)
		if err != nil || info.Annotation != nil {
			t.Fatalf("refused repair changed target: %#v, %v", info, err)
		}

		mustAnnotateHostTestSession(t, env, target, extensioncontract.SessionsAnnotateParams{
			InvocationID: childInvocation(t, env, t.Context(), target), Annotation: annotation,
		})
		params.Annotation = nil
		params.Clear = true
		params.ExpectKey = &annotation.Key
		if _, err := callChildHost(t, env, ctx, childTestExtension, "sessions/annotate", params); err != nil {
			t.Fatalf("clear owned annotation: %v", err)
		}
	})
}

func TestHostAPIIntegrationAnnotatedSessionPages(t *testing.T) {
	t.Parallel()

	t.Run("Should require a scoped bundled grant for the checkout", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		WithHostAPICheckoutResolver(trees)(env.handler)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostWorktreeParams(t, env, parent)
		child := mustCreateHostTestChild(t, env, t.Context(), params)
		if child.Worktree == nil {
			t.Fatal("missing child worktree")
		}
		query := extensioncontract.SessionsListParams{
			Workspace: env.workspaceID,
			Annotation: &extensioncontract.SessionAnnotationFilter{
				Namespace: childTestExtension, Key: params.Annotation.Key,
			},
		}
		expectRoot := func(page extensioncontract.SessionsAnnotatedListResult, want string) {
			t.Helper()
			if len(page.Sessions) != 1 || page.Sessions[0].ID != child.SessionID ||
				page.Sessions[0].ExecutionRoot != want {
				t.Fatalf("annotated sessions = %#v, want child with execution root %q", page.Sessions, want)
			}
		}
		expectRoot(childHostListPage(t, env, query), "")
		env.checker.Register(childTestExtension, SourceBundled, &Manifest{
			Permissions: PermissionsConfig{Requires: []string{"sessions/list"}},
		})
		expectRoot(childHostListPage(t, env, query), child.Worktree.Path)
		query.Annotation.Key = ""
		expectRoot(childHostListPage(t, env, query), "")
		query.Annotation.Key = params.Annotation.Key
		query.Workspace = ""
		result, err := env.callFromWorkspace(t, childTestExtension, "sessions/list", query)
		if err != nil {
			t.Fatal(err)
		}
		var page extensioncontract.SessionsAnnotatedListResult
		decodeResult(t, result, &page)
		expectRoot(page, "")
		query.Workspace = env.workspaceID
		if err := os.Rename(child.Worktree.Path, child.Worktree.Path+"-moved"); err != nil {
			t.Fatal(err)
		}
		expectRoot(childHostListPage(t, env, query), "")
	})

	t.Run("Should use the registered root for an annotated session without a worktree", func(t *testing.T) {
		t.Parallel()
		env := newChildHostAPITestEnv(t, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		params := childHostTestParams(t, env, parent)
		mustAnnotateHostTestSession(t, env, parent, extensioncontract.SessionsAnnotateParams{
			InvocationID: params.InvocationID, Annotation: &params.Annotation,
		})
		const grantID = "bundled-instance"
		env.checker.Register(grantID, SourceBundled, &Manifest{
			Permissions: PermissionsConfig{Requires: []string{"sessions/list"}},
		})
		ctx := withHostAPICapabilityGrantID(t.Context(), grantID)
		result, err := callChildHost(
			t,
			env,
			ctx,
			childTestExtension,
			"sessions/list",
			extensioncontract.SessionsListParams{
				Workspace: env.workspaceID,
				Annotation: &extensioncontract.SessionAnnotationFilter{
					Namespace: childTestExtension, Key: params.Annotation.Key,
				},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		var page extensioncontract.SessionsAnnotatedListResult
		decodeResult(t, result, &page)
		if len(page.Sessions) != 1 || page.Sessions[0].ExecutionRoot != env.workspace.RootDir {
			t.Fatalf("annotated sessions = %#v, want registered root", page.Sessions)
		}
	})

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

func (f *childHostTestTrees) ResolveSessionWorktreeForProfile(
	ctx context.Context, workspaceID, profileID, ref string,
) (string, string, error) {
	item, err := f.service.Get(ctx, workspaceID, ref)
	if err != nil {
		return "", "", err
	}
	if item.ProfileID != profileID || item.State != worktree.StateReady {
		return "", "", worktree.ErrNotFound
	}
	if _, err := os.Stat(item.Path); err != nil {
		return "", "", err
	}
	return item.ID, item.Path, nil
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
