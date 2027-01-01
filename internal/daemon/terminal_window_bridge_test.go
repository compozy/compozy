package daemon

// Invariant: agent terminal lifecycle cannot litter durable desktops; this bridge suite owns event composition.
import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/windowmanager"
)

const bridgeTestWorkspace = "workspace-a"

type staticWindowManagerProvider struct {
	manager  *windowmanager.Manager
	err      error
	failures atomic.Int32
}

func (p *staticWindowManagerProvider) For(string) (*windowmanager.Manager, error) {
	if p.failures.Add(-1) >= 0 {
		return nil, errors.New("transient provider failure")
	}
	if p.err != nil {
		return nil, p.err
	}
	return p.manager, nil
}

// failingLayoutRepository refuses to read the project layout while failing is set.
type failingLayoutRepository struct {
	*windowmanager.MemoryRepository
	failing atomic.Bool
}

func (r *failingLayoutRepository) Load(
	ctx context.Context, workspaceID windowmanager.WorkspaceID,
) (windowmanager.Snapshot, error) {
	if workspaceID == bridgeTestWorkspace && r.failing.Load() {
		return windowmanager.Snapshot{}, windowmanager.ErrUnavailable
	}
	return r.MemoryRepository.Load(ctx, workspaceID)
}

func newBridgeTestManager(t *testing.T, repository windowmanager.Repository) *windowmanager.Manager {
	t.Helper()
	manager, err := windowmanager.NewService(
		repository,
		windowmanager.NewMemoryWorkspaceResolver(
			bridgeTestWorkspace,
			windowmanager.GlobalDesktopWorkspaceID,
			windowmanager.UserDesktopWorkspaceID,
		),
		nil,
		windowmanager.DefaultConfig(),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := manager.Close(); closeErr != nil {
			t.Errorf("Manager.Close() error = %v", closeErr)
		}
	})
	return manager
}

