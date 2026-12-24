package browser

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

var ErrLoginSessionPending = errors.New("browser: session recovery is pending")
var ErrLoginSessionEnded = errors.New("browser: the login session ended")

// LoginReceipt retains the authenticated requester even if its session stops.
type LoginReceipt struct {
	LoginRequestRecord
	Requester Actor
}

// LoginRepository uses the workspace of the requester. InsertPending assigns
// blr_<ulid> and returns false for the partial unique index conflict. ResolvePending
// updates only pending rows. AdvanceReceipt never regresses acknowledged rows.
type LoginRepository interface {
	InsertPending(context.Context, LoginReceipt) (id string, inserted bool, err error)
	LookupLogin(ctx context.Context, scope Actor, id string) (LoginReceipt, error)
	ResolvePending(ctx context.Context, scope Actor, id, status, resolver string) (bool, error)
	AdvanceReceipt(ctx context.Context, scope Actor, id, state string) error
	Outstanding(ctx context.Context, scope Actor) ([]LoginReceipt, error)
}

// LoginLifecycle applies idempotent tab and attention changes keyed by request ID.
// KeepSignIn takes the sites of a manual sign-in out of the login import. It returns true and changes no site if
// only an import of the request answered it.
// FinishLogin releases control, clears attention and checkpoints completed logins.
type LoginLifecycle interface {
	PinLogin(ctx context.Context, r LoginReceipt) error
	KeepSignIn(ctx context.Context, r LoginReceipt) (byImport bool, err error)
	FinishLogin(ctx context.Context, r LoginReceipt) error
}

type LoginHandoff struct {
	Store        LoginRepository
	Tabs         LoginLifecycle
	Attention    AttentionNotifier
	Waker        SessionWaker
	Now          func() time.Time
	retryWake    func(Actor)
	mu           sync.Mutex
	disconnected map[string]bool
}

