package globaldb

import (
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/operations"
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
