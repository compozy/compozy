package cdp

import (
	"context"
	"errors"
	"time"
)

// CallOnActivePage waits only for a frame that DevTools selected before the browser committed it.
// Each retry enters the driver again so that takeover can reject an obsolete epoch.
func CallOnActivePage(ctx context.Context, call func(context.Context) error, current func() error) error {
	err := call(ctx)
	if !errors.Is(err, ErrInactivePage) {
		return err
	}
	work, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-work.Done():
		case <-tick.C:
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if work.Err() != nil {
			return err
		}
		if current != nil {
			if changed := current(); changed != nil {
				return changed
			}
		}
		next := call(work)
		if errors.Is(next, context.DeadlineExceeded) && work.Err() != nil && ctx.Err() == nil {
			return err
		}
		if !errors.Is(next, ErrInactivePage) {
			return next
		}
		err = next
	}
}
