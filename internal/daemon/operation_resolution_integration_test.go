//go:build integration && !windows

package daemon

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

func TestOperationResolutionWake(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		person bool
	}{
		{"Should send one result to the main session after a person confirms delivery [IT-017]", true},
		{"Should close the approval without another prompt after a verified read [IT-017]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newMailHarness(t)
			id := h.hold(t)
			ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
			if _, err := h.db.ResolveHeldApproval(
				ctx,
				id,
				tools.ApprovalResolution{Outcome: tools.ApprovalApproved, DecidedBy: "human"},
				time.Now(),
			); err != nil {
				t.Fatal(err)
			}
			repo := h.db.Operations()
			op, err := repo.Prepare(
				ctx,
				operations.Operation{
					SessionID:    h.instance.MainSessionID,
					InstanceID:   h.instance.ID,
					ApprovalID:   id,
					ToolID:       mailToolID,
					RequestKey:   id,
					EffectDigest: "delivery-" + id,
					Target:       mailOther,
					Content:      "Status report",
					Server:       "mail",
					Account:      "work",
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.MarkSent(ctx, op.ID); err != nil {
				t.Fatal(err)
			}
			h.mailbox.deliver(mailEnvelope{To: mailOther, Body: "Status report"})
			if _, err := h.db.CompleteApprovalExecution(
				ctx,
				id,
				tools.ApprovalUncertain,
				nil,
				json.RawMessage(`{"code":"uncertain"}`),
				time.Now(),
			); err != nil {
				t.Fatal(err)
			}
			h.sessions.NotifyApprovalWake()
			waitForRuntimeCondition(t, "initial uncertainty result", 30*time.Second, func() bool {
				row, err := h.db.GetApproval(ctx, id)
				return err == nil && row.WakeState == "done" && len(h.wakes(t, id)) == 1
			})
			proof := operations.Proof{InstanceID: h.instance.ID, Person: tc.person, Sent: true}
			if !tc.person {
				proof.SessionID = h.instance.MainSessionID
				if err := repo.Resolve(ctx, op.ID, proof); !errors.Is(err, operations.ErrProofRequired) {
					t.Fatalf("unverified resolution: %v", err)
				}
				read := operations.Read{
					SessionID:  proof.SessionID,
					InstanceID: h.instance.ID,
					ToolID:     "mcp__mail__list",
					Server:     "mail",
					Account:    "work",
					StartedAt:  time.Now(),
					Result: json.RawMessage(
						`{"to":"other@example.org","subject":"Status report","sent_at":"` + time.Now().
							UTC().
							Format(time.RFC3339Nano) +
							`"}`,
					),
				}
				if err := repo.RecordRead(ctx, read); err != nil {
					t.Fatal(err)
				}
			}
			if tc.person {
				scope := tools.Scope{
					Operator:    true,
					ProfileID:   h.instance.ProfileID,
					WorkspaceID: h.instance.WorkspaceID,
				}
				result, err := h.daemon.toolRegistry.Call(ctx, scope, tools.CallRequest{
					ToolID: tools.ToolIDOperationList, ToolCallID: "list-uncertain",
					Input: json.RawMessage(`{"instance_id":"` + h.instance.ID + `","state":"uncertain"}`),
				})
				if err != nil || !strings.Contains(string(result.Structured), op.ID) {
					t.Fatalf("uncertain operations: %s %v", result.Structured, err)
				}
				result, err = h.daemon.toolRegistry.Call(ctx, scope, tools.CallRequest{
					ToolID:     tools.ToolIDOperationResolve,
					ToolCallID: "resolve-uncertain",
					Input: json.RawMessage(
						`{"instance_id":"` + h.instance.ID + `","operation_id":"` + op.ID + `","sent":true}`,
					),
				})
				if err != nil || !strings.Contains(string(result.Structured), "resolved") {
					t.Fatalf("resolution: %s %v", result.Structured, err)
				}
			} else if err := repo.Resolve(ctx, op.ID, proof); err != nil {
				t.Fatal(err)
			}
			if err := repo.Resolve(ctx, op.ID, proof); !errors.Is(err, operations.ErrNotUncertain) {
				t.Fatalf("duplicate resolution: %v", err)
			}
			if tc.person {
				waitForRuntimeCondition(t, "operator resolution", 30*time.Second, func() bool {
					row, err := repo.Get(ctx, op.ID)
					return err == nil && row.Resolution != nil && row.Resolution.WakeState == "done" &&
						len(h.wakes(t, op.ID)) == 1
				})
			}
			if err := h.sessions.RecoverApprovalWakes(ctx); err != nil {
				t.Fatal(err)
			}
			status, err := h.db.GetApproval(ctx, id)
			if err != nil || status.ExecutionStatus != tools.ApprovalCompleted || len(h.mailbox.sent()) != 1 {
				t.Fatalf("approval %+v, mail %v, error %v", status, h.mailbox.sent(), err)
			}
			wakes := h.wakes(t, op.ID)
			if !tc.person {
				if len(wakes) != 0 {
					t.Fatalf("unexpected prompt: %+v", wakes)
				}
				return
			}
			if len(wakes) != 1 {
				t.Fatalf("resolution prompts: %+v", wakes)
			}
			event, err := transcript.UnmarshalAgentEvent(wakes[0].Content)
			if err != nil || event.MessageIDValue() != "operation:"+op.ID || !strings.Contains(event.Text, "sent") {
				t.Fatalf("resolution event: %+v %v", event, err)
			}
		})
	}
}