func TestAttachTerminalWindowBridge(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		kind      terminalpkg.EventKind
		origin    terminalpkg.ActorKind
		remaining int
		partition windowmanager.WorkspaceID
	}{
		{terminalpkg.EventKindClosed, terminalpkg.ActorKindAgent, 0, bridgeTestWorkspace},
		{terminalpkg.EventKindClosed, terminalpkg.ActorKindRemoteAgent, 0, bridgeTestWorkspace},
		{terminalpkg.EventKindClosed, terminalpkg.ActorKindAgent, 0, windowmanager.GlobalDesktopWorkspaceID},
		{terminalpkg.EventKindClosed, terminalpkg.ActorKindAgent, 0, windowmanager.UserDesktopWorkspaceID},
		{terminalpkg.EventKindDeleted, terminalpkg.ActorKindAgent, 0, bridgeTestWorkspace},
		{terminalpkg.EventKindDeleted, terminalpkg.ActorKindAgent, 0, windowmanager.GlobalDesktopWorkspaceID},
		{terminalpkg.EventKindDeleted, terminalpkg.ActorKindAgent, 0, windowmanager.UserDesktopWorkspaceID},
		{terminalpkg.EventKindClosed, terminalpkg.ActorKindHuman, 1, bridgeTestWorkspace},
	} {
		name := fmt.Sprintf(
			"Should reconcile %s windows on %s in %s",
			testCase.origin,
			testCase.kind,
			testCase.partition,
		)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			manager := newBridgeTestManager(t, windowmanager.NewMemoryRepository())
			notifier := terminalpkg.NewNotifier(discardLogger())
			terminals, err := terminalpkg.NewManager(
				terminalpkg.WithNotifier(notifier),
				terminalpkg.WithJournal(nativeTerminalJournalStub{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			provider := &staticWindowManagerProvider{manager: manager}
			worker := attachTerminalWindowBridge(
				ctx,
				terminals,
				provider,
				discardLogger(),
			)
			t.Cleanup(func() {
				if err := stopOwnedWorker(context.Background(), "test terminal windows", worker); err != nil {
					t.Errorf("stop bridge: %v", err)
				}
			})
			before, err := manager.Snapshot(ctx, testCase.partition)
			if err != nil {
				t.Fatal(err)
			}
			for range 5 {
				notifier.Notify(
					ctx,
					terminalpkg.Event{
						Kind:        terminalpkg.EventKindOpened,
						WorkspaceID: bridgeTestWorkspace,
						ProfileID:   "profile-a",
						Origin:      terminalpkg.Actor{Kind: testCase.origin},
						Actor:       terminalpkg.Actor{Kind: terminalpkg.ActorKindAgent},
						Detail:      &terminalpkg.EventDetail{Mode: terminalpkg.ModePTY},
					},
				)
			}
			after, err := manager.Snapshot(ctx, testCase.partition)
			if err != nil {
				t.Fatal(err)
			}
			if after.Revision != before.Revision || len(after.Windows) != len(before.Windows) {
				t.Fatal("agent opens changed desktop")
			}
			id := "term-0000000000ab"
			_, err = manager.Execute(
				ctx,
				windowmanager.CommandRequest{
					WorkspaceID:      testCase.partition,
					ExpectedRevision: after.Revision,
					Actor:            windowmanager.Actor{Kind: "system", ID: "test"},
					Payload: windowmanager.OpenWindowCommand{
						Window: windowmanager.WindowSpec{
							App:         "terminal",
							InstanceKey: &id,
							Route: windowmanager.RouteIntent{
								Pathname: "/terminal/" + id,
								Search:   windowmanager.RouteSearch{},
							},
						},
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			// UT-016. A daemon restart keeps the window and its layout revision.
			for _, kind := range []terminalpkg.EventKind{terminalpkg.EventKindClosed, terminalpkg.EventKindDeleted} {
				notifier.Notify(
					ctx,
					terminalpkg.Event{
						Kind:        kind,
						Cause:       "restart",
						TerminalID:  terminalpkg.ID(id),
						ProfileID:   "profile-a",
						WorkspaceID: bridgeTestWorkspace,
						Origin:      terminalpkg.Actor{Kind: testCase.origin},
					},
				)
			}
			kept, err := manager.Snapshot(ctx, testCase.partition)
			if err != nil || len(kept.Windows) != 1 {
				t.Fatalf("restart retired window: %v, %v", kept.Windows, err)
			}
			if err := manager.RetainTerminals(ctx, testCase.partition, map[string]bool{id: true}); err != nil {
				t.Fatal(err)
			}
			var updates <-chan windowmanager.SubscriptionUpdate
			if testCase.remaining == 0 {
				seeded, err := manager.Snapshot(ctx, testCase.partition)
				if err != nil {
					t.Fatal(err)
				}
				subscription, err := manager.Subscribe(
					ctx,
					windowmanager.SubscriptionRequest{WorkspaceID: testCase.partition, AfterRevision: seeded.Revision},
				)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := subscription.Close(); err != nil {
						t.Errorf("Close subscription: %v", err)
					}
				})
				updates = subscription.Updates()
				provider.failures.Store(1)
			}
			notifier.Notify(
				ctx,
				terminalpkg.Event{
					Kind:        testCase.kind,
					WorkspaceID: bridgeTestWorkspace,
					ProfileID:   "profile-a",
					TerminalID:  terminalpkg.ID(id),
					Origin:      terminalpkg.Actor{Kind: testCase.origin},
					Actor:       terminalpkg.Actor{Kind: terminalpkg.ActorKindAgent},
				},
			)
			if updates != nil {
				waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				select {
				case update := <-updates:
					if update.Event == nil {
						t.Fatal("missing retirement event")
					}
				case <-waitCtx.Done():
					t.Fatal("retirement was not retried")
				}
			}
			after, err = manager.Snapshot(ctx, testCase.partition)
			if err != nil {
				t.Fatal(err)
			}
			if len(after.Windows) != testCase.remaining {
				t.Fatalf("stale windows: %+v", after.Windows)
			}
			if testCase.remaining != 0 {
				return
			}
			for _, entries := range [][]windowmanager.HistoryEntry{after.History.Undo, after.History.Redo} {
				for _, entry := range entries {
					if len(entry.Before.Windows) != 0 || len(entry.After.Windows) != 0 {
						t.Fatal("history can resurrect terminal")
					}
				}
			}
		})
	}
}

func TestTerminalWindowBridgeBacklog(t *testing.T) {
	t.Parallel()
	t.Run("Should keep restart windows during a cleanup retry and log the failure once [UT-016]", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			repository := &failingLayoutRepository{MemoryRepository: windowmanager.NewMemoryRepository()}
			manager := newBridgeTestManager(t, repository)
			notifier := terminalpkg.NewNotifier(discardLogger())
			terminals, err := terminalpkg.NewManager(
				terminalpkg.WithNotifier(notifier),
				terminalpkg.WithJournal(nativeTerminalJournalStub{}),
			)
			if err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			worker := attachTerminalWindowBridge(ctx, terminals, &staticWindowManagerProvider{manager: manager},
				slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() {
				if err := stopOwnedWorker(context.Background(), "test terminal windows", worker); err != nil {
					t.Errorf("stop bridge: %v", err)
				}
			})
			terminalWindows := func(partition windowmanager.WorkspaceID) int {
				t.Helper()
				snapshot, err := manager.Snapshot(ctx, partition)
				if err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, window := range snapshot.Windows {
					if window.App == "terminal" {
						count++
					}
				}
				return count
			}
			reserved := []windowmanager.WorkspaceID{
				windowmanager.GlobalDesktopWorkspaceID, windowmanager.UserDesktopWorkspaceID,
			}
			ids := []string{"term-0000000000ab", "term-0000000000cd"}
			for _, partition := range append([]windowmanager.WorkspaceID{bridgeTestWorkspace}, reserved...) {
				for _, id := range ids {
					snapshot, err := manager.Snapshot(ctx, partition)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := manager.Execute(ctx, windowmanager.CommandRequest{
						WorkspaceID:      partition,
						ExpectedRevision: snapshot.Revision,
						Actor:            windowmanager.Actor{Kind: "system", ID: "test"},
						Payload: windowmanager.OpenWindowCommand{Window: windowmanager.WindowSpec{
							App: "terminal", InstanceKey: &id,
							Route: windowmanager.RouteIntent{
								Pathname: "/terminal/" + id, Search: windowmanager.RouteSearch{},
							},
						}},
					}); err != nil {
						t.Fatal(err)
					}
				}
			}

			repository.failing.Store(true)
			for _, id := range ids {
				notifier.Notify(ctx, terminalpkg.Event{
					Kind: terminalpkg.EventKindDeleted, WorkspaceID: bridgeTestWorkspace, ProfileID: "profile-a",
					TerminalID: terminalpkg.ID(id),
				})
			}
			for _, partition := range reserved {
				if remaining := terminalWindows(partition); remaining != 0 {
					t.Fatalf("%d terminal windows stay in %s behind a failed layout", remaining, partition)
				}
			}
			time.Sleep(time.Hour)
			synctest.Wait()
			if lines := strings.Count(logs.String(), "terminal window cleanup is pending"); lines != 1 {
				t.Fatalf("one repeated failure wrote %d lines: %s", lines, logs.String())
			}

			// Cancel only the first retirement before the next attempt.
			notifier.Notify(
				ctx,
				terminalpkg.Event{
					Kind:        terminalpkg.EventKindClosed,
					WorkspaceID: bridgeTestWorkspace,
					ProfileID:   "profile-a",
					TerminalID:  terminalpkg.ID(ids[0]),
					Cause:       "restart",
				},
			)
			repository.failing.Store(false)
			time.Sleep(2 * terminalWindowRetryMaxDelay)
			synctest.Wait()
			snapshot, err := manager.Snapshot(ctx, bridgeTestWorkspace)
			if err != nil || terminalWindows(bridgeTestWorkspace) != 1 {
				t.Fatalf("expected only the restart window after retry: %v", err)
			}
			for _, w := range snapshot.Windows {
				if w.App == "terminal" && w.Route.Pathname != "/terminal/"+ids[0] {
					t.Fatalf("wrong window after retry: %s", w.Route.Pathname)
				}
			}
			notifier.Notify(
				ctx,
				terminalpkg.Event{
					Kind:        terminalpkg.EventKindDeleted,
					WorkspaceID: bridgeTestWorkspace,
					ProfileID:   "profile-a",
					TerminalID:  terminalpkg.ID(ids[0]),
					Cause:       "closed",
				},
			)
			if remaining := terminalWindows(bridgeTestWorkspace); remaining != 0 {
				t.Fatalf("%d terminal windows stay in the recovered layout", remaining)
			}
		})
	})
}
