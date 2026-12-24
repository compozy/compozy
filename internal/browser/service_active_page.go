package browser

import (
	"context"

	"github.com/compozy/compozy/internal/browser/cdp"
)

type pageRetryScope uint8

const (
	retrySameAttempt pageRetryScope = iota
	retrySameTab
)

func (t *liveTab) callPage(ctx context.Context, sid string, epoch uint64, method string, params, result any) error {
	return t.withActivePage(ctx, epoch, retrySameAttempt, func(work context.Context) error {
		return t.driver.Call(work, sid, epoch, method, params, result)
	})
}

// A commit can change the page version before Chromium accepts the command.
// The response guard and screencast belong to the tab across navigation attempts.
func (t *liveTab) withActivePage(
	ctx context.Context,
	epoch uint64,
	scope pageRetryScope,
	call func(context.Context) error,
) error {
	t.mu.Lock()
	attempt, life := t.nav.attempt, t.info.Life
	t.mu.Unlock()
	return cdp.CallOnActivePage(ctx, call, func() error {
		if epoch != 0 && t.control != nil && t.control.Observe().Epoch != epoch {
			return controlLost()
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.info.Life != life || scope == retrySameAttempt && t.nav.attempt != attempt {
			return errReplacedNavigation
		}
		return nil
	})
}
