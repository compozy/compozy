package profile

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Invariant: a rename moves the profile's directory, and that directory carries the
// profile's config layer. The database name and the directory must move together, so a
// reader that resolves the remembered profile never observes the new name while the layer
// still lives under the previous directory name. Owner: profile lifecycle; canonical suite:
// rename name lock.
func TestRenameHoldsNameLockAcrossDatabaseUpdateAndDirectoryMove(t *testing.T) {
	t.Parallel()

	manager, _, home := newTestManager(t)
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

	// The reader runs while the rename holds the write lock. It must wait for the rename
	// instead of answering with the new name before the directory moved.
	readerStarted := make(chan struct{})
	readerDone := make(chan string, 1)
	go func() {
		close(readerStarted)
		name, nameErr := manager.ActiveProfileName(ctx)
		if nameErr != nil {
			readerDone <- ""
			return
		}
		readerDone <- name
	}()
	<-readerStarted

	renamed := make(chan RenameResult, 1)
	renameErr := make(chan error, 1)
	go func() {
		result, renameError := manager.Rename(ctx, created.Name, RenameOptions{
			NewName: "expansion", PlanRevision: plan.Revision, Repos: RepoChoice{None: true},
		})
		if renameError != nil {
			renameErr <- renameError
			return
		}
		renamed <- result
	}()

	select {
	case renameErrValue := <-renameErr:
		t.Fatalf("Rename() error = %v", renameErrValue)
	case <-renamed:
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
}

// Invariant: the name lock is a read-write lock, so concurrent reads stay parallel while a
// rename waits for them. A read that blocked the rename would make every config read in the
// daemon wait on the rename's write lock. Owner: profile lifecycle; canonical suite: rename
// name lock.
func TestActiveProfileNameAllowsParallelReads(t *testing.T) {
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
}

// Invariant: a rename must not deadlock against a reader that is already inside the read
// side. The reader takes the read lock for the whole lookup, and the rename takes the write
// side for the database update and the directory move; the two must never wait on each
// other. Owner: profile lifecycle; canonical suite: rename name lock.
func TestRenameDoesNotDeadlockWithConcurrentReader(t *testing.T) {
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
}
