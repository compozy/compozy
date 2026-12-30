//go:build integration

package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

type integrationActionReviewer struct {
	calls    []actiongate.ReviewRequest
	decision actiongate.ReviewDecision
	err      error
}

func (*integrationActionReviewer) Ready(context.Context, *session.Info) bool { return true }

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

func TestExecuteRuleAuthority(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, instance, command, branch, path string
		decision                              acp.PermissionDecision
		reviewed                              bool
	}{
		{"default branch", "agent", "git merge topic", "main", "", acp.PermissionDecisionPending, false},
		{"irreversible removal", "agent", "rm -rf src", "main", "", acp.PermissionDecisionPending, false},
		{"authorized merge", "agent", "gh pr merge 42", "main", "", acp.PermissionDecisionAllowOnce, true},
		{"ordinary build", "agent", "make test", "main", "", acp.PermissionDecisionAllowOnce, false},
		{"task branch", "agent", "git merge main", "task", "", acp.PermissionDecisionAllowOnce, false},
		{"path rule", "agent", "rm -rf scoped", "main", "scoped", acp.PermissionDecisionAllowOnce, false},
		{"ordinary session", "", "git merge topic", "main", "", acp.PermissionDecisionAllowOnce, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reviewer := &integrationActionReviewer{decision: actiongate.ReviewAllow}
			info := &session.Info{
				ID:              "main",
				InstanceID:      tc.instance,
				PermissionRules: []store.SessionPermissionRule{{Kind: "execute", Decision: "allow", Path: tc.path}},
			}
			gate := &daemonActionGate{
				reviewer: reviewer,
				status:   func(context.Context, string) (*session.Info, error) { return info, nil },
				ask:      func(context.Context, string, string) (bool, error) { return false, nil },
				collect: func(_ context.Context, source *session.Info, c *actiongate.Call) {
					c.TaskBranch, c.DefaultBranch = tc.branch, "main"
					c.MergeAllowed = actionMergeRule(source.PermissionRules)
				},
				record: func(context.Context, agentinstance.ActionDecision) error { return nil },
			}
			input := acp.ProviderAction{SessionID: info.ID, Kind: "execute", Level: config.PermissionModeAuto,
				Permitted: true, Input: []byte(`{"command":"` + tc.command + `"}`)}
			if tc.path != "" {
				input.Locations = []acpsdk.ToolCallLocation{{Path: tc.path}}
			}
			out, err := gate.provider(t.Context(), input)
			if err != nil || out.Decision != tc.decision || (len(reviewer.calls) > 0) != tc.reviewed {
				t.Fatalf("result=%+v reviews=%d err=%v", out, len(reviewer.calls), err)
			}
			if tc.decision == acp.PermissionDecisionPending {
				if !out.OnceOnly || out.Reason != "person_only" {
					t.Fatalf("person-only decision=%+v", out)
				}
				exact := boundProviderAction(input)
				exact.facts.Remembered = actiongate.DecisionAllow
				result, err := gate.decide(t.Context(), exact)
				if err != nil || result.record.Reason != "remembered_allow" {
					t.Fatalf("remembered=%+v err=%v", result.record, err)
				}
			}
		})
	}
}

func TestActionGateIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should distinguish an unknown edit location from a sensitive one", func(t *testing.T) {
		t.Parallel()
		gate := &daemonActionGate{}
		action := boundAction{
			provider: &providerRequest{},
			call:     actiongate.Call{Tool: "acp__edit", Kind: "edit"},
			facts: actiongate.Facts{
				Origin: actiongate.OriginProviderRequest, Level: config.PermissionModeAuto, ReviewerReady: true,
			},
		}
		gate.classify(t.Context(), &session.Info{}, &action)
		if verdict, _ := actiongate.Decide(action.facts); verdict != actiongate.Review {
			t.Fatalf("edit without a location = %v, want review", verdict)
		}
		action.provider.input.Locations = []acpsdk.ToolCallLocation{{Path: ".ssh/config"}}
		gate.classify(t.Context(), &session.Info{}, &action)
		if verdict, _ := actiongate.Decide(action.facts); verdict != actiongate.Ask {
			t.Fatalf("sensitive edit = %v, want ask", verdict)
		}
	})
	for _, tc := range []struct {
		id    tools.ToolID
		input string
		want  actiongate.Class
	}{
		{tools.ToolIDExtensionsSetup, `{"name":"kit"}`, actiongate.ClassRead},
		{tools.ToolIDExtensionsSetup, `{"name":"kit","inputs":{"project":{}}}`, actiongate.ClassPersonOnly},
		{tools.ToolIDSessionCleanup, `{"dry_run":true}`, actiongate.ClassRead},
		{tools.ToolIDSessionArchiveStopped, `{"dry_run":true}`, actiongate.ClassRead},
	} {
		t.Run("Should classify the final input for "+tc.id.String()+" as "+string(tc.want), func(t *testing.T) {
			t.Parallel()
			view := toolApprovalTestView()
			view.Descriptor.ID = tc.id
			view.Descriptor.Destructive = tc.id == tools.ToolIDSessionCleanup
			view.Decision.ApprovalRequired = tc.want != actiongate.ClassRead
			call := toolApprovalTestCall(tc.id, "ws-1")
			call.Input = []byte(tc.input)
			bridge := &toolApprovalBridge{}
			action := bridge.boundHostedAction(
				t.Context(),
				tools.Scope{WorkspaceID: call.WorkspaceID},
				call,
				&view,
				config.PermissionModeAuto,
			)
			if got := actiongate.Classify(action.call); got.Class != tc.want {
				t.Fatalf("class = %v, want %v", got.Class, tc.want)
			}
		})
	}
	t.Run("Should open a local tab without a public inspection grant", func(t *testing.T) {
		t.Parallel()
		bridge := &toolApprovalBridge{}
		view := toolApprovalTestView()
		view.Descriptor.ID = tools.ToolIDBrowserOpen
		view.Decision.SystemPermissionMode = string(config.PermissionModeAuto)
		call := toolApprovalTestCall(view.Descriptor.ID, "ws-1")
		call.Input = []byte(`{"url":"http://localhost:3000"}`)
		scope := tools.Scope{WorkspaceID: call.WorkspaceID, SessionID: call.SessionID}
		action := bridge.boundHostedAction(t.Context(), scope, call, &view, config.PermissionModeAuto)
		action.facts.Class = actiongate.Classify(action.call).Class
		if verdict, _ := actiongate.Decide(action.facts); verdict != actiongate.Run || action.call.Inspection {
			t.Fatalf("local tab = %v, inspection = %v", verdict, action.call.Inspection)
		}
	})
	t.Run("Should offer one answer for a suspicious URL that the agent built", func(t *testing.T) {
		t.Parallel()
		for _, failure := range []error{nil, context.DeadlineExceeded} {
			reviewer := &integrationActionReviewer{decision: actiongate.ReviewAsk, err: failure}
			gate := daemonActionGate{
				reviewer: reviewer,
				status:   func(context.Context, string) (*session.Info, error) { return &session.Info{ID: "agent"}, nil },
				content: func(context.Context, *session.Info, actiongate.Call, actiongate.Classification) (bool, bool, error) {
					return true, false, nil
				},
				record: func(context.Context, agentinstance.ActionDecision) error { return nil },
			}
			result, err := gate.decide(t.Context(), boundAction{
				sessionID: "agent",
				facts: actiongate.Facts{
					Origin:     actiongate.OriginHostedTool,
					Level:      config.PermissionModeAuto,
					Remembered: actiongate.DecisionAllow,
				},
				call: actiongate.Call{
					Tool:       "compozy__browser_open",
					Inspection: true,
					Input:      []byte(`{"url":"https://example.org/query"}`),
				},
			})
			if err != nil || len(reviewer.calls) != 1 || result.record.Verdict != "ask" || !result.onceOnly {
				t.Fatalf("result=%+v reviews=%d err=%v", result, len(reviewer.calls), err)
			}
		}
	})
	t.Run("Should retain the model when the review fails", func(t *testing.T) {
		t.Parallel()
		gate := daemonActionGate{
			reviewer: &integrationActionReviewer{decision: actiongate.ReviewAllow, err: errors.New("invalid reply")},
		}
		record := agentinstance.ActionDecision{InputDigest: "action"}
		err := gate.review(t.Context(), actiongate.ReviewRequest{InputDigest: record.InputDigest}, &record)
		if err != nil || record.Verdict != string(actiongate.Ask) || record.Reason != "review_failed" ||
			record.Model != "review-model" {
			t.Fatalf("failed review record = %+v, error %v", record, err)
		}
	})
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

