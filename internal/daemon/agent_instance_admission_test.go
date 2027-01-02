package daemon

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type instanceAdmissionInputs struct {
	definition instanceDefinition
	caller     agentinstance.Caller
	reachErr   error
	session    store.SessionInfo
	policy     store.SessionPermissionPolicy
}

func (i *instanceAdmissionInputs) AdoptionSession(
	context.Context,
	string,
) (store.SessionInfo, store.SessionPermissionPolicy, error) {
	return i.session, i.policy, nil
}

func TestInstanceAdoptAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, kind, agent, profile, workspace, parent, grant, want string
		operator, wider                                            bool
	}{
		{name: "Should adopt an eligible root", kind: "always_on", agent: "coder", profile: "profile", workspace: "workspace", operator: true},
		{name: "Should reject agent adoption", want: "agent_instance_forbidden"},
		{name: "Should reject on demand adoption", kind: "on_demand", agent: "coder", profile: "profile", workspace: "workspace", operator: true, want: "agent_not_always_on"},
		{name: "Should reject child adoption", parent: "parent", operator: true, want: "session_not_root"},
		{name: "Should reject cross agent adoption", agent: "other", operator: true, want: "session_scope_mismatch"},
		{name: "Should reject cross profile adoption", agent: "coder", profile: "other", operator: true, want: "session_scope_mismatch"},
		{name: "Should reject cross workspace adoption", agent: "coder", profile: "profile", workspace: "other", operator: true, want: "session_scope_mismatch"},
		{name: "Should reject wider permissions", kind: "always_on", agent: "coder", profile: "profile", workspace: "workspace", operator: true, wider: true, want: "workspace_access_denied"},
		{name: "Should reject wider workspace grant", kind: "always_on", agent: "coder", profile: "profile", workspace: "workspace", operator: true, grant: "unrestricted", want: "workspace_access_denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := &instanceAdmissionInputs{
				definition: instanceDefinition{
					Kind:   tc.kind,
					Policy: store.SessionPermissionPolicy{Tools: []string{"read"}},
				},
				policy: store.SessionPermissionPolicy{
					Tools:                  []string{"read"},
					MaterializedTools:      true,
					MaterializedMCPServers: true,
				},
				session: store.SessionInfo{SessionType: "user", AgentName: tc.agent, ProfileID: tc.profile,
					WorkspaceID: tc.workspace, EffectiveWorkspaceAccess: tc.grant,
					Lineage: &store.SessionLineage{ParentSessionID: tc.parent}},
			}
			if tc.wider {
				inputs.policy.Tools = append(inputs.policy.Tools, "write")
			}
			admission := &instanceAdmission{definitions: inputs, sessions: inputs, reach: inputs}
			got, err := admission.ResolveAdopt(t.Context(), agentinstance.AdoptRequest{
				Agent: "coder", Profile: "profile", Workspace: "workspace",
				Actor: workspaceaccess.ActorRef{Operator: tc.operator}, SessionID: "candidate",
			})
			if tc.want != "" {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("adoption error = %v, want %s", err, tc.want)
				}
				return
			}
			if err != nil || got.AgentName != "coder" || got.WorkspaceID != "workspace" {
				t.Fatalf("adoption: %#v, %v", got, err)
			}
			var ceiling store.SessionPermissionPolicy
			if err := json.Unmarshal([]byte(got.PermissionCeiling), &ceiling); err != nil {
				t.Fatal(err)
			}
			if ceiling.MaterializedTools || ceiling.MaterializedMCPServers {
				t.Fatal("adoption retained mutable root provenance")
			}
		})
	}
}

func (i *instanceAdmissionInputs) InstanceDefinition(
	context.Context,
	string,
	string,
	string,
) (instanceDefinition, error) {
	return i.definition, nil
}
func (i *instanceAdmissionInputs) InstanceCaller(context.Context, string) (agentinstance.Caller, error) {
	return i.caller, nil
}

func (i *instanceAdmissionInputs) OriginatingInstanceID(context.Context, string) (string, error) {
	return i.caller.InstanceID, nil
}

func (i *instanceAdmissionInputs) AuthorizeInstanceWorkspace(
	context.Context,
	workspaceaccess.ActorRef,
	string,
	string,
) error {
	return i.reachErr
}

