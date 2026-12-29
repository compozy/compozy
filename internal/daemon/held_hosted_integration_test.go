//go:build integration && !windows

package daemon

import (
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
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
