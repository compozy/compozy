package daemon

import (
	"strings"
	"sync"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/session"
)

type managedGoalUsageReporterEntry struct {
	revision uint64
	reporter looppkg.ActionUsageReporter
}

type managedGoalUsageReporters struct {
	mu       sync.Mutex
	next     uint64
	byTicket map[string]managedGoalUsageReporterEntry
}

func (r *managedGoalUsageReporters) install(
	queueEntryID string,
	reporter looppkg.ActionUsageReporter,
) func() {
	key := strings.TrimSpace(queueEntryID)
	if r == nil || key == "" || reporter == nil {
		return func() {}
	}
	r.mu.Lock()
	if r.byTicket == nil {
		r.byTicket = make(map[string]managedGoalUsageReporterEntry)
	}
	r.next++
	revision := r.next
	r.byTicket[key] = managedGoalUsageReporterEntry{revision: revision, reporter: reporter}
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		entry, ok := r.byTicket[key]
		if ok && entry.revision == revision {
			delete(r.byTicket, key)
		}
		r.mu.Unlock()
	}
}

func (r *managedGoalUsageReporters) lookup(queueEntryID string) looppkg.ActionUsageReporter {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byTicket[strings.TrimSpace(queueEntryID)].reporter
}

func (r *managedGoalUsageReporters) remove(queueEntryID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.byTicket, strings.TrimSpace(queueEntryID))
	r.mu.Unlock()
}

// managedGoalPromptWaits wakes the executor that awaits a prompt when the daemon settles it.
// A settlement that only the store sees is found by the slower fallback read.
type managedGoalPromptWaits struct {
	mu       sync.Mutex
	byTicket map[string]map[chan struct{}]struct{}
}

func (w *managedGoalPromptWaits) subscribe(queueEntryID string) (<-chan struct{}, func()) {
	settled := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.byTicket == nil {
		w.byTicket = make(map[string]map[chan struct{}]struct{})
	}
	if w.byTicket[queueEntryID] == nil {
		w.byTicket[queueEntryID] = make(map[chan struct{}]struct{}, 1)
	}
	w.byTicket[queueEntryID][settled] = struct{}{}
	return settled, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.byTicket[queueEntryID], settled)
		if len(w.byTicket[queueEntryID]) == 0 {
			delete(w.byTicket, queueEntryID)
		}
	}
}

func (w *managedGoalPromptWaits) wake(queueEntryID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for settled := range w.byTicket[strings.TrimSpace(queueEntryID)] {
		select {
		case settled <- struct{}{}:
		default:
		}
	}
}

func (l *loopGoalManagedInputLifecycle) usageReporter(queueEntryID string) session.ManagedInputUsageReporter {
	if l == nil || l.binder == nil {
		return nil
	}
	return l.binder.usageReporters.lookup(queueEntryID)
}

// promptSettled runs after the store commits a terminal or fenced prompt.
func (l *loopGoalManagedInputLifecycle) promptSettled(queueEntryID string) {
	if l == nil || l.binder == nil {
		return
	}
	l.binder.usageReporters.remove(queueEntryID)
	l.binder.promptWaits.wake(queueEntryID)
}