func TestInstanceCreateAdmission(t *testing.T) {
	t.Run(
		"Should persist a remote creator level and grant independently of the definition [UT-011]",
		func(t *testing.T) {
			t.Parallel()
			inputs := &instanceAdmissionInputs{
				definition: instanceDefinition{Kind: "always_on", Grant: workspaceaccess.Unrestricted},
			}
			admission := instanceAdmission{definitions: inputs, reach: inputs}
			scope := toolspkg.Scope{
				Operator: true,
				RemoteCaller: &toolspkg.RemoteCaller{
					ComputerID: "laptop",
					SessionID:  "creator",
					Ceiling: toolspkg.CallerCeiling{
						Level:           "approve-reads",
						WorkspaceAccess: workspaceaccess.Unrestricted,
					},
				},
			}
			actor, err := (&daemonNativeTools{}).nativeInstanceActor(t.Context(), scope)
			if err != nil {
				t.Fatal(err)
			}
			instance, err := admission.ResolveCreate(
				session.WithToolActor(t.Context(), scope),
				agentinstance.CreateRequest{Actor: actor, Agent: "coder", Profile: store.DefaultProfileID},
			)
			if err != nil {
				t.Fatal(err)
			}
			db := openDaemonTestGlobalDB(t)
			instance, created, err := db.Instances().AdmitCreate(t.Context(), instance, 10)
			if err != nil || !created {
				t.Fatalf("create instance: created=%v err=%v", created, err)
			}
			ceiling, err := instanceCeilingReader(db.Instances())(t.Context(), "main", instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			if ceiling == nil || ceiling.CreatorLevel != compozyconfig.PermissionModeApproveReads ||
				ceiling.Grant != workspaceaccess.Unrestricted {
				t.Fatalf("instance ceiling = %+v", ceiling)
			}
			var limits store.CreatorLimits
			if err := json.Unmarshal([]byte(instance.CreatorLimits), &limits); err != nil {
				t.Fatal(err)
			}
			if limits.Level != "approve-reads" || limits.WorkspaceAccess != workspaceaccess.Unrestricted ||
				instance.GrantCeiling != workspaceaccess.Unrestricted ||
				instance.CreatedByID != "cmp:laptop/creator" {
				t.Fatalf("unexpected instance authority: %+v", instance)
			}
		},
	)
	for _, tc := range []struct {
		name, workspace, wantGrant string
		operator                   bool
	}{
		{name: "Should deny unrestricted inheritance to agent created global instances"},
		{name: "Should deny unrestricted inheritance to agent created workspace instances", workspace: "workspace"},
		{name: "Should retain unrestricted for operator created global instances", operator: true, wantGrant: workspaceaccess.Unrestricted},
		{name: "Should restrict operator created workspace instances", operator: true, workspace: "workspace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := &instanceAdmissionInputs{
				definition: instanceDefinition{Kind: "always_on", Grant: workspaceaccess.Unrestricted},
				caller: agentinstance.Caller{
					AgentName: "coder",
					ProfileID: "profile",
					Grant:     workspaceaccess.Unrestricted,
				},
			}
			admission := &instanceAdmission{definitions: inputs, callers: inputs, reach: inputs}
			got, err := admission.ResolveCreate(t.Context(), agentinstance.CreateRequest{
				Agent:     "coder",
				Profile:   "profile",
				Workspace: tc.workspace,
				Actor: workspaceaccess.ActorRef{
					Kind:      workspaceaccess.ActorAgentSession,
					SessionID: "caller",
					Operator:  tc.operator,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.GrantCeiling != tc.wantGrant {
				t.Fatalf("grant = %q, want %q", got.GrantCeiling, tc.wantGrant)
			}
		})
	}

	denied := errors.New("workspace_access_denied")
	for _, tc := range []struct {
		name, kind, agent, profile string
		depth                      int
		reachErr, wantErr          error
	}{
		{"Should admit the same agent", "always_on", "coder", "profile", 0, nil, nil},
		{"Should reject on demand definitions", "on_demand", "coder", "profile", 0, nil, agentinstance.ErrNotAlwaysOn},
		{"Should reject another agent", "always_on", "other", "profile", 0, nil, agentinstance.ErrForbidden},
		{"Should reject another profile", "always_on", "coder", "other", 0, nil, agentinstance.ErrForbidden},
		{"Should reject depth one callers", "always_on", "coder", "profile", 1, nil, agentinstance.ErrDepth},
		{"Should reject callers below depth one", "always_on", "coder", "profile", 2, nil, agentinstance.ErrDepth},
		{"Should retain workspace denial", "always_on", "coder", "profile", 0, denied, denied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			narrow := store.SessionPermissionPolicy{
				Tools: []string{"read"}, Skills: []string{"review"},
				MCPServers: []string{"docs"}, WorkspacePaths: []string{"/project"},
			}
			inputs := &instanceAdmissionInputs{
				definition: instanceDefinition{
					Kind:  tc.kind,
					Grant: "unrestricted",
					Policy: store.SessionPermissionPolicy{
						Tools: []string{"read", "write"}, Skills: []string{"review", "deploy"},
						MCPServers: []string{"docs", "admin"}, WorkspacePaths: []string{"/project", "/other"},
					},
				},
				caller: agentinstance.Caller{AgentName: tc.agent, ProfileID: tc.profile,
					InstanceDepth: tc.depth, PermissionPolicy: narrow},
				reachErr: tc.reachErr,
			}
			admission := &instanceAdmission{definitions: inputs, callers: inputs, reach: inputs}
			var boundary agentinstance.Admission = admission
			got, err := boundary.ResolveCreate(t.Context(), agentinstance.CreateRequest{
				Agent: "coder", Profile: "profile", Workspace: "workspace",
				Actor: workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: "caller"},
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("admission error = %v, want %v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			var policy store.SessionPermissionPolicy
			if err := json.Unmarshal([]byte(got.PermissionCeiling), &policy); err != nil {
				t.Fatal(err)
			}
			wantPolicy := store.NormalizeSessionPermissionPolicy(narrow)
			wantPolicy.WorkspacePathsMode = store.PermissionList
			wantPolicy.MCPServersMode, wantPolicy.ToolsMode = store.PermissionList, store.PermissionList
			wantPolicy.AncestorMCPCeiling = new([]string{"docs"})
			if !reflect.DeepEqual(policy, wantPolicy) || got.GrantCeiling != "" || got.Depth != 1 {
				t.Fatalf("admission widened authority: %#v, policy %#v", got, policy)
			}
		})
	}
}

type nativeInstanceTargetStore struct {
	agentinstance.InstanceStore
	target agentinstance.Instance
}

var _ agentinstance.InstanceStore = nativeInstanceTargetStore{}

func (s nativeInstanceTargetStore) Get(context.Context, string) (agentinstance.Instance, error) {
	return s.target, nil
}

// List answers the one target row for the profiles the query names.
func (s nativeInstanceTargetStore) List(
	_ context.Context,
	query agentinstance.ListQuery,
) ([]agentinstance.Instance, error) {
	if (!query.AllProfiles && query.ProfileID != s.target.ProfileID) || query.AfterID != "" {
		return nil, nil
	}
	return []agentinstance.Instance{s.target}, nil
}

type nativeGoalHistory struct{ core.LoopService }

func (nativeGoalHistory) ListInstanceGoals(
	_ context.Context,
	id string,
	limit, offset int,
) ([]session.GoalSnapshot, error) {
	if id != "target" || limit != 2 || offset != 3 {
		return nil, fmt.Errorf("unexpected Goal page: %q %d %d", id, limit, offset)
	}
	return []session.GoalSnapshot{{InstanceID: id, GoalSessionID: "linked", Status: "complete", RunStatus: "done",
		Context: session.GoalContextSnapshot{State: "unknown"}}, {InstanceID: id}}, nil
}

func TestNativeInstanceAuthority(t *testing.T) {
	t.Run("Should page linked Goals only in the selected profile", func(t *testing.T) {
		t.Parallel()
		api := &core.AgentInstanceAPI{Store: nativeInstanceTargetStore{target: agentinstance.Instance{
			ID: "target", ProfileID: "profile", AgentName: "coder",
		}}}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return api },
			Loops:          func() core.LoopService { return nativeGoalHistory{} },
		}}
		req := toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceGoals,
			Input:  []byte(`{"id":"target","limit":1,"offset":3}`),
		}
		scope := toolspkg.Scope{Operator: true, ProfileID: "profile"}
		result, err := native.agentInstanceCall(t.Context(), scope, req)
		if err != nil {
			t.Fatal(err)
		}
		var page contract.AgentInstanceGoalsResponse
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Goals) != 1 || page.Goals[0].GoalSessionID != "linked" || page.NextOffset == nil ||
			*page.NextOffset != 4 {
			t.Fatalf("Goal page = %+v", page)
		}
		scope.ProfileID = "another"
		if _, err := native.agentInstanceCall(t.Context(), scope, req); !errors.Is(err, agentinstance.ErrNotFound) {
			t.Fatalf("foreign profile = %v", err)
		}
	})
	t.Run("Should read decision history and independent rules through instance authority", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(
			ctx,
			agentinstance.Instance{
				ProfileID:         store.DefaultProfileID,
				AgentName:         "coder",
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			1,
		)
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{registry: db}
		d := agentinstance.ActionDecision{
			SessionID:   "sess-review",
			InstanceID:  instance.ID,
			ToolID:      "compozy__terminal_exec",
			Subject:     "command:git push",
			Verdict:     "ask",
			DecidedBy:   "reviewer",
			Reason:      "token=cause-secret",
			Summary:     "git push password=example-secret",
			InputDigest: "hidden-hash",
		}
		if err := recordActionDecision(ctx, state, d); err != nil {
			t.Fatal(err)
		}
		if err := repo.SetAlwaysAsk(ctx, instance.ID, d.Subject, true); err != nil {
			t.Fatal(err)
		}
		if got, err := alwaysAsk(ctx, state, instance.ID, d.Subject); err != nil || !got {
			t.Fatalf("rule=%t %v", got, err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return &core.AgentInstanceAPI{Store: repo} },
		}, nativeApproveAllPolicyInputs())
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAgentInstanceDecisions, toolspkg.ToolIDAgentInstanceAlwaysAsk} {
			result, err := registry.Call(
				ctx,
				toolspkg.Scope{ProfileID: instance.ProfileID, Operator: true},
				toolspkg.CallRequest{
					ToolID: id, Input: []byte(`{"agent":"coder","workspace":"@user"}`),
				},
			)
			if err != nil || !bytes.Contains(result.Structured, []byte(d.Subject)) ||
				bytes.Contains(result.Structured, []byte("secret")) ||
				bytes.Contains(result.Structured, []byte("hidden-hash")) {
				t.Fatalf("decision projection for %s: %s, %v", id, result.Structured, err)
			}
		}
	})
	t.Run("Should read proposal kinds through instance report authority", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		repo := openDaemonTestGlobalDB(t).Instances()
		instance, _, err := repo.AdmitCreate(
			ctx,
			agentinstance.Instance{
				ProfileID:         store.DefaultProfileID,
				AgentName:         "coder",
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			1,
		)
		if err != nil {
			t.Fatal(err)
		}
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return &core.AgentInstanceAPI{Store: repo} },
		}, nativeApproveAllPolicyInputs())
		result, err := registry.Call(
			ctx,
			toolspkg.Scope{ProfileID: instance.ProfileID, Operator: true},
			toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentInstanceProposalKinds,
				Input:  []byte(`{"agent":"coder","workspace":"@user"}`),
			},
		)
		if err != nil || !bytes.Contains(result.Structured, []byte(`"kinds":[]`)) {
			t.Fatalf("proposal kinds = %s, %v", result.Structured, err)
		}
	})

	t.Run("Should restore the archived User instance by name and report a live replacement", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		repo := openDaemonTestGlobalDB(t).Instances()
		input := agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder",
			CreatedByKind: "human", PermissionCeiling: "{}"}
		first, _, err := repo.AdmitCreate(ctx, input, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Archive(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		admission := &instanceAdmission{definitions: &instanceAdmissionInputs{
			definition: instanceDefinition{Kind: compozyconfig.AgentKindAlwaysOn},
		}}
		service, err := agentinstance.NewService(agentinstance.WithStore(repo), agentinstance.WithAdmission(admission),
			agentinstance.WithActiveLimit(1), agentinstance.WithMainSessions(instanceMainSessions{}))
		if err != nil {
			t.Fatal(err)
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return &core.AgentInstanceAPI{Store: repo, Service: service} },
		}}
		scope := toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		request := toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceUnarchive,
			Input: []byte(`{"agent":"coder","workspace":"@user"}`)}
		for range 2 {
			result, err := native.agentInstanceCall(ctx, scope, request)
			if err != nil || !bytes.Contains(result.Structured, []byte(first.ID)) {
				t.Fatalf("unarchive = %s, %v", result.Structured, err)
			}
		}
		if _, err := repo.Archive(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		if _, created, err := repo.AdmitCreate(ctx, input, 1); err != nil || !created {
			t.Fatalf("replacement: created=%v, %v", created, err)
		}
		_, err = native.agentInstanceCall(ctx, scope, request)
		if conflict, ok := errors.AsType[*toolspkg.ToolError](err); !ok ||
			conflict.Code != "agent_instance_conflict" || conflict.HTTPStatus != 409 {
			t.Fatalf("restore conflict = %v", err)
		}
	})

	for _, tc := range []struct {
		id    toolspkg.ToolID
		input string
	}{
		{toolspkg.ToolIDAgentInstancePause, `{"id":"target"}`},
		{toolspkg.ToolIDAgentInstanceEnsureMain, `{"id":"target"}`},
		{toolspkg.ToolIDAgentInstanceChecks, `{"id":"target","enabled":false}`},
		{toolspkg.ToolIDAgentInstanceSkillAutoApprove, `{"id":"target","enabled":false}`},
		{toolspkg.ToolIDAgentInstanceCheck, `{"id":"target","dry_run":true}`},
	} {
		t.Run("Should retain foreign instance denial without approval for "+tc.id.String(), func(t *testing.T) {
			t.Parallel()
			api := &core.AgentInstanceAPI{
				Store: nativeInstanceTargetStore{
					target: agentinstance.Instance{ID: "target", AgentName: "coder", ProfileID: "profile"},
				},
				Authority: agentinstance.Authority{
					Callers: &instanceAdmissionInputs{
						caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
					},
				},
			}
			inputs := nativeApproveAllPolicyInputs()
			inputs.SystemPermissionMode = toolspkg.PermissionModeApproveReads
			inputs.ApprovalAvailable = false
			registry := newDaemonNativeRegistry(
				t,
				&daemonNativeToolsDeps{
					AgentInstances: func() *core.AgentInstanceAPI { return api },
					Sessions: &testutil.StubSessionManager{
						StatusFn: func(context.Context, string) (*session.Info, error) {
							return &session.Info{ID: "caller", ProfileID: "profile", AgentName: "coder"}, nil
						},
					},
				},
				inputs,
			)
			_, err := registry.Call(
				t.Context(),
				toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
				toolspkg.CallRequest{ToolID: tc.id, Input: []byte(tc.input)},
			)
			if !errors.Is(err, agentinstance.ErrForbidden) {
				t.Fatalf("foreign instance error=%v", err)
			}
		})
	}
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAgentInstanceUnarchive, toolspkg.ToolIDAgentInstanceArchive, toolspkg.ToolIDAgentInstanceCheck} {
		t.Run(
			"Should admit approve-all without a receipt and still enforce ownership for "+id.String(),
			func(t *testing.T) {
				t.Parallel()
				api := &core.AgentInstanceAPI{
					Store: nativeInstanceTargetStore{
						target: agentinstance.Instance{ID: "target", AgentName: "coder", ProfileID: "profile"},
					},
					Authority: agentinstance.Authority{
						Callers: &instanceAdmissionInputs{
							caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
						},
					},
				}
				native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
					AgentInstances: func() *core.AgentInstanceAPI { return api },
					Sessions: &testutil.StubSessionManager{
						StatusFn: func(context.Context, string) (*session.Info, error) {
							return &session.Info{EffectivePermissions: "approve-all"}, nil
						},
					},
				}}
				_, err := native.agentInstanceCall(
					t.Context(),
					toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
					toolspkg.CallRequest{ToolID: id, Input: []byte(`{"id":"target"}`)},
				)
				if !errors.Is(err, agentinstance.ErrForbidden) {
					t.Fatalf("ownership after approval admission: %v", err)
				}
			},
		)
	}

	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAgentInstanceCreate, toolspkg.ToolIDAgentInstanceUnarchive, toolspkg.ToolIDAgentInstanceArchive} {
		t.Run("Should require approval for "+id.String(), func(t *testing.T) {
			t.Parallel()
			native := &daemonNativeTools{
				deps: &daemonNativeToolsDeps{
					AgentInstances: func() *core.AgentInstanceAPI { return &core.AgentInstanceAPI{} },
				},
			}
			_, err := native.agentInstanceCall(
				t.Context(),
				toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
				toolspkg.CallRequest{ToolID: id, Input: []byte(`{}`)},
			)
			if !errors.Is(err, toolspkg.ErrToolApprovalRequired) {
				t.Fatalf("approval: %v", err)
			}
		})
	}
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDAgentInstancePause,
		toolspkg.ToolIDAgentInstanceResume,
		toolspkg.ToolIDAgentInstanceUnarchive,
		toolspkg.ToolIDAgentInstanceArchive,
		toolspkg.ToolIDAgentInstanceEnsureMain,
		toolspkg.ToolIDAgentInstanceClearMain,
		toolspkg.ToolIDAgentInstanceReports,
		toolspkg.ToolIDAgentInstanceDayCards,
		toolspkg.ToolIDAgentInstanceGoals,
		toolspkg.ToolIDAgentInstanceDecisions,
		toolspkg.ToolIDAgentInstanceAlwaysAsk,
		toolspkg.ToolIDAgentInstanceProposalKinds,
		toolspkg.ToolIDAgentInstanceGet,
		toolspkg.ToolIDAgentInstanceAway,
		toolspkg.ToolIDAgentInstanceSeen,
		toolspkg.ToolIDAgentInstanceCheckIns,
	} {
		t.Run("Should deny another instance through "+id.String(), func(t *testing.T) {
			t.Parallel()
			api := &core.AgentInstanceAPI{
				Store: nativeInstanceTargetStore{
					target: agentinstance.Instance{ID: "target", AgentName: "coder", ProfileID: "profile"},
				},
				Authority: agentinstance.Authority{
					Callers: &instanceAdmissionInputs{
						caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
					},
				},
			}
			native := &daemonNativeTools{
				deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
			}
			_, err := native.agentInstanceCall(
				t.Context(),
				toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
				toolspkg.CallRequest{ToolID: id, Input: []byte(`{"id":"target"}`), ApprovalGranted: true},
			)
			if !errors.Is(err, agentinstance.ErrForbidden) {
				t.Fatalf("authority: %v", err)
			}
		})
	}
}

