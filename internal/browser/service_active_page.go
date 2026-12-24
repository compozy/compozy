package browser

import (
	"context"

	"github.com/compozy/compozy/internal/browser/cdp"
)

func (t *liveTab) callPage(ctx context.Context, sid string, epoch uint64, method string, params, result any) error {
	return t.withActivePage(ctx, epoch, func(work context.Context) error {
		return t.driver.Call(work, sid, epoch, method, params, result)
	})
}

func (t *liveTab) withActivePage(ctx context.Context, epoch uint64, call func(context.Context) error) error {
	t.mu.Lock()
	version, attempt, life := t.pageVersionLocked(), t.nav.attempt, t.info.Life
	t.mu.Unlock()
	return cdp.CallOnActivePage(ctx, call, func() error {
		if epoch != 0 && t.control != nil && t.control.Observe().Epoch != epoch {
			return controlLost()
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.info.Life != life || t.pageVersionLocked() != version || t.nav.attempt != attempt {
			return errReplacedNavigation
		}
		return nil
	})
}
