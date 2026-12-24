package browser

import "context"

type inputLeaser interface {
	WithInputLease(context.Context, uint64, func(context.Context) error) error
}

func (t *liveTab) actWithLease(ctx context.Context, a Actor, epoch uint64, r ActRequest) error {
	if d, ok := t.driver.(inputLeaser); ok && a.Kind == ActorAgent {
		switch r.Action {
		case actionClick,
			actionDoubleClick,
			actionHover,
			actionDrag,
			actionPress,
			actionType,
			actionFill,
			actionSelect,
			actionScroll:
			return d.WithInputLease(ctx, epoch, func(work context.Context) error { return t.act(work, a, epoch, r) })
		}
	}
	return t.act(ctx, a, epoch, r)
}

const (
	dialogBeforeUnload = "beforeunload"
	leaveContinued     = "continued"
)

type dialogResult struct {
	Leave string `json:"leave,omitempty"`
}

func (t *liveTab) leaveResult(dialog *Dialog, answer DialogAnswer, leave string) string {
	if dialog.Type != dialogBeforeUnload || !answer.Accept {
		return ""
	}
	if t.snapshot().Runtime == RuntimeHeadless {
		return leaveContinued
	}
	if guest, ok := t.driver.(interface{ Supports(string) bool }); ok && guest.Supports(pageDialogsCapability) &&
		(leave == leaveContinued || leave == "repeat_action") {
		return leave
	}
	return ""
}

func (t *liveTab) actDialog(ctx context.Context, a Actor, dialog *DialogResponse) (out ActResult, err error) {
	if dialog == nil {
		return out, staleRef()
	}
	if a.Kind != ActorHuman || !a.IsOperator {
		t.mu.Lock()
		auth := t.media.authRequest != ""
		t.mu.Unlock()
		if auth || dialog.Username != "" || dialog.Password != "" {
			return out, failure(ErrorCodeOperatorOnly, "Only the operator can answer an HTTP sign-in request.")
		}
	}
	err = t.control.dispatchDialog(ctx, a, 0, func(work context.Context, epoch uint64) error {
		var result dialogResult
		if err := t.submitDialog(work, a, epoch, DialogAnswer(*dialog), &result); err != nil {
			return driverError(err)
		}
		out = t.actionResult(actionDialog, epoch, false)
		out.Leave = result.Leave
		return nil
	})
	return out, err
}

// A navigation can wait for this answer while it owns the mutation queue.
// Admission and the driver's epoch fence still apply to the answer.
func (c *SessionControl) dispatchDialog(
	ctx context.Context,
	a Actor,
	expected uint64,
	dispatch func(context.Context, uint64) error,
) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	if c.closed || expected != 0 && (expected != c.state.Epoch || !c.owns(a)) {
		c.mu.Unlock()
		return controlLost()
	}
	if err := c.admitLocked(ctx, a, admitMutation); err != nil {
		return err
	}
	if c.owner.Kind != ActorHuman {
		c.stopIdle()
	}
	epoch := c.state.Epoch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.state.Epoch == epoch && len(c.queue) == 0 {
			c.startIdle()
		}
	}()
	return dispatch(ctx, epoch)
}
