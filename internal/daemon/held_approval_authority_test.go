package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

func allowHeldProviderCheck(_ context.Context, input acp.ProviderAction, _ []string) (acp.ProviderAction, error) {
	return input, nil
}

func TestHeldApprovalAuthority(t *testing.T) {
	t.Parallel()
	t.Run("Should check the main session's reach and classify the exact remote target", func(t *testing.T) {
		t.Parallel()
		info := &session.Info{
			ID:                   "sess-1",
			State:                session.StateActive,
			ProfileID:            store.DefaultProfileID,
			AgentName:            "coder",
			EffectivePermissions: "approve-reads",
		}
		link := &agentLinkFixture{current: true}
		call := newComputerCallFixture(info, link)
		authorized := false
		forwarder := monitorApprovalFixture{call, func() { authorized = true }}
		registry := newDaemonNativeRegistryWithPolicyResolverAndWorkspaceAccess(t, &daemonNativeToolsDeps{
			Sessions: nativeTestSessionManager(""), Workspaces: &nativeUserWorkspaceService{},
		}, tools.NewStaticPolicyInputResolver(nativeApproveAllPolicyInputs()), nil, tools.WithComputerForwarder(forwarder))
		authority := heldAuthority{bridge: &toolApprovalBridge{registry: registry}}
		status := tools.ApprovalStatus{
			Origin: tools.ApprovalOriginHostedTool, ExecutorKey: tools.ToolIDSessionPrompt.String(),
			Target: tools.ApprovalTarget{Kind: tools.ApprovalTargetTool, ToolID: tools.ToolIDSessionPrompt},
			Args:   []byte(`{"computer":"cmp_fixture","session_id":"peer","message":"hello"}`),
		}
		action, err := authority.action(t.Context(), info, &status)
		if err != nil || !authorized || !action.call.Outside || string(action.call.Input) != string(status.Args) {
			t.Fatalf("authorization=%v action=%+v err=%v", authorized, action.call, err)
		}
		link.current = false
		if _, err := authority.action(t.Context(), info, &status); !errors.Is(err, tools.ErrApprovalUnauthorized) {
			t.Fatalf("changed link: %v", err)
		}
	})

	for _, tc := range []struct {
		name, caller, target, level string
		outcome                     tools.ApprovalOutcome
		allow                       bool
	}{
		{"Should permit a main session to approve a direct child", "main", "child", "approve-all", tools.ApprovalApproved, true},
		{"Should permit a main session to reject a direct child", "main", "child", "approve-all", tools.ApprovalDenied, true},
		{"Should deny a decision that would need permission", "main", "child", "approve-reads", tools.ApprovalApproved, false},
		{"Should apply the same gate to refusals", "main", "child", "approve-reads", tools.ApprovalDenied, false},
		{"Should reject a denial by the action gate", "main", "child", "deny-all", tools.ApprovalApproved, false},
		{"Should exclude the caller itself", "main", "main", "approve-all", tools.ApprovalDenied, false},
		{"Should exclude grandchildren", "main", "grandchild", "approve-all", tools.ApprovalApproved, false},
		{"Should reject a direct parent that is not the main session", "child", "grandchild", "approve-all", tools.ApprovalDenied, false},
		{"Should reject an adopted session", "main", "adopted", "approve-all", tools.ApprovalApproved, false},
		{"Should reject an unrelated session", "main", "other", "approve-all", tools.ApprovalCanceled, false},
		{"Should reject a remote creator with a matching ID", "main", "remote", "approve-all", tools.ApprovalCanceled, false},
		{"Should allow cancellation of the caller request", "main", "main", "approve-reads", tools.ApprovalCanceled, true},
		{"Should allow a direct creator to cancel", "child", "grandchild", "approve-reads", tools.ApprovalCanceled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lookup := func(_ context.Context, id string) (*session.Info, error) {
				info := &session.Info{
					ID:                   id,
					ProfileID:            "profile",
					WorkspaceID:          "workspace",
					InstanceID:           "instance",
					EffectivePermissions: tc.level,
				}
				switch id {
				case "child":
					info.Lineage = &store.SessionLineage{ParentSessionID: "main", Kind: store.LineageKindSpawn}
				case "grandchild":
					info.StartedBy = store.SessionStartedBy{Kind: "session", SessionID: "child"}
				case "remote":
					info.StartedBy = store.SessionStartedBy{Kind: "computer", SessionID: "main", ComputerID: "remote"}
				case "adopted":
					info.Lineage = &store.SessionLineage{ParentSessionID: "main", Kind: store.LineageKindProvenance}
				}
				return info, nil
			}
			authority := heldAuthority{recheck: allowHeldProviderCheck,
				actions: &daemonActionGate{
					status: lookup,
					ask:    func(context.Context, string, string) (bool, error) { return false, nil },
					record: func(_ context.Context, d agentinstance.ActionDecision) error {
						if d.SessionID != tc.caller || d.ToolID != "acp__edit" {
							t.Fatalf("unexpected gate decision %+v", d)
						}
						return nil
					},
				},
				instance: func(context.Context, string) (agentinstance.Instance, error) {
					return agentinstance.Instance{MainSessionID: "main"}, nil
				},
			}
			status := tools.ApprovalStatus{
				ProfileID:   "profile",
				WorkspaceID: "workspace",
				InstanceID:  "instance",
				SessionID:   tc.target,
				Origin:      tools.ApprovalOriginProviderRequest,
				ExecutorKey: "acp__edit",
				Args:        []byte(`{"path":"test.go"}`),
				Target: tools.ApprovalTarget{
					Kind:    tools.ApprovalTargetProviderAction,
					ToolID:  "acp__edit",
					Payload: []byte(`{"kind":"edit","contained_edit":true}`),
				},
			}
			err := authority.authorize(
				t.Context(),
				&status,
				tools.ApprovalResolution{DecidedBy: "session:" + tc.caller, Outcome: tc.outcome},
			)
			if tc.allow && err != nil || !tc.allow && !errors.Is(err, tools.ErrApprovalUnauthorized) {
				t.Fatalf("allow=%v, error=%v", tc.allow, err)
			}
		})
	}
}
