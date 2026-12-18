package globaldb

import (
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func testCheckoutActivityInterval(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	var history store.CheckoutHistory = db
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, activity := range []store.CheckoutActivity{
		{SessionID: "s", CheckoutRoot: "/first", LastTurnAt: at, ReadOnlyProven: true},
		{SessionID: "s", CheckoutRoot: "/first", LastTurnAt: at.Add(time.Minute)},
		{SessionID: "s", CheckoutRoot: "/second", LastTurnAt: at.Add(2 * time.Minute), ReadOnlyProven: true},
		{SessionID: "s", CheckoutRoot: "/first", LastTurnAt: at.Add(3 * time.Minute), ReadOnlyProven: true},
		{SessionID: "s", CheckoutRoot: "/first", LastTurnAt: at.Add(time.Second)},
	} {
		if err := history.RecordCheckoutActivity(ctx, activity); err != nil {
			t.Fatal(err)
		}
	}
	records, err := history.ListCheckoutActivity(ctx, at.Add(time.Minute))
	if err != nil || len(records) != 2 || records[0].CheckoutRoot != "/first" || records[0].ReadOnlyProven ||
		records[0].LastTurnAt != at.Add(
			3*time.Minute,
		) || records[1].CheckoutRoot != "/second" || !records[1].ReadOnlyProven {
		t.Fatalf("activity across rebind = %+v, %v", records, err)
	}
	records, err = history.ListCheckoutActivity(ctx, at.Add(time.Minute+time.Nanosecond))
	if err != nil || len(records) != 2 || !records[0].ReadOnlyProven || !records[1].ReadOnlyProven {
		t.Fatalf("activity after last write = %+v, %v", records, err)
	}
	records, err = history.ListCheckoutActivity(ctx, at.Add(4*time.Minute))
	if err != nil || len(records) != 0 {
		t.Fatalf("expired activity = %+v, %v", records, err)
	}
	// Closing a later writer must not conceal an earlier writer with an unknown end.
	for _, id := range []string{"earlier", "later"} {
		if err := history.RecordCheckoutActivity(ctx, store.CheckoutActivity{
			SessionID: "s", CheckoutRoot: "/first", LastTurnAt: at.Add(5 * time.Minute), WriterID: id,
		}); err != nil {
			t.Fatal(err)
		}
	}
	finished := at.Add(6 * time.Minute)
	writer := store.CheckoutWriter{ID: "later", SessionID: "s", CheckoutRoot: "/first"}
	if err := history.CloseCheckoutWriter(ctx, writer, finished); err != nil {
		t.Fatal(err)
	}
	if err := history.CloseCheckoutWriter(ctx, writer, finished.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	open, err := history.OpenCheckoutWriters(ctx)
	if err != nil || len(open) != 1 || open[0].ID != "earlier" {
		t.Fatalf("remaining writer = %+v, %v", open, err)
	}
	records, err = history.ListCheckoutActivity(ctx, finished.Add(time.Second))
	if err != nil || len(records) != 1 || !records[0].WriterOpen || records[0].ReadOnlyProven {
		t.Fatalf("open writer after later close = %+v, %v", records, err)
	}
	if err := history.CloseCheckoutWriter(ctx, open[0], finished); err != nil {
		t.Fatal(err)
	}
	records, err = history.ListCheckoutActivity(ctx, finished)
	if err != nil || len(records) != 1 || records[0].WriterOpen || records[0].ReadOnlyProven {
		t.Fatalf("writer end must overlap the inclusive baseline = %+v, %v", records, err)
	}
	records, err = history.ListCheckoutActivity(ctx, finished.Add(time.Nanosecond))
	if err != nil || len(records) != 0 {
		t.Fatalf("closed writers outside interval = %+v, %v", records, err)
	}
}

func TestCheckoutRecoveryDecoding(t *testing.T) {
	t.Parallel()
	t.Run("Should retain healthy records and identify each unreadable checkout", func(t *testing.T) {
		t.Parallel()
		at := store.FormatTimestamp(time.Now())
		rows, err := checkoutRecoveriesFromRows([]sqlcgen.CheckoutRewindRecovery{
			{CheckoutRoot: "/first", CreatedAt: "broken", UpdatedAt: at},
			{CheckoutRoot: "/healthy", CreatedAt: at, UpdatedAt: at},
			{CheckoutRoot: "/last", CreatedAt: at, UpdatedAt: "broken"},
		})
		partial, ok := errors.AsType[*store.CheckoutRecoveryDecodeError](err)
		if !ok || len(partial.Roots) != 2 || partial.Roots[0] != "/first" || partial.Roots[1] != "/last" ||
			len(rows) != 1 || rows[0].CheckoutRoot != "/healthy" {
			t.Fatalf("decoded records = %+v, decode failure = %+v", rows, partial)
		}
	})
}

func testCheckoutRecoveryAfterDelete(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	var journal store.CheckoutRecoveryRepository = db
	workspaceID := registerSessionForGlobalTests(t, db, "sess-checkout")
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	r := store.CheckoutRecovery{
		SessionID: "sess-checkout", WorkspaceID: workspaceID, Profile: store.DefaultProfileID,
		RequestHash: "hash", IdempotencyKey: "key", CheckoutRoot: "/first", BaselineTreeOID: "base",
		CheckoutIdentity: "original", SourceMessageID: "source", CreatedDirectoriesJSON: `["new"]`,
		PreRestoreTreeOID: "safety", SafetyRef: "refs/recovery/key", Phase: "prepared",
		PlannedPathsJSON: `["a","b"]`, AppliedPathsJSON: "[]", CreatedAt: at, UpdatedAt: at,
	}
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.AppliedPathsJSON = `["a"]`
	r.PendingPath = "b"
	r.UpdatedAt = at.Add(time.Minute)
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	other := r
	other.CheckoutIdentity = "replacement"
	if err := journal.SaveCheckoutRecovery(
		ctx,
		other,
	); !errors.Is(
		err,
		store.ErrConversationRewindIdempotencyConflict,
	) {
		t.Fatalf("replacement checkout overwrote the journal: %v", err)
	}
	// Idempotency keys are session-scoped: another session keeps its own record under the same key.
	other = r
	other.SessionID = "different"
	other.Phase = "committed"
	if err := journal.SaveCheckoutRecovery(ctx, other); err != nil {
		t.Fatalf("same key in another session = %v", err)
	}
	if got, found, err := journal.CheckoutRecovery(ctx, other.SessionID, other.IdempotencyKey); err != nil ||
		!found || got != other {
		t.Fatalf("other session recovery = %+v, %v, %v", got, found, err)
	}
	if got, found, err := journal.CheckoutRecovery(ctx, r.SessionID, r.IdempotencyKey); err != nil ||
		!found || got != r {
		t.Fatalf("original recovery after other session = %+v, %v, %v", got, found, err)
	}
	other = r
	other.RequestHash = "different"
	if err := journal.SaveCheckoutRecovery(
		ctx,
		other,
	); !errors.Is(
		err,
		store.ErrConversationRewindIdempotencyConflict,
	) {
		t.Fatalf("different request overwrote journal: %v", err)
	}
	if err := db.DeleteSession(ctx, r.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	journal = openCurrentSchemaGlobalDBForTest(ctx, t, db.path)
	pending, err := journal.PendingCheckoutRecoveries(ctx)
	if err != nil || len(pending) != 1 || pending[0] != r {
		t.Fatalf("pending journal = %+v, %v", pending, err)
	}
	r.Phase = "recovery_incomplete"
	r.LastError = "pending write"
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, found, err := journal.CheckoutRecovery(ctx, r.SessionID, r.IdempotencyKey)
	if err != nil || !found || got != r {
		t.Fatalf("recovery = %+v, %v, %v", got, found, err)
	}
	r.Phase = "rolled_back"
	r.PendingPath = ""
	r.LastError = ""
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	pending, err = journal.PendingCheckoutRecoveries(ctx)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after rollback = %+v, %v", pending, err)
	}
	r.Phase = "prepared"
	r.AppliedPathsJSON = "[]"
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Phase = "files_restored"
	r.AppliedPathsJSON = r.PlannedPathsJSON
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Phase = "committed"
	if err := journal.SaveCheckoutRecovery(ctx, r); err != nil {
		t.Fatal(err)
	}
	pending, err = journal.PendingCheckoutRecoveries(ctx)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after commit = %+v, %v", pending, err)
	}
	r.Phase = "prepared"
	if err := journal.SaveCheckoutRecovery(ctx, r); !errors.Is(err, store.ErrConversationRewindIdempotencyConflict) {
		t.Fatalf("reopened committed journal: %v", err)
	}
}
