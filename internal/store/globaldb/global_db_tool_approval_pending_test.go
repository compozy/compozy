package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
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

type heldTestDispatcher struct {
	db    *GlobalDB
	calls atomic.Int32
}

func (d *heldTestDispatcher) DispatchApproval(
	ctx context.Context,
	status *toolspkg.ApprovalStatus,
) (json.RawMessage, error) {
	if err := d.db.ClaimHostedApproval(ctx, status.ApprovalID, time.Now().UTC()); err != nil {
		return nil, err
	}
	d.calls.Add(1)
	return json.RawMessage(`{"ok":true}`), nil
}

func newHeldApprovalTest(t *testing.T) (context.Context, *GlobalDB, toolspkg.ApprovalRequest) {
	t.Helper()
	db := openTestGlobalDB(t)
	ctx := toolspkg.WithApprovalProfile(testutil.Context(t), store.DefaultProfileID)
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
(id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
VALUES ('ins_held',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID); err != nil {
		t.Fatal(err)
	}
	request := pendingApprovalTestRequest("", "inv-first", time.Now().Add(time.Hour))
	request.Origin = toolspkg.ApprovalOriginHostedTool
	request.InstanceID, request.SessionID = "ins_held", "session-first"
	request.ExecutorKey = string(request.Target.ToolID)
	request.EditableInput = []toolspkg.EditableField{{Path: "/name", Kind: "text", Label: "Name"}}
	request.Args = json.RawMessage(`{"name":"first","value":1}`)
	return ctx, db, request
}

func TestGlobalDBHeldApprovals(t *testing.T) {
	t.Parallel()
	t.Run("Should store one identical request and accept one concurrent decision [UT-007]", func(t *testing.T) {
		t.Parallel()
		ctx, db, request := newHeldApprovalTest(t)
		dispatcher := &heldTestDispatcher{db: db}
		var wakes, held, withdrawals atomic.Int32
		coordinator, err := toolspkg.NewApprovalCoordinator(
			db,
			dispatcher,
			toolspkg.WithApprovalWakeChanged(func() { wakes.Add(1) }),
			toolspkg.WithHeldApprovalResolved(func() { withdrawals.Add(1) }),
			toolspkg.WithApprovalObserver(func(_ context.Context, status toolspkg.ApprovalStatus) {
				if status.ApprovalStatus == toolspkg.ApprovalPending {
					held.Add(1)
				}
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := coordinator.Close(); err != nil {
				t.Error(err)
			}
		})
		var tickets [2]toolspkg.ApprovalTicket
		var errs [2]error
		var wg sync.WaitGroup
		for i := range tickets {
			wg.Go(func() {
				r := request
				if i == 1 {
					r.InvocationID = "inv-second"
					r.Args = json.RawMessage(`{"value":1,"name":"first"}`)
				}
				tickets[i], errs[i] = coordinator.Begin(ctx, r)
			})
		}
		wg.Wait()
		id := tickets[0].ApprovalID
		if errs[0] != nil || errs[1] != nil || id == "" || tickets[1].ApprovalID != id || dispatcher.calls.Load() != 0 {
			t.Fatalf("duplicate tickets %+v, errors %v", tickets, errs)
		}
		rows, err := coordinator.List(
			ctx,
			toolspkg.ApprovalFilter{InstanceID: request.InstanceID, SessionID: request.SessionID},
		)
		if err != nil || len(rows) != 1 || len(rows[0].EditableInput) != 1 || rows[0].InputDigest == "" ||
			rows[0].InputDigest != rows[0].RequestDigest {
			t.Fatalf("pending rows %+v: %v", rows, err)
		}
		foreign, err := coordinator.List(
			toolspkg.WithApprovalProfile(ctx, "foreign"),
			toolspkg.ApprovalFilter{State: "all"},
		)
		if err != nil || len(foreign) != 0 {
			t.Fatalf("foreign approvals %+v: %v", foreign, err)
		}
		for i := range errs {
			wg.Go(func() {
				errs[i] = coordinator.ResolveWith(
					ctx,
					id,
					toolspkg.ApprovalResolution{
						Outcome:   toolspkg.ApprovalDenied,
						DecidedBy: "human",
						Note:      "Wait for review.",
					},
				)
			})
		}
		wg.Wait()
		oneWinner := errs[0] == nil && errors.Is(errs[1], toolspkg.ErrApprovalTerminal) ||
			errs[1] == nil && errors.Is(errs[0], toolspkg.ErrApprovalTerminal)
		if !oneWinner {
			t.Fatalf("concurrent decisions %v", errs)
		}
		if withdrawals.Load() != 1 {
			t.Fatalf("withdrawal notifications = %d, want one committed refusal", withdrawals.Load())
		}
		for _, ticket := range tickets {
			select {
			case <-ticket.Completion:
			default:
				t.Fatal("missing terminal signal")
			}
		}
		row, err := coordinator.Status(ctx, id)
		if err != nil || row.WakeState != "due" || row.DecidedBy != "human" || row.DecisionNote != "Wait for review." ||
			row.ExecutionStatus != "" ||
			wakes.Load() != 1 {
			t.Fatalf("refusal %+v: %v", row, err)
		}
		if err := coordinator.Close(); err != nil {
			t.Fatal(err)
		}
		if held.Load() != 1 {
			t.Fatalf("held events = %d", held.Load())
		}
	})
	t.Run("Should expire a matching request in the insertion transaction and keep a single wake", func(t *testing.T) {
		t.Parallel()
		ctx, db, request := newHeldApprovalTest(t)
		now := approvalGrantTestTime()
		request.ExpiresAt = now.Add(time.Hour)
		old, err := db.CreateApproval(ctx, "apr_old", request, now)
		if err != nil {
			t.Fatal(err)
		}
		request.InvocationID = "inv-after-expiry"
		request.ExpiresAt = old.ExpiresAt.Add(time.Hour)
		fresh, err := db.CreateApproval(ctx, "apr_fresh", request, old.ExpiresAt)
		if err != nil || fresh.ApprovalID == old.ApprovalID || fresh.ExpiredPredecessorID != old.ApprovalID {
			t.Fatalf("replacement %+v: %v", fresh, err)
		}
		expired, err := db.GetApproval(ctx, old.ApprovalID)
		if err != nil || expired.ApprovalStatus != toolspkg.ApprovalTimedOut || expired.WakeState != "due" {
			t.Fatalf("old row %+v: %v", expired, err)
		}
		if rows, err := db.ExpireApprovals(ctx, old.ExpiresAt); err != nil || len(rows) != 0 {
			t.Fatalf("second expiry %+v: %v", rows, err)
		}
		request.InvocationID = "inv-other-input"
		request.Args = json.RawMessage(`{"name":"changed","value":1}`)
		changed, err := db.CreateApproval(ctx, "apr_changed", request, old.ExpiresAt)
		if err != nil || changed.ApprovalID == fresh.ApprovalID {
			t.Fatalf("changed input %+v: %v", changed, err)
		}
		if _, err := db.ResolveApproval(
			ctx,
			fresh.ApprovalID,
			toolspkg.ApprovalApproved,
			fresh.ExpiresAt.Add(time.Millisecond),
		); !errors.Is(
			err,
			toolspkg.ErrApprovalTerminal,
		) {
			t.Fatalf("late decision: %v", err)
		}
		if _, err := db.ResolveApproval(
			ctx,
			changed.ApprovalID,
			toolspkg.ApprovalApproved,
			changed.ExpiresAt.Add(-time.Millisecond),
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run(
		"Should separate provider grants from hosted dispatch and recover only unclaimed effects",
		func(t *testing.T) {
			t.Parallel()
			ctx, db, request := newHeldApprovalTest(t)
			now := time.Now().UTC()
			for _, id := range []string{"apr_claimed", "apr_unclaimed", "apr_provider"} {
				r := request
				r.InvocationID = id
				if id == "apr_unclaimed" {
					r.Args = json.RawMessage(`{"value":2}`)
				}
				if id == "apr_provider" {
					r.Origin = toolspkg.ApprovalOriginProviderRequest
					r.Target.Kind = toolspkg.ApprovalTargetProviderAction
					r.EditableInput = nil
				}
				row, err := db.CreateApproval(ctx, id, r, now)
				if err != nil || row.ApprovalID != id {
					t.Fatalf("created %+v: %v", row, err)
				}
				row, err = db.ResolveApproval(ctx, id, toolspkg.ApprovalApproved, now)
				if err != nil {
					t.Fatal(err)
				}
				if id == "apr_provider" {
					if row.GrantState != "waiting" || row.ExecutionStatus != "" || row.WakeState != "due" ||
						row.ResumeFence {
						t.Fatalf("provider %+v", row)
					}
					r.InvocationID = "repeat-provider"
					same, err := db.CreateApproval(ctx, "apr_provider_again", r, now)
					if err != nil || same.ApprovalID != id || same.GrantState != "waiting" {
						t.Fatalf("approved grant %+v: %v", same, err)
					}
				}
			}
			if err := db.ClaimHostedApproval(ctx, "apr_claimed", now); err != nil {
				t.Fatal(err)
			}
			if err := db.ClaimHostedApproval(
				ctx,
				"apr_claimed",
				now,
			); !errors.Is(
				err,
				toolspkg.ErrApprovalDispatchFenced,
			) {
				t.Fatalf("duplicate claim: %v", err)
			}
			expired := request
			expired.InvocationID = "timeout"
			expired.Args = json.RawMessage(`{"value":3}`)
			expired.ExpiresAt = now.Add(-time.Minute)
			if _, err := db.CreateApproval(ctx, "apr_expired", expired, now.Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			var withdrawals atomic.Int32
			dispatcher := &heldTestDispatcher{db: db}
			done := make(chan struct{}, 1)
			coordinator, err := toolspkg.NewApprovalCoordinator(
				db,
				dispatcher,
				toolspkg.WithHeldApprovalResolved(func() { withdrawals.Add(1) }),
				toolspkg.WithApprovalObserver(func(_ context.Context, row toolspkg.ApprovalStatus) {
					if row.ExecutionStatus == toolspkg.ApprovalCompleted {
						done <- struct{}{}
					}
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := coordinator.Close(); err != nil {
					t.Error(err)
				}
			})
			start, err := coordinator.PrepareRecovery(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if withdrawals.Load() != 1 {
				t.Fatalf("withdrawal signals for expired holds = %d", withdrawals.Load())
			}
			claimed, err := db.GetApproval(ctx, "apr_claimed")
			if err != nil || claimed.ExecutionStatus != toolspkg.ApprovalUncertain || dispatcher.calls.Load() != 0 {
				t.Fatalf(
					"before providers are ready: claimed=%+v calls=%d err=%v",
					claimed,
					dispatcher.calls.Load(),
					err,
				)
			}
			start()
			start()
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if dispatcher.calls.Load() != 1 {
				t.Fatalf("dispatch count %d", dispatcher.calls.Load())
			}
			for id, want := range map[string]toolspkg.ApprovalExecutionStatus{"apr_claimed": toolspkg.ApprovalUncertain, "apr_unclaimed": toolspkg.ApprovalCompleted} {
				row, err := db.GetApproval(ctx, id)
				if err != nil || row.ExecutionStatus != want || row.DispatchStartedAt == nil || row.WakeState != "due" {
					t.Fatalf("recovered %+v: %v", row, err)
				}
			}
		},
	)
}