func (h *LoginHandoff) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *LoginHandoff) RequestLogin(
	ctx context.Context,
	a Actor,
	tab string,
	req LoginRequest,
) (LoginRequestRecord, error) {
	var empty LoginRequestRecord
	if !validActor(a) || a.ProfileID == "" || a.WorkspaceID == "" ||
		(a.Kind != ActorAgent && a.Kind != ActorExtension && a.Kind != ActorHuman) {
		return empty, denied()
	}
	if tab == "" || strings.TrimSpace(req.Reason) == "" || req.TimeoutSeconds < 0 || req.TimeoutSeconds > 3600 {
		return empty, failure(
			ErrorCodeInvalidRequest,
			"Specify a tab, a login reason and a timeout of up to 3600 seconds.",
		)
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 900
	}
	r := LoginReceipt{
		Requester:     a,
		LoginRequest:  req,
		TabID:         tab,
		Status:        loginPending,
		DeliveryMode:  "inline",
		DeliveryState: loginPending,
		DeadlineAt:    h.now().Add(time.Duration(req.TimeoutSeconds) * time.Second),
	}
	if a.Kind == ActorAgent {
		r.SessionID = a.ID
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	id, inserted, err := h.Store.InsertPending(ctx, r)
	if err != nil {
		return empty, err
	}
	if !inserted {
		return empty, failure(ErrorCodeLoginRequestPending, "This tab already has a pending login request.")
	}
	r.ID = id
	err = h.Tabs.PinLogin(ctx, r)
	if err == nil {
		err = h.Attention.NotifyLogin(ctx, a, r.LoginRequestRecord)
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, finishErr := h.finish(cleanup, r, "interrupted", "")
		return r.LoginRequestRecord, errors.Join(err, finishErr)
	}
	return r.LoginRequestRecord, nil
}

func (h *LoginHandoff) lookup(ctx context.Context, a Actor, tab, id string) (LoginReceipt, error) {
	if !validActor(a) || a.Kind == ActorApp || tab == "" || id == "" {
		return LoginReceipt{}, denied()
	}
	r, err := h.Store.LookupLogin(ctx, a, id)
	if err != nil {
		return LoginReceipt{}, err
	}
	if r.TabID != tab || r.ID != id || r.Requester.ProfileID != a.ProfileID ||
		r.Requester.WorkspaceID != a.WorkspaceID ||
		a.Kind != ActorHuman && a.OwnerKey() != r.Requester.OwnerKey() {
		return LoginReceipt{}, denied()
	}
	return r, nil
}

func (h *LoginHandoff) Get(ctx context.Context, a Actor, tab, id string) (LoginRequestRecord, error) {
	r, err := h.lookup(ctx, a, tab, id)
	return r.LoginRequestRecord, err
}

func (h *LoginHandoff) Ack(ctx context.Context, a Actor, tab, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, err := h.lookup(ctx, a, tab, id)
	if err != nil {
		return err
	}
	if a.OwnerKey() != r.Requester.OwnerKey() {
		return denied()
	}
	if r.Status == loginPending {
		return failure(ErrorCodeLoginRequestPending, "Wait for a login result before acknowledgement.")
	}
	if r.DeliveryState == loginAcknowledged {
		return nil
	}
	return h.Store.AdvanceReceipt(ctx, a, id, loginAcknowledged)
}

func (h *LoginHandoff) ResolveLogin(
	ctx context.Context,
	a Actor,
	tab, id string,
	res LoginResolution,
) (LoginRequestRecord, error) {
	if a.Kind != ActorHuman {
		return LoginRequestRecord{}, failure(
			ErrorCodeOperatorOnly,
			"Only a human operator can resolve a login request.",
		)
	}
	if res.Outcome != loginCompleted && res.Outcome != "canceled" {
		return LoginRequestRecord{}, failure(ErrorCodeInvalidRequest, "Choose completed or canceled.")
	}
	return h.resolve(ctx, a, tab, id, res.Outcome, a.ID)
}

// CompleteImport completes a request that an import answered. A request that ended keeps its outcome.
func (h *LoginHandoff) CompleteImport(ctx context.Context, a Actor, tab, id string) (LoginRequestRecord, error) {
	return h.resolve(ctx, a, tab, id, loginCompleted, loginImportResolver)
}

func (h *LoginHandoff) resolve(
	ctx context.Context,
	a Actor,
	tab, id, status, resolver string,
) (LoginRequestRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, err := h.lookup(ctx, a, tab, id)
	if err != nil {
		return LoginRequestRecord{}, err
	}
	if !h.now().Before(r.DeadlineAt) {
		return h.finish(ctx, r, "timed_out", "")
	}
	if r.Status == loginPending && loginCompletedBy(status, resolver) == LoginCompletedByOperator {
		// A completed request never runs this step again, so a failure must keep the request open.
		byImport, err := h.Tabs.KeepSignIn(ctx, r)
		if err != nil {
			return LoginRequestRecord{}, err
		}
		if byImport {
			resolver = loginImportResolver
		}
	}
	return h.finish(ctx, r, status, resolver)
}

func (h *LoginHandoff) finish(
	ctx context.Context,
	r LoginReceipt,
	status, resolver string,
) (LoginRequestRecord, error) {
	won, err := h.Store.ResolvePending(ctx, r.Requester, r.ID, status, resolver)
	if err != nil {
		return LoginRequestRecord{}, err
	}
	if !won {
		// The caller already has access. The stored requester has no run, so it cannot pass that check again.
		stored, err := h.Store.LookupLogin(ctx, r.Requester, r.ID)
		return stored.LoginRequestRecord, err
	}
	r.Status, r.CompletedBy = status, loginCompletedBy(status, resolver)
	if err := h.Tabs.FinishLogin(ctx, r); err != nil {
		return r.LoginRequestRecord, err
	}
	if h.disconnected[r.ID] {
		return r.LoginRequestRecord, h.wake(ctx, r)
	}
	return r.LoginRequestRecord, nil
}

// Receive records inline delivery. Only Ack suppresses a recovery wake.
func (h *LoginHandoff) Receive(ctx context.Context, a Actor, tab, id string) (LoginRequestRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, err := h.lookup(ctx, a, tab, id)
	if err != nil {
		return LoginRequestRecord{}, err
	}
	if r.Requester.OwnerKey() != a.OwnerKey() {
		return LoginRequestRecord{}, denied()
	}
	if r.Status != loginPending && r.DeliveryState == loginPending {
		if err := h.Store.AdvanceReceipt(ctx, a, id, loginDelivered); err != nil {
			return LoginRequestRecord{}, err
		}
		r.DeliveryState = loginDelivered
	}
	return r.LoginRequestRecord, nil
}

func (h *LoginHandoff) Recover(ctx context.Context, scope Actor) error {
	return h.reconcile(ctx, scope, true, "", "")
}
func (h *LoginHandoff) Sweep(ctx context.Context, scope Actor) error {
	return h.reconcile(ctx, scope, false, "", "")
}
func (h *LoginHandoff) TabClosed(ctx context.Context, scope Actor, tab string) error {
	return h.reconcile(ctx, scope, false, tab, "")
}
func (h *LoginHandoff) Disconnected(ctx context.Context, scope Actor, sessionID string) error {
	return h.reconcile(ctx, scope, false, "", sessionID)
}

func (h *LoginHandoff) reconcile(ctx context.Context, scope Actor, boot bool, closed, session string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.Store.Outstanding(ctx, scope)
	if err != nil {
		return err
	}
	var result error
	for _, r := range rows {
		if r.Requester.ProfileID != scope.ProfileID || r.Requester.WorkspaceID != scope.WorkspaceID {
			return denied()
		}
		if r.DeliveryState == loginAcknowledged {
			continue
		}
		if r.SessionID != "" && (boot || session == r.SessionID || r.DeliveryMode == "wake") {
			if h.disconnected == nil {
				h.disconnected = make(map[string]bool)
			}
			h.disconnected[r.ID] = true
		}
		if r.Status == loginPending {
			result = errors.Join(result, h.finishPending(ctx, r, boot, closed))
			continue
		}
		if boot || (closed != "" && closed == r.TabID && r.Status == "tab_closed") {
			// The close transaction can resolve the receipt before this callback.
			if err := h.Tabs.FinishLogin(ctx, r); err != nil {
				result = errors.Join(result, err)
				continue
			}
		}
		if h.disconnected[r.ID] {
			result = errors.Join(result, h.wake(ctx, r))
		}
	}
	return result
}

func (h *LoginHandoff) finishPending(ctx context.Context, r LoginReceipt, boot bool, closed string) error {
	var status string
	switch {
	case boot:
		status = "interrupted"
	case closed != "" && closed == r.TabID:
		status = "tab_closed"
	case !h.now().Before(r.DeadlineAt):
		status = "timed_out"
	default:
		return nil
	}
	_, err := h.finish(ctx, r, status, "")
	return err
}

// The session store deduplicates this ID across restarts, including a crash
// after session delivery but before the receipt advances.
func (h *LoginHandoff) wake(ctx context.Context, r LoginReceipt) error {
	state := loginDelivered
	message := "Browser login " + r.ID + " " + r.Status
	if r.CloseReason != "" {
		message += " close_reason=" + string(r.CloseReason)
	}
	if err := h.Waker.WakeSession(
		ctx,
		r.SessionID,
		"browser-login-"+r.ID,
		message,
	); errors.Is(err, ErrLoginSessionPending) && h.retryWake != nil {
		h.retryWake(r.Requester)
		return nil
	} else if errors.Is(err, ErrLoginSessionEnded) {
		state = loginAcknowledged
	} else if err != nil {
		return err
	}
	if err := h.Store.AdvanceReceipt(ctx, r.Requester, r.ID, state); err != nil {
		return err
	}
	delete(h.disconnected, r.ID)
	return nil
}
