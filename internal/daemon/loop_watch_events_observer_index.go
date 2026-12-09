package daemon

import (
	"context"
	"fmt"
	"maps"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
)

const loopWatchEventsHydratePageSize = 100

func (o *loopWatchEventsObserver) Hydrate(ctx context.Context) error {
	waitStore, hasWaitStore := o.store.(loopWaitEventStore)
	parked, err := o.listParkedWatchEventSubscriptions(ctx, hasWaitStore)
	if err != nil {
		return fmt.Errorf("daemon: hydrate loop watch-events observer: %w", err)
	}
	if hasWaitStore {
		waits, waitErr := waitStore.ListParkedLoopWaitEventSubscriptions(ctx)
		if waitErr != nil {
			return fmt.Errorf("daemon: hydrate Loop event waits observer: %w", waitErr)
		}
		parked = append(parked, waits...)
	}
	o.replaceIndex(parked)
	return nil
}

// listParkedWatchEventSubscriptions paginates the shared parked-watch listing. When the store also
// provides wait-specific listing, Wait != nil rows are skipped here so wait subscriptions are not
// double-indexed.
func (o *loopWatchEventsObserver) listParkedWatchEventSubscriptions(
	ctx context.Context,
	skipEventWaits bool,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	var parked []looppkg.ParkedWatchEventSubscription
	var cursor looppkg.ParkedWatchEventScanCursor
	for {
		page, err := o.store.ListParkedWatchEventSubscriptions(ctx, cursor, loopWatchEventsHydratePageSize)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return parked, nil
		}
		for idx := range page {
			entry := &page[idx]
			if skipEventWaits && entry.Wait != nil {
				continue
			}
			parked = append(parked, *entry)
		}
		if len(page) < loopWatchEventsHydratePageSize {
			return parked, nil
		}
		last := &page[len(page)-1]
		next := looppkg.ParkedWatchEventScanCursor{
			WorkspaceID: last.WorkspaceID,
			LoopRunID:   last.LoopRunID,
			NodeID:      last.NodeID,
		}
		if next == cursor {
			return parked, nil
		}
		cursor = next
	}
}

func (o *loopWatchEventsObserver) refreshLoopRun(ctx context.Context, loopRunID string) error {
	loopRunID = strings.TrimSpace(loopRunID)
	parked, err := o.store.ListParkedWatchEventSubscriptionsForLoopRun(ctx, loopRunID)
	if err != nil {
		return fmt.Errorf("daemon: refresh loop watch-events observer for loop run %q: %w", loopRunID, err)
	}
	if waitStore, ok := o.store.(loopWaitEventStore); ok {
		waits, waitErr := waitStore.ListParkedLoopWaitEventSubscriptionsForLoopRun(ctx, loopRunID)
		if waitErr != nil {
			return fmt.Errorf("daemon: refresh Loop event waits observer for loop run %q: %w", loopRunID, waitErr)
		}
		parked = append(parked, waits...)
	}
	o.replaceLoopRun(loopRunID, parked)
	return nil
}

func (o *loopWatchEventsObserver) replaceIndex(entries []looppkg.ParkedWatchEventSubscription) {
	byKind := make(map[hookspkg.HookEvent][]looppkg.ParkedWatchEventSubscription)
	byLoopRun := make(map[string]map[hookspkg.HookEvent]struct{})
	for idx := range entries {
		indexParkedWatchEventSubscription(byKind, byLoopRun, &entries[idx])
	}
	o.mu.Lock()
	o.byKind = byKind
	o.byLoopRun = byLoopRun
	o.mu.Unlock()
}

func (o *loopWatchEventsObserver) replaceLoopRun(
	loopRunID string,
	entries []looppkg.ParkedWatchEventSubscription,
) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.removeLoopRunLocked(loopRunID)
	for idx := range entries {
		indexParkedWatchEventSubscription(o.byKind, o.byLoopRun, &entries[idx])
	}
}

func (o *loopWatchEventsObserver) removeLoopRun(loopRunID string) {
	loopRunID = strings.TrimSpace(loopRunID)
	if loopRunID == "" {
		return
	}
	o.mu.Lock()
	o.removeLoopRunLocked(loopRunID)
	o.mu.Unlock()
}

func (o *loopWatchEventsObserver) removeLoopRunLocked(loopRunID string) {
	for kind := range o.byLoopRun[loopRunID] {
		entries := o.byKind[kind]
		kept := entries[:0]
		for idx := range entries {
			if strings.TrimSpace(entries[idx].LoopRunID) != loopRunID {
				kept = append(kept, entries[idx])
			}
		}
		clear(entries[len(kept):])
		if len(kept) == 0 {
			delete(o.byKind, kind)
		} else {
			o.byKind[kind] = kept
		}
	}
	delete(o.byLoopRun, loopRunID)
}

func (o *loopWatchEventsObserver) subscriptionsForKind(
	kind hookspkg.HookEvent,
) []looppkg.ParkedWatchEventSubscription {
	o.mu.RLock()
	entries := append([]looppkg.ParkedWatchEventSubscription(nil), o.byKind[kind]...)
	o.mu.RUnlock()
	return entries
}

func indexParkedWatchEventSubscription(
	byKind map[hookspkg.HookEvent][]looppkg.ParkedWatchEventSubscription,
	byLoopRun map[string]map[hookspkg.HookEvent]struct{},
	entry *looppkg.ParkedWatchEventSubscription,
) {
	if entry == nil {
		return
	}
	cloned := cloneParkedWatchEventSubscription(entry)
	loopRunID := strings.TrimSpace(cloned.LoopRunID)
	if loopRunID == "" {
		return
	}
	seen := map[hookspkg.HookEvent]struct{}{}
	for _, ref := range cloned.Subscriptions {
		kind := hookspkg.HookEvent(strings.TrimSpace(ref.Kind))
		if _, ok := cloned.Contracts[kind]; !ok {
			continue
		}
		if _, ok := seen[kind]; ok {
			continue
		}
		seen[kind] = struct{}{}
		byKind[kind] = append(byKind[kind], cloned)
		if byLoopRun[loopRunID] == nil {
			byLoopRun[loopRunID] = map[hookspkg.HookEvent]struct{}{}
		}
		byLoopRun[loopRunID][kind] = struct{}{}
	}
}

func cloneParkedWatchEventSubscription(
	src *looppkg.ParkedWatchEventSubscription,
) looppkg.ParkedWatchEventSubscription {
	cloned := *src
	cloned.Inputs = maps.Clone(cloned.Inputs)
	cloned.Subscriptions = append(cloned.Subscriptions[:0:0], cloned.Subscriptions...)
	cloned.Cursors = maps.Clone(cloned.Cursors)
	cloned.Contracts = maps.Clone(cloned.Contracts)
	if cloned.Wait != nil {
		wait := *cloned.Wait
		cloned.Wait = &wait
	}
	return cloned
}
