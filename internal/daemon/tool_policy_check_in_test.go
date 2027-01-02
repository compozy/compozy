package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type checkInReadSession struct{ nativeToolPolicySessionReader }

func (checkInReadSession) FollowUpReads(string) *heartbeat.FollowUpReads {
	return &heartbeat.FollowUpReads{Rules: []heartbeat.RequiredReadSpec{{ID: "reply"}}}
}

func TestCheckInSessionPolicy(t *testing.T) {
	t.Run("Should allow approved writes only without an action link [UT-008]", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{"linked_check", heartbeat.CheckModeScheduled} {
			policy := tools.CheckInPolicy{
				Mode:              mode,
				AuthorityApproved: true,
				AllowWrites:       []string{"issue"},
				MaxWriteCalls:     1,
			}
			restrictCheckInWrites(&policy)
			want := mode == heartbeat.CheckModeScheduled
			if policy.AllowsApprovedWrites() != want || policy.AuthorityApproved != want ||
				(len(policy.AllowWrites) > 0) != want ||
				(policy.MaxWriteCalls > 0) != want {
				t.Fatalf("mode %s: %+v", mode, policy)
			}
		}
	})
	t.Run("Should preserve approved writes when a follow-up adds a read", func(t *testing.T) {
		t.Parallel()
		resolver := nativeToolPolicyResolver{sessions: checkInReadSession{}}
		for _, mode := range []string{heartbeat.CheckModeRun, heartbeat.CheckModeScheduled} {
			policy := tools.CheckInPolicy{
				Mode:              mode,
				AuthorityApproved: true,
				AllowWrites:       []string{"issue"},
				MaxWriteCalls:     1,
				RequiredReads:     []heartbeat.RequiredReadSpec{{ID: "existing"}},
			}
			resolver.applyFollowUpReads(&policy, "child")
			if !policy.AuthorityApproved || policy.MaxWriteCalls != 1 || len(policy.AllowWrites) != 1 ||
				policy.AllowWrites[0] != "issue" ||
				policy.ObserveRead == nil ||
				len(policy.RequiredReads) != 2 ||
				policy.RequiredReads[0].ID != "existing" ||
				policy.RequiredReads[1].ID != "reply" {
				t.Fatalf("check-in policy = %+v", policy)
			}
		}
	})
	t.Parallel()
	t.Run("Should project the router for a non-core triage read [UT-085]", func(t *testing.T) {
		t.Parallel()
		policy := tools.DefaultPolicyInputs()
		policy.CheckIn = &tools.CheckInPolicy{Mode: heartbeat.CheckModeReadPreview, OccurrenceID: "triage"}
		registry := newDaemonNativeRegistry(
			t,
			&daemonNativeToolsDeps{Config: compozyconfig.DefaultWithHome(compozyconfig.HomePaths{})},
			policy,
		)
		views, err := registry.List(t.Context(), tools.Scope{SessionID: "triage"})
		if err != nil {
			t.Fatal(err)
		}
		requireNativeViewContains(t, views, tools.ToolIDToolCall)
		requireNativeViewContains(t, views, tools.ToolIDToolList)
		requireNativeViewExcludes(t, views, tools.ToolIDTerminalExec)
	})

	t.Run("Should disable all tools for unbound triage [UT-009]", func(t *testing.T) {
		t.Parallel()
		inputs := tools.PolicyInputs{ApprovalAvailable: true}
		resolver := &nativeToolPolicyResolver{}
		err := resolver.resolveCheckInPolicy(
			t.Context(),
			&inputs,
			&session.Info{ID: "unbound"},
			tools.Scope{},
			nil,
			&compozyconfig.Config{},
		)
		if err != nil || inputs.ApprovalAvailable || inputs.CheckIn == nil || !inputs.CheckIn.Disabled ||
			!inputs.CheckIn.Unbound {
			t.Fatalf("unbound policy %+v: %v", inputs.CheckIn, err)
		}
	})
}

type nativeCheckProbe struct{ request heartbeat.CheckRequest }

var _ core.AgentInstanceChecker = (*nativeCheckProbe)(nil)

func (p *nativeCheckProbe) CheckWithOptions(
	_ context.Context,
	request heartbeat.CheckRequest,
) (heartbeat.CheckResult, error) {
	p.request = request
	return heartbeat.CheckResult{Gate: "no_slot"}, nil
}

func TestNativeCheckAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body, mode string
		approve, deny    bool
		want             error
	}{
		{"implicit approved run", `{"id":"own"}`, "run", true, false, nil},
		{"explicit approved run", `{"id":"own","mode":"run"}`, "run", true, false, nil},
		{"unapproved run", `{"id":"own","mode":"run"}`, "run", false, false, tools.ErrToolApprovalRequired},
		{"legacy dry run", `{"id":"own","dry_run":true}`, "dry_run", false, false, nil},
		{"explicit dry run", `{"id":"own","mode":"dry_run"}`, "dry_run", false, false, nil},
		{"verified preview", `{"id":"own","mode":"read_preview","instruction":"Verify A","required_reads":[{"id":"a","tool":"mcp__fixture__read"}]}`, "read_preview", false, false, nil},
		{"unreachable preview", `{"id":"own","mode":"read_preview"}`, "read_preview", false, true, agentinstance.ErrWorkspaceAccessDenied},
	} {
		t.Run("Should enforce native approval for "+tc.name+" [IT-003]", func(t *testing.T) {
			t.Parallel()
			checks := &nativeCheckProbe{}
			target := agentinstance.Instance{ID: "own", AgentName: "coder", ProfileID: "profile", WorkspaceID: "target"}
			api := &core.AgentInstanceAPI{
				Store:  nativeInstanceTargetStore{target: target},
				Checks: checks,
				Authority: agentinstance.Authority{
					Callers: &instanceAdmissionInputs{
						caller: agentinstance.Caller{InstanceID: "own", AgentName: "coder", ProfileID: "profile"},
					},
				},
			}
			policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: !tc.deny}}
			native := &daemonNativeTools{
				deps: &daemonNativeToolsDeps{
					AgentInstances:  func() *core.AgentInstanceAPI { return api },
					WorkspaceAccess: policy,
				},
			}
			_, err := native.agentInstanceCall(
				t.Context(),
				tools.Scope{SessionID: "caller", AgentName: "coder", ProfileID: "profile"},
				tools.CallRequest{
					ToolID:          tools.ToolIDAgentInstanceCheck,
					Input:           []byte(tc.body),
					ApprovalGranted: tc.approve,
				},
			)
			if !errors.Is(err, tc.want) {
				t.Fatalf("authority %v", err)
			}
			if tc.want != nil {
				if checks.request.InstanceID != "" {
					t.Fatal("unauthorized check executed")
				}
				return
			}
			if checks.request.Mode != tc.mode || checks.request.CallerIsOp || policy.calls != 1 ||
				policy.last.ReadOnly != (tc.mode != "run") {
				t.Fatalf("check %+v access %+v", checks.request, policy.last)
			}
			if tc.mode == "read_preview" &&
				(len(checks.request.RequiredReads) != 1 || checks.request.Instruction != "Verify A") {
				t.Fatalf("preview %+v", checks.request)
			}
		})
	}
}
