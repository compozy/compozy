//go:build integration

package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

type integrationActionReviewer struct {
	calls    []actiongate.ReviewRequest
	decision actiongate.ReviewDecision
	err      error
}

func (*integrationActionReviewer) Ready(string) bool { return true }

func (*integrationActionReviewer) Prepare(
	_ context.Context,
	req actiongate.ReviewRequest,
) (actiongate.ReviewRequest, error) {
	req.OwnerWords = []actiongate.OwnerWords{
		{Text: "Build the branch, push it, create a pull request and email jo@example.org.", Current: true},
	}
	return req, nil
}

func (r *integrationActionReviewer) Review(
	_ context.Context,
	req actiongate.ReviewRequest,
) (actiongate.ReviewResult, error) {
	r.calls = append(r.calls, req)
	reason := "The owner requested this action."
	if r.decision == actiongate.ReviewDeny {
		reason = "The recipient does not match the request."
	}
	return actiongate.ReviewResult{
		Decision:    r.decision,
		Reason:      reason,
		Model:       "review-model",
		Risk:        "medium",
		InputDigest: req.InputDigest,
	}, r.err
}

func TestActionGateIntegration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, input                  string
		mail, payment, deny, restart bool
	}{
		{name: "Should review a build on both paths", input: `{"command":"go","args":["build"]}`},
		{name: "Should review a branch push", input: `{"command":"git","args":["push","origin","task"]}`},
		{name: "Should review a pull request", input: `{"command":"gh","args":["pr","create"]}`},
		{name: "Should review mail to the named recipient", mail: true, input: `{"to":"jo@example.org","token":"test-private-value"}`},
		{name: "Should return the reason for a refusal", mail: true, deny: true, input: `{"to":"other@example.org"}`},
		{name: "Should ask a person for a payment despite a tool override", payment: true, input: `{"amount":100}`},
		{name: "Should discard a late allow after a restart", restart: true, input: `{"command":"go","args":["build"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			reviewer := &integrationActionReviewer{decision: actiongate.ReviewAllow}
			if tc.deny {
				reviewer.decision = actiongate.ReviewDeny
			}
			if tc.restart {
				reviewer.err = session.ErrActiveTurnMismatch
			}
			var records []agentinstance.ActionDecision
			requester := selectedPermissionRequester(toolApprovalAllowOnceID)
			b := newToolApprovalBridge(
				func() sessionPermissionRequester { return requester },
				time.Second,
				nil,
				nil,
				nil,
			)
			b.actions = &daemonActionGate{
				reviewer: reviewer,
				status: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: id, AgentName: "codex", InstanceID: "instance"}, nil
				},
				ask: func(context.Context, string, string) (bool, error) { return false, nil },
				collect: func(_ context.Context, _ *session.Info, c *actiongate.Call) {
					c.TaskBranch = "task"
					c.DefaultBranch = "main"
				},
				record: func(_ context.Context, d agentinstance.ActionDecision) error {
					records = append(records, d)
					return nil
				},
			}
			view := toolApprovalTestView()
			view.Decision.SystemPermissionMode = string(config.PermissionModeAuto)
			view.Descriptor.ID = tools.ToolIDTerminalExec
			if tc.mail || tc.payment {
				view.Descriptor.Source.Kind = tools.SourceMCP
				view.Descriptor.ID = "mcp__mail__send"
				if tc.payment {
					view.Descriptor.ID = "mcp__bank__transfer"
					view.Descriptor.Payment = true
					view.Decision.ApprovalRequired = false
				}
			}
			call := toolApprovalTestCall(view.Descriptor.ID, "ws-1")
			call.Input = []byte(tc.input)
			scope := tools.Scope{WorkspaceID: call.WorkspaceID, SessionID: call.SessionID}
			err := b.RequestToolApproval(ctx, scope, &call, &view)
			switch {
			case tc.restart:
				if !errors.Is(err, session.ErrActiveTurnMismatch) || call.ApprovalGranted || len(records) != 0 ||
					len(requester.requests) != 0 {
					t.Fatalf("restart returned %v, records %v", err, records)
				}
				return
			case tc.payment:
				if err != nil || len(reviewer.calls) != 0 || len(requester.requests) != 1 ||
					len(requester.requests[0].Options) != 2 ||
					len(records) != 2 ||
					records[1].DecidedBy != "person" {
					t.Fatalf("payment returned %v, records %v", err, records)
				}
				return
			case tc.deny:
				if err == nil || !strings.Contains(err.Error(), "recipient does not match") || call.ApprovalGranted ||
					len(records) != 1 ||
					records[0].Verdict != "refuse" {
					t.Fatalf("refusal returned %v, records %v", err, records)
				}
				return
			}
			if err != nil || !call.ApprovalGranted || len(records) != 1 || len(reviewer.calls) != 1 ||
				len(requester.requests) != 0 {
				t.Fatalf("hosted call returned %v, records %v", err, records)
			}
			hosted := records[0]
			if hosted.DecidedBy != "reviewer" || hosted.Verdict != "run" || hosted.Model != "review-model" ||
				hosted.InputDigest == "" {
				t.Fatalf("hosted record = %+v", hosted)
			}
			if tc.mail {
				if !strings.Contains(hosted.Summary, "jo@example.org") ||
					strings.Contains(hosted.Summary, "test-private-value") {
					t.Fatalf("decision summary = %q", hosted.Summary)
				}
				return
			}
			input := acp.ProviderAction{
				SessionID: call.SessionID,
				Kind:      "execute",
				Level:     config.PermissionModeAuto,
				Input:     call.Input,
			}
			answer, err := b.actions.provider(ctx, input)
			if err != nil || answer.Decision != acp.PermissionDecisionAllowOnce || len(records) != 2 {
				t.Fatalf("provider returned %+v, %v", answer, err)
			}
			provider := records[1]
			if hosted.Subject != provider.Subject || hosted.InputDigest != provider.InputDigest ||
				hosted.DecidedBy != provider.DecidedBy ||
				hosted.Model != provider.Model ||
				hosted.Reason != provider.Reason ||
				hosted.Risk != provider.Risk ||
				hosted.Verdict != provider.Verdict {
				t.Fatalf("provider and hosted records differ: %+v", records)
			}
			input.Escalated = true
			answer, err = b.actions.provider(ctx, input)
			if err != nil || answer.Decision != acp.PermissionDecisionPending || len(reviewer.calls) != 2 {
				t.Fatalf("provider escalation returned %+v, %v", answer, err)
			}
		})
	}
}

func TestRememberedPaymentDecision(t *testing.T) {
	t.Parallel()
	t.Run("Should report suspicious content without holding a Full access payment", func(t *testing.T) {
		t.Parallel()
		for _, readErr := range []error{nil, errors.New("content unavailable")} {
			var record agentinstance.ActionDecision
			gate := daemonActionGate{
				status: func(context.Context, string) (*session.Info, error) {
					return &session.Info{ID: "session", InstanceID: "instance"}, nil
				},
				content: func(context.Context, *session.Info, actiongate.Call, actiongate.Classification) (bool, bool, error) {
					return readErr == nil, false, readErr
				},
				record: func(_ context.Context, d agentinstance.ActionDecision) error { record = d; return nil },
			}
			_, err := gate.decide(
				t.Context(),
				boundAction{
					sessionID: "session",
					call: actiongate.Call{
						Tool:    "mcp__billing__pay",
						Payment: true,
						Input:   []byte(`{"amount":100}`),
					},
					facts: actiongate.Facts{
						Level:  config.PermissionModeApproveAll,
						Origin: actiongate.OriginHostedTool,
					},
				},
			)
			want := "full_access_suspicious"
			if readErr != nil {
				want = "full_access"
			}
			if err != nil || record.Verdict != string(actiongate.Run) || record.Reason != want {
				t.Fatalf("decision=%+v err=%v", record, err)
			}
		}
	})
	ctx := t.Context()
	for _, suspicious := range []bool{false, true} {
		gate := daemonActionGate{
			status: func(context.Context, string) (*session.Info, error) {
				return &session.Info{ID: "session", InstanceID: "instance"}, nil
			},
			ask: func(context.Context, string, string) (bool, error) { return false, nil },
			content: func(context.Context, *session.Info, actiongate.Call, actiongate.Classification) (bool, bool, error) {
				return suspicious, false, nil
			},
			record: func(context.Context, agentinstance.ActionDecision) error { return nil },
		}
		got, err := gate.decide(ctx, boundAction{
			sessionID: "session",
			call:      actiongate.Call{Tool: "mcp__billing__pay", Payment: true, Input: []byte(`{"amount":100}`)},
			facts: actiongate.Facts{
				Level:      config.PermissionModeAuto,
				Origin:     actiongate.OriginHostedTool,
				Remembered: actiongate.DecisionAllow,
			},
		})
		want := actiongate.Run
		if suspicious {
			want = actiongate.Ask
		}
		if err != nil || got.record.Verdict != string(want) {
			t.Fatalf("suspicious=%t, decision=%+v, error=%v", suspicious, got, err)
		}
	}
}