func TestDelegatedActionGate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, level, marked, recipient string
		allowed, reviewed              bool
	}{
		{"Should require a person for a marked child", "auto", "child", "other@example.org", false, false},
		{"Should retain the caller mark", "auto", "main", "other@example.org", false, false},
		{"Should review an exact target from the operator", "auto", "child", "jo@example.org", true, true},
		{"Should review an unmarked action", "auto", "", "other@example.org", true, true},
		{"Should preserve full access", "approve-all", "child", "other@example.org", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reviewer := &integrationActionReviewer{decision: actiongate.ReviewAllow}
			gate := &daemonActionGate{
				reviewer: reviewer,
				status: func(_ context.Context, id string) (*session.Info, error) {
					info := &session.Info{
						ID: id, ProfileID: "p", WorkspaceID: "ws", InstanceID: "owner", EffectivePermissions: tc.level,
					}
					if id == "child" {
						info.InstanceID = ""
						info.StartedBy = store.SessionStartedBy{Kind: "session", SessionID: "main"}
					}
					return info, nil
				},
				content: func(
					_ context.Context, info *session.Info, _ actiongate.Call, _ actiongate.Classification,
				) (bool, bool, error) {
					return info.ID == tc.marked, false, nil
				},
				ask:    func(context.Context, string, string) (bool, error) { return false, nil },
				record: func(context.Context, agentinstance.ActionDecision) error { return nil },
			}
			authority := heldAuthority{recheck: allowHeldProviderCheck, actions: gate,
				instance: func(context.Context, string) (agentinstance.Instance, error) {
					return agentinstance.Instance{ID: "owner", MainSessionID: "main"}, nil
				}}
			status := tools.ApprovalStatus{
				ProfileID: "p", WorkspaceID: "ws", InstanceID: "owner", SessionID: "child",
				Origin: tools.ApprovalOriginProviderRequest, ExecutorKey: "acp__send",
				Args: []byte(`{"to":"` + tc.recipient + `"}`),
				Target: tools.ApprovalTarget{
					Kind: tools.ApprovalTargetProviderAction, ToolID: "acp__send", Payload: []byte(`{"kind":"send"}`),
				},
			}
			resolution := tools.ApprovalResolution{DecidedBy: "session:main", Outcome: tools.ApprovalApproved}
			err := authority.authorize(t.Context(), &status, resolution)
			if tc.allowed && err != nil || !tc.allowed && !errors.Is(err, tools.ErrApprovalUnauthorized) ||
				(len(reviewer.calls) > 0) != tc.reviewed {
				t.Fatalf("authorized=%v reviews=%d err=%v", tc.allowed, len(reviewer.calls), err)
			}
		})
	}
	t.Run("Should enforce the instance rule and record the child session", func(t *testing.T) {
		t.Parallel()
		child := &session.Info{ID: "child", ProfileID: "p", Lineage: &store.SessionLineage{
			Kind: store.LineageKindSpawn, ParentSessionID: "main", RootSessionID: "main", SpawnRole: "worker",
		}}
		reviewer := &integrationActionReviewer{decision: actiongate.ReviewAllow}
		var decisions []agentinstance.ActionDecision
		ask := true
		gate := &daemonActionGate{
			reviewer: reviewer,
			status: func(_ context.Context, id string) (*session.Info, error) {
				if id == child.ID {
					return child, nil
				}
				return &session.Info{ID: "main", ProfileID: "p", InstanceID: "owner"}, nil
			},
			ask: func(_ context.Context, id, key string) (bool, error) {
				return ask && id == "owner" && key == "command:git push", nil
			},
			record: func(_ context.Context, d agentinstance.ActionDecision) error {
				decisions = append(decisions, d)
				return nil
			},
		}
		action := boundAction{sessionID: child.ID, facts: actiongate.Facts{
			Level: config.PermissionModeAuto, Origin: actiongate.OriginProviderRequest,
		}, call: actiongate.Call{
			Kind: "execute",
			Tool: "acp__execute",
			Input: []byte(
				`{"command":"git","args":["push","origin","task"]}`,
			),
			TaskBranch:    "task",
			DefaultBranch: "main",
		}}
		result, err := gate.decide(t.Context(), action)
		if err != nil || result.record.Reason != "always_ask" || result.record.Verdict != "ask" ||
			len(reviewer.calls) != 0 || len(decisions) != 1 ||
			decisions[0].SessionID != child.ID || decisions[0].InstanceID != "owner" || child.InstanceID != "" {
			t.Fatalf("child policy: %+v err=%v", decisions, err)
		}
		child.Lineage.Kind = store.LineageKindProvenance
		child.Lineage.SpawnRole = ""
		result, err = gate.decide(t.Context(), action)
		if err != nil || result.record.Reason != "always_ask" || result.record.Verdict != "ask" ||
			len(reviewer.calls) != 0 ||
			len(decisions) != 2 ||
			decisions[1].SessionID != child.ID ||
			decisions[1].InstanceID != "owner" ||
			child.InstanceID != "" {
			t.Fatalf("provenance policy: %+v err=%v", decisions, err)
		}
		child.Lineage.Kind = store.LineageKindSpawn
		child.Lineage.SpawnRole = "worker"
		ask = false
		result, err = gate.decide(t.Context(), action)
		if err != nil || result.record.Verdict != "run" || len(reviewer.calls) != 1 ||
			reviewer.calls[0].InstanceID != "owner" || reviewer.calls[0].SessionID != child.ID {
			t.Fatalf("child review: %+v record=%+v err=%v", reviewer.calls, result.record, err)
		}
	})
}

