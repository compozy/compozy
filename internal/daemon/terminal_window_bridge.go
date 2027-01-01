package daemon

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/retry"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/windowmanager"
)

const (
	terminalWindowRetryInitialDelay = time.Second
	terminalWindowRetryMaxDelay     = time.Minute
)

// terminalWindowOwner identifies the project of a profile whose layouts can show a terminal.
type terminalWindowOwner struct{ profileID, workspaceID string }

// terminalWindowBacklog holds the terminals of one owner that wait for the next shared attempt.
type terminalWindowBacklog struct {
	ids       map[string]bool
	lastError string
}

// terminalWindowRetirer removes the windows of retired terminals. One goroutine per owner repeats a
// failed cleanup for all terminals of that owner.
type terminalWindowRetirer struct {
	windows windowManagerProvider
	logger  *slog.Logger
	worker  *ownedWorkerGroup

	mu       sync.Mutex
	backlogs map[terminalWindowOwner]*terminalWindowBacklog
}

// Agent terminals stay in the catalog until the operator explicitly opens a window.
func attachTerminalWindowBridge(
	ctx context.Context,
	terminals *terminalpkg.Service,
	windows windowManagerProvider,
	logger *slog.Logger,
) *ownedWorkerGroup {
	if terminals == nil || windows == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	workerCtx, cancelWorker := context.WithCancel(ctx)
	retirer := &terminalWindowRetirer{
		windows:  windows,
		logger:   logger,
		worker:   newOwnedWorkerGroup(cancelWorker),
		backlogs: make(map[terminalWindowOwner]*terminalWindowBacklog),
	}
	terminals.Observe(func(ctx context.Context, event terminalpkg.Event) {
		if event.Cause == "restart" || event.Kind == terminalpkg.EventKindOpened {
			retirer.mu.Lock()
			owner := terminalWindowOwner{profileID: event.ProfileID, workspaceID: event.WorkspaceID}
			if backlog := retirer.backlogs[owner]; backlog != nil {
				delete(backlog.ids, string(event.TerminalID))
			}
			retirer.mu.Unlock()
			return
		}
		retire := event.Kind == terminalpkg.EventKindDeleted ||
			(event.Kind == terminalpkg.EventKindClosed && event.Origin.IsAgent())
		if !retire {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), windowPartitionReconcileTimeout)
		defer cancel()
		owner := terminalWindowOwner{profileID: event.ProfileID, workspaceID: event.WorkspaceID}
		terminalID := string(event.TerminalID)
		if err := retireTerminalWindows(cleanupCtx, windows, owner, map[string]bool{terminalID: true}); err != nil {
			retirer.retryLater(workerCtx, owner, terminalID, err)
		}
	})
	return retirer.worker
}

// retireTerminalWindows visits every layout that can show the terminals, also after one of them failed.
func retireTerminalWindows(
	ctx context.Context,
	windows windowManagerProvider,
	owner terminalWindowOwner,
	ids map[string]bool,
) error {
	manager, err := windows.For(owner.profileID)
	if errors.Is(err, errWindowManagerProfileDeleted) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures []error
	// Terminal windows can be opened on the project, All projects, or User desktop.
	for _, partition := range []windowmanager.WorkspaceID{
		windowmanager.WorkspaceID(owner.workspaceID),
		windowmanager.GlobalDesktopWorkspaceID,
		windowmanager.UserDesktopWorkspaceID,
	} {
		err := reconcileWindowPartition(ctx, manager, partition, func(
			ctx context.Context,
			manager *windowmanager.Manager,
			partition windowmanager.WorkspaceID,
		) error {
			return manager.RetireTerminals(ctx, partition, ids)
		})
		if err != nil && !errors.Is(err, windowmanager.ErrWorkspaceNotFound) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (r *windowManagerRegistry) reconcileBootTerminals(ctx context.Context) error {
	return r.reconcileBootTerminalRecords(ctx, nil)
}

func (r *windowManagerRegistry) reconcileBootTerminalRecords(
	ctx context.Context,
	terminals *terminalpkg.Service,
) error {
	keep := map[string]bool{}
	if terminals != nil {
		items, err := terminals.ListAggregate(ctx, store.ReadScope{AllProfiles: true})
		if err != nil {
			return err
		}
		for _, info := range items {
			keep[string(info.ID)] = true
		}
	}
	return r.reconcilePartitions(ctx, true, func(
		ctx context.Context,
		manager *windowmanager.Manager,
		partition windowmanager.WorkspaceID,
	) error {
		return manager.RetainTerminals(ctx, partition, keep)
	})
}

// retryLater adds the terminal to the backlog of its owner and starts the retry of a new backlog.
func (r *terminalWindowRetirer) retryLater(
	ctx context.Context, owner terminalWindowOwner, terminalID string, cause error,
) {
	r.mu.Lock()
	defer r.mu.Unlock()
	backlog := r.backlogs[owner]
	if backlog != nil {
		backlog.ids[terminalID] = true
		r.logFailureLocked(owner, backlog, cause)
		return
	}
	complete, ok := r.worker.Begin()
	if !ok {
		return
	}
	backlog = &terminalWindowBacklog{ids: map[string]bool{terminalID: true}}
	r.backlogs[owner] = backlog
	r.logFailureLocked(owner, backlog, cause)
	go func() {
		defer complete()
		r.retry(ctx, owner)
	}()
}

func (r *terminalWindowRetirer) retry(ctx context.Context, owner terminalWindowOwner) {
	backoff := retry.Exponential(retry.ExponentialConfig{
		BaseDelay: terminalWindowRetryInitialDelay,
		MaxDelay:  terminalWindowRetryMaxDelay,
	})
	var delay time.Duration
	for {
		delay = backoff(retry.DelayInput{Previous: delay})
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		r.mu.Lock()
		ids := maps.Clone(r.backlogs[owner].ids)
		r.mu.Unlock()
		err := retireTerminalWindows(ctx, r.windows, owner, ids)
		if ctx.Err() != nil || r.settle(owner, ids, err) {
			return
		}
	}
}

// settle removes the finished terminals and reports whether the backlog of the owner is empty.
func (r *terminalWindowRetirer) settle(owner terminalWindowOwner, ids map[string]bool, err error) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	backlog := r.backlogs[owner]
	if err != nil {
		r.logFailureLocked(owner, backlog, err)
		return false
	}
	maps.DeleteFunc(backlog.ids, func(id string, _ bool) bool { return ids[id] })
	if len(backlog.ids) > 0 {
		return false
	}
	delete(r.backlogs, owner)
	return true
}

// logFailureLocked writes one line when the failure of an owner changes. The caller holds r.mu.
func (r *terminalWindowRetirer) logFailureLocked(
	owner terminalWindowOwner, backlog *terminalWindowBacklog, cause error,
) {
	message := cause.Error()
	if backlog.lastError == message {
		return
	}
	backlog.lastError = message
	r.logger.Warn("daemon: terminal window cleanup is pending", "profile_id", owner.profileID,
		"workspace_id", owner.workspaceID, "pending", len(backlog.ids), "error", cause)
}
