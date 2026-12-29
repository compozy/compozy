package globaldb

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/tools"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

func TestExternalOperationClaims(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	owner := adoptCheckedInstance(t, db, "send-claims")
	repo := db.Operations()
	request := operations.Operation{
		InstanceID:   owner.ID,
		SessionID:    owner.MainSessionID,
		ToolID:       "send",
		EffectDigest: "effect",
	}
	prepare := func(key string) operations.Operation {
		t.Helper()
		request.RequestKey = key
		op, err := repo.Prepare(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	a, b, late := prepare("a"), prepare("b"), prepare("late")
	if err := repo.Finish(
		ctx,
		a.ID,
		operations.Receipt{State: operations.Confirmed},
	); !errors.Is(
		err,
		operations.ErrTransition,
	) {
		t.Fatal("confirmed a prepared operation", err)
	}
	type claim struct {
		id  string
		err error
	}
	claims := make(chan claim, 2)
	start := make(chan struct{})
	for _, id := range []string{a.ID, b.ID} {
		go func() { <-start; claims <- claim{id, repo.MarkSent(ctx, id)} }()
	}
	close(start)
	winner, blocked := <-claims, <-claims
	if winner.err != nil {
		winner, blocked = blocked, winner
	}
	if winner.err != nil || !errors.Is(blocked.err, operations.ErrUncertain) {
		t.Fatalf("claims: %v %v", winner.err, blocked.err)
	}
	request.RequestKey = "next"
	if op, err := repo.Prepare(ctx, request); !errors.Is(err, operations.ErrUncertain) || op.ID != winner.id {
		t.Fatalf("sent twin %v %v", op, err)
	}
	if err := repo.Finish(
		ctx,
		winner.id,
		operations.Receipt{State: operations.Failed, BeforeSend: true},
	); !errors.Is(
		err,
		operations.ErrTransition,
	) {
		t.Fatal("a losing caller canceled a send", err)
	}
	answer := operations.Receipt{State: operations.Confirmed, Result: []byte(`{"receipt":"442"}`)}
	if err := repo.Finish(ctx, winner.id, answer); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkSent(ctx, late.ID); !errors.Is(err, operations.ErrConfirmed) {
		t.Fatal("sent a completed twin", err)
	}
	for _, id := range []string{late.ID, blocked.id, winner.id} {
		op, err := repo.Get(ctx, id)
		if err != nil || op.State != operations.Confirmed || string(op.Receipt) != string(answer.Result) {
			t.Fatalf("receipt %v %v", op, err)
		}
		if err := repo.Finish(ctx, id, answer); !errors.Is(err, operations.ErrTransition) {
			t.Fatal("confirmed twice", err)
		}
	}
	next := prepare("next")
	if err := repo.MarkSent(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if recovered, err := repo.Recover(
		ctx,
	); err != nil || len(recovered) != 1 || recovered[0].ID != next.ID ||
		recovered[0].State != operations.Uncertain {
		t.Fatalf("recover %v %v", recovered, err)
	}
	request.RequestKey = "later"
	if op, err := repo.Prepare(ctx, request); !errors.Is(err, operations.ErrUncertain) || op.ID != next.ID {
		t.Fatalf("uncertain twin %v %v", op, err)
	}
}

func TestExternalOperationRetries(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	owner := adoptCheckedInstance(t, db, "send-retry")
	ctx := t.Context()
	repo := db.Operations()
	for _, request := range []operations.Operation{{EffectDigest: "send", KeyPath: "/key", RepeatKey: "saved"}, {EffectDigest: "update", RepeatUpdate: true}} {
		request.InstanceID, request.SessionID, request.ToolID, request.RequestKey = owner.ID, owner.MainSessionID, request.EffectDigest, request.EffectDigest
		for _, before := range []bool{true, false} {
			op, err := repo.Prepare(ctx, request)
			if err != nil || op.State != operations.Prepared {
				t.Fatalf("prepare %v %v", op, err)
			}
			if !before {
				if err := repo.MarkSent(ctx, op.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.Finish(
				ctx,
				op.ID,
				operations.Receipt{State: operations.Failed, BeforeSend: before},
			); err != nil {
				t.Fatal(err)
			}
		}
		op, err := repo.Prepare(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkSent(ctx, op.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.Finish(
			ctx,
			op.ID,
			operations.Receipt{State: operations.Uncertain, Result: []byte(`{"sent":true}`)},
		); err != nil {
			t.Fatal(err)
		}
		request.RequestKey += "-retry"
		if request.KeyPath != "" {
			request.RepeatKey = "new"
		}
		retry, err := repo.Prepare(ctx, request)
		if err != nil || retry.ID != op.ID || retry.RepeatKey != op.RepeatKey {
			t.Fatalf("retry %v %v", retry, err)
		}
		if err := repo.Reclaim(ctx, retry); err != nil {
			t.Fatal(err)
		}
		if err := repo.Reclaim(ctx, retry); !errors.Is(err, operations.ErrUncertain) {
			t.Fatal("concurrent retry", err)
		}
		sent, err := repo.Get(ctx, op.ID)
		if err != nil || sent.State != operations.Sent || len(sent.Receipt) != 0 {
			t.Fatalf("reclaim %v %v", sent, err)
		}
	}
}

func TestMobileUncertainOperations(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	first := adoptCheckedInstance(t, db, "mobile-first")
	ctx := tools.WithApprovalProfile(t.Context(), first.ProfileID)
	second := adoptCheckedInstance(t, db, "mobile-second")
	repo := db.Operations()
	create := func(key, instanceID, sessionID string) string {
		t.Helper()
		op, err := repo.Prepare(
			ctx,
			operations.Operation{
				InstanceID:   instanceID,
				SessionID:    sessionID,
				ToolID:       "send",
				EffectDigest: key,
				RequestKey:   key,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkSent(ctx, op.ID); err != nil {
			t.Fatal(err)
		}
		if err := repo.Finish(ctx, op.ID, operations.Receipt{State: operations.Uncertain}); err != nil {
			t.Fatal(err)
		}
		return op.ID
	}
	own := create("own", first.ID, first.MainSessionID)
	create("second", second.ID, second.MainSessionID)
	mismatch := create("mismatch", second.ID, first.MainSessionID)
	orphan := create("missing", first.ID, first.MainSessionID)
	// Simulate an approval that no longer exists after the send.
	if _, err := db.DB().
		ExecContext(ctx, "UPDATE external_operations SET approval_id='missing-approval' WHERE id=?", orphan); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.ListMobileUncertain(ctx, first.ProfileID, "")
	if err != nil || len(rows) != 2 {
		t.Fatalf("scope = %+v, %v", rows, err)
	}
	rows, err = repo.ListMobileUncertain(ctx, first.ProfileID, first.ID)
	if err != nil || len(rows) != 1 || rows[0].ID != own || rows[0].WorkspaceID != first.WorkspaceID {
		t.Fatalf("first = %+v, %v", rows, err)
	}
	rows, err = repo.ListMobileUncertain(ctx, "other-profile", "")
	if err != nil || len(rows) != 0 {
		t.Fatalf("other profile = %+v, %v", rows, err)
	}
	for _, tc := range []struct{ id, instance, profile string }{
		{orphan, first.ID, first.ProfileID}, {own, first.ID, "other-profile"}, {own, second.ID, first.ProfileID}, {mismatch, second.ID, second.ProfileID},
	} {
		err := repo.Resolve(
			ctx,
			tc.id,
			operations.Proof{MobileProfileID: tc.profile, InstanceID: tc.instance, Person: true, Sent: true},
		)
		if !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("foreign resolution = %v", err)
		}
	}
	if err := repo.Resolve(
		ctx,
		own,
		operations.Proof{MobileProfileID: first.ProfileID, InstanceID: first.ID, Person: true, Sent: false},
	); err != nil {
		t.Fatal(err)
	}
	rows, err = repo.ListMobileUncertain(ctx, first.ProfileID, first.ID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("resolved action = %+v, %v", rows, err)
	}

	proof := operations.Proof{InstanceID: first.ID, Person: true, Sent: false}
	if err := repo.Resolve(ctx, orphan, proof); err != nil {
		t.Fatal(err)
	}
	if op, err := repo.Get(ctx, orphan); err != nil || op.State != operations.Resolved || op.Resolution == nil || op.Resolution.Sent {
		t.Fatalf("orphan resolution=%+v err=%v", op, err)
	}
	// The effect is available again after the person confirms it was not sent.
	retry := create("new-effect", first.ID, first.MainSessionID)
	target := registerWorkspaceForGlobalTests(t, db, "reach-target", t.TempDir())
	now := approvalGrantTestTime()
	request := pendingApprovalTestRequest(target, "invocation-reach", now.Add(time.Minute))
	request.InstanceID, request.SessionID = first.ID, first.MainSessionID
	request.Origin = tools.ApprovalOriginHostedTool
	request.ExecutorKey = string(request.Target.ToolID)
	approval, err := db.CreateApproval(ctx, "apr_reach", request, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(ctx, "UPDATE external_operations SET approval_id=?,effect_digest='missing' WHERE id=?", approval.ApprovalID, retry); err != nil {
		t.Fatal(err)
	}
	if err := repo.Resolve(ctx, retry, proof); !errors.Is(err, operations.ErrNotUncertain) {
		t.Fatalf("existing pending approval = %v", err)
	}
	if op, err := repo.Get(ctx, retry); err != nil || op.State != operations.Uncertain {
		t.Fatalf("rollback=%+v err=%v", op, err)
	}
	if err := db.DeleteWorkspace(ctx, target); err != nil {
		t.Fatal(err)
	}
	if err := repo.Resolve(ctx, retry, proof); err != nil {
		t.Fatal(err)
	}
}

func TestMobileUncertainOperationAfterRotation(t *testing.T) {
	t.Parallel()
	db := openTestGlobalDB(t)
	owner := adoptCheckedInstance(t, db, "retry-owner")
	foreign := adoptCheckedInstance(t, db, "retry-foreign")
	ctx := tools.WithApprovalProfile(t.Context(), owner.ProfileID)
	repo := db.Operations()
	approve := func(id, sessionID string) {
		t.Helper()
		now := time.Now()
		req := pendingApprovalTestRequest(owner.WorkspaceID, "inv-"+id, now.Add(time.Hour))
		req.InstanceID, req.SessionID = owner.ID, sessionID
		req.Origin, req.ExecutorKey = tools.ApprovalOriginHostedTool, string(req.Target.ToolID)
		if _, err := db.CreateApproval(ctx, id, req, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ResolveApproval(ctx, id, tools.ApprovalApproved, now); err != nil {
			t.Fatal(err)
		}
	}
	uncertain := func(id string) {
		t.Helper()
		if _, err := db.CompleteApprovalExecution(ctx, id, tools.ApprovalUncertain,
			nil, []byte(`{"code":"operation_uncertain"}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	approve("apr_first", owner.MainSessionID)
	op, err := repo.Prepare(ctx, operations.Operation{
		InstanceID: owner.ID, SessionID: owner.MainSessionID, ToolID: "compozy__test", ApprovalID: "apr_first",
		EffectDigest: "effect", KeyPath: "/key", RepeatKey: "stable", RequestKey: "first",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkSent(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	uncertain("apr_first")
	const next = "sess-next"
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID: next, AgentName: owner.AgentName, ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID,
		State: "active", RuntimeStatus: store.SessionRuntimeUnbound,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Instances().PublishRotation(ctx, agentinstance.RotationPublication{
		InstanceID: owner.ID, PredecessorID: owner.MainSessionID, SuccessorID: next,
	}); err != nil {
		t.Fatal(err)
	}
	approve("apr_next", next)
	retry, err := repo.Get(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	retry.RequestKey, retry.SessionID, retry.ApprovalID = "next", foreign.MainSessionID, ""
	if err := repo.Reclaim(ctx, retry); !errors.Is(err, operations.ErrTransition) {
		t.Fatalf("foreign session retry: %v", err)
	}
	retry.SessionID, retry.ApprovalID = owner.MainSessionID, "apr_next"
	if err := repo.Reclaim(ctx, retry); !errors.Is(err, operations.ErrTransition) {
		t.Fatalf("mismatched approval retry: %v", err)
	}
	retry.SessionID = next
	if err := repo.Reclaim(ctx, retry); err != nil {
		t.Fatal(err)
	}
	uncertain("apr_next")
	rows, err := repo.ListMobileUncertain(ctx, owner.ProfileID, owner.ID)
	if err != nil || len(rows) != 1 || rows[0].SessionID != next ||
		rows[0].ApprovalID != "apr_next" || rows[0].ID != op.ID || rows[0].RepeatKey != "stable" {
		t.Fatalf("mobile retry = %+v, %v", rows, err)
	}
	if err := repo.Resolve(ctx, op.ID, operations.Proof{
		MobileProfileID: owner.ProfileID, InstanceID: owner.ID, Person: true, Sent: true,
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"apr_first", "apr_next"} {
		row, err := db.GetApproval(ctx, id)
		if err != nil || row.ExecutionStatus != tools.ApprovalCompleted {
			t.Fatalf("resolved approval %s: %v, %v", id, row.ExecutionStatus, err)
		}
	}
}
