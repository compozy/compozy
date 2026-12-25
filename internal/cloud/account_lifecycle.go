// SPDX-License-Identifier: FSL-1.1-MIT

package cloud

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
)

func (a *App) runAccountLifecycle(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		work, cancel := context.WithTimeout(ctx, time.Minute)
		err := errors.Join(a.Accounts.SweepAccountDeletions(work), a.Accounts.SweepAccountEmail(work))
		cancel()
		if err != nil && ctx.Err() == nil {
			a.logger.WarnContext(ctx, "Cloud account lifecycle work will be retried",
				"cause", observe.ErrorClass(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
