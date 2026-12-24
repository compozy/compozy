package desktoprelay

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser"
)

const leaseCanceled = "cancelled" //nolint:misspell // The desktop wire protocol uses this spelling.

type inputLease struct {
	id      string
	ready   chan struct{}
	granted bool
	cancel  context.CancelCauseFunc
}

func typingFailure(committed bool) *browser.Error {
	message := "The operator is typing in the app. The action did not run. Try again later or use a streamed page."
	if committed {
		message = "The operator started to type, so the action stopped. Read the page before you try again."
	}
	return &browser.Error{Code: browser.ErrorCodeOperatorTyping, Message: message, Phase: "execute",
		Retryable: new(!committed), EffectMayHaveCommitted: new(committed)}
}

func leaseTimeout() *browser.Error {
	return &browser.Error{
		Code:                   browser.ErrorCodeTimeout,
		Message:                "The input lease expired. Read the page before you try again.",
		Phase:                  "execute",
		Retryable:              new(false),
		EffectMayHaveCommitted: new(true),
	}
}

func (d *Driver) loseLeaseLocked(err error) {
	if d.lease != nil {
		d.lease.cancel(err)
		d.lease = nil
	}
}

func (d *Driver) leaseReplyLocked(e *Envelope) error {
	l := d.lease
	if l == nil || l.id != e.RequestID {
		return ErrStaleGuest
	}
	if e.Type == InputLeaseResponse && e.OK != nil && *e.OK {
		if l.granted {
			return ErrStaleGuest
		}
		l.granted = true
		close(l.ready)
		return nil
	}
	switch {
	case e.Reason == "operator_typing":
		l.cancel(typingFailure(l.granted))
	case l.granted && (e.Reason == "timeout" || e.Reason == leaseCanceled):
		l.cancel(leaseTimeout())
	default:
		l.cancel(lost())
	}
	return nil
}

// WithInputLease keeps the wait out of the CDP request set. A takeover can
// cancel it before the drain starts, even when the app has no focus.
func (d *Driver) WithInputLease(ctx context.Context, epoch uint64, run func(context.Context) error) (err error) {
	if !d.relay.supports(CapabilityInputLease) {
		return run(ctx)
	}
	wait, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	lease := &inputLease{id: rand.Text(), ready: make(chan struct{}), cancel: cancel}
	r := d.relay
	r.mu.Lock()
	if d.detached || d.fence != nil || epoch != d.epoch || d.lease != nil {
		r.mu.Unlock()
		return lost()
	}
	d.lease = lease
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		if d.lease == lease {
			d.lease = nil
		}
		detached := d.detached
		r.mu.Unlock()
		if !detached {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), browser.DrainTimeout)
			defer stop()
			err = errors.Join(err, d.send(cleanup, &Envelope{Type: InputLeaseEnd, RequestID: lease.id}))
		}
	}()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(10 * time.Second)
	}
	request := Envelope{
		Type:           InputLeaseRequest,
		RequestID:      lease.id,
		ExpectedEpoch:  epoch,
		LeaseTimeoutMS: max(1, time.Until(deadline).Milliseconds()),
	}
	if err := d.send(context.WithoutCancel(ctx), &request); err != nil {
		return err
	}
	select {
	case <-wait.Done():
		if errors.Is(context.Cause(wait), context.DeadlineExceeded) {
			return typingFailure(false)
		}
		return context.Cause(wait)
	case <-lease.ready:
	}
	if wait.Err() != nil {
		return context.Cause(wait)
	}
	active, stop := context.WithTimeoutCause(wait, 5*time.Second, leaseTimeout())
	defer stop()
	err = run(active)
	if cause := context.Cause(active); cause != nil {
		if errors.Is(cause, context.DeadlineExceeded) {
			return leaseTimeout()
		}
		return cause
	}
	return err
}
