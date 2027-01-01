//go:build integration

package extensionpkg

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/worktree"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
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
			info.Lineage.PermissionPolicy.Thaw().ToolsMode != store.PermissionInherit || info.Name != params.Name ||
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
		finished := *annotation
		finished.Outcome, finished.Left = store.SessionAnnotationOutcomeDelivered, 2
		params.Annotation, params.ExpectKey = &finished, &annotation.Key
		if _, err := callChildHost(t, env, ctx, childTestExtension, "sessions/annotate", params); err != nil {
			t.Fatalf("add the outcome to an owned annotation: %v", err)
		}
		info, err = env.sessions.Status(ctx, target)
		if err != nil || info.Annotation == nil || *info.Annotation != store.SessionAnnotation(finished) {
			t.Fatalf("annotation with an outcome = %#v, %v", info, err)
		}
		params.Annotation = nil
		params.Clear = true
		if _, err := callChildHost(t, env, ctx, childTestExtension, "sessions/annotate", params); err != nil {
			t.Fatalf("clear owned annotation: %v", err)
		}
	})
}

func TestHostAPIIntegrationAnnotatedSessionPages(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should keep live state and pending credentials and prefer an intentional stop to an old failure",
		func(t *testing.T) {
			t.Parallel()
			info := &session.Info{
				ID:                     "member",
				State:                  session.StateActive,
				Annotation:             &store.SessionAnnotation{Namespace: childTestExtension},
				PendingCredentialCount: 2,
				Failure:                &store.SessionFailure{Kind: "provider"},
			}
			if got := annotatedSessionSummary(
				info,
			); got.Pending.Credentials != 2 || got.State != session.StateActive ||
				got.Activity != "failed" {
				t.Fatal(got)
			}
			info.State = session.StateStopped
			for _, actor := range []string{"human", "agent_session", "extension:swarm"} {
				info.StopActor = actor
				if got := annotatedSessionSummary(info); got.Activity != "stopped" || got.LastProviderError != "" {
					t.Fatal(got)
				}
			}
		},
	)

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
			{
				changedPolicy := info.Lineage.PermissionPolicy.Thaw()
				changedPolicy.ToolsMode = store.PermissionList
				info.Lineage.PermissionPolicy = store.FreezePermissionPolicy(changedPolicy)
			}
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
	var data map[string]any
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

// IT-015 uses the host acceptance boundary, real managed worktrees and the durable budget ledger.
func TestHostAPIIntegrationInstanceChildren(t *testing.T) {
	t.Parallel()
	t.Run("Should block rotation until the lead publishes an outcome", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		env := newChildHostAPITestEnv(t, nil)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		repo := env.registry.Instances()
		a := apicontract.SessionAnnotationPayload{
			Namespace: childTestExtension,
			Key:       "team",
			Name:      "lead",
			Kind:      "lead",
		}
		params := extensioncontract.SessionsAnnotateParams{
			InvocationID:         childInvocation(t, env, ctx, parent),
			Annotation:           &a,
			RequireChildEligible: true,
		}
		for _, outcome := range []string{"", "finished"} {
			a.Outcome = outcome
			mustAnnotateHostTestSession(t, env, parent, params)
			blockers, err := repo.RotationBlockers(ctx, parent)
			if err != nil || slices.Contains(blockers, "open_swarm") != (outcome == "") {
				t.Fatalf("blockers: %v %v", blockers, err)
			}
			ready, err := repo.RotationPersistenceReady(ctx, parent)
			if err != nil || ready != (outcome != "") {
				t.Fatalf("rotation ready: %v %v", ready, err)
			}
			params.ExpectKey = &a.Key
		}
	})
	t.Run("Should refuse disabled teams and missing tools before provisioning", func(t *testing.T) {
		t.Parallel()
		trees := &childHostTestTrees{}
		env := newChildHostAPITestEnv(t, trees)
		parent := childHostTestParent(t, env, store.DefaultProfileID)
		ceiling := testChildCeiling(t, env, parent)
		params := childHostWorktreeParams(t, env, parent)
		ceiling.Swarm.Enabled = false
		_, err := callChildHost(t, env, t.Context(), childTestExtension, "sessions/children/create", params)
		assertChildHostCode(t, err, "instance_children_disabled")
		ceiling.Swarm.Enabled = true
		_, err = callChildHost(
			t,
			env,
			t.Context(),
			childTestExtension,
			"sessions/annotate",
			extensioncontract.SessionsAnnotateParams{
				InvocationID:         params.InvocationID,
				Annotation:           &params.Annotation,
				RequireChildEligible: true,
				RequiredChildTools:   []string{"missing"},
			},
		)
		assertChildHostCode(t, err, "instance_child_tools_denied")
		_, err = callChildHost(
			t,
			env,
			t.Context(),
			childTestExtension,
			"sessions/children/create",
			childHostTestParams(t, env, parent),
		)
		assertChildHostCode(t, err, "instance_child_needs_worktree")
		assertNoHostTestChildWorktree(t, env, trees, params.Worktree)
	})
	t.Run("Should admit one last member and replay its receipt after the budget pause", testLastInstanceSlot)
}

