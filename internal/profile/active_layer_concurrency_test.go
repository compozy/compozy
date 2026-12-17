package profile

import (
	"sync"
	"testing"
	"time"
)

// Invariant: the layer resolution holds the name read lock alone. The lock order is opMu
// then nameMu, so a resolution that took opMu under nameMu would invert it and deadlock
// against a rename that holds opMu and waits for the name write lock. Owner: profile layer
// resolution; canonical suite: active layer concurrency.
func TestActiveProfileLayerDoesNotDeadlockWithRename(t *testing.T) {
	t.Parallel()

	t.Run("Should not deadlock when the layer resolution runs during a rename", func(t *testing.T) {
		t.Parallel()

		manager, _, _ := newTestManager(t)
		ctx := t.Context()

		created, err := manager.Create(ctx, CreateInput{Name: "growth"})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		if err := manager.PutSelection(ctx, Selection{
			Lens: SelectionLensGlobal, ProfileID: created.ID,
		}); err != nil {
			t.Fatalf("PutSelection() error = %v", err)
		}
		plan, err := manager.PrepareRename(ctx, created.Name, "expansion")
		if err != nil {
			t.Fatalf("PrepareRename() error = %v", err)
		}

		// The hook runs inside the rename's locked window: the database carries the new name
		// and the directory has not moved yet. The rename blocks there until the test
		// releases it, so the window is observed exactly rather than by scheduling.
		windowReached := make(chan struct{})
		releaseWindow := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(releaseWindow) }) }
		manager.renameWindowHook = func() {
			close(windowReached)
			<-releaseWindow
		}

		renameErr := make(chan error, 1)
		layerDone := make(chan error, 1)
		var goroutines sync.WaitGroup
		// The cleanup owns the goroutines: it releases the window exactly once and joins
		// every goroutine it started, so a failing assertion never leaves the rename
		// blocked while it holds the write side of the name lock.
		t.Cleanup(func() {
			release()
			joined := make(chan struct{})
			go func() {
				goroutines.Wait()
				close(joined)
			}()
			select {
			case <-joined:
			case <-time.After(30 * time.Second):
				t.Errorf("the rename goroutines never finished: the rename stayed blocked in its locked window")
			}
		})

		goroutines.Add(1)
		go func() {
			defer goroutines.Done()
			_, renameError := manager.Rename(ctx, created.Name, RenameOptions{
				NewName: "expansion", PlanRevision: plan.Revision, Repos: RepoChoice{None: true},
			})
			renameErr <- renameError
		}()

		select {
		case <-windowReached:
		case <-time.After(10 * time.Second):
			t.Fatal("the rename never reached its locked window")
		}

		// The resolution runs while the rename holds the write side of the name lock: it
		// waits for the rename instead of deadlocking against it.
		goroutines.Add(1)
		go func() {
			defer goroutines.Done()
			_, layerError := manager.ActiveProfileLayer(ctx)
			layerDone <- layerError
		}()

		select {
		case layerError := <-layerDone:
			t.Fatalf("ActiveProfileLayer() = %v, want it to wait for the rename", layerError)
		case <-time.After(100 * time.Millisecond):
		}

		release()

		select {
		case renameError := <-renameErr:
			if renameError != nil {
				t.Fatalf("Rename() error = %v", renameError)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Rename() did not return: the rename never finished")
		}

		select {
		case layerError := <-layerDone:
			if layerError != nil {
				t.Fatalf("ActiveProfileLayer() error = %v", layerError)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("ActiveProfileLayer() did not return: the resolution never acquired the read side")
		}
	})
}