// autoApproveTargetStore records skill auto-approve writes to its one target.
type autoApproveTargetStore struct {
	nativeInstanceTargetStore
	writes *[]bool
}

func (s autoApproveTargetStore) SetSkillAutoApprove(
	_ context.Context,
	_ string,
	enabled bool,
) (agentinstance.Instance, error) {
	*s.writes = append(*s.writes, enabled)
	target := s.target
	target.SkillAutoApprove = enabled
	return target, nil
}

// Invariant (IT-008): the native auto-approve tool bypasses the HTTP handler, so a non-operator
// scope turning it on gets skill_auto_approve_operator_only before the verb mapping and the setter,
// while the instance's own agent may turn it off, also under a narrowed tool policy.
// Owning layer: daemon native instance tools.
func TestNativeInstanceSkillAutoApprove(t *testing.T) {
	newAPI := func(writes *[]bool) *core.AgentInstanceAPI {
		return &core.AgentInstanceAPI{
			Store: autoApproveTargetStore{
				nativeInstanceTargetStore: nativeInstanceTargetStore{
					target: agentinstance.Instance{ID: "own", AgentName: "coder", ProfileID: "profile"},
				},
				writes: writes,
			},
			Authority: agentinstance.Authority{
				Callers: &instanceAdmissionInputs{
					caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
				},
			},
		}
	}
	agentScope := toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"}
	allowAll := func() *recordingNativeWorkspaceAccessPolicy {
		return &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
	}
	t.Run("Should refuse an agent turning it on and let it turn it off", func(t *testing.T) {
		t.Parallel()
		var writes []bool
		api := newAPI(&writes)
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return api }, WorkspaceAccess: allowAll(),
		}}
		_, err := native.agentInstanceCall(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceSkillAutoApprove, Input: []byte(`{"id":"own","enabled":true}`),
			ApprovalGranted: true,
		})
		toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
		if !errors.Is(err, agentinstance.ErrSkillAutoApproveOperatorOnly) || len(writes) != 0 || !ok ||
			toolErr.Code != "skill_auto_approve_operator_only" || toolErr.HTTPStatus != 403 ||
			toolErr.PublicMessage != "only an operator can turn on skill auto-approve" {
			t.Fatalf("agent on = %v, writes %v; want a 403 skill_auto_approve_operator_only tool error and no write",
				err, writes)
		}
		result, err := native.agentInstanceCall(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceSkillAutoApprove, Input: []byte(`{"id":"own","enabled":false}`),
		})
		if err != nil || !slices.Equal(writes, []bool{false}) ||
			!strings.Contains(string(result.Structured), `"skill_auto_approve":false`) {
			t.Fatalf("agent off = %s, %v, writes %v", result.Structured, err, writes)
		}
		operator := agentScope
		operator.Operator = true
		if _, err := native.agentInstanceCall(t.Context(), operator, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceSkillAutoApprove, Input: []byte(`{"id":"own","enabled":true}`),
		}); err != nil || !slices.Equal(writes, []bool{false, true}) {
			t.Fatalf("operator on = %v, writes %v", err, writes)
		}
	})
	t.Run("Should let a narrowed always-on session turn it off and never on", func(t *testing.T) {
		t.Parallel()
		var writes []bool
		api := newAPI(&writes)
		inputs := nativeApproveAllPolicyInputs()
		inputs.SystemPermissionMode = toolspkg.PermissionModeApproveReads
		inputs.ApprovalAvailable = false
		registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
			AgentInstances:  func() *core.AgentInstanceAPI { return api },
			WorkspaceAccess: allowAll(),
			Sessions: &testutil.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{ID: "caller", ProfileID: "profile", AgentName: "coder"}, nil
				},
			},
		}, inputs)
		if _, err := registry.Call(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceSkillAutoApprove, Input: []byte(`{"id":"own","enabled":false}`),
		}); err != nil || !slices.Equal(writes, []bool{false}) {
			t.Fatalf("narrowed off = %v, writes %v", err, writes)
		}
		if _, err := registry.Call(t.Context(), agentScope, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceSkillAutoApprove, Input: []byte(`{"id":"own","enabled":true}`),
		}); (!errors.Is(err, toolspkg.ErrToolApprovalRequired) && !errors.Is(err, toolspkg.ErrToolDenied)) ||
			!slices.Equal(writes, []bool{false}) {
			t.Fatalf("narrowed on = %v, writes %v; want a refusal and no write", err, writes)
		}
	})
}

func TestInstanceWorkspaceReach(t *testing.T) {
	t.Run("Should preserve the workspace denial code from the real admission boundary", func(t *testing.T) {
		t.Parallel()
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: false}}
		reach := instanceWorkspaceReach{policy: policy}
		err := reach.AuthorizeInstanceWorkspace(
			t.Context(),
			workspaceaccess.ActorRef{Kind: workspaceaccess.ActorAgentSession, SessionID: "caller"},
			"target",
			"profile",
		)
		if !errors.Is(err, agentinstance.ErrWorkspaceAccessDenied) {
			t.Fatalf("workspace denial: %v", err)
		}
		if policy.calls != 1 || policy.last.Seam != workspaceaccess.SeamSpawn {
			t.Fatalf("authorization request: %#v", policy.last)
		}
	})
}

func TestNativeInstanceAggregateQuery(t *testing.T) {
	t.Parallel()

	t.Run("Should admit an approve-all all-workspaces instance list under the real policy", func(t *testing.T) {
		t.Parallel()
		sessions := &testutil.StubSessionManager{StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			return &session.Info{
				ID: id, AgentName: "coder", WorkspaceID: "ws_00000000000000a1", ProfileID: "profile",
				State: session.StateActive, EffectivePermissions: string(workspaceaccess.ModeApproveAll),
			}, nil
		}}
		facts, err := newWorkspaceAccessModeSource(sessions)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := workspaceaccess.New(workspaceaccess.Deps{
			Facts: facts, Consent: newWorkspaceAccessConsentCache(),
			Audit: nativeSessionTargetAuditStub{}, Log: slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{WorkspaceAccess: policy}}
		input := nativeInstanceInput{AllWorkspaces: true}
		query, err := native.nativeInstanceQuery(
			t.Context(),
			toolspkg.Scope{
				SessionID: "caller", AgentName: "coder", ProfileID: "profile", WorkspaceID: "ws_00000000000000a1",
			},
			&input,
			workspaceaccess.ActorRef{
				Kind: workspaceaccess.ActorAgentSession, SessionID: "caller", WorkspaceID: "ws_00000000000000a1",
			},
			"list",
		)
		if err != nil || !query.AllWorkspaces {
			t.Fatalf("nativeInstanceQuery() = %#v, %v; want the aggregate admitted", query, err)
		}
	})
}

func TestNativeDayCardLimits(t *testing.T) {
	t.Parallel()
	for _, limit := range []int{0, 1, 90, 91, -1} {
		t.Run(fmt.Sprintf("Should bound the day card limit %d", limit), func(t *testing.T) {
			t.Parallel()
			input := nativeInstanceInput{Limit: limit}
			query, err := new(
				daemonNativeTools,
			).nativeInstanceQuery(t.Context(), toolspkg.Scope{}, &input, workspaceaccess.ActorRef{}, nativeInstanceActionDayCards)
			if limit < 0 || limit > 90 {
				if err == nil {
					t.Fatal("accepted an invalid limit")
				}
				return
			}
			want := limit
			if want == 0 {
				want = 14
			}
			if err != nil || query.Limit != want || input.Limit != want {
				t.Fatal(query, input.Limit, err)
			}
		})
	}
}

func TestNativeInstanceWorkspaceAuthority(t *testing.T) {
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDAgentInstancePause,
		toolspkg.ToolIDAgentInstanceResume,
		toolspkg.ToolIDAgentInstanceUnarchive,
		toolspkg.ToolIDAgentInstanceArchive,
		toolspkg.ToolIDAgentInstanceEnsureMain,
		toolspkg.ToolIDAgentInstanceReports,
		toolspkg.ToolIDAgentInstanceDayCards,
		toolspkg.ToolIDAgentInstanceGoals,
		toolspkg.ToolIDAgentInstanceDecisions,
		toolspkg.ToolIDAgentInstanceAlwaysAsk,
		toolspkg.ToolIDAgentInstanceProposalKinds,
		toolspkg.ToolIDAgentInstanceGet,
		toolspkg.ToolIDAgentInstanceCheckIns,
	} {
		t.Run("Should deny an unreachable owned instance through "+id.String(), func(t *testing.T) {
			t.Parallel()
			// This suite owns the workspace boundary. Use an agent-resumable
			// definition pause so the earlier instance authority admits resume.
			target := agentinstance.Instance{
				ID: "own", AgentName: "coder", ProfileID: "profile", WorkspaceID: "target",
				State: "paused", PauseReason: "definition_missing",
			}
			api := &core.AgentInstanceAPI{
				Store: nativeInstanceTargetStore{target: target},
				Authority: agentinstance.Authority{
					Callers: &instanceAdmissionInputs{
						caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
					},
				},
			}
			policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: false}}
			native := &daemonNativeTools{
				deps: &daemonNativeToolsDeps{
					AgentInstances:    func() *core.AgentInstanceAPI { return api },
					WorkspaceAccess:   policy,
					WorkspaceResolver: nativeTestWorkspaceService(t),
				},
			}
			_, err := native.agentInstanceCall(
				t.Context(),
				toolspkg.Scope{
					SessionID:   "caller",
					AgentName:   "coder",
					ProfileID:   "profile",
					WorkspaceID: "caller-workspace",
				},
				toolspkg.CallRequest{
					ToolID:          id,
					Input:           []byte(`{"id":"own","workspace":"target"}`),
					ApprovalGranted: true,
				},
			)
			if !errors.Is(err, agentinstance.ErrWorkspaceAccessDenied) {
				t.Fatalf("workspace authority: %v", err)
			}
			if policy.calls != 1 || policy.last.Seam != workspaceaccess.SeamTool {
				t.Fatalf("policy request: %#v", policy.last)
			}
		})
	}
	t.Run("Should refuse native resume after a manual pause", func(t *testing.T) {
		t.Parallel()
		api := &core.AgentInstanceAPI{
			Store: nativeInstanceTargetStore{
				target: agentinstance.Instance{
					ID:          "own",
					AgentName:   "coder",
					ProfileID:   "profile",
					State:       "paused",
					PauseReason: "manual",
				},
			},
			Authority: agentinstance.Authority{
				Callers: &instanceAdmissionInputs{
					caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
				},
			},
		}
		native := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
		}
		_, err := native.agentInstanceCall(
			t.Context(),
			toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceResume, Input: []byte(`{"id":"own"}`)},
		)
		if !errors.Is(err, agentinstance.ErrForbidden) {
			t.Fatalf("manual resume: %v", err)
		}
	})
}

