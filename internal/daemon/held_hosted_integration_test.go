//go:build integration && !windows

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/tools"
)

// IT-004 repeats admission after a decision without asking the person a second time.
func TestHeldHostedAdmissionIntegration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name              string
		denyRule, denyAll bool
	}{
		{name: "Should refuse a held send after a new deny rule", denyRule: true},
		{name: "Should refuse a held send after a change to Deny all", denyAll: true},
		{name: "Should accept the existing approval after a change to Accept edits"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newMailHarness(t)
			id := h.hold(t)
			ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
			switch {
			case tc.denyRule:
				h.policy.denyMail()
			case tc.denyAll:
				h.policy.setLevel(tools.PermissionModeDenyAll)
			default:
				h.policy.setLevel(tools.PermissionModeApproveEdits)
			}
			if err := h.resolve(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			waitForRuntimeCondition(t, "approval result after policy change", 30*time.Second, func() bool {
				status, err := h.db.GetApproval(ctx, id)
				return err == nil && status.WakeState == "done" && len(h.wakes(t, id)) > 0
			})
			status, err := h.db.GetApproval(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			decisions, _, err := h.db.Instances().
				ActionDecisions(ctx, agentinstance.DecisionQuery{InstanceID: h.instance.ID, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			answers := 0
			for _, decision := range decisions {
				if decision.ToolID == mailToolID && decision.DecidedBy == "person" && decision.Verdict == "run" {
					answers++
				}
			}
			if answers != 1 {
				t.Fatalf("expected one person decision, got %+v", decisions)
			}
			sent := h.mailbox.sent()
			if tc.denyRule || tc.denyAll {
				if status.DispatchStartedAt != nil || status.ExecutionStatus != tools.ApprovalFailed ||
					!strings.Contains(string(status.Error), "approval_no_longer_valid") ||
					len(sent) != 0 {
					t.Fatalf("invalid approval reached the backend or lost its reason: %+v, mail %v", status, sent)
				}
				return
			}
			if status.DispatchStartedAt == nil || status.ExecutionStatus != tools.ApprovalCompleted || len(sent) != 1 ||
				sent[0].To != mailOther ||
				sent[0].Body != "Status report" {
				t.Fatalf("expected one approved message: %+v, mail %v", status, sent)
			}
		})
	}
}

func TestHeldHostedErrorAnswerIntegration(t *testing.T) {
	t.Parallel()
	h := newMailHarness(t)
	id := h.hold(t)
	h.mailbox.reject.Store(true)
	if err := h.resolve(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
	waitForRuntimeCondition(t, "error answer in the approval wake", 30*time.Second, func() bool {
		status, err := h.db.GetApproval(ctx, id)
		return err == nil && status.WakeState == "done" && len(h.wakes(t, id)) > 0
	})
	status, err := h.db.GetApproval(ctx, id)
	if err != nil || status.ExecutionStatus != tools.ApprovalFailed ||
		!bytes.Contains(status.Result, []byte("invalid recipient domain")) {
		t.Fatalf("approval: %+v %v", status, err)
	}
	rows, err := h.db.Operations().List(ctx, h.instance.ID, operations.Failed)
	if err != nil || len(rows) != 1 || rows[0].ApprovalID != id || !bytes.Equal(rows[0].Receipt, status.Result) {
		t.Fatalf("operations: %+v %v", rows, err)
	}
	wakes := h.wakes(t, id)
	if len(wakes) != 1 || !strings.Contains(wakes[0].Content, "invalid recipient domain") ||
		h.mailbox.attempts.Load() != 1 ||
		len(h.mailbox.sent()) != 0 {
		t.Fatalf("wake: %+v, attempts: %d", wakes, h.mailbox.attempts.Load())
	}
}

type unavailableMailRegistry struct {
	tools.Registry
	calls int
}

func (r *unavailableMailRegistry) Call(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	r.calls++
	if r.calls == 1 {
		return tools.ToolResult{}, tools.NewToolError(
			tools.ErrorCodeUnavailable,
			req.ToolID,
			"not active",
			tools.ErrToolUnavailable,
			tools.ReasonExtensionInactive,
		)
	}
	return r.Registry.Call(ctx, scope, req)
}

func TestHostedApprovalPreClaimIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the original operation ID and receipt when a twin blocks the claim", func(t *testing.T) {
		cause := tools.NewToolError(
			tools.ErrorCodeOperationUncertain,
			mailToolID,
			"Check op-442 with mcp__mail__sent_folder.",
			operations.ErrUncertain,
		).
			WithPartialResult(tools.ToolResult{Structured: json.RawMessage(`{"sent":true}`)})
		result, err := refusedHostedDispatch(cause)
		if !errors.Is(err, cause) || !bytes.Contains(result, []byte(`"sent":true`)) {
			t.Fatalf("refusal %s: %v", result, err)
		}
		unavailable := tools.NewToolError(
			tools.ErrorCodeUnavailable,
			mailToolID,
			"mail unavailable",
			tools.ErrToolUnavailable,
		)
		if _, err := refusedHostedDispatch(unavailable); !errors.Is(err, unavailable) {
			t.Fatal(err)
		}
	})
	t.Run("Should recover a temporary outage before the claim without another approval", func(t *testing.T) {
		h := newMailHarness(t)
		id := h.hold(t)
		ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
		status, err := h.db.ResolveHeldApproval(
			ctx,
			id,
			tools.ApprovalResolution{Outcome: tools.ApprovalApproved, DecidedBy: "human"},
			time.Now(),
		)
		if err != nil {
			t.Fatal(err)
		}
		registry := &unavailableMailRegistry{Registry: h.state.toolRegistry}
		state := &bootState{registry: h.state.registry, toolRegistry: registry}
		result, err := (hostedApprovalDispatcher{state: state}).DispatchApproval(ctx, &status)
		if err != nil || registry.calls != 2 || h.mailbox.attempts.Load() != 1 ||
			!bytes.Contains(result, []byte("mail-442")) {
			t.Fatalf("calls %d receipt %s error %v", registry.calls, result, err)
		}
		if _, err := h.db.CompleteApprovalExecution(
			ctx,
			id,
			tools.ApprovalCompleted,
			result,
			nil,
			time.Now(),
		); err != nil {
			t.Fatal(err)
		}
	})
}
