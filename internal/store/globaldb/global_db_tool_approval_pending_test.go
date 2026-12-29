package globaldb

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// Suite: durable asynchronous tool approvals.
// Invariant: pending approvals are workspace-owned, resolve once, atomically fence dispatch,
// recover ambiguous execution without replay, and survive the 00078 upgrade/reopen boundary.
// Owning layer: GlobalDB pending-approval repository. Canonical suite: this file.
func TestGlobalDBToolApprovalPending(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the component origin after a read", func(t *testing.T) {
		t.Parallel()
		ctx := toolspkg.WithApprovalProfile(testutil.Context(t), store.DefaultProfileID)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "approval-component", t.TempDir())
		now := approvalGrantTestTime()
		request := pendingApprovalTestRequest(workspaceID, "invocation-component", now.Add(time.Minute))
		request.CommandID = "transcript-component"
		request.Origin = toolspkg.ApprovalOriginComponent
		created, err := globalDB.CreateApproval(ctx, "apr_component", request, now)
		if err != nil {
			t.Fatalf("CreateApproval() error = %v", err)
		}
		stored, err := globalDB.GetApproval(ctx, created.ApprovalID)
		if err != nil {
			t.Fatalf("GetApproval() error = %v", err)
		}
		if stored.Origin != toolspkg.ApprovalOriginComponent {
			t.Fatalf("GetApproval() origin = %q, want component", stored.Origin)
		}
	})

	t.Run("Should fence transitions recover ambiguous dispatch and cascade workspace deletion", func(t *testing.T) {
		t.Parallel()
		ctx := toolspkg.WithApprovalProfile(testutil.Context(t), store.DefaultProfileID)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "approval-pending", t.TempDir())
		now := approvalGrantTestTime()
		created, err := globalDB.CreateApproval(
			ctx,
			"apr_pending",
			pendingApprovalTestRequest(workspaceID, "invocation-pending", now.Add(time.Minute)),
			now,
		)
		if err != nil {
			t.Fatalf("CreateApproval() error = %v", err)
		}
		if created.Origin != toolspkg.ApprovalOriginPalette {
			t.Fatalf("CreateApproval() origin = %q, want palette", created.Origin)
		}
		if created.ApprovalStatus != toolspkg.ApprovalPending || created.ResumeFence {
			t.Fatalf("CreateApproval() = %#v, want unfenced pending", created)
		}
		foreignProfileID := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if _, err := globalDB.db.ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, 'approval-foreign', '#5FBF85', 'circle', 'active', ?)`,
			foreignProfileID,
			store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert foreign approval profile error = %v", err)
		}
		foreignContext := toolspkg.WithApprovalProfile(testutil.Context(t), foreignProfileID)
		if _, err := globalDB.GetApproval(foreignContext, created.ApprovalID); !errors.Is(
			err,
			toolspkg.ErrApprovalNotFound,
		) {
			t.Fatalf("GetApproval(foreign profile) error = %v, want ErrApprovalNotFound", err)
		}
		if _, err := globalDB.ResolveApproval(
			foreignContext,
			created.ApprovalID,
			toolspkg.ApprovalDenied,
			now.Add(time.Second),
		); !errors.Is(err, toolspkg.ErrApprovalNotFound) {
			t.Fatalf("ResolveApproval(foreign profile) error = %v, want ErrApprovalNotFound", err)
		}
		claimed, err := globalDB.ResolveApproval(
			ctx,
			created.ApprovalID,
			toolspkg.ApprovalApproved,
			now.Add(time.Second),
		)
		if err != nil {
			t.Fatalf("ResolveApproval() error = %v", err)
		}
		if claimed.ExecutionStatus != toolspkg.ApprovalDispatching || !claimed.ResumeFence {
			t.Fatalf("ResolveApproval() = %#v, want atomically fenced dispatch", claimed)
		}
		if _, err := globalDB.ResolveApproval(
			ctx,
			created.ApprovalID,
			toolspkg.ApprovalDenied,
			now.Add(2*time.Second),
		); !errors.Is(err, toolspkg.ErrApprovalTerminal) {
			t.Fatalf("ResolveApproval(duplicate) error = %v, want ErrApprovalTerminal", err)
		}
		recovered, err := globalDB.RecoverDispatchingApprovals(ctx, now.Add(3*time.Second))
		if err != nil {
			t.Fatalf("RecoverDispatchingApprovals() error = %v", err)
		}
		if len(recovered) != 1 || recovered[0].ExecutionStatus != toolspkg.ApprovalUncertain {
			t.Fatalf("RecoverDispatchingApprovals() = %#v, want one uncertain", recovered)
		}
		if err := globalDB.DeleteWorkspace(ctx, workspaceID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		var count int
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM tool_approval_pending WHERE workspace_id = ?`,
			workspaceID,
		).Scan(&count); err != nil {
			t.Fatalf("query pending approval cascade count error = %v", err)
		}
		if count != 0 {
			t.Fatalf("pending approval cascade count = %d, want 0", count)
		}
	})
}
func pendingApprovalTestRequest(
	workspaceID string,
	invocationID string,
	expiresAt time.Time,
) toolspkg.ApprovalRequest {
	return toolspkg.ApprovalRequest{
		ProfileID:   store.DefaultProfileID,
		WorkspaceID: workspaceID, InvocationID: invocationID,
		Target: toolspkg.ApprovalTarget{
			Kind: toolspkg.ApprovalTargetTool, ToolID: toolspkg.ToolID("compozy__test"),
		},
		Args: json.RawMessage(`{"value":1}`), ExpiresAt: expiresAt,
	}
}