func testChildCeiling(t *testing.T, env *hostAPITestEnv, parent string) *session.InstanceCeiling {
	t.Helper()
	instance, err := env.registry.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID:         store.DefaultProfileID,
		WorkspaceID:       env.workspaceID,
		AgentName:         "coder",
		PermissionCeiling: "{}",
		CreatedByKind:     "human",
	}, parent, 10)
	if err != nil {
		t.Fatal(err)
	}
	main := &session.InstanceCeiling{InstanceID: instance.ID, Main: true, ActiveMain: true, ActiveMainID: parent,
		Swarm: compozyconfig.AlwaysOnSwarmConfig{Enabled: true, MaxLiveMembers: 1},
		Policy: store.SessionPermissionPolicy{
			ToolsMode:          store.PermissionList,
			Tools:              []string{"ext__swarm__read"},
			WorkspacePathsMode: store.PermissionList,
			WorkspacePaths:     []string{env.workspace.RootDir},
			MCPServersMode:     store.PermissionList,
		}}
	env.sessions.SetInstanceCeilingReader(func(ctx context.Context, id, _ string) (*session.InstanceCeiling, error) {
		if id == parent {
			copy := *main
			return &copy, nil
		}
		if id == "" {
			return nil, nil
		}
		caller, err := env.registry.Instances().InstanceCaller(ctx, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && caller.InstanceID == "") {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		child := *main
		child.Main, child.ActiveMain = false, false
		return &child, nil
	})
	return main
}

func testLastInstanceSlot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	trees := &childHostTestTrees{}
	env := newChildHostAPITestEnv(t, trees)
	parent := childHostTestParent(t, env, store.DefaultProfileID)
	main := testChildCeiling(t, env, parent)
	requests := []extensioncontract.SessionsChildCreateParams{
		childHostWorktreeParams(t, env, parent),
		childHostWorktreeParams(t, env, parent),
	}
	requests[1].Annotation.Name = "second"
	requests[1].Worktree.ID, requests[1].Worktree.Name = "wt-second", "second"
	requests[1].Worktree.Branch = "swarm/group/second"
	type answer struct {
		index  int
		result any
		err    error
	}
	results := make(chan answer, 2)
	for i, params := range requests {
		data, err := marshalParams(params)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			result, err := env.handler.Handle(ctx, childTestExtension, "sessions/children/create", data)
			results <- answer{i, result, err}
		}()
	}
	win, lose := <-results, <-results
	if win.err != nil {
		win, lose = lose, win
	}
	if win.err != nil {
		t.Fatal(win.err)
	}
	assertChildHostCode(t, lose.err, "instance_child_limit")
	if _, err := trees.service.Get(
		ctx,
		env.workspaceID,
		requests[lose.index].Worktree.ID,
	); !errors.Is(
		err,
		worktree.ErrNotFound,
	) {
		t.Fatalf("refusal left a checkout: %v", err)
	}
	var created extensioncontract.SessionsChildCreateResult
	decodeResult(t, win.result, &created)
	if rows := childHostTestRows(
		t,
		env,
	); len(rows) != 1 || rows[0].SpendInstanceID != main.InstanceID ||
		rows[0].InstanceID != "" {
		t.Fatalf("unexpected child ownership: %+v", rows)
	}
	info, err := env.sessions.Status(ctx, created.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	policy := info.Lineage.PermissionPolicy.Thaw()
	if policy.ToolsMode != store.PermissionList || !slices.Equal(policy.Tools, main.Policy.Tools) ||
		!policy.ConfinedToPaths() || len(policy.WorkspacePaths) != 2 || created.Worktree == nil ||
		!slices.Contains(policy.WorkspacePaths, created.Worktree.Path) {
		t.Fatalf("unexpected member policy: %+v", policy)
	}
	nested := childHostTestParams(t, env, created.SessionID)
	nested.Annotation.Name = "nested"
	_, err = callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", nested)
	assertChildHostCode(t, err, "instance_child_depth")
	checkMemberBudget(t, env, main.InstanceID, created.SessionID)
	_, err = callChildHost(t, env, ctx, childTestExtension, "sessions/children/create", requests[lose.index])
	assertChildHostCode(t, err, childBudgetCode)
	replay := mustCreateHostTestChild(t, env, ctx, requests[win.index])
	if replay.Created || replay.SessionID != created.SessionID {
		t.Fatalf("lost receipt: %+v", replay)
	}
}

func checkMemberBudget(t *testing.T, env *hostAPITestEnv, id, member string) {
	t.Helper()
	ctx := t.Context()
	repo := env.registry.Instances()
	tokens := int64(100)
	if err := repo.SetDailyBudgetLimits(ctx, id, agentinstance.DailyBudgetLimits{Tokens: &tokens}); err != nil {
		t.Fatal(err)
	}
	if err := env.sessions.CheckInstanceBudget(ctx, member); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	stats := store.TokenStatsUpdate{SessionID: member, AgentName: "coder", TurnID: "member-turn", TotalTokens: &tokens,
		CostStatus: "unknown", CostSource: "none", Turns: 1, UpdatedAt: now}
	daily := store.TokenUsageDailyUpdate{
		ProfileID:   store.DefaultProfileID,
		Day:         store.LocalDay(now),
		AgentName:   "coder",
		TotalTokens: &tokens,
		CostStatus:  "unknown",
		CostSource:  "none",
		Turns:       1,
		UpdatedAt:   now,
	}
	for _, want := range []bool{true, false} {
		accepted, err := env.registry.RecordTokenUsageOnce(ctx, stats, daily)
		if err != nil || accepted != want {
			t.Fatalf("receipt accepted: %v %v", accepted, err)
		}
	}
	usage, err := repo.ReadDailyBudgetUsage(ctx, id, now)
	if err != nil || usage.Tokens != tokens {
		t.Fatalf("usage: %+v %v", usage, err)
	}
	if err := env.sessions.CheckInstanceBudget(ctx, member); !errors.Is(err, store.ErrDailyBudgetTurnBlocked) {
		t.Fatalf("next turn: %v", err)
	}
}
