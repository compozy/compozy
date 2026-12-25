package cdp

import "strings"

// A command of these domains runs in the renderer. Chromium holds it until the target has another renderer.
func needsRenderer(method string) bool {
	switch method {
	case "Page.getFrameTree", "Page.getLayoutMetrics", "Page.captureScreenshot", "Page.createIsolatedWorld":
		return true
	}
	domain, _, _ := strings.Cut(method, ".")
	switch domain {
	case "Runtime", "DOM", "Accessibility", "Input":
		return true
	default:
		return false
	}
}

// A navigation replaces the stopped renderer. The commands that follow it wait for the new document.
func startsRenderer(method string) bool {
	switch method {
	case pageNavigate, "Page.reload", "Page.navigateToHistoryEntry":
		return true
	default:
		return false
	}
}

func (c *Client) admitRendererLocked(r *request) error {
	switch {
	case !c.crashed[r.session]:
		return nil
	case startsRenderer(r.method):
		delete(c.crashed, r.session)
		return nil
	case needsRenderer(r.method):
		return ErrTargetCrashed
	default:
		return nil
	}
}

func (c *Client) endRendererLocked(sid string, crashed bool) {
	if crashed {
		if c.crashed == nil {
			c.crashed = make(map[string]bool)
		}
		c.crashed[sid] = true
	} else {
		delete(c.crashed, sid)
	}
	c.retirePageLocked(sid, !crashed)
}

// retirePageLocked answers the commands that this target can no longer answer.
func (c *Client) retirePageLocked(sid string, detached bool) {
	for f := range c.fences {
		f.retireTargetLocked(sid, detached)
	}
	delete(c.dialogs, sid)
	c.retireHeldLocked(sid)
	for id, r := range c.pending {
		if r.session != sid {
			continue
		}
		if !detached && r.scope != nil && r.scope.fence != nil {
			r.scope.fence.cancel()
		}
		switch {
		case r.fenceRelease != nil:
			if r.mutation {
				r.scope.finishMutation()
			}
			r.reply <- response{err: ErrInputInterrupted}
		case r.stopLate != nil:
			r.stopLate()
		case r.waitingForSignIn || r.lateFence || detached && r.mutation:
			c.retireMutationLocked(r)
			continue
		case r.dialogPaused:
			r.reply <- response{err: ErrControlLost}
		case r.releaseForClose || sid == "":
			// The detach completes a debugger release as a success. An empty ID is the browser itself.
			continue
		case detached:
			r.reply <- response{err: ErrTargetDetached}
		case needsRenderer(r.method):
			if r.mutation {
				r.scope.finishMutation()
			}
			r.reply <- response{err: ErrTargetCrashed}
		default:
			continue
		}
		delete(c.pending, id)
	}
}