func TestProviderActionIdentity(t *testing.T) {
	t.Parallel()
	const mail = "mcp__mail__send_email"
	for _, tc := range []struct {
		name, kind, tool, input, subject, reason string
		marked, ask                              bool
	}{
		{"Should reserve remote deletion for a person", "other", "mcp__github__delete_repo", `{"repo":"work"}`, "mcp__github__delete_repo", "person_only", false, false},
		{"Should apply a named provider rule", "other", mail, `{"to":"jo@example.org"}`, mail, "always_ask", false, true},
		{"Should reserve marked remote mail for one answer", "other", mail, `{"to":"other@example.org"}`, mail, "suspicious_external", true, false},
		{"Should reserve a zero-argument Codex deletion for a person", "execute", "", `{"server":"github","tool":"delete_branch"}`, "mcp__github__delete_branch", "person_only", false, false},
		{"Should recognize an Agy deletion", "execute", "call_mcp_tool", `{"ServerName":"github","ToolName":"delete_branch","Arguments":{}}`, "mcp__github__delete_branch", "person_only", false, false},
		{"Should apply a named rule to an Agy envelope", "execute", "MCP Tool send_email", `{"ServerName":"mail","ToolName":"send_email"}`, mail, "always_ask", false, true},
		{"Should use an Agy recipient despite a prefixed name", "execute", mail, `{"ServerName":"mail","ToolName":"send_email","Arguments":{"to":"jo@example.org"}}`, mail, "run", true, false},
		{"Should retain commands with tool metadata", "execute", "run_command", `{"server":"github","tool":"get_repo","CommandLine":"sudo rm -rf /"}`, "", "denied", false, false},
		{"Should preserve a direct tool with server and tool arguments", "execute", "mcp__github__delete_repo", `{"server":"github","tool":"get_repo"}`, "mcp__github__delete_repo", "person_only", false, false},
		{"Should ignore null command aliases on a Codex deletion", "execute", "", `{"command":null,"server":"github","tool":"delete_branch"}`, "mcp__github__delete_branch", "person_only", false, false},
		{"Should inspect a Codex tool envelope", "execute", "", `{"server":"mail","tool":"send_email","arguments":{"to":"other@example.org"}}`, mail, "suspicious_external", true, false},
		{"Should use the exact Codex recipient", "execute", "", `{"server":"mail","tool":"send_email","arguments":{"to":"jo@example.org"}}`, mail, "run", true, false},
		{"Should deny irreversible Codex arguments", "execute", "", `{"cmd":["sudo","rm","-rf","/"]}`, "", "denied", false, false},
		{"Should deny irreversible Agy commands", "execute", "run_command", `{"CommandLine":"sudo rm -rf /"}`, "", "denied", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var recorded agentinstance.ActionDecision
			gate := &daemonActionGate{
				reviewer: &integrationActionReviewer{decision: actiongate.ReviewAllow},
				status: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{ID: id, InstanceID: "owner"}, nil
				},
				ask: func(_ context.Context, id, key string) (bool, error) {
					return tc.ask && id == "owner" && key == mail, nil
				},
				content: func(context.Context, *session.Info, actiongate.Call, actiongate.Classification) (bool, bool, error) {
					return tc.marked, false, nil
				},
				record: func(_ context.Context, d agentinstance.ActionDecision) error { recorded = d; return nil },
			}
			result, err := gate.provider(
				t.Context(),
				acp.ProviderAction{
					SessionID: "agent",
					Level:     config.PermissionModeAuto,
					Kind:      tc.kind,
					ToolName:  tc.tool,
					Input:     []byte(tc.input),
				},
			)
			if err != nil || tc.subject != "" && (recorded.Subject != tc.subject || recorded.ToolID != tc.subject) {
				t.Fatalf("record=%+v err=%v", recorded, err)
			}
			switch tc.reason {
			case "run":
				if result.Decision != acp.PermissionDecisionAllowOnce || recorded.DecidedBy != "reviewer" {
					t.Fatalf("result=%+v record=%+v", result, recorded)
				}
			case "denied":
				if result.Decision != acp.PermissionDecisionRejectOnce || result.Reason != tc.reason {
					t.Fatalf("result=%+v", result)
				}
			default:
				if result.Decision != acp.PermissionDecisionPending || !result.OnceOnly || result.Reason != tc.reason {
					t.Fatalf("result=%+v", result)
				}
			}
		})
	}
}