func TestInstanceMainReadModel(t *testing.T) {
	for _, tc := range []struct {
		name string
		info session.Info
		want string
	}{
		{"Should show an idle main", session.Info{State: session.StateActive}, "idle"},
		{"Should show a starting main as unknown", session.Info{State: session.StateStarting}, "unknown"},
		{"Should show a failed main", session.Info{State: session.StateActive, Failure: &store.SessionFailure{}}, "failed"},
		{"Should keep a canceled main idle after a clean stop", session.Info{State: session.StateStopped, Failure: &store.SessionFailure{Kind: store.FailureCanceled}}, "idle"},
		{"Should wait for a password request", session.Info{State: session.StateActive, PendingCredentialCount: 1}, "waiting"},
		{"Should prioritize pending permission over failure", session.Info{State: session.StateActive, Failure: &store.SessionFailure{}, PendingPermissionCount: 1}, "waiting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			payload := contract.AgentInstancePayload{}
			projectInstanceMain(&payload, &tc.info)
			if payload.Activity != tc.want {
				t.Fatalf("activity=%q want %q", payload.Activity, tc.want)
			}
		})
	}

	t.Run("Should bound the latest activity to eighty characters on one line", func(t *testing.T) {
		t.Parallel()
		payload := contract.AgentInstancePayload{}
		info := &session.Info{
			Provider: "claude",
			State:    session.StateActive,
			Liveness: &store.SessionLivenessMeta{
				Activity: &store.SessionActivityMeta{
					TurnID:             "turn",
					LastActivityDetail: "  Working\n" + strings.Repeat("界", 90),
				},
			},
		}
		projectInstanceMain(&payload, info)
		if utf8.RuneCountInString(payload.Now) != 80 || strings.Contains(payload.Now, "\n") ||
			payload.Activity != "working" ||
			payload.Provider != "claude" {
			t.Fatalf("unexpected projection: %+v", payload)
		}
	})
	t.Run("Should clear stale activity when the main is idle", func(t *testing.T) {
		t.Parallel()
		payload := contract.AgentInstancePayload{Now: "stale"}
		projectInstanceMain(
			&payload,
			&session.Info{
				State: session.StateActive,
				Liveness: &store.SessionLivenessMeta{
					Activity: &store.SessionActivityMeta{LastActivityDetail: "old work"},
				},
			},
		)
		if payload.Now != "" {
			t.Fatalf("idle now = %q", payload.Now)
		}
	})

	t.Run("Should expose a pending interaction as waiting", func(t *testing.T) {
		t.Parallel()
		payload := contract.AgentInstancePayload{}
		projectInstanceMain(&payload, &session.Info{State: session.StateActive, PendingClarifyCount: 1})
		if payload.Activity != "waiting" {
			t.Fatalf("activity = %q", payload.Activity)
		}
	})
}

type rotationEligibilityFixture struct {
	staticLoopSessionEventReader
	info      *session.Info
	monitors  []monitor.Monitor
	ready     bool
	exhausted bool
}

func (f rotationEligibilityFixture) Status(context.Context, string) (*session.Info, error) {
	return f.info, nil
}
func (f rotationEligibilityFixture) List(string) []monitor.Monitor { return f.monitors }
func (f rotationEligibilityFixture) RotationAdmissionCount(context.Context, string) (int64, error) {
	return 7, nil
}
func (f rotationEligibilityFixture) RotationPersistenceReady(context.Context, string) (bool, error) {
	return f.ready, nil
}

func TestInstanceRotationEligibility(t *testing.T) {
	for _, tc := range []struct {
		name        string
		exhausted   bool
		used        int64
		unknown     bool
		compact     bool
		monitor     monitor.Status
		blocked     bool
		credentials int
		want        bool
	}{
		{name: "Should rotate only after real exhaustion", exhausted: true, used: 80, want: true},
		{name: "Should never rotate at high usage alone", used: 99},
		{name: "Should rotate exhausted sessions without usage telemetry", exhausted: true, unknown: true, want: true},
		{name: "Should rotate on exhaustion even if compaction is advertised", exhausted: true, used: 90, compact: true, want: true},
		{name: "Should wait for active monitors", exhausted: true, used: 90, monitor: monitor.StatusActive},
		{name: "Should wait for monitors retrying delivery", exhausted: true, used: 90, monitor: monitor.StatusDelivering},
		{name: "Should ignore completed monitor history", exhausted: true, used: 90, monitor: monitor.StatusFired, want: true},
		{name: "Should wait for password requests", exhausted: true, used: 90, credentials: 1},
		{name: "Should wait for persisted dependencies", exhausted: true, used: 90, blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			size := int64(100)
			f := rotationEligibilityFixture{
				info:      &session.Info{State: session.StateActive, PendingCredentialCount: tc.credentials},
				ready:     !tc.blocked,
				exhausted: tc.exhausted,
			}
			if !tc.unknown {
				f.events = []store.SessionEvent{
					managedGoalContextEvent(
						t,
						1,
						acp.AgentEvent{
							Type:  acp.EventTypeUsage,
							Usage: &acp.TokenUsage{ContextUsed: &tc.used, ContextSize: &size},
						},
					),
				}
			}
			if tc.compact {
				f.info.AdvertisedCommands = []store.SessionAdvertisedCommand{{Name: "compact"}}
			}
			if tc.monitor != "" {
				f.monitors = []monitor.Monitor{{Status: tc.monitor}}
			}
			r := instanceMainRotator{sessions: f, store: f, monitors: f, now: time.Now, reports: &rotationFlowFixture{}}
			got, err := r.Eligible(
				t.Context(),
				agentinstance.Instance{ID: "instance", MainSessionID: "main", State: "active"},
			)
			if err != nil || got.Eligible != tc.want || got.Publication.AdmissionCount != 7 {
				t.Fatalf("eligibility = %#v, %v", got, err)
			}
		})
	}
}

func (f rotationEligibilityFixture) SupersededSessions(context.Context, string) ([]string, error) {
	return nil, nil
}
func (f rotationEligibilityFixture) Stop(context.Context, string) error { return nil }

type rotationFlowFixture struct {
	rotationEligibilityFixture
	agentinstance.ReportStore
	startErr, publishErr, stopErr error
	published                     bool
	metadata                      []string
	stopped                       []string
	reports                       []agentinstance.ReportInput
}

func (f *rotationFlowFixture) StartSuccessor(context.Context, agentinstance.Instance, string) (string, error) {
	return "candidate", f.startErr
}
func (f *rotationFlowFixture) PublishRotation(context.Context, agentinstance.RotationPublication) error {
	if f.publishErr != nil {
		return f.publishErr
	}
	f.published = true
	return nil
}
func (f *rotationFlowFixture) PublishInstanceRotation(_ context.Context, _ string, publish func() error) error {
	return publish()
}
func (f *rotationFlowFixture) PublishRotationMetadata(_, _, oldID, nextID string) {
	if f.published && len(f.stopped) == 0 {
		f.metadata = append(f.metadata, oldID, nextID)
	}
}
func (f *rotationFlowFixture) RetireSession(_ string, publish func() error) error { return publish() }
func (f *rotationFlowFixture) Stop(_ context.Context, id string) error {
	f.stopped = append(f.stopped, id)
	return f.stopErr
}
func (f *rotationFlowFixture) SupersededSessions(context.Context, string) ([]string, error) {
	if f.published {
		return []string{"main"}, nil
	}
	return nil, nil
}

func (f *rotationFlowFixture) AppendReport(
	_ context.Context,
	_ string,
	input agentinstance.ReportInput,
) (agentinstance.Report, error) {
	if err := input.Validate(); err != nil {
		return agentinstance.Report{}, err
	}
	f.reports = append(f.reports, input)
	return agentinstance.Report{}, nil
}

func TestInstanceRotationFlow(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		start, publish, stop bool
	}{
		{name: "Should publish a successor and stop only the predecessor"},
		{name: "Should stop a failed candidate and report without publication", start: true},
		{name: "Should stop a candidate when publication is refused", publish: true},
		{name: "Should retain publication when predecessor cleanup fails", stop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &rotationFlowFixture{}
			failure := errors.New("injected boundary failure")
			if tc.start {
				f.startErr = failure
			}
			if tc.publish {
				f.publishErr = failure
			}
			if tc.stop {
				f.stopErr = failure
			}
			r := instanceMainRotator{
				sessions: f,
				store:    f,
				monitors: f,
				starter:  f,
				reports:  f,
				now:      func() time.Time { return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) },
			}
			var changes []agentinstance.Instance
			r.changed = func(instance agentinstance.Instance) {
				if !f.published || len(f.stopped) != 0 {
					t.Fatal("catalog change must follow publication and precede cleanup")
				}
				changes = append(changes, instance)
			}
			err := r.Rotate(
				t.Context(),
				agentinstance.Instance{ID: "instance", MainSessionID: "main"},
				agentinstance.RotationDecision{
					Eligible:    true,
					Publication: agentinstance.RotationPublication{InstanceID: "instance", PredecessorID: "main"},
				},
			)
			failed := tc.start || tc.publish || tc.stop
			if (err != nil) != failed {
				t.Fatalf("rotation error = %v", err)
			}
			wantPublished := !tc.start && !tc.publish
			if (wantPublished && !slices.Equal(f.metadata, []string{"main", "candidate"})) ||
				(!wantPublished && len(f.metadata) != 0) {
				t.Fatalf("metadata invalidations = %v, published=%v", f.metadata, wantPublished)
			}
			if wantPublished {
				if len(changes) != 1 || changes[0].ID != "instance" || changes[0].MainSessionID != "candidate" {
					t.Fatalf("catalog changes = %#v", changes)
				}
			} else if len(changes) != 0 {
				t.Fatalf("failed publication emitted catalog changes: %#v", changes)
			}
			wantStopped := "candidate"
			if wantPublished {
				wantStopped = "main"
			}
			if f.published != wantPublished || len(f.stopped) != 1 || f.stopped[0] != wantStopped {
				t.Fatalf("published %v stopped %v", f.published, f.stopped)
			}
			if wantPublished && len(f.reports) != 0 {
				t.Fatal("post-publication cleanup generated a pre-publication failure report")
			}
			if !wantPublished &&
				(len(f.reports) != 1 || f.reports[0].Kind != "rotation_failed" || f.reports[0].SourceKey != "rotation:failed:main") {
				t.Fatalf("failure reports = %v", f.reports)
			}
		})
	}
}

