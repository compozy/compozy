package browser

import (
	"context"
	"errors"
	"testing"
	"time"
)

type loginFixture struct {
	r                 LoginReceipt
	wakeErr           error
	pinned, attention bool
	transitions       int
	messages          map[string]string
}

func (f *loginFixture) manager() *LoginHandoff {
	return &LoginHandoff{Store: f, Tabs: f, Attention: f, Waker: f, Now: func() time.Time { return time.Unix(100, 0) }}
}
func (f *loginFixture) InsertPending(_ context.Context, r LoginReceipt) (string, bool, error) {
	if f.r.Status == "pending" {
		return "", false, nil
	}
	r.ID = "blr_test"
	f.r = r
	return r.ID, true, nil
}
func (f *loginFixture) LookupLogin(context.Context, Actor, string) (LoginReceipt, error) {
	return f.r, nil
}
func (f *loginFixture) ResolvePending(_ context.Context, _ Actor, _, status, _ string) (bool, error) {
	if f.r.Status != "pending" {
		return false, nil
	}
	f.transitions++
	f.r.Status = status
	return true, nil
}
func (f *loginFixture) AdvanceReceipt(_ context.Context, _ Actor, _, state string) error {
	f.r.DeliveryState = state
	return nil
}
func (f *loginFixture) Outstanding(context.Context, Actor) ([]LoginReceipt, error) {
	return []LoginReceipt{f.r}, nil
}
func (f *loginFixture) PinLogin(context.Context, LoginReceipt) error { f.pinned = true; return nil }
func (f *loginFixture) KeepSignIn(context.Context, LoginReceipt) (bool, error) {
	return false, nil
}
func (f *loginFixture) FinishLogin(context.Context, LoginReceipt) error {
	f.pinned = false
	f.attention = false
	return nil
}
func (f *loginFixture) NotifyLogin(context.Context, Actor, LoginRequestRecord) error {
	f.attention = true
	return nil
}
func (f *loginFixture) WakeSession(_ context.Context, session, id, message string) error {
	if f.wakeErr != nil {
		return f.wakeErr
	}
	if session != f.r.SessionID {
		return errors.New("session mismatch")
	}
	if f.messages == nil {
		f.messages = make(map[string]string)
	}
	f.messages[id] = message
	return nil
}

func TestLoginHandoff(t *testing.T) {
	t.Parallel()
	a := Actor{Kind: ActorAgent, ID: "s", WorkspaceID: "w", ProfileID: "p", RunID: "run", RunGeneration: 1}
	op := Actor{Kind: ActorHuman, ID: "operator", WorkspaceID: "w", ProfileID: "p", IsOperator: true}
	req := LoginRequest{Reason: "MFA"}
	t.Run("Should pin one concurrent request and commit one terminal outcome", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := &loginFixture{}
		h := f.manager()
		results := make(chan error, 3)
		for range 2 {
			go func() { _, err := h.RequestLogin(ctx, a, "tab", req); results <- err }()
		}
		x, y := <-results, <-results
		if (x == nil) == (y == nil) || !f.pinned || !f.attention || f.r.DeadlineAt.Unix() != 1000 {
			t.Fatal("expected one pinned request")
		}
		requireCode(t, errors.Join(x, y), ErrorCodeLoginRequestPending)
		id := f.r.ID
		_, err := h.ResolveLogin(ctx, a, "tab", id, LoginResolution{Outcome: "completed"})
		requireCode(t, err, ErrorCodeOperatorOnly)
		for _, outcome := range []string{"completed", "canceled"} {
			go func() {
				_, err := h.ResolveLogin(ctx, op, "tab", id, LoginResolution{Outcome: outcome})
				results <- err
			}()
		}
		go func() { results <- h.TabClosed(ctx, op, "tab") }()
		for range 3 {
			requireOK(t, <-results)
		}
		if f.pinned || f.attention || f.transitions != 1 || f.r.Status == "pending" {
			t.Fatal("terminal transition did not release the tab exactly once")
		}
	})
	t.Run(
		"Should release the pin after the close transaction and include the cause in the child wake",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := &loginFixture{}
			h := f.manager()
			r, err := h.RequestLogin(ctx, a, "tab", req)
			requireOK(t, err)
			requireOK(t, h.Disconnected(ctx, a, a.ID))
			f.r.Status = "tab_closed"
			f.r.CloseReason = CloseByUser
			requireOK(t, h.TabClosed(ctx, op, "tab"))
			if f.transitions != 0 || f.pinned || f.attention || len(f.messages) != 1 ||
				f.messages["browser-login-"+r.ID] != "Browser login "+r.ID+" tab_closed close_reason=closed_by_user" {
				t.Fatalf("close delivery = %+v", f)
			}
		},
	)
	t.Run("Should keep the first outcome when an import answers later", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := &loginFixture{}
		h := f.manager()
		r, err := h.RequestLogin(ctx, a, "tab", req)
		requireOK(t, err)
		_, err = h.ResolveLogin(ctx, op, "tab", r.ID, LoginResolution{Outcome: "canceled"})
		requireOK(t, err)
		// The store does not keep the run of the agent.
		f.r.Requester.RunID, f.r.Requester.RunGeneration = "", 0
		result, err := h.CompleteImport(ctx, op, "tab", r.ID)
		requireOK(t, err)
		if result.Status != "canceled" || result.CompletedBy != "" || f.transitions != 1 {
			t.Fatalf("result = %+v, transitions = %d", result, f.transitions)
		}
	})
	for _, stage := range []string{"pending", "resolved", "received", "acknowledged"} {
		t.Run("Should recover a request at stage "+stage, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := &loginFixture{}
			h := f.manager()
			r, err := h.RequestLogin(ctx, a, "tab", req)
			requireOK(t, err)
			if stage != "pending" {
				_, err = h.ResolveLogin(ctx, op, "tab", r.ID, LoginResolution{Outcome: "completed"})
				requireOK(t, err)
			}
			if stage == "received" || stage == "acknowledged" {
				_, err = h.Receive(ctx, a, "tab", r.ID)
				requireOK(t, err)
			}
			if stage == "acknowledged" {
				requireOK(t, h.Ack(ctx, a, "tab", r.ID))
			}
			for range 2 {
				requireOK(t, f.manager().Recover(ctx, op))
			}
			if stage == "pending" && f.r.Status != "interrupted" {
				t.Fatal("pending login survived restart")
			}
			if stage == "acknowledged" {
				if len(f.messages) != 0 {
					t.Fatal("acknowledged result woke the session")
				}
				return
			}
			if f.messages["browser-login-"+r.ID] == "" || len(f.messages) != 1 || f.pinned || f.attention {
				t.Fatal("recovery missed the durable result")
			}
		})
	}
	t.Run("Should preserve a timed out receipt for a caller without a session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := &loginFixture{}
		h := f.manager()
		r, err := h.RequestLogin(ctx, op, "tab", req)
		requireOK(t, err)
		h.Now = func() time.Time { return r.DeadlineAt }
		requireOK(t, h.Sweep(ctx, op))
		got, err := f.manager().Get(ctx, op, "tab", r.ID)
		requireOK(t, err)
		if got.Status != "timed_out" || len(f.messages) != 0 {
			t.Fatal("invalid non-session receipt")
		}
		requireOK(t, h.Ack(ctx, op, "tab", r.ID))
		requireOK(t, h.Ack(ctx, op, "tab", r.ID))
	})
}
