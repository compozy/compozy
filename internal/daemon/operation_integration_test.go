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

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func (m *mailLedger) readSent(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	records := make([]map[string]string, len(m.messages))
	for i, message := range m.messages {
		records[i] = map[string]string{
			"to":      message.To,
			"body":    message.Body,
			"sent_at": m.sentAt[i].Format(time.RFC3339Nano),
		}
	}
	return &sdkmcp.CallToolResult{
		StructuredContent: map[string]any{"messages": records},
		Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: "Sent messages."}},
	}, nil
}

func TestOperationReceiptRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		commit bool
		state  operations.State
		status tools.ApprovalExecutionStatus
	}{
		{"before the joint commit", false, operations.Uncertain, tools.ApprovalUncertain},
		{"after the joint commit", true, operations.Confirmed, tools.ApprovalCompleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newMailHarness(t)
			ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
			id := h.hold(t)
			status, err := h.db.ResolveHeldApproval(
				ctx,
				id,
				tools.ApprovalResolution{Outcome: tools.ApprovalApproved, DecidedBy: "human"},
				time.Now(),
			)
			if err != nil {
				t.Fatal(err)
			}
			// Drive the coordinator steps separately to stop at a precise transaction boundary.
			result, err := (hostedApprovalDispatcher{state: h.state}).DispatchApproval(ctx, status)
			if err != nil || !bytes.Contains(result, []byte("mail-442")) {
				t.Fatalf("dispatch %s %v", result, err)
			}
			repo := h.db.Operations()
			rows, err := repo.List(ctx, h.instance.ID, operations.Sent)
			if err != nil || len(rows) != 1 || rows[0].ApprovalID != id {
				t.Fatalf("sent %v %v", rows, err)
			}
			if _, err := repo.Finish(
				ctx,
				rows[0].ID,
				operations.Receipt{State: operations.Confirmed, Result: result},
			); !errors.Is(
				err,
				operations.ErrTransition,
			) {
				t.Fatal("split the receipt from the approval", err)
			}
			if tc.commit {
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
			}
			if err := h.coordinator.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			op, err := repo.Get(ctx, rows[0].ID)
			if err != nil || op.State != tc.state {
				t.Fatalf("operation %v %v", op, err)
			}
			saved, err := h.db.GetApproval(ctx, id)
			if err != nil || saved.ExecutionStatus != tc.status || !bytes.Equal(saved.Result, op.Receipt) {
				t.Fatalf("approval %v, receipt %s, %v", saved, op.Receipt, err)
			}
			if tc.commit {
				if !bytes.Contains(op.Receipt, []byte("mail-442")) {
					t.Fatalf("missing receipt %s", op.Receipt)
				}
			} else {
				h.policy.setLevel(tools.PermissionModeApproveAll)
				scope := tools.Scope{
					ProfileID:   h.instance.ProfileID,
					SessionID:   status.SessionID,
					AgentName:   h.instance.AgentName,
					WorkspaceID: h.instance.WorkspaceID,
				}
				_, err := h.state.toolRegistry.Call(
					ctx,
					scope,
					tools.CallRequest{ToolID: mailToolID, Input: status.Args, TurnID: "next", ToolCallID: "repeat"},
				)
				if !errors.Is(err, operations.ErrUncertain) ||
					!strings.Contains(err.Error(), "mcp__mail__sent_folder") {
					t.Fatalf("repeat: %v", err)
				}
				proof := operations.Proof{InstanceID: h.instance.ID, SessionID: status.SessionID, Sent: true}
				if err := repo.Resolve(ctx, op.ID, proof); !errors.Is(err, operations.ErrProofRequired) {
					t.Fatalf("resolved without evidence: %v", err)
				}
				if _, err := h.state.toolRegistry.Call(
					ctx,
					scope,
					tools.CallRequest{
						ToolID:     "mcp__mail__sent_folder",
						Input:      json.RawMessage(`{}`),
						TurnID:     "next",
						ToolCallID: "read",
					},
				); err != nil {
					t.Fatal(err)
				}
				if err := repo.Resolve(ctx, op.ID, proof); err != nil {
					t.Fatal(err)
				}
				saved, err = h.db.GetApproval(ctx, id)
				if err != nil || saved.ExecutionStatus != tools.ApprovalCompleted {
					t.Fatalf("linked approval %v %v", saved, err)
				}
			}
			if messages := h.mailbox.sent(); len(messages) != 1 || messages[0].To != mailOther {
				t.Fatalf("messages %v", messages)
			}
		})
	}
}