func (f rotationEligibilityFixture) RotationWaitingSince(
	_ context.Context,
	_, _ string,
	now time.Time,
) (time.Time, error) {
	return now, nil
}
func (f rotationEligibilityFixture) ClearRotationWait(context.Context, string, string) error {
	return nil
}

func TestInstanceRotationDeferral(t *testing.T) {
	t.Run("Should report blocking dependencies immediately and dedupe across reopen", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "rotation.db")
		db, err := globaldb.OpenGlobalDB(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.RegisterInstanceSession(
			t.Context(),
			new(store.SessionInfo{
				ID:            "main",
				ProfileID:     store.DefaultProfileID,
				AgentName:     "coder",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
				SessionType:   "user",
			}),
			instance.ID,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		instance, err = db.Instances().BindMain(t.Context(), instance.ID, "main")
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		r := instanceMainRotator{
			store:   db.Instances(),
			reports: db.InstanceReports(),
			now:     func() time.Time { return now },
		}
		if err := r.recordRotationDeferral(t.Context(), instance, false, []string{"queued_input"}); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		db, err = globaldb.OpenGlobalDB(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		r.store, r.reports = db.Instances(), db.InstanceReports()
		now = now.Add(time.Hour - time.Second)
		if err := r.recordRotationDeferral(t.Context(), instance, false, []string{"queued_input"}); err != nil {
			t.Fatal(err)
		}
		reports, err := db.InstanceReports().
			ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100})
		if err != nil || len(reports) != 1 || !strings.Contains(string(reports[0].Payload), "queued_input") {
			t.Fatalf("early reports = %v, %v", reports, err)
		}
		now = now.Add(time.Second)
		for range 2 {
			if err := r.recordRotationDeferral(t.Context(), instance, false, []string{"queued_input"}); err != nil {
				t.Fatal(err)
			}
		}
		reports, err = db.InstanceReports().
			ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100})
		if err != nil || len(reports) != 1 || reports[0].Kind != "rotation_deferred" {
			t.Fatalf("reports = %v, %v", reports, err)
		}
		if err := r.recordRotationDeferral(t.Context(), instance, true, nil); err != nil {
			t.Fatal(err)
		}
		since, err := db.Instances().RotationWaitingSince(t.Context(), instance.ID, "main", now)
		if err != nil || !since.Equal(now) {
			t.Fatalf("new waiting interval = %v, %v", since, err)
		}
	})
}

func TestNativeInstanceCheckIns(t *testing.T) {
	t.Run("Should apply evidence and time filters before the native page limit", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			AgentName:         "quiet-filter",
			ProfileID:         store.DefaultProfileID,
			CreatedByKind:     "human",
			PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct{ id, reason, at string }{
			{"older-match", "digest_empty", "2026-11-01T00:00:00.000000000Z"},
			{"newer-other", "digest_unchanged", "2026-11-02T00:00:00.000000000Z"},
		} {
			if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
			(id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at,sources_asked)
			VALUES (?,'','quiet-filter',?,'timer','skipped',?,?,'2026-11-03T00:00:00.000000000Z',1)`, row.id, instance.ID, row.reason, row.at); err != nil {
				t.Fatal(err)
			}
		}
		api := &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: db.Instances()},
		}
		native := &daemonNativeTools{
			deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
		}
		input, err := json.Marshal(
			nativeInstanceInput{ID: instance.ID, Limit: 1,
				QuietReason: "nothing_found",
				Evidence:    "unknown",
				Since:       "2026-11-01T00:00:00Z",
				Until:       "2026-11-02T00:00:00Z"},
		)
		if err != nil {
			t.Fatal(err)
		}
		result, err := native.agentInstanceCall(
			t.Context(),
			toolspkg.Scope{Operator: true, ProfileID: store.DefaultProfileID},
			toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceCheckIns, Input: input},
		)
		if err != nil {
			t.Fatal(err)
		}
		var body contract.AgentInstanceCheckInsResponse
		if err := json.Unmarshal(result.Structured, &body); err != nil {
			t.Fatal(err)
		}
		if len(body.CheckIns) != 1 || body.CheckIns[0].ID != "older-match" || body.CheckIns[0].Evidence != "unknown" ||
			body.CheckIns[0].CalledModel ||
			body.NextCursor != "" {
			t.Fatalf("native filtered checks: %#v", body)
		}
	})
	t.Run(
		"Should page persisted wake events through the native tool without leaking another instance",
		func(t *testing.T) {
			t.Parallel()
			db := openDaemonTestGlobalDB(t)
			var instances []agentinstance.Instance
			for _, agent := range []string{"coder", "reviewer"} {
				instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
					AgentName: agent, ProfileID: store.DefaultProfileID,
					CreatedByKind: "human", PermissionCeiling: "{}",
				}, 10)
				if err != nil {
					t.Fatal(err)
				}
				instances = append(instances, instance)
			}
			for index, id := range []string{"event-a", "event-b", "event-other"} {
				instance := instances[0]
				if index == 2 {
					instance = instances[1]
				}
				_, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_heartbeat_wake_events
				(id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at)
				VALUES (?,'',?,?,'timer','skipped','quiet','2026-11-01T00:00:00Z','2026-11-02T00:00:00Z')`,
					id, instance.AgentName, instance.ID)
				if err != nil {
					t.Fatal(err)
				}
			}
			api := &core.AgentInstanceAPI{
				Store:     db.Instances(),
				Authority: agentinstance.Authority{Callers: db.Instances()},
			}
			native := &daemonNativeTools{
				deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
			}
			cursor := ""
			for _, want := range []string{"event-b", "event-a"} {
				input, err := json.Marshal(nativeInstanceInput{ID: instances[0].ID, Limit: 1, Cursor: cursor})
				if err != nil {
					t.Fatal(err)
				}
				result, err := native.agentInstanceCall(t.Context(), toolspkg.Scope{
					Operator: true, ProfileID: store.DefaultProfileID,
				}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceCheckIns, Input: input})
				if err != nil {
					t.Fatal(err)
				}
				var body contract.AgentInstanceCheckInsResponse
				if err := json.Unmarshal(result.Structured, &body); err != nil {
					t.Fatal(err)
				}
				if len(body.CheckIns) != 1 || body.CheckIns[0].ID != want || body.CheckIns[0].Reason != "quiet" ||
					body.CheckIns[0].Result != "skipped" {
					t.Fatalf("native check-ins = %+v, want %s", body, want)
				}
				cursor = body.NextCursor
			}
			if cursor != "" {
				t.Fatalf("terminal cursor = %q", cursor)
			}
		},
	)
}

func TestInstanceDefinitionPaths(t *testing.T) {
	t.Run("Should retain every resolved workspace directory in the instance ceiling", func(t *testing.T) {
		t.Parallel()
		definitions, resolver := newInstanceDefinitionsFixture(t, nil)
		definition, err := definitions.InstanceDefinition(
			t.Context(),
			store.DefaultProfileID,
			"ws-instance-paths",
			"coder",
		)
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := resolver.ResolveForProfile(t.Context(), "ws-instance-paths", "default")
		if err != nil {
			t.Fatal(err)
		}
		want := store.NormalizeSessionPermissionPolicy(
			store.SessionPermissionPolicy{
				WorkspacePaths: append([]string{resolved.RootDir}, resolved.AdditionalDirs...),
			},
		)
		if len(want.WorkspacePaths) != 2 || !reflect.DeepEqual(definition.Policy.WorkspacePaths, want.WorkspacePaths) {
			t.Fatalf("definition paths = %v, want %v", definition.Policy.WorkspacePaths, want.WorkspacePaths)
		}
	})
	t.Run("Should read an instance whose definition saved an unsupported appearance [#1204]", func(t *testing.T) {
		t.Parallel()
		definitions, _ := newInstanceDefinitionsFixture(
			t,
			map[string]any{"version": 1, "avatar": "icon", "icon": "radar"},
		)
		payload := contract.AgentInstancePayload{}
		err := definitions.projectInstanceDefinition(
			t.Context(),
			agentinstance.Instance{
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-instance-paths",
				AgentName:   "coder",
			},
			&payload, nil,
		)
		if err != nil {
			t.Fatalf("projectInstanceDefinition() error = %v, want the default face", err)
		}
		if payload.ResolvedAppearance["avatar"] != "generated" || payload.ResolvedAppearance["seed"] != "coder" {
			t.Fatalf("resolved appearance = %#v, want the default generated face", payload.ResolvedAppearance)
		}
	})
	t.Run("Should keep a valid saved appearance in the instance projection", func(t *testing.T) {
		t.Parallel()
		definitions, _ := newInstanceDefinitionsFixture(
			t,
			map[string]any{"version": 1, "avatar": "icon", "icon": "compass", "color": "#123456"},
		)
		payload := contract.AgentInstancePayload{}
		err := definitions.projectInstanceDefinition(
			t.Context(),
			agentinstance.Instance{
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: "ws-instance-paths",
				AgentName:   "coder",
			},
			&payload, nil,
		)
		if err != nil {
			t.Fatalf("projectInstanceDefinition() error = %v", err)
		}
		if payload.ResolvedAppearance["avatar"] != "icon" || payload.ResolvedAppearance["icon"] != "compass" ||
			payload.ResolvedAppearance["color"] != "#123456" {
			t.Fatalf("resolved appearance = %#v, want the saved compass icon", payload.ResolvedAppearance)
		}
	})
}

