package observe

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// StartOverviewCounts counts the retained events once in the background. The store keeps the counts and
// follows new events, so the first Home does not wait for a read of the complete window.
func (o *Observer) StartOverviewCounts(ctx context.Context) {
	if o == nil || ctx == nil {
		return
	}
	overviewStore, ok := o.registry.(OverviewStore)
	if !ok {
		return
	}
	o.overviewCountsMu.Lock()
	defer o.overviewCountsMu.Unlock()
	if o.overviewCounts != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	run := &retentionRun{cancel: cancel, done: make(chan struct{})}
	o.overviewCounts = run
	go func() {
		defer close(run.done)
		defer cancel()
		_, err := overviewStore.CountEventsByHourWeekday(runCtx, store.OverviewSinceQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			Since:     store.LocalDayStart(o.now(), overviewPulseWindowDays-1),
		})
		// A failure costs only time: the next overview counts the events.
		if err != nil && runCtx.Err() == nil {
			o.logger.Warn("observe: overview counts are not ready", "error", err)
		}
	}()
}

// ShutdownOverviewCounts stops the background count and waits for it to exit.
func (o *Observer) ShutdownOverviewCounts(ctx context.Context) error {
	if o == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("observe: overview counts shutdown context is required")
	}
	o.overviewCountsMu.Lock()
	run := o.overviewCounts
	o.overviewCountsMu.Unlock()
	if run == nil {
		return nil
	}
	run.cancel()
	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("observe: shutdown overview counts: %w", ctx.Err())
	}
}
