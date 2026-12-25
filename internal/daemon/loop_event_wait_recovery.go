package daemon

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const loopEventWaitScanPageSize = 50

var (
	_ loopWaitEventStore       = (*globaldb.GlobalDB)(nil)
	_ parkedEventWaitMatcher   = (*looppkg.CoordinatorRunner)(nil)
	_ parkedEventWaitRecoverer = (*loopWatchEventsObserver)(nil)
)

// parkedEventWaitMatcher finds the event that resumes one parked event wait in the event ledger.
type parkedEventWaitMatcher interface {
	MatchParkedEventWait(
		context.Context,
		*looppkg.ParkedWatchEventSubscription,
	) (looppkg.ParkedEventWaitMatch, error)
}

// parkedEventWaitRecoverer resumes the parked event waits that missed their live event.
type parkedEventWaitRecoverer interface {
	RecoverParkedEventWaits(context.Context) error
}

type parkedEventWaitKey struct {
	loopRunID   string
	generation  int
	nodeID      string
	itemIndex   int
	issuedEpoch int64
}

func parkedEventWaitKeyFor(subscription *looppkg.ParkedWatchEventSubscription) parkedEventWaitKey {
	return parkedEventWaitKey{
		loopRunID:  strings.TrimSpace(subscription.LoopRunID),
		generation: subscription.Generation, nodeID: strings.TrimSpace(subscription.NodeID),
		itemIndex: subscription.Wait.ItemIndex, issuedEpoch: subscription.Wait.IssuedEpoch,
	}
}

// parkedEventWaitPositions keeps the last ledger position that the daemon read for each parked event
// wait, so each event is evaluated one time. A lost entry costs one more read from the position that
// the wait stored.
type parkedEventWaitPositions struct {
	mu      sync.Mutex
	entries map[parkedEventWaitKey]map[string]int64
}

func (p *parkedEventWaitPositions) apply(subscription *looppkg.ParkedWatchEventSubscription) {
	p.mu.Lock()
	defer p.mu.Unlock()
	subscription.Cursors = laterWatchCursors(subscription.Cursors, p.entries[parkedEventWaitKeyFor(subscription)])
}

func (p *parkedEventWaitPositions) advance(
	subscription *looppkg.ParkedWatchEventSubscription,
	cursors map[string]int64,
) {
	if len(cursors) == 0 {
		return
	}
	key := parkedEventWaitKeyFor(subscription)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = map[parkedEventWaitKey]map[string]int64{}
	}
	p.entries[key] = laterWatchCursors(p.entries[key], cursors)
}

func (p *parkedEventWaitPositions) retain(parked map[parkedEventWaitKey]struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.entries, func(key parkedEventWaitKey, _ map[string]int64) bool {
		_, found := parked[key]
		return !found
	})
}

func laterWatchCursors(base map[string]int64, other map[string]int64) map[string]int64 {
	merged := make(map[string]int64, max(len(base), len(other)))
	maps.Copy(merged, base)
	for stream, cursor := range other {
		merged[stream] = max(merged[stream], cursor)
	}
	return merged
}

// parkedEventWaitScan is the progress of the recovery scan over all parked event waits.
type parkedEventWaitScan struct {
	mu     sync.Mutex
	cursor int64
	parked map[parkedEventWaitKey]struct{}
}

// RecoverParkedEventWaits reads the event ledger for one page of parked event waits. A wait resumes
// also when its event came before the live index knew the wait, during a daemon start, or together
// with a failed resume. The failure of one wait does not stop the waits after it.
func (o *loopWatchEventsObserver) RecoverParkedEventWaits(ctx context.Context) error {
	waits, ok := o.store.(loopWaitEventStore)
	if !ok {
		return errors.New("daemon: loop watch-events store must support event wait admission")
	}
	o.waitScan.mu.Lock()
	defer o.waitScan.mu.Unlock()
	page, next, err := waits.ListParkedLoopEventWaitsPage(ctx, o.waitScan.cursor, loopEventWaitScanPageSize)
	if err != nil {
		return fmt.Errorf("daemon: list parked Loop event waits: %w", err)
	}
	if o.waitScan.parked == nil {
		o.waitScan.parked = map[parkedEventWaitKey]struct{}{}
	}
	var errs []error
	for idx := range page {
		subscription := &page[idx]
		if subscription.Broken != nil {
			errs = append(errs, parkedEventWaitError(subscription, subscription.Broken))
			continue
		}
		o.waitScan.parked[parkedEventWaitKeyFor(subscription)] = struct{}{}
		if err := o.resumeParkedEventWait(ctx, subscription); err != nil {
			errs = append(errs, parkedEventWaitError(subscription, err))
		}
		if ctx.Err() != nil {
			return errors.Join(errs...)
		}
	}
	o.waitScan.cursor = next
	if next == 0 {
		o.waitPositions.retain(o.waitScan.parked)
		o.waitScan.parked = nil
	}
	return errors.Join(errs...)
}

func parkedEventWaitError(subscription *looppkg.ParkedWatchEventSubscription, cause error) error {
	return fmt.Errorf(
		"daemon: resume event wait %q of Loop run %q: %w", subscription.NodeID, subscription.LoopRunID, cause,
	)
}

// resumeParkedEventWait resumes one wait with the first event of the ledger that satisfies it.
func (o *loopWatchEventsObserver) resumeParkedEventWait(
	ctx context.Context,
	subscription *looppkg.ParkedWatchEventSubscription,
) error {
	current := cloneParkedWatchEventSubscription(subscription)
	o.waitPositions.apply(&current)
	match, err := o.waits.MatchParkedEventWait(ctx, &current)
	o.waitPositions.advance(&current, match.Cursors)
	if errors.Is(err, looppkg.ErrRunNotFound) {
		return o.refreshLoopRun(ctx, current.LoopRunID)
	}
	if err != nil {
		return err
	}
	if match.Event == nil {
		return nil
	}
	matchedErr := o.writeObserverEvent(
		ctx, loopWatchEventsMatchedEvent, &current, match.Event, "", false, nil,
	)
	return errors.Join(matchedErr, o.resumeEventWait(ctx, &current, match.Event))
}