// newInstanceDefinitionsFixture resolves workspace ws-instance-paths and answers every agent
// lookup with an always-on definition carrying the given appearance.
func newInstanceDefinitionsFixture(
	t *testing.T,
	appearance map[string]any,
) (instanceDefinitions, *workspacepkg.Resolver) {
	t.Helper()
	db := openDaemonTestGlobalDB(t)
	home := testHomePaths(t)
	root, additional := t.TempDir(), t.TempDir()
	now := time.Now().UTC()
	if err := db.InsertWorkspace(
		t.Context(),
		workspacepkg.Workspace{
			ID:             "ws-instance-paths",
			Name:           "instance-paths",
			RootDir:        root,
			AdditionalDirs: []string{additional},
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	); err != nil {
		t.Fatal(err)
	}
	resolver, err := workspacepkg.NewResolver(
		db,
		workspacepkg.WithHomePaths(home),
		workspacepkg.WithProfileConfigLoader(
			func(string, string) (compozyconfig.Config, error) { return compozyconfig.DefaultWithHome(home), nil },
		),
	)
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
	return instanceDefinitions{
		workspaces: resolver,
		profiles:   nativeProfileReaderStub{},
		sessions:   manager,
		agents: stubSessionCommandAgentResolver(
			func(name string, _ *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
				return compozyconfig.AgentDef{
					Name:       name,
					Kind:       "always_on",
					Provider:   "claude",
					Prompt:     "Review work.",
					Appearance: appearance,
				}, nil
			},
		),
	}, resolver
}

type blockedInstanceReconciliation struct {
	agentinstance.InstanceStore
	agentinstance.Admission
	agentinstance.MainSessionStarter
	agentinstance.ReconciliationSessions
	started chan struct{}
	stopped chan struct{}
}

func (b *blockedInstanceReconciliation) ReconciliationPage(
	ctx context.Context,
	_ string,
	_ int,
) ([]agentinstance.Instance, error) {
	close(b.started)
	<-ctx.Done()
	close(b.stopped)
	return nil, ctx.Err()
}

type monthlyRetryObserver struct {
	Observer
	reconciled []string
}

func (o *monthlyRetryObserver) WithDailyBudgetMutation(ctx context.Context, commit func(context.Context) error) error {
	return commit(ctx)
}

func (o *monthlyRetryObserver) ReconcileDailyBudgetInstance(_ context.Context, id string) error {
	o.reconciled = append(o.reconciled, id)
	return nil
}

func testPendingMonthlyLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
	cloneDaemonTestStoreSeed(t, path)
	now := time.Date(2026, time.March, 6, 12, 0, 0, 0, time.Local)
	clock := func() time.Time { return now }
	db, err := globaldb.OpenGlobalDB(ctx, path, globaldb.WithClock(clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
		AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.MarkUncertainDailyBudgetDay(ctx, instance.ID, "missing", now); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	observer := &monthlyRetryObserver{}
	state := &bootState{
		registry: db,
		observer: observer,
		cfg:      compozyconfig.DefaultWithHome(testHomePaths(t)),
		logger:   slog.New(slog.NewTextHandler(&logs, nil)),
	}
	d := &Daemon{now: clock}
	state.cfg.Agents.AlwaysOn.MonthlyTokenLimit = 100
	if err := d.configureBootMonthlyBudget(ctx, state); err != nil {
		t.Fatal(err)
	}
	pending := state.pendingMonthlyBudget.Load()
	if pending == nil || !strings.Contains(logs.String(), "Usage history is incomplete") {
		t.Fatalf("pending=%v logs=%s", pending, logs.String())
	}
	if err := state.retryMonthlyBudget(ctx, now); err != nil {
		t.Fatal(err)
	}
	status, err := db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, agentinstance.GlobalBudgetScope)
	if err != nil || status.Limits.Enabled() || !slices.Equal(observer.reconciled, []string{instance.ID}) {
		t.Fatalf("premature publish=%+v reconciled=%v error=%v", status, observer.reconciled, err)
	}
	now = now.AddDate(0, 1, 0)
	if err := state.retryMonthlyBudget(ctx, now); err != nil {
		t.Fatal(err)
	}
	status, err = db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, agentinstance.GlobalBudgetScope)
	if err != nil || status.Limits.Tokens != 100 || state.pendingMonthlyBudget.Load() != nil ||
		!slices.Equal(observer.reconciled, []string{instance.ID, instance.ID}) {
		t.Fatalf("rollover=%+v reconciled=%v error=%v", status, observer.reconciled, err)
	}
	if err := state.publishMonthlyBudget(ctx, agentinstance.MonthlyBudgetLimits{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := state.publishMonthlyBudget(ctx, pending.limits, pending); err != nil {
		t.Fatal(err)
	}
	status, err = db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, agentinstance.GlobalBudgetScope)
	if err != nil || status.Limits.Enabled() {
		t.Fatalf("stale retry=%+v error=%v", status, err)
	}
	state.cfg.Agents.AlwaysOn.MonthlyTokenLimit = -1
	if err := d.configureBootMonthlyBudget(ctx, state); err == nil {
		t.Fatal("boot accepted invalid limits")
	}
}

func TestInstanceMaintenanceWorker(t *testing.T) {
	t.Run("Should keep uncertain monthly limits pending at boot and retry next month", testPendingMonthlyLimit)
	t.Run("Should isolate blocked reconciliation and join it on shutdown", func(t *testing.T) {
		t.Parallel()
		boundary := &blockedInstanceReconciliation{started: make(chan struct{}), stopped: make(chan struct{})}
		service, err := agentinstance.NewService(
			agentinstance.WithStore(boundary),
			agentinstance.WithAdmission(boundary),
			agentinstance.WithMainSessions(boundary),
			agentinstance.WithActiveLimit(10),
		)
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{logger: slog.Default(), agentInstances: &core.AgentInstanceAPI{Service: service}}
		cleanup := &bootCleanup{}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := (&Daemon{}).bootInstanceMaintenance(ctx, state, cleanup, time.Hour); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			workers := workerShutdown{ctx: context.WithoutCancel(t.Context())}
			state.runtimeWorkers.stop(&workers)
			var errs []error
			workers.wait(&errs)
			if len(errs) > 0 {
				t.Error(errs)
			}
		})
		select {
		case <-boundary.started:
		case <-t.Context().Done():
			t.Fatal("maintenance did not start")
		}
		workers := workerShutdown{ctx: t.Context()}
		state.runtimeWorkers.stop(&workers)
		var errs []error
		workers.wait(&errs)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		select {
		case <-boundary.stopped:
		default:
			t.Fatal("shutdown did not join reconciliation")
		}
	})
}

func TestInstanceRotationRetry(t *testing.T) {
	t.Run("Should postpone failed rotation until the configured retry interval", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		used, size := int64(90), int64(100)
		f := &rotationFlowFixture{startErr: errors.New("start failed")}
		f.info = &session.Info{State: session.StateActive}
		f.ready = true
		f.exhausted = true
		f.events = []store.SessionEvent{
			managedGoalContextEvent(
				t,
				1,
				acp.AgentEvent{
					Type:  acp.EventTypeUsage,
					Usage: &acp.TokenUsage{ContextUsed: &used, ContextSize: &size},
				},
			),
		}
		r := instanceMainRotator{
			sessions:   f,
			store:      f,
			monitors:   f,
			starter:    f,
			reports:    f,
			now:        func() time.Time { return now },
			retryDelay: time.Minute,
		}
		instance := agentinstance.Instance{ID: "instance", MainSessionID: "main", State: "active"}
		if err := r.Rotate(t.Context(), instance, agentinstance.RotationDecision{}); err == nil {
			t.Fatal("missing startup error")
		}
		decision, err := r.Eligible(t.Context(), instance)
		if err != nil || decision.Eligible {
			t.Fatalf("early retry = %#v, %v", decision, err)
		}
		now = now.Add(time.Minute)
		decision, err = r.Eligible(t.Context(), instance)
		if err != nil || !decision.Eligible {
			t.Fatalf("due retry = %#v, %v", decision, err)
		}
	})
}

