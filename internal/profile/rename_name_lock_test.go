package profile

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store/globaldb"
)

// Invariant: a rename moves the profile's directory, and that directory carries the
// profile's config layer. The database name and the directory must move together, so a
// reader that resolves the remembered profile never observes the new name while the layer
// still lives under the previous directory name. Owner: profile lifecycle; canonical suite:
// rename name lock.
func TestRenameHoldsNameLockAcrossDatabaseUpdateAndDirectoryMove(t *testing.T) {
	t.Parallel()

	t.Run("Should hold the name lock across the database update and the directory move", func(t *testing.T) {
		t.Parallel()

		manager, database, home := newTestManager(t)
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
		// and the directory has not moved yet. The rename blocks there until the test releases
		// it, so the window is observed exactly rather than by scheduling.
		windowReached := make(chan struct{})
		releaseWindow := make(chan struct{})
		var releaseOnce sync.Once
		release := func() { releaseOnce.Do(func() { close(releaseWindow) }) }
		manager.renameWindowHook = func() {
			close(windowReached)
			<-releaseWindow
		}

		renameErr := make(chan error, 1)
		readerDone := make(chan string, 1)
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

		// The database already carries the new name while the layer still lives under the
		// previous directory name: exactly the window the lock protects.
		if name := readProfileName(t, database, created.ID); name != "expansion" {
			t.Fatalf("profile name = %q, want the renamed profile inside the window", name)
		}
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "growth")); err != nil {
			t.Fatalf("Stat(previous profile directory) error = %v, want it still present", err)
		}

		// A reader that starts now must wait for the rename: the write side is held, and a
		// read-write lock blocks new readers behind a writer that is already waiting.
		goroutines.Add(1)
		go func() {
			defer goroutines.Done()
			name, nameErr := manager.ActiveProfileName(ctx)
			if nameErr != nil {
				readerDone <- ""
				return
			}
			readerDone <- name
		}()

		select {
		case name := <-readerDone:
			t.Fatalf("ActiveProfileName() = %q, want it to wait for the rename", name)
		case <-time.After(100 * time.Millisecond):
		}

		// Releasing the window lets the rename move the directory and finish. Only then does
		// the reader resolve the name.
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
		case name := <-readerDone:
			if name != "expansion" {
				t.Fatalf("ActiveProfileName() = %q, want the renamed profile", name)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("ActiveProfileName() did not return: the reader never acquired the read side")
		}

		// The name the reader answered with must name the directory that now exists.
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "expansion")); err != nil {
			t.Fatalf("Stat(renamed profile directory) error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(home.ProfilesDir, "growth")); !os.IsNotExist(err) {
			t.Fatalf("Stat(previous profile directory) error = %v, want the directory gone", err)
		}
	})
}

// readProfileName reads the name the profile row carries.
func readProfileName(t *testing.T, database *globaldb.GlobalDB, profileID string) string {
	t.Helper()

	var name string
	if err := database.DB().QueryRowContext(
		t.Context(),
		`SELECT name FROM profiles WHERE id = ?`,
		profileID,
	).Scan(&name); err != nil {
		t.Fatalf("read profile name error = %v", err)
	}
	return name
}

// Invariant: the name lock is a read-write lock, so concurrent reads stay parallel while a
// rename waits for them. A read that blocked the rename would make every config read in the
// daemon wait on the rename's write lock. Owner: profile lifecycle; canonical suite: rename
// name lock.
func TestActiveProfileNameAllowsParallelReads(t *testing.T) {
	t.Parallel()

	t.Run("Should let concurrent reads run in parallel", func(t *testing.T) {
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

		const readers = 8
		var group sync.WaitGroup
		group.Add(readers)
		results := make(chan string, readers)
		for range readers {
			go func() {
				defer group.Done()
				name, nameErr := manager.ActiveProfileName(ctx)
				if nameErr != nil {
					results <- ""
					return
				}
				results <- name
			}()
		}
		group.Wait()
		close(results)
		for name := range results {
			if name != "growth" {
				t.Fatalf("ActiveProfileName() = %q, want the remembered profile", name)
			}
		}
	})
}

// Invariant: a rename must not deadlock against a reader that is already inside the read
// side. The reader takes the read lock for the whole lookup, and the rename takes the write
// side for the database update and the directory move; the two must never wait on each
// other. Owner: profile lifecycle; canonical suite: rename name lock.
func TestRenameDoesNotDeadlockWithConcurrentReader(t *testing.T) {
	t.Parallel()

	t.Run("Should not deadlock the rename against a concurrent reader", func(t *testing.T) {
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

		readerDone := make(chan struct{})
		// The cleanup owns the reader goroutine: a failing assertion never leaves it
		// running past the end of the test. The wait is bounded, because a real deadlock
		// must fail the test instead of hanging it.
		t.Cleanup(func() {
			select {
			case <-readerDone:
			case <-time.After(10 * time.Second):
				t.Errorf("the concurrent reader never finished: the rename deadlocked against it")
			}
		})
		go func() {
			defer close(readerDone)
			for range 50 {
				if _, nameErr := manager.ActiveProfileName(ctx); nameErr != nil {
					return
				}
			}
		}()

		renameCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if _, err := manager.Rename(renameCtx, created.Name, RenameOptions{
			NewName: "expansion", PlanRevision: plan.Revision, Repos: RepoChoice{None: true},
		}); err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		select {
		case <-readerDone:
		case <-time.After(10 * time.Second):
			t.Fatal("the concurrent reader never finished: the rename deadlocked against it")
		}
	})
}
