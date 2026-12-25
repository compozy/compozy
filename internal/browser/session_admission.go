package browser

import (
	"context"
	"errors"
)

type admissionKind uint8

const (
	admitMutation admissionKind = iota
	admitRetry
	admitTake
)

func (c *SessionControl) admit(a Actor, kind admissionKind) error {
	if !validActor(a) || !c.sameScope(a) {
		return denied()
	}
	if c.state.Draining {
		return controlLost()
	}
	// A take reports the operator's hold. A mutation reports the specific
	// reason that automation must wait, even when the operator has control.
	humanConflict := c.owner.Kind == ActorHuman && !c.owns(a)
	if kind != admitTake || !humanConflict {
		if c.state.DevTools {
			return failure(ErrorCodeDevToolsOpen, "Close DevTools before browser automation.")
		}
		if c.state.Annotating {
			return failure(ErrorCodeAnnotating, "Finish the annotation before browser automation.")
		}
	}
	if humanConflict {
		return failure(ErrorCodeControlHuman, "The operator has control of this tab.")
	}
	if c.state.Owner == Unclaimed {
		if a.Kind == ActorHuman || kind == admitRetry && a.Kind == ActorSystem {
			return nil
		}
		if kind == admitRetry {
			// The controller left after the retry chose its actor.
			return controlLost()
		}
		c.page.menu = nil
		c.owner = a
		c.state.Owner = a.OwnerKey()
	} else if !c.owns(a) {
		if c.owner.Kind == ActorAgent {
			return failure(ErrorCodeControlAgentConflict, "Session "+c.owner.ID+" controls this tab.")
		}
		return failure(ErrorCodeControlAgentConflict, "Another caller controls this tab.")
	}
	return nil
}

// On failure the caller no longer holds mu. Session lookup must run outside the lock.
func (c *SessionControl) admitLocked(ctx context.Context, a Actor, kind admissionKind) error {
	if kind == admitMutation && c.state.Owner == Unclaimed &&
		(ctx.Value(retryKey{}) != nil || ctx.Value(certificateRetryKey{}) != nil) {
		kind = admitRetry
	}
	err := c.admit(a, kind)
	if err == nil {
		return nil
	}
	owner := c.owner
	c.mu.Unlock()
	if errors.Is(err, &Error{Code: ErrorCodeControlHuman}) ||
		errors.Is(err, &Error{Code: ErrorCodeControlAgentConflict}) {
		return c.conflict(ctx, owner, err)
	}
	return err
}