func TestBootAgentInstances(t *testing.T) {
	t.Run("Should notify only the instance owner without forwarding external fields", func(t *testing.T) {
		t.Parallel()
		manager := &nativeNotificationSessionManager{}
		owner := agentinstance.Instance{
			ID:            "instance",
			ProfileID:     "profile",
			WorkspaceID:   "workspace",
			MainSessionID: "main",
		}
		state := &bootState{sessions: manager, agentInstances: &core.AgentInstanceAPI{
			Store: nativeInstanceTargetStore{target: owner},
		}}
		held := contentscan.Item{InstanceID: owner.ID, SessionID: "untrusted", Source: "external", SourceRef: "private",
			Rule: "override", ContentRedacted: "hidden text", State: "held"}
		notifyHeldContent(t.Context(), state, held)
		held.State = "released"
		notifyHeldContent(t.Context(), state, held)
		if len(manager.requests) != 1 {
			t.Fatalf("notices = %d", len(manager.requests))
		}
		want := session.NotifyRequest{
			Kind: session.NotifyKindSuspiciousContent, SessionID: owner.MainSessionID, ProfileID: owner.ProfileID,
			WorkspaceID: owner.WorkspaceID, Title: "Check-in item needs review",
			Body: "Review the held item in Needs you before you give it to the agent.",
		}
		if manager.requests[0] != want {
			t.Fatalf("unexpected held item notice: %+v", manager.requests[0])
		}
	})

	t.Run("Should keep startup available when a paused instance project folder is missing", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		if err := db.InsertWorkspace(
			t.Context(),
			workspacepkg.Workspace{
				ID:        "missing",
				Name:      "missing",
				RootDir:   filepath.Join(t.TempDir(), "gone"),
				CreatedAt: now,
				UpdatedAt: now,
			},
		); err != nil {
			t.Fatal(err)
		}
		instance, _, err := db.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, WorkspaceID: "missing", CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(t.Context(), "UPDATE agent_instances SET state='paused', pause_reason='manual' WHERE id=?", instance.ID); err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(db, workspacepkg.WithHomePaths(home))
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
		var logs bytes.Buffer
		state := &bootState{
			sessions:          manager,
			registry:          db,
			workspaceResolver: resolver,
			profiles:          profiles,
			cfg:               compozyconfig.DefaultWithHome(home),
			logger:            slog.New(slog.NewTextHandler(&logs, nil)),
		}
		if err := (&Daemon{now: func() time.Time { return now }}).bootAgentInstances(t.Context(), state); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(logs.String(), instance.ID) {
			t.Fatalf("instance setup reconciled before server startup: %s", logs.String())
		}
		if err := reconcileBootInstances(t.Context(), state); err != nil {
			t.Fatal(err)
		}
		if state.deps.AgentInstances == nil || !strings.Contains(logs.String(), instance.ID) {
			t.Fatalf("missing API or reconciliation diagnostic: %s", logs.String())
		}
		got, err := db.Instances().Get(t.Context(), instance.ID)
		if err != nil || got.State != "paused" || got.PauseReason != "manual" {
			t.Fatalf("instance = %+v, %v", got, err)
		}
	})
	t.Run("Should keep startup and pause available when an instance report cannot publish", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		home := testHomePaths(t)
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.RegisterSession(t.Context(), new(store.SessionInfo{
			ProfileID: store.DefaultProfileID, ID: "sess-unloaded", AgentName: "coder",
			State: string(session.StateActive), RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt: now, UpdatedAt: now,
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(t.Context(),
			"UPDATE agent_instances SET state='paused', pause_reason='manual', main_session_id='sess-unloaded' WHERE id=?",
			instance.ID,
		); err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{
			SourceKey: "turn:unpublishable", Kind: "failure",
			Payload: []byte(`{"reason":"fatigue","detail":"Checks paused"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		resolver, err := workspacepkg.NewResolver(db, workspacepkg.WithHomePaths(home))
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
		var logs bytes.Buffer
		state := &bootState{
			sessions:          manager,
			registry:          db,
			workspaceResolver: resolver,
			profiles:          profiles,
			cfg:               compozyconfig.DefaultWithHome(home),
			logger:            slog.New(slog.NewTextHandler(&logs, nil)),
		}
		if err := (&Daemon{now: func() time.Time { return now }}).bootAgentInstances(t.Context(), state); err != nil {
			t.Fatalf("bootAgentInstances() error = %v", err)
		}
		if err := reconcileBootInstances(t.Context(), state); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logs.String(), "publish instance reports at startup") ||
			!strings.Contains(logs.String(), report.ID) {
			t.Fatalf("missing report publication diagnostic: %s", logs.String())
		}
		paused, err := db.Instances().Get(t.Context(), instance.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := state.agentInstances.Service.ApplyPause(t.Context(), paused); err != nil {
			t.Fatalf("ApplyPause() error = %v", err)
		}
		if !strings.Contains(logs.String(), "publish instance reports after pause") {
			t.Fatalf("missing pause publication diagnostic: %s", logs.String())
		}
		pending, err := db.InstanceReports().UnpublishedReports(t.Context(), "", 10)
		if err != nil || len(pending) != 1 || pending[0].Report.ID != report.ID {
			t.Fatalf("unpublished = %+v, %v", pending, err)
		}
	})
}

func TestInstanceMonitorReadModel(t *testing.T) {
	t.Run("Should expose untimed monitors and select the earliest timer", func(t *testing.T) {
		t.Parallel()
		payload := contract.AgentInstancePayload{}
		projectInstanceMonitors(
			&payload,
			[]monitor.Monitor{
				{Kind: monitor.KindTerminal, Status: monitor.StatusActive, Description: "inspect output"},
			},
		)
		if payload.NextWake == nil || payload.NextWake.Kind != "terminal" || payload.NextWake.At != "" {
			t.Fatalf("untimed = %+v", payload.NextWake)
		}
		early := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
		projectInstanceMonitors(&payload, []monitor.Monitor{
			{Kind: monitor.KindTimer, Status: monitor.StatusActive, DeadlineAt: early.Add(time.Hour)},
			{Kind: monitor.KindTimer, Status: monitor.StatusActive, DeadlineAt: early, Description: "follow up"},
			{Kind: monitor.KindTimer, Status: monitor.StatusFired, DeadlineAt: early.Add(-time.Hour)},
		})
		if payload.NextWake.At != early.Format(time.RFC3339Nano) || payload.NextWake.Description != "follow up" {
			t.Fatalf("timed = %+v", payload.NextWake)
		}
	})
}

func (f rotationEligibilityFixture) RotationDueSession(context.Context, string) (string, error) {
	if f.exhausted {
		return "main", nil
	}
	return "", nil
}
func (f rotationEligibilityFixture) RotationBlockers(context.Context, string) ([]string, error) {
	return []string{"queued_input"}, nil
}

func TestNativeAgentReadsAllProfiles(t *testing.T) {
	t.Parallel()
	// Invariant: native agent reads honor the resolved all-profiles lens or refuse it; none ignore it.
	foreign := agentinstance.Instance{ID: "target", AgentName: "coder", ProfileID: "foreign", State: "active"}
	native := &daemonNativeTools{deps: &daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI {
		return &core.AgentInstanceAPI{
			Store:    nativeInstanceTargetStore{target: foreign},
			Profiles: nativeInstanceProfileOwners{{ID: "foreign", Name: "foreign"}, {ID: "profile", Name: "home"}},
		}
	}}}
	operator := toolspkg.Scope{Operator: true, ProfileID: "profile"}
	aggregate := operator
	aggregate.AllProfiles = true

	t.Run("Should read another profile's instance with its owner label under all_profiles", func(t *testing.T) {
		t.Parallel()
		result, err := native.agentInstanceCall(t.Context(), aggregate, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceGet, Input: []byte(`{"id":"target"}`),
		})
		if err != nil {
			t.Fatalf("aggregate get: %v", err)
		}
		var body contract.AgentInstanceResponse
		if err := json.Unmarshal(result.Structured, &body); err != nil {
			t.Fatal(err)
		}
		if body.Instance.ProfileID != "foreign" || body.Instance.ProfileName != "foreign" {
			t.Fatalf("aggregate get = %+v", body.Instance)
		}
	})
	t.Run("Should keep another profile's instance hidden without all_profiles", func(t *testing.T) {
		t.Parallel()
		_, err := native.agentInstanceCall(t.Context(), operator, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceGet, Input: []byte(`{"id":"target"}`),
		})
		if !errors.Is(err, agentinstance.ErrNotFound) {
			t.Fatalf("scoped get error = %v, want not found", err)
		}
	})
	t.Run("Should list every profile under all_profiles", func(t *testing.T) {
		t.Parallel()
		input := nativeInstanceInput{}
		query, err := native.nativeInstanceQuery(t.Context(), aggregate, &input,
			workspaceaccess.ActorRef{Operator: true}, "list")
		if err != nil || !query.AllProfiles || query.ProfileID != "" {
			t.Fatalf("aggregate list query = %#v, %v", query, err)
		}
		result, err := native.agentInstanceCall(t.Context(), aggregate, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceList, Input: []byte(`{}`),
		})
		if err != nil {
			t.Fatalf("aggregate list: %v", err)
		}
		var page contract.AgentInstanceListResponse
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Instances) != 1 || page.Instances[0].ID != "target" ||
			page.Instances[0].ProfileName != "foreign" {
			t.Fatalf("aggregate list rows = %+v, want the foreign row labeled by its owner", page.Instances)
		}
	})
	t.Run("Should refuse all_profiles instead of ignoring it on agent definitions", func(t *testing.T) {
		t.Parallel()
		_, err := native.agentList(t.Context(), aggregate, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentList, Input: []byte(`{}`),
		})
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) || !strings.Contains(err.Error(), "one profile") {
			t.Fatalf("agent list aggregate error = %v, want a one-profile refusal", err)
		}
	})
	t.Run("Should refuse all_profiles instead of ignoring it on agent activity", func(t *testing.T) {
		t.Parallel()
		_, err := native.nativeAgentActivity(t.Context(), aggregate, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentActivity,
		}, nativeInstanceInput{Agent: "coder"}, workspaceaccess.ActorRef{Operator: true})
		if !errors.Is(err, toolspkg.ErrToolInvalidInput) || !strings.Contains(err.Error(), "one profile") {
			t.Fatalf("agent activity aggregate error = %v, want a one-profile refusal", err)
		}
	})
}

type nativeInstanceProfileOwners []profile.Profile

func (owners nativeInstanceProfileOwners) ListIdentities(context.Context) ([]profile.Profile, error) {
	return owners, nil
}

func TestNativeInstanceEnsureMainDryRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		exists bool
		byID   bool
		code   toolspkg.ErrorCode
	}{
		{name: "Should classify a missing named target as not found", code: toolspkg.ErrorCodeAgentInstanceNotFound},
		{name: "Should classify a missing explicit target as not found", byID: true, code: toolspkg.ErrorCodeAgentInstanceNotFound},
		{name: "Should reject unsupported dry run without starting a main", exists: true, code: toolspkg.ErrorCodeInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openDaemonTestGlobalDB(t)
			id := "ainst-missing"
			if tc.exists {
				instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
					ProfileID: store.DefaultProfileID, AgentName: "coder",
					PermissionCeiling: "{}", CreatedByKind: "human",
				}, 10)
				if err != nil {
					t.Fatal(err)
				}
				id = instance.ID
			}
			api := &core.AgentInstanceAPI{Store: db.Instances()}
			registry := newDaemonNativeRegistry(t, &daemonNativeToolsDeps{
				AgentInstances: func() *core.AgentInstanceAPI { return api },
			}, nativeApproveAllPolicyInputs())
			input := map[string]any{"agent": "coder", "dry_run": true}
			if tc.byID || tc.exists {
				input["id"] = id
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			_, err = registry.Call(t.Context(), toolspkg.Scope{
				Operator: true, ProfileID: store.DefaultProfileID,
			}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceEnsureMain, Input: raw})
			toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || toolErr.Code != tc.code {
				t.Fatalf("ensure main error = %v, want %s", err, tc.code)
			}
			if tc.exists {
				instance, err := db.Instances().Get(t.Context(), id)
				if err != nil || instance.MainSessionID != "" {
					t.Fatalf("dry run changed instance: %+v, %v", instance, err)
				}
			} else if !errors.Is(err, agentinstance.ErrNotFound) {
				t.Fatalf("missing target lost error identity: %v", err)
			}
		})
	}
}

// Invariant: clearing an instance main is an operator recovery. It clears exactly the instance's
// main session and keeps the instance record; agent sessions, dry runs and instances without a
// main are refused before any session is touched.
// Owner: daemon native instance tools; canonical suite: agent_instance_admission_test.go.
func TestNativeInstanceClearMain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		operator bool
		main     string
		input    string
		wantCode toolspkg.ErrorCode
		wantErr  error
		cleared  string
	}{
		{
			name: "Should clear the main session for the operator", operator: true,
			main: "sess-main", input: `{"id":"target"}`, cleared: "sess-main",
		},
		{
			name: "Should refuse the instance's own agent session",
			main: "sess-main", input: `{"id":"target"}`, wantErr: agentinstance.ErrForbidden,
		},
		{
			name: "Should reject a dry run without clearing", operator: true,
			main: "sess-main", input: `{"id":"target","dry_run":true}`, wantCode: toolspkg.ErrorCodeInvalidInput,
		},
		{
			name: "Should reject an instance without a main session", operator: true,
			input: `{"id":"target"}`, wantCode: toolspkg.ErrorCodeInvalidInput,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cleared := ""
			api := &core.AgentInstanceAPI{
				Store: nativeInstanceTargetStore{target: agentinstance.Instance{
					ID: "target", AgentName: "coder", ProfileID: "profile", MainSessionID: tc.main,
				}},
				Authority: agentinstance.Authority{Callers: &instanceAdmissionInputs{
					caller: agentinstance.Caller{InstanceID: "target", AgentName: "coder", ProfileID: "profile"},
				}},
			}
			native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
				AgentInstances: func() *core.AgentInstanceAPI { return api },
				Sessions: &testutil.StubSessionManager{
					// Full access of the caller must not open an operator action.
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						return &session.Info{
							ID: id, AgentName: "coder", ProfileID: "profile",
							EffectivePermissions: string(toolspkg.PermissionModeApproveAll),
						}, nil
					},
					ClearFn: func(_ context.Context, id string) (*session.Session, error) {
						cleared = id
						return &session.Session{ID: id}, nil
					},
				},
			}}
			_, err := native.agentInstanceCall(
				t.Context(),
				toolspkg.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile", Operator: tc.operator},
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceClearMain, Input: []byte(tc.input)},
			)
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("clear main error = %v, want %v", err, tc.wantErr)
				}
			case tc.wantCode != "":
				toolErr, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || toolErr.Code != tc.wantCode {
					t.Fatalf("clear main error = %v, want %s", err, tc.wantCode)
				}
			case err != nil:
				t.Fatalf("clear main error = %v", err)
			}
			if cleared != tc.cleared {
				t.Fatalf("cleared session = %q, want %q", cleared, tc.cleared)
			}
		})
	}
}

func TestNativeInstanceListCapacity(t *testing.T) {
	t.Run("Should retain profile capacity when the caller agent has no visible instances", func(t *testing.T) {
		t.Parallel()
		db := openDaemonTestGlobalDB(t)
		_, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder",
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		api := &core.AgentInstanceAPI{
			Store: db.Instances(), CountActive: db.Instances().CountActive, MaxActiveInstances: 10,
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{
			AgentInstances: func() *core.AgentInstanceAPI { return api },
		}}
		result, err := native.agentInstanceCall(t.Context(), toolspkg.Scope{
			ProfileID: store.DefaultProfileID, AgentName: "reviewer",
		}, toolspkg.CallRequest{ToolID: toolspkg.ToolIDAgentInstanceList, Input: []byte("{}")})
		if err != nil {
			t.Fatal(err)
		}
		var page contract.AgentInstanceListResponse
		if err := json.Unmarshal(result.Structured, &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Instances) != 0 || page.ActiveCount != 1 || page.MaxActiveInstances != 10 {
			t.Fatalf("filtered list capacity = %+v", page)
		}
	})
}

// The upgrade notice uses the level that each agent would receive at launch.
func TestAgentReachUpgradeEligibility(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		agent compozyconfig.AgentDef
		want  bool
	}{
		{name: "Should use the always-on default", agent: compozyconfig.AgentDef{Kind: compozyconfig.AgentKindAlwaysOn}},
		{name: "Should detect explicit full access", agent: compozyconfig.AgentDef{Kind: compozyconfig.AgentKindAlwaysOn, Permissions: "approve-all"}, want: true},
		{name: "Should use the default level for an on-demand agent", want: true},
		{name: "Should omit a lower explicit level", agent: compozyconfig.AgentDef{Permissions: "approve-reads"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := &bootState{agentCatalog: newResourceCatalog(cloneAgentDef)}
			state.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
			state.agentCatalog.Replace(1, []resources.Record[compozyconfig.AgentDef]{{Spec: tc.agent}})
			if got := state.hasFullAccessAgent(); got != tc.want {
				t.Fatalf("eligible = %t, want %t", got, tc.want)
			}
		})
	}
}

// Invariant: authored instance ceilings retain intent across later scope changes.
// Owner: instance definition/admission; canonical suite: instance admission (UT-100/101).
func TestInstancePermissionIntent(t *testing.T) {
	t.Parallel()
	for _, named := range []bool{false, true} {
		name := "Should inherit newly added MCP servers at the next occurrence [UT-100]"
		if named {
			name = "Should retain an authored MCP list [UT-101]"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			definitions, _ := newInstanceDefinitionsFixture(t, nil)
			definitions.agents = stubSessionCommandAgentResolver(
				func(name string, _ *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error) {
					agent := compozyconfig.AgentDef{
						Name:     name,
						Kind:     "always_on",
						Provider: "claude",
						Prompt:   "Review work.",
					}
					if named {
						agent.MCPServers = []compozyconfig.MCPServer{{Name: "linear", Command: "test"}}
					}
					return agent, nil
				},
			)
			admission := &instanceAdmission{definitions: definitions, reach: &instanceAdmissionInputs{}}
			instance, err := admission.ResolveCreate(t.Context(), agentinstance.CreateRequest{
				Agent:     "coder",
				Profile:   store.DefaultProfileID,
				Workspace: "ws-instance-paths",
				Actor:     workspaceaccess.ActorRef{Operator: true},
			})
			if err != nil {
				t.Fatal(err)
			}
			var policy store.SessionPermissionPolicy
			if err := json.Unmarshal([]byte(instance.PermissionCeiling), &policy); err != nil {
				t.Fatal(err)
			}
			want := store.PermissionInherit
			if named {
				want = store.PermissionList
			}
			if policy.ConfinedToPaths() || policy.MCPServersMode != want ||
				policy.ToolsMode != store.PermissionInherit {
				t.Fatalf("ceiling intent=%+v", policy)
			}
			cfg := testConfig(t, testHomePaths(t))
			cfg.Tools.Policy.ExternalDefault = "enabled"
			cfg.MCPServers = []compozyconfig.MCPServer{{Name: "linear", Command: "test"}}
			resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{Config: &cfg})
			if err != nil {
				t.Fatal(err)
			}
			ctx := session.WithMCPAuthoritySession(
				t.Context(),
				&session.Info{ID: "occurrence", Type: session.SessionTypeSystem,
					Lineage: &store.SessionLineage{PermissionPolicy: store.FreezePermissionPolicy(policy)}},
			)
			first, err := resolver.EffectiveMCPAuthority(ctx, "occurrence")
			if err != nil || !reflect.DeepEqual(first.MCPServers, []string{"linear"}) {
				t.Fatalf("initial occurrence=%+v, %v", first, err)
			}
			cfg.MCPServers = append(cfg.MCPServers, compozyconfig.MCPServer{Name: "sentry", Command: "test"})
			later, err := resolver.EffectiveMCPAuthority(ctx, "occurrence")
			wantNames := []string{"linear", "sentry"}
			if named {
				wantNames = []string{"linear"}
			}
			if err != nil || !reflect.DeepEqual(later.MCPServers, wantNames) {
				t.Fatalf("later occurrence=%+v, %v", later, err)
			}
		})
	}
}

// Native proposal calls must preserve the operator boundary and the shared queue transaction.
func TestNativeInstanceProposalMutations(t *testing.T) {
	t.Parallel()
	t.Run("Should reject agents and foreign targets and commit one operator pick", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		if err := db.RegisterSession(
			ctx,
			&store.SessionInfo{
				ID:            "proposal-main",
				ProfileID:     store.DefaultProfileID,
				AgentName:     "coder",
				Provider:      "codex",
				State:         "active",
				RuntimeStatus: store.SessionRuntimeUnbound,
			},
		); err != nil {
			t.Fatal(err)
		}
		instance, err := db.Instances().
			Adopt(ctx, agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, PermissionCeiling: "{}", CreatedByKind: "human"}, "proposal-main", 10)
		if err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().
			AppendReport(ctx, instance.ID, agentinstance.ReportInput{SourceKey: "occ:native", Kind: "proposal", Payload: []byte(`{"proposals":[{"title":"Review","body":"Review change"},{"title":"Test","body":"Check tests"}]}`)})
		if err != nil {
			t.Fatal(err)
		}
		var picks []agentinstance.Pick
		api := &core.AgentInstanceAPI{
			Store:    db.Instances(),
			Reports:  db.InstanceReports(),
			QueueCap: 10,
			AfterPicks: func(_ context.Context, _ string, rows []agentinstance.Pick) error {
				picks = append(picks, rows...)
				return nil
			},
		}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{AgentInstances: func() *core.AgentInstanceAPI { return api }},
			nativeApproveAllPolicyInputs(),
		)
		operator := toolspkg.Scope{ProfileID: instance.ProfileID, Operator: true}
		invoke := func(scope toolspkg.Scope, id toolspkg.ToolID, index int, status int, want string) {
			t.Helper()
			input := map[string]any{"id": instance.ID, "report_id": report.ID, "proposal": index}
			if id == toolspkg.ToolIDAgentInstanceProposalSnooze {
				input["until"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
			}
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			res, err := registry.Call(ctx, scope, toolspkg.CallRequest{ToolID: id, Input: raw})
			if status == 200 {
				if err != nil || !strings.Contains(string(res.Structured), want) {
					t.Fatalf("%s: %s %v", id, res.Structured, err)
				}
				return
			}
			failure, ok := errors.AsType[*toolspkg.ToolError](err)
			if !ok || failure.HTTPStatus != status || string(failure.Code) != want {
				t.Fatalf("%s: got %+v, want %d %s", id, failure, status, want)
			}
		}
		for _, id := range []toolspkg.ToolID{toolspkg.ToolIDAgentInstanceProposalPick, toolspkg.ToolIDAgentInstanceProposalDismiss, toolspkg.ToolIDAgentInstanceProposalSnooze, toolspkg.ToolIDAgentInstanceProposalUnsnooze} {
			code := "proposal_disposition_operator_only"
			if id == toolspkg.ToolIDAgentInstanceProposalPick {
				code = "proposal_pick_operator_only"
			}
			invoke(
				toolspkg.Scope{ProfileID: instance.ProfileID, SessionID: "agent", AgentName: "coder"},
				id,
				0,
				403,
				code,
			)
			invoke(toolspkg.Scope{ProfileID: "foreign", Operator: true}, id, 0, 404, "agent_instance_not_found")
			invoke(
				toolspkg.Scope{ProfileID: instance.ProfileID, WorkspaceID: "other", Operator: true},
				id,
				0,
				404,
				"agent_instance_not_found",
			)
		}
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalDismiss, 2, 422, "proposal_out_of_range")
		missingTime, err := json.Marshal(map[string]any{"id": instance.ID, "report_id": report.ID, "proposal": 0})
		if err != nil {
			t.Fatal(err)
		}
		_, err = registry.Call(ctx, operator, toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDAgentInstanceProposalSnooze, Input: missingTime,
		})
		if failure, ok := errors.AsType[*toolspkg.ToolError](err); !ok || core.StatusForToolError(err) != 422 ||
			failure.Code != "invalid_snooze_time" {
			t.Fatalf("missing until: %v", err)
		}
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalSnooze, 0, 200, `"state":"snoozed"`)
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalUnsnooze, 0, 200, `"cleared":true`)
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalDismiss, 1, 200, `"state":"dismissed"`)
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalPick, 1, 409, "proposal_already_dismissed")
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalSnooze, 0, 200, `"snoozed_until"`)
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalPick, 0, 200, `"queue_entry_id"`)
		invoke(operator, toolspkg.ToolIDAgentInstanceProposalDismiss, 0, 409, "proposal_already_picked")
		if len(picks) != 1 || picks[0].Actor != "operator" || picks[0].ProposalIndex != 0 {
			t.Fatalf("pick effects=%+v", picks)
		}
		if row, err := db.GetSessionInputQueueEntry(
			ctx,
			instance.MainSessionID,
			picks[0].QueueEntryID,
		); err != nil ||
			row.Status != "queued" {
			t.Fatalf("queue=%+v err=%v", row, err)
		}
	})
}
