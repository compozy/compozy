package session

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func newTreeStopRefusalHarness(t *testing.T) (*harness, *Session, *Session, error) {
	t.Helper()
	paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
	catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
		pagedRecordingSessionCatalog: paged, members: map[string][]string{},
	}}
	refusal := errors.New("refused the first child stop")
	var target atomic.Value
	hooks := &spyHookDispatcher{
		dispatchSessionPreStopFn: func(
			_ context.Context, payload hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			if target.CompareAndSwap(payload.SessionID, "") {
				return payload, refusal
			}
			return payload, nil
		},
	}
	h := newHarness(t, WithSessionCatalog(catalog), WithHookSet(fullHookSet(hooks)))
	parent, first, sibling := createSession(t, h), createSession(t, h), createSession(t, h)
	catalog.setMembers(parent.ID, first.ID, sibling.ID)
	target.Store(first.ID)
	return h, parent, sibling, refusal
}

type signalingAttachmentScopeLease struct {
	permits              chan struct{}
	uploadLeaseAttempted chan struct{}
	mu                   sync.Mutex
	acquisitions         int
	deleted              bool
}

type budgetDeleteSafetyNotifier struct {
	*fakeNotifier
	denied    error
	sessionID string
	called    atomic.Bool
}

func (n *budgetDeleteSafetyNotifier) ReconcileBudgetSessionBeforeDeletion(
	_ context.Context, sessionID string,
) error {
	if n.sessionID != "" && sessionID != n.sessionID {
		return nil
	}
	n.called.Store(true)
	return n.denied
}

func newSignalingAttachmentScopeLease() *signalingAttachmentScopeLease {
	lease := &signalingAttachmentScopeLease{
		permits:              make(chan struct{}, 1),
		uploadLeaseAttempted: make(chan struct{}),
	}
	lease.permits <- struct{}{}
	return lease
}

func (s *signalingAttachmentScopeLease) AcquireScopeLease(
	ctx context.Context,
	_ string,
	_ string,
) (attachmentspkg.ScopeLeaseGuard, error) {
	s.mu.Lock()
	s.acquisitions++
	if s.acquisitions == 2 {
		close(s.uploadLeaseAttempted)
	}
	s.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.permits:
		return &signalingAttachmentScopeLeaseGuard{lease: s}, nil
	}
}

func (s *signalingAttachmentScopeLease) Put(ctx context.Context) error {
	guard, err := s.AcquireScopeLease(ctx, "ws-delete-race", "sess-delete-race")
	if err != nil {
		return err
	}
	defer guard.Release()

	s.mu.Lock()
	deleted := s.deleted
	s.mu.Unlock()
	if deleted {
		return attachmentspkg.ErrNotFound
	}
	return nil
}

type signalingAttachmentScopeLeaseGuard struct {
	lease *signalingAttachmentScopeLease
	once  sync.Once
}

func (g *signalingAttachmentScopeLeaseGuard) Release() {
	if g == nil || g.lease == nil {
		return
	}
	g.once.Do(func() { g.lease.permits <- struct{}{} })
}

func (g *signalingAttachmentScopeLeaseGuard) MarkDeleted() {
	if g == nil || g.lease == nil {
		return
	}
	g.lease.mu.Lock()
	g.lease.deleted = true
	g.lease.mu.Unlock()
}

var _ attachmentScopeLease = (*signalingAttachmentScopeLease)(nil)

type nonReentrantAttachmentScopeLease struct {
	mu     sync.Mutex
	active bool
}

func (s *nonReentrantAttachmentScopeLease) AcquireScopeLease(
	_ context.Context,
	_ string,
	_ string,
) (attachmentspkg.ScopeLeaseGuard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active {
		return nil, errors.New("nested attachment scope lease")
	}
	s.active = true
	return &nonReentrantAttachmentScopeLeaseGuard{lease: s}, nil
}

type nonReentrantAttachmentScopeLeaseGuard struct {
	lease *nonReentrantAttachmentScopeLease
	once  sync.Once
}

func (g *nonReentrantAttachmentScopeLeaseGuard) Release() {
	if g == nil || g.lease == nil {
		return
	}
	g.once.Do(func() {
		g.lease.mu.Lock()
		g.lease.active = false
		g.lease.mu.Unlock()
	})
}

func (*nonReentrantAttachmentScopeLeaseGuard) MarkDeleted() {}

var _ attachmentScopeLease = (*nonReentrantAttachmentScopeLease)(nil)

type sessionWindowReconcilerFunc func(context.Context, []string) error

func (f sessionWindowReconcilerFunc) ReconcileDeletedSessions(ctx context.Context, sessionIDs []string) error {
	return f(ctx, sessionIDs)
}

func TestManagerDelete(t *testing.T) {
	t.Parallel()
	// Invariant: Later and recursive delete finish when a child's lock sorts before its parent's.
	// Owner: daemon session-family operations. Suite: TestManagerDelete.
	t.Run("Should serialize Later and recursive delete when the child sorts first", func(t *testing.T) {
		t.Parallel()
		entered, release := make(chan struct{}, 1), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		hooks := &spyHookDispatcher{}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		child := createSession(t, h.harness)
		parent := createSession(t, h.harness)
		if child.ID >= parent.ID {
			t.Fatalf("expected child %s before parent %s in lock order", child.ID, parent.ID)
		}
		if _, err := h.manager.AdoptSession(t.Context(), h.workspaceID, child.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		hooks.dispatchSessionPreStopFn = func(
			ctx context.Context, payload hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			if payload.SessionID == parent.ID {
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-ctx.Done():
					return payload, ctx.Err()
				}
			}
			return payload, nil
		}

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var workers sync.WaitGroup
		defer func() {
			unblock()
			cancel()
			workers.Wait()
		}()
		type outcome struct {
			deleted []string
			err     error
		}
		deletion, later := make(chan outcome, 1), make(chan error, 1)
		workers.Go(func() {
			ids, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, parent.ID)
			deletion <- outcome{deleted: ids, err: err}
		})
		select {
		case <-entered:
		case result := <-deletion:
			t.Fatalf("DeleteWithChildren ended before parent stop: %v", result.err)
		case <-ctx.Done():
			t.Fatal("DeleteWithChildren did not reach the parent stop")
		}
		workers.Go(func() {
			_, err := h.manager.MoveToLater(ctx, h.workspaceID, parent.ID, LaterRequest{})
			later <- err
		})
		waitForCondition(t, "Later waiting for a family lock", func() bool {
			h.manager.conversationOperationMu.Lock()
			defer h.manager.conversationOperationMu.Unlock()
			for _, id := range []string{child.ID, parent.ID} {
				if lock := h.manager.conversationOperationLocks[id]; lock != nil && lock.refs > 1 {
					return true
				}
			}
			return false
		})
		if !h.manager.laterOpMu.TryLock() {
			t.Fatal("Later held its operation mutex while waiting for family locks")
		}
		h.manager.laterOpMu.Unlock()
		unblock()
		select {
		case result := <-deletion:
			if result.err != nil || !slices.Equal(result.deleted, []string{child.ID, parent.ID}) {
				t.Fatalf("DeleteWithChildren() = %v, %v, want child then parent", result.deleted, result.err)
			}
		case <-ctx.Done():
			t.Fatal("DeleteWithChildren did not finish while Later waited")
		}
		select {
		case err := <-later:
			if !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("MoveToLater() error = %v, want session not found after delete", err)
			}
		case <-ctx.Done():
			t.Fatal("MoveToLater did not finish after deletion")
		}
	})

	// Invariant: recursive delete and monitor recovery both finish when recovery needs a family member's lock.
	// Owner: daemon session-family operations. Suite: TestManagerDelete.
	t.Run("Should finish recursive delete while a monitor resumes a worker", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		stopEntered, resumeStop := make(chan struct{}), make(chan struct{})
		announceStop := sync.OnceFunc(func() { close(stopEntered) })
		releaseStop := sync.OnceFunc(func() { close(resumeStop) })
		var parentID string
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(
				ctx context.Context, payload hookspkg.SessionPreStopPayload,
			) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID != parentID {
					return payload, nil
				}
				announceStop()
				select {
				case <-resumeStop:
					return payload, nil
				case <-ctx.Done():
					return payload, ctx.Err()
				}
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		parent := createSession(t, h.harness)
		parentID = parent.ID
		worker, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: parentID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		binding, err := h.manager.MonitorOwnerBinding(ctx, worker.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.manager.StopWithCause(ctx, worker.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}

		var operations sync.WaitGroup
		defer func() {
			releaseStop()
			cancel()
			operations.Wait()
		}()
		type deleteResult struct {
			ids []string
			err error
		}
		deleted := make(chan deleteResult, 1)
		recovered := make(chan error, 1)
		operations.Go(func() {
			ids, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, parentID)
			deleted <- deleteResult{ids, err}
		})
		select {
		case <-stopEntered:
		case outcome := <-deleted:
			t.Fatalf("recursive delete returned before stopping the root: %v", outcome.err)
		case <-ctx.Done():
			t.Fatal("recursive delete did not reach the parent stop")
		}

		operations.Go(func() { recovered <- h.manager.ResumeMonitorOwner(ctx, worker.ID, binding) })
		waitForCondition(t, "monitor recovery waiting for the worker lock", func() bool {
			h.manager.conversationOperationMu.Lock()
			defer h.manager.conversationOperationMu.Unlock()
			lock := h.manager.conversationOperationLocks[worker.ID]
			return lock != nil && lock.refs > 1
		})
		releaseStop()

		select {
		case err := <-recovered:
			if err != nil && !errors.Is(err, ErrSessionNotFound) && !errors.Is(err, ErrMonitorOwnerStopped) {
				refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err)
				if !ok || refusal.Reason != restartParentStoppedReason {
					t.Fatalf("ResumeMonitorOwner() = %v, want success or a clean refusal", err)
				}
			}
		case <-ctx.Done():
			t.Fatal("monitor recovery did not finish after the parent stopped")
		}
		select {
		case result := <-deleted:
			if result.err != nil || !slices.Equal(result.ids, []string{worker.ID, parentID}) {
				t.Fatalf("DeleteWithChildren() = %v, %v, want worker then parent", result.ids, result.err)
			}
		case <-ctx.Done():
			t.Fatal("recursive delete did not finish after monitor recovery")
		}
	})

	// Invariant: catalog-only deletion restores a replacement predecessor that is still in memory.
	// Owner: daemon session deletion. Suite: TestManagerDelete.
	t.Run("Should restore a predecessor after deleting its successor with missing history", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var sourceID string
		hooks := &spyHookDispatcher{
			dispatchSessionPreStopFn: func(_ context.Context, payload hookspkg.SessionPreStopPayload) (hookspkg.SessionPreStopPayload, error) {
				if payload.SessionID == sourceID {
					return payload, errDeriveInjectedCrash
				}
				return payload, nil
			},
		}
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithHookSet(fullHookSet(hooks)) })
		source := h.newDeriveSource(t)
		sourceID = source.ID
		opts := h.continueOpts(source, "replace-before-delete")
		opts.ReplaceSource = true
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || result.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", result, err)
		}
		childID := result.Child.ID
		before, err := h.manager.Status(ctx, sourceID)
		if err != nil || before.State != StateActive || before.ReplacedBySessionID != childID {
			t.Fatalf("predecessor before deletion = %+v, %v, want frozen active session", before, err)
		}
		if err := h.manager.Stop(ctx, childID); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(h.manager.homePaths.SessionsDir, childID)); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(ctx, childID); err != nil {
			t.Fatal(err)
		}
		after, err := h.manager.Status(ctx, sourceID)
		if err != nil || after.State != StateActive || after.ReplacedBySessionID != "" {
			t.Fatalf("predecessor after catalog-only deletion = %+v, %v, want restored active session", after, err)
		}
		sessions, err := h.manager.ListForWorkspace(
			ctx,
			h.workspaceID,
			store.ReadScope{ProfileID: store.DefaultProfileID},
		)
		if err != nil || !slices.ContainsFunc(sessions, func(info *Info) bool { return info.ID == sourceID }) {
			t.Fatalf("workspace sessions after catalog-only deletion = %+v, %v, want predecessor", sessions, err)
		}
	})

	// Invariant: restoring a predecessor during recursive delete is not tree growth.
	// Owner: recursive deletion. Suite: TestManagerDelete.
	t.Run("Should delete a descendant chain longer than the tree growth limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		parent := h.newDeriveSource(t)
		child := h.newDeriveSource(t)
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, child.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(child, "delete-chain")
		opts.ReplaceSource = true
		for i := range maxDeleteTreePasses {
			opts.IdempotencyKey = fmt.Sprintf("delete-chain-%d", i)
			replacement, err := h.manager.ContinueSession(ctx, opts)
			if err != nil {
				t.Fatalf("replace link %d: %v", i, err)
			}
			opts.SourceSessionID = replacement.ChildSessionID
			if opts.AgentName == "b" {
				opts.AgentName = "coder"
			} else {
				opts.AgentName = "b"
			}
		}
		deleted, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, parent.ID)
		if err != nil || len(deleted) != maxDeleteTreePasses+2 || deleted[len(deleted)-1] != parent.ID {
			t.Fatalf("DeleteWithChildren() = %v, %v, want all predecessors followed by the root", deleted, err)
		}
	})

	// Invariant: recursive delete removes a restored nested predecessor before its parent.
	// Owner: daemon session-family operations. Suite: TestManagerDelete.
	t.Run("Should delete a restored grandchild before its parent", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		root := createSession(t, h.harness)
		parent := createSession(t, h.harness)
		predecessor := h.newDeriveSource(t)
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, parent.ID, root.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, predecessor.ID, parent.ID); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(predecessor, "replace-grandchild")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.ChildSessionID == "" {
			t.Fatalf("ContinueSession(grandchild) = %+v, %v", replacement, err)
		}

		deleted, err := h.manager.DeleteWithChildren(ctx, h.workspaceID, root.ID)
		want := []string{replacement.ChildSessionID, predecessor.ID, parent.ID, root.ID}
		if err != nil || !slices.Equal(deleted, want) {
			t.Fatalf("DeleteWithChildren() = %v, %v, want %v", deleted, err, want)
		}
		rows, err := h.db.ListSessions(ctx, store.SessionListQuery{
			WorkspaceID: h.workspaceID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil || len(rows) != 0 {
			t.Fatalf("catalog after recursive delete = %+v, %v, want empty workspace", rows, err)
		}
		if _, err := os.Stat(predecessor.SessionDir()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("restored grandchild history after delete: %v, want missing directory", err)
		}
	})

	// Invariant: contention respects the caller deadline without staging or losing history.
	// Owner: Manager deletion admission; canonical suite: TestManagerDelete.
	t.Run("Should cancel lifecycle admission and allow deletion after contention", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		created := createSession(t, h)
		if err := h.manager.Stop(t.Context(), created.ID); err != nil {
			t.Fatal(err)
		}
		info, _, err := h.manager.prepareSessionDelete(t.Context(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		h.manager.lifecycleMu.Lock()
		unlock := sync.OnceFunc(h.manager.lifecycleMu.Unlock)
		defer unlock()
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		deleted := make(chan error, 1)
		go func() { deleted <- h.manager.deletePreparedSession(ctx, created.ID, info, sessionDeleteOptions{}) }()
		select {
		case err := <-deleted:
			if !errors.Is(err, context.DeadlineExceeded) ||
				!strings.Contains(err.Error(), "await delete lifecycle lock") {
				t.Fatalf("Delete(contended) error = %v", err)
			}
		case <-testutil.Context(t).Done():
			t.Fatal("deletion ignored its deadline while waiting for the lifecycle lock")
		}
		if _, err := os.Stat(created.DBPath()); err != nil {
			t.Fatalf("history changed before admission: %v", err)
		}
		assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
		unlock()
		if err := h.manager.Delete(t.Context(), created.ID); err != nil {
			t.Fatalf("Delete(after contention) error = %v", err)
		}
	})

	// Invariant: recovery uses the verified database owner independently of reconciliation scope.
	// Owner: Manager deletion recovery; canonical suite: TestManagerDelete.
	t.Run("Should recover a receipt whose reconciliation workspace differs from its owner", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		created := createSession(t, h)
		if err := h.manager.Stop(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		info, err := h.manager.Status(ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(created.MetaPath()); err != nil {
			t.Fatal(err)
		}
		info.WorkspaceID = "reconciliation-workspace"
		staged, err := h.manager.stageSessionDirectoryDeleteWithoutAttachments(ctx, created.ID, info)
		if err != nil {
			t.Fatal(err)
		}
		if err := staged.capabilities.Release(); err != nil {
			t.Fatal(err)
		}
		if err := catalog.DeleteSession(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		recovered := newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		shutdownQueryStoreRuntimeForTest(t, recovered)
		assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
		if _, err := os.Stat(created.SessionDir()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deleted session directory error = %v", err)
		}
	})

	// Invariant: a stuck reader bounds deletion without losing history or blocking retry.
	// Owner: session deletion; canonical Manager suite over the real read-only pool and SQLite.
	for _, test := range []struct {
		name           string
		quiesceTimeout time.Duration
		callerTimeout  time.Duration
	}{
		{
			name:           "Should bound deletion without a caller deadline and allow retry",
			quiesceTimeout: 20 * time.Millisecond,
		},
		{
			name:           "Should honor an earlier caller deadline while waiting for readers",
			quiesceTimeout: time.Hour,
			callerTimeout:  500 * time.Millisecond,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			catalog := newRecordingSessionCatalog()
			h := newHarness(
				t,
				WithSessionCatalog(catalog),
				withDefaultQueryStoreRuntime(),
				WithQueryQuiesceTimeout(test.quiesceTimeout),
			)
			shutdownQueryStoreRuntimeForTest(t, h.manager)
			session := createSession(t, h)
			if err := h.manager.Stop(t.Context(), session.ID); err != nil {
				t.Fatalf("Stop() error = %v", err)
			}
			attachmentPath := writeSessionAttachmentFixture(t, h, session.ID, "keep-me")
			owner := testSessionDBOwner(session.ID, session.WorkspaceID)
			reader, err := h.manager.queryStoreRuntime.Open(t.Context(), owner, session.DBPath())
			if err != nil {
				t.Fatalf("Open(stored reader) error = %v", err)
			}
			t.Cleanup(func() {
				if err := reader.Close(testutil.Context(t)); err != nil {
					t.Errorf("Close(stored reader cleanup) error = %v", err)
				}
			})
			deleteCtx := context.WithoutCancel(t.Context())
			if test.callerTimeout > 0 {
				var cancel context.CancelFunc
				deleteCtx, cancel = context.WithTimeout(deleteCtx, test.callerTimeout)
				defer cancel()
			}
			deleteDone := make(chan error, 1)
			started := time.Now()
			go func() { deleteDone <- h.manager.Delete(deleteCtx, session.ID) }()
			select {
			case err := <-deleteDone:
				if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), session.ID) {
					t.Fatalf("Delete() error = %v, want per-session deadline error", err)
				}
			case <-testutil.Context(t).Done():
				t.Fatal("Delete() did not finish with a held read lease")
			}
			if test.callerTimeout == 0 {
				limit := test.quiesceTimeout + testutil.Scaled(t, time.Second)
				if elapsed := time.Since(started); elapsed > limit {
					t.Fatalf("Delete() took %v, want configured reader wait within %v", elapsed, limit)
				}
			}
			if test.callerTimeout == 0 && deleteCtx.Err() != nil {
				t.Fatalf("quiescence timeout canceled caller context: %v", deleteCtx.Err())
			}
			if _, ok := catalog.get(session.ID); !ok {
				t.Fatal("quiescence timeout removed the catalog row")
			}
			if _, err := os.Stat(session.DBPath()); err != nil {
				t.Fatalf("Stat(preserved database) error = %v", err)
			}
			if payload, err := os.ReadFile(attachmentPath); err != nil || string(payload) != "keep-me" {
				t.Fatalf("ReadFile(preserved attachment) = %q, %v", payload, err)
			}
			assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
			probe, err := h.manager.queryStoreRuntime.Open(t.Context(), owner, session.DBPath())
			if err != nil {
				t.Fatalf("Open(after quiescence timeout) error = %v", err)
			}
			if err := probe.Close(t.Context()); err != nil {
				t.Fatalf("Close(probe) error = %v", err)
			}
			if err := reader.Close(t.Context()); err != nil {
				t.Fatalf("Close(stored reader) error = %v", err)
			}
			if err := h.manager.Delete(t.Context(), session.ID); err != nil {
				t.Fatalf("Delete(retry) error = %v", err)
			}
			if _, ok := catalog.get(session.ID); ok {
				t.Fatal("retry retained the deleted catalog row")
			}
			if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Stat(after retry) error = %v, want not found", err)
			}
		})
	}

	// Invariant: with the opt-in the tree goes deepest first, so a failure leaves
	// what remains reachable from the root; without it only the target goes.
	t.Run("Should delete descendants deepest first, then the root", func(t *testing.T) {
		t.Parallel()
		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog))
		parent := createSession(t, h)
		child := createSession(t, h)
		grandchild := createSession(t, h)
		catalog.setMembers(parent.ID, child.ID, grandchild.ID)

		deleted, err := h.manager.DeleteWithChildren(t.Context(), h.workspaceID, parent.ID)
		if err != nil {
			t.Fatalf("DeleteWithChildren() error = %v", err)
		}
		if want := []string{grandchild.ID, child.ID, parent.ID}; !slices.Equal(deleted, want) {
			t.Fatalf("deleted = %v, want %v", deleted, want)
		}
		for _, id := range deleted {
			if _, err := h.manager.Status(t.Context(), id); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("Status(%s) after tree delete = %v, want not found", id, err)
			}
		}
	})

	t.Run("Should leave later siblings active when a delete stop hook refuses", func(t *testing.T) {
		t.Parallel()
		h, parent, sibling, refusal := newTreeStopRefusalHarness(t)
		deleted, err := h.manager.DeleteWithChildren(t.Context(), h.workspaceID, parent.ID)
		if !errors.Is(err, refusal) || len(deleted) != 0 {
			t.Fatalf("delete refusal = %v, %v, want no deletions", deleted, err)
		}
		info, err := h.manager.Status(t.Context(), sibling.ID)
		if err != nil || info.State != StateActive {
			t.Fatalf("later sibling = %#v, %v, want active", info, err)
		}
	})

	t.Run("Should keep the root and name the child when a descendant delete fails", func(t *testing.T) {
		t.Parallel()
		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog))
		parent := createSession(t, h)
		child := createSession(t, h)
		grandchild := createSession(t, h)
		catalog.setMembers(parent.ID, child.ID, grandchild.ID)
		catalog.failDelete = child.ID

		deleted, err := h.manager.DeleteWithChildren(t.Context(), h.workspaceID, parent.ID)
		if err == nil || !strings.Contains(err.Error(), child.ID) {
			t.Fatalf("DeleteWithChildren() error = %v, want it to name %s", err, child.ID)
		}
		if !slices.Equal(deleted, []string{grandchild.ID}) {
			t.Fatalf("deleted = %v, want only %s", deleted, grandchild.ID)
		}
		if _, err := h.manager.Status(t.Context(), parent.ID); err != nil {
			t.Fatalf("Status(root) after failed child = %v, want reachable", err)
		}
	})

	t.Run("Should leave children in place when the plain delete targets their parent", func(t *testing.T) {
		t.Parallel()
		paged := &pagedRecordingSessionCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		catalog := &sessionTreeCatalog{familyArchiveCatalog: &familyArchiveCatalog{
			pagedRecordingSessionCatalog: paged, members: map[string][]string{},
		}}
		h := newHarness(t, WithSessionCatalog(catalog))
		parent := createSession(t, h)
		child := createSession(t, h)
		catalog.setMembers(parent.ID, child.ID)
		if err := h.manager.Delete(t.Context(), parent.ID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if _, err := h.manager.Status(t.Context(), child.ID); err != nil {
			t.Fatalf("Status(child) after parent delete = %v, want reachable", err)
		}
	})

	// Invariant (#1717): the archived-only delete removes a session only while it
	// is archived and still owned by the expected profile and workspace; any other
	// target is refused before anything stops and the session stays.
	// Owner: session deletion over the real global catalog.
	t.Run("Should delete an archived session only inside its owner's scope", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		live := createSession(t, h.harness)
		archived := createSession(t, h.harness)
		if err := h.manager.Stop(t.Context(), archived.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, archived.ID); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		info, err := h.manager.Status(t.Context(), archived.ID)
		if err != nil || info.ArchivedAt == nil {
			t.Fatalf("Status(archived) = %+v, error = %v, want archived", info, err)
		}
		owner := store.ArchivedSessionDelete{
			SessionID: archived.ID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
		}

		refused := []store.ArchivedSessionDelete{
			{SessionID: live.ID, ProfileID: owner.ProfileID, WorkspaceID: owner.WorkspaceID},
			{SessionID: archived.ID, ProfileID: "other-profile", WorkspaceID: owner.WorkspaceID},
			{SessionID: archived.ID, ProfileID: owner.ProfileID, WorkspaceID: "ws-other"},
		}
		for _, target := range refused {
			if err := h.manager.DeleteArchived(t.Context(), target); !errors.Is(err, store.ErrSessionNotArchived) {
				t.Fatalf("DeleteArchived(%+v) error = %v, want ErrSessionNotArchived", target, err)
			}
			if _, err := h.manager.Status(t.Context(), target.SessionID); err != nil {
				t.Fatalf("Status(%s) after refused delete = %v, want it kept", target.SessionID, err)
			}
		}

		if err := h.manager.DeleteArchived(t.Context(), owner); err != nil {
			t.Fatalf("DeleteArchived(owner) error = %v", err)
		}
		if _, err := h.manager.Status(t.Context(), archived.ID); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("Status(archived) after delete = %v, want not found", err)
		}
		if _, err := h.manager.Status(t.Context(), live.ID); err != nil {
			t.Fatalf("Status(live) after archived delete = %v, want reachable", err)
		}
	})

	// Invariant: missing stopped history is explicitly deletable through the manager, with archive scope guards intact.
	// Owner: session manager deletion; this suite uses the real global catalog.
	for _, archivedOnly := range []bool{false, true} {
		for _, missingDirectory := range []bool{false, true} {
			name := fmt.Sprintf(
				"Should delete missing stopped history archived=%t directory=%t",
				archivedOnly,
				missingDirectory,
			)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := newDeriveHarness(t)
				session := createSession(t, h.harness)
				if err := h.manager.Stop(t.Context(), session.ID); err != nil {
					t.Fatal(err)
				}
				if archivedOnly {
					if _, err := h.manager.Archive(t.Context(), h.workspaceID, session.ID); err != nil {
						t.Fatal(err)
					}
				}
				attachmentPath := ""
				if !missingDirectory {
					attachmentPath = writeSessionAttachmentFixture(t, h.harness, session.ID, "delete-me")
				}
				if missingDirectory {
					if err := os.RemoveAll(session.SessionDir()); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Remove(store.SessionMetaFile(session.SessionDir())); err != nil {
					t.Fatal(err)
				}
				target := store.ArchivedSessionDelete{
					SessionID: session.ID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
				}
				if archivedOnly {
					for _, refused := range []store.ArchivedSessionDelete{
						{SessionID: session.ID, ProfileID: "other-profile", WorkspaceID: h.workspaceID},
						{SessionID: session.ID, ProfileID: target.ProfileID, WorkspaceID: "other-workspace"},
					} {
						err := h.manager.DeleteArchived(t.Context(), refused)
						if !errors.Is(err, store.ErrSessionNotArchived) {
							t.Fatalf("DeleteArchived(wrong scope) = %v", err)
						}
					}
					if err := h.manager.DeleteArchived(t.Context(), target); err != nil {
						t.Fatal(err)
					}
				} else {
					err := h.manager.DeleteArchived(t.Context(), target)
					if !errors.Is(err, store.ErrSessionNotArchived) {
						t.Fatalf("DeleteArchived(unarchived) = %v", err)
					}
					if err := h.manager.Delete(t.Context(), session.ID); err != nil {
						t.Fatal(err)
					}
				}
				rows, err := h.db.ListSessions(t.Context(), store.SessionListQuery{
					ReadScope: store.ReadScope{AllProfiles: true}, ID: session.ID,
					Archive: store.SessionArchiveInclude, Limit: 1,
				})
				if err != nil || len(rows) != 0 {
					t.Fatalf("catalog after delete = %+v, %v", rows, err)
				}
				if _, err := os.Lstat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("deleted session files remain: %v", err)
				}
				if attachmentPath != "" {
					if _, err := os.Stat(attachmentPath); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("deleted attachment remains: %v", err)
					}
				}
				assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
				if err := (historyCleanupDeleter{manager: h.manager}).DeleteArchived(t.Context(), target); err != nil {
					t.Fatalf("cleanup of already absent catalog row = %v", err)
				}
			})
		}
	}

	t.Run("Should retain catalog-only history when the budget ledger is unreconciled", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		sess := createSession(t, h.harness)
		if err := h.manager.Stop(t.Context(), sess.ID); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(sess.SessionDir()); err != nil {
			t.Fatal(err)
		}
		ledgerLost := errors.New("budgeted Done ledger is missing")
		notifier := &budgetDeleteSafetyNotifier{fakeNotifier: h.notifier, denied: ledgerLost}
		h.manager.notifier = notifier
		if err := h.manager.Delete(t.Context(), sess.ID); !errors.Is(err, ledgerLost) {
			t.Fatalf("catalog-only Delete error=%v, want unreconciled ledger refusal", err)
		}
		if !notifier.called.Load() {
			t.Fatal("catalog-only deletion skipped the receipt reconciliation guard")
		}
		rows, err := h.db.ListSessions(t.Context(), store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, ID: sess.ID,
			Archive: store.SessionArchiveInclude, Limit: 1,
		})
		if err != nil || len(rows) != 1 {
			t.Fatalf("unreconciled catalog row=%+v err=%v, want preserved", rows, err)
		}
	})

	t.Run("Should keep a catalog row when cleanup cannot prove its metadata identity", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		session := createSession(t, h.harness)
		if err := h.manager.Stop(t.Context(), session.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, session.ID); err != nil {
			t.Fatal(err)
		}
		metaPath := store.SessionMetaFile(session.SessionDir())
		meta := readMeta(t, metaPath)
		meta.ID = "different-session"
		meta.Lineage.RootSessionID = meta.ID
		payload, err := json.Marshal(meta)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(metaPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		err = (historyCleanupDeleter{manager: h.manager}).DeleteArchived(t.Context(), store.ArchivedSessionDelete{
			SessionID: session.ID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
		})
		if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("cleanup of mismatched metadata = %v, want failed delete", err)
		}
		rows, err := h.db.ListSessions(t.Context(), store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, ID: session.ID,
			Archive: store.SessionArchiveInclude, Limit: 1,
		})
		if err != nil || len(rows) != 1 {
			t.Fatalf("catalog after refused cleanup = %+v, %v", rows, err)
		}
	})

	// Invariant: failed Goal settlement preserves stopped history and attachments for a safe retry.
	// Owner: session deletion; canonical manager lifecycle suite with the Goal I/O boundary injected.
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should settle pending deletion after restart %t", restart), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			active := createSession(t, h)
			attachmentPath := writeSessionAttachmentFixture(t, h, active.ID, "retain-until-commit")
			settlementErr := errors.New("Goal settlement unavailable")
			handler := &stopGoalHandler{stop: func(context.Context, *Info) error { return settlementErr }}
			h.manager.SetGoalCommandHandler(handler)
			if err := h.manager.Stop(t.Context(), active.ID); !errors.Is(err, ErrRecoveryPersistence) ||
				!errors.Is(err, settlementErr) {
				t.Fatalf("partial stop error = %v", err)
			}
			if !h.manager.hasPendingStopSettlement(active.ID) {
				t.Fatal("partial stop lost its recovery receipt")
			}
			manager := h.manager
			if restart {
				h.manager.removeActive(active.ID)
				manager = newManagerWithHarness(t, h, WithGoalCommandHandler(handler))
				cleanupTestManager(t, manager)
			}
			if err := manager.Delete(t.Context(), active.ID); !errors.Is(err, settlementErr) ||
				!errors.Is(err, ErrRecoveryPersistence) {
				t.Fatalf("delete error = %v", err)
			}
			wantState := StateStopping
			if restart {
				wantState = StateStopped
			}
			if info, err := manager.Status(t.Context(), active.ID); err != nil || info.State != wantState {
				t.Fatalf("preserved session = %#v, error = %v", info, err)
			}
			if meta := readMeta(t, active.MetaPath()); meta.State != string(StateStopped) {
				t.Fatalf("persisted history state = %q, want stopped", meta.State)
			}
			if content, err := os.ReadFile(attachmentPath); err != nil || string(content) != "retain-until-commit" {
				t.Fatalf("preserved attachment = %q, error = %v", content, err)
			}
			manager.SetGoalCommandHandler(&stopGoalHandler{stop: func(context.Context, *Info) error { return nil }})
			if err := manager.Delete(t.Context(), active.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.Status(t.Context(), active.ID); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("deleted status error = %v", err)
			}
		})
	}
	t.Run("Should forget the rate state of a deleted session", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		at := h.manager.now()
		h.manager.sessionHealthHookMu.Lock()
		h.manager.sessionHealthHookLast[active.ID] = at
		h.manager.sessionHealthHookMu.Unlock()
		h.manager.notifyMu.Lock()
		h.manager.notifyLastBySession[active.ID] = at
		h.manager.notifyMu.Unlock()
		h.manager.missingAncestorWarned.Store(active.ID, "missing-parent")

		if err := h.manager.Delete(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.sessionHealthHookMu.Lock()
		_, keptHook := h.manager.sessionHealthHookLast[active.ID]
		h.manager.sessionHealthHookMu.Unlock()
		h.manager.notifyMu.Lock()
		_, keptNotice := h.manager.notifyLastBySession[active.ID]
		h.manager.notifyMu.Unlock()
		if _, keptWarning := h.manager.missingAncestorWarned.Load(active.ID); keptHook || keptNotice || keptWarning {
			t.Fatalf("deleted session kept hook=%v notice=%v warning=%v", keptHook, keptNotice, keptWarning)
		}
	})
	t.Run("Should reject stop requests after deleting a previously stopped session", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.manager.RequestStop(
				t.Context(),
				active.ID,
				CauseUserRequested,
			); !errors.Is(
				err,
				ErrSessionNotFound,
			) {
				t.Fatalf("stop deleted session = %v, want ErrSessionNotFound", err)
			}
		}
	})

	t.Run("Should retain recovered session history until process exit is verified", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := seedRecoveredUnverifiedStop(t, h)
		before := readStoredEvents(t, active)
		if err := h.manager.Delete(testutil.Context(t), active.ID); !errors.Is(err, ErrStopVerificationFailed) {
			t.Fatalf("delete bypassed unverified recovered process: %v", err)
		}
		meta := readMeta(t, active.MetaPath())
		if meta.State != string(StateStopping) || len(readStoredEvents(t, active)) != len(before) {
			t.Fatal("rejected delete changed recovered history or terminal truth")
		}
	})

	cases := []struct {
		name string
		run  func(*testing.T)
	}{
		{
			name: "Should remove a User session's attachments from the reserved User directory",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
					t.Fatalf("EnsureHomeLayout() error = %v", err)
				}
				const sessionID = "sess-user-delete"
				sessionDir := filepath.Join(homePaths.SessionAttachmentsDir, attachmentspkg.ScopeDir(""), sessionID)
				if err := os.MkdirAll(sessionDir, 0o700); err != nil {
					t.Fatalf("MkdirAll(User attachment fixture) error = %v", err)
				}
				if err := os.WriteFile(filepath.Join(sessionDir, "notes.txt"), []byte("user"), 0o600); err != nil {
					t.Fatalf("WriteFile(User attachment fixture) error = %v", err)
				}
				manager := &Manager{homePaths: homePaths, attachmentScopeLease: newSignalingAttachmentScopeLease()}
				staged, err := manager.stageSessionAttachmentDelete(ctx, "", sessionID, "delete-user")
				if err != nil {
					t.Fatalf("stageSessionAttachmentDelete(User) error = %v", err)
				}
				if err := manager.commitStagedAttachmentDelete(ctx, staged); err != nil {
					t.Fatalf("commitStagedAttachmentDelete(User) error = %v", err)
				}
				if err := staged.Release(); err != nil {
					t.Fatalf("Release(User staged delete) error = %v", err)
				}
				if _, err := os.Stat(sessionDir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("User attachment directory still present after deletion: %v", err)
				}
			},
		},
		{
			name: "Should fence a concurrent attachment upload until deletion commits",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
				if err != nil {
					t.Fatalf("ResolveHomePathsFrom() error = %v", err)
				}
				if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
					t.Fatalf("EnsureHomeLayout() error = %v", err)
				}
				const workspaceID = "ws-delete-race"
				const sessionID = "sess-delete-race"
				attachmentPath := filepath.Join(
					homePaths.SessionAttachmentsDir,
					workspaceID,
					sessionID,
					"before.txt",
				)
				if err := os.MkdirAll(filepath.Dir(attachmentPath), 0o700); err != nil {
					t.Fatalf("MkdirAll(attachment fixture) error = %v", err)
				}
				if err := os.WriteFile(attachmentPath, []byte("before"), 0o600); err != nil {
					t.Fatalf("WriteFile(attachment fixture) error = %v", err)
				}

				lease := newSignalingAttachmentScopeLease()
				manager := &Manager{homePaths: homePaths, attachmentScopeLease: lease}
				staged, err := manager.stageSessionAttachmentDelete(ctx, workspaceID, sessionID, "delete-race")
				if err != nil {
					t.Fatalf("stageSessionAttachmentDelete() error = %v", err)
				}
				t.Cleanup(func() {
					if releaseErr := staged.Release(); releaseErr != nil {
						t.Errorf("Release(staged attachment delete) error = %v", releaseErr)
					}
				})

				putDone := make(chan error, 1)
				go func() { putDone <- lease.Put(ctx) }()
				select {
				case <-lease.uploadLeaseAttempted:
				case <-ctx.Done():
					t.Fatalf("concurrent upload did not reach scope lease acquisition: %v", ctx.Err())
				}
				select {
				case putErr := <-putDone:
					t.Fatalf("Put(concurrent) returned before deletion commit: %v", putErr)
				default:
				}

				if err := manager.commitStagedAttachmentDelete(ctx, staged); err != nil {
					t.Fatalf("commitStagedAttachmentDelete() error = %v", err)
				}
				select {
				case putErr := <-putDone:
					if !errors.Is(putErr, attachmentspkg.ErrNotFound) {
						t.Fatalf("Put(after committed delete) error = %v, want attachment not found", putErr)
					}
				case <-ctx.Done():
					t.Fatalf("Put(concurrent) did not finish after delete released the lease: %v", ctx.Err())
				}
			},
		},
		{
			name: "Should reject malformed session deletion tombstones at the parser boundary",
			run: func(t *testing.T) {
				tests := []struct {
					name  string
					value string
				}{
					{
						name:  "Should reject an unknown tombstone prefix",
						value: ".compozy-delete-unknown-c2Vzcw.delete-1",
					},
					{
						name: "Should reject a tombstone without a target separator",
						value: sessionDeleteStagedPrefix +
							base64.RawURLEncoding.EncodeToString([]byte("sess-1")),
					},
					{
						name:  "Should reject a tombstone without a deletion identifier",
						value: sessionDeleteStagedPrefix + base64.RawURLEncoding.EncodeToString([]byte("sess-1")) + ".",
					},
					{
						name:  "Should reject an invalid encoded session identifier",
						value: sessionDeleteCommittedPrefix + "%%%" + ".delete-1",
					},
					{
						name: "Should reject an invalid stored session identifier",
						value: sessionDeleteStagedPrefix +
							base64.RawURLEncoding.EncodeToString([]byte("../sess-1")) + ".delete-1",
					},
				}
				for _, test := range tests {
					t.Run(test.name, func(t *testing.T) {
						t.Parallel()

						state, target, deletionID, err := parseSessionDeleteTombstoneParts(test.value)
						if !errors.Is(err, errInvalidSessionDeleteTombstone) {
							t.Fatalf(
								"parseSessionDeleteTombstoneParts(%q) error = %v, want %v",
								test.value,
								err,
								errInvalidSessionDeleteTombstone,
							)
						}
						if state != 0 || target != "" || deletionID != "" {
							t.Fatalf(
								"parseSessionDeleteTombstoneParts(%q) = (%d, %q, %q), want zero values",
								test.value,
								state,
								target,
								deletionID,
							)
						}
					})
				}
			},
		},
		{
			name: "Should preserve a system child when its provenance parent is deleted",
			run: func(t *testing.T) {
				h := newHarness(t)
				parent := createSession(t, h)
				child, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
					AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
					ProvenanceParentSessionID: parent.ID,
				}))
				if err != nil {
					t.Fatalf("Create(system child) error = %v", err)
				}

				if err := h.manager.Delete(testutil.Context(t), parent.ID); err != nil {
					t.Fatalf("Delete(parent) error = %v", err)
				}
				info, err := h.manager.Status(testutil.Context(t), child.ID)
				if err != nil {
					t.Fatalf("Status(child after parent deletion) error = %v", err)
				}
				if info.Lineage == nil || info.Lineage.ParentSessionID != parent.ID ||
					info.Lineage.RootSessionID != parent.ID {
					t.Fatalf("child lineage = %#v, want preserved dangling provenance to %q", info.Lineage, parent.ID)
				}
				if err := h.manager.Delete(testutil.Context(t), child.ID); err != nil {
					t.Fatalf("Delete(child with missing parent) error = %v", err)
				}
			},
		},
		{
			name: "Should remove a stopped user session from durable counts",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				h := newHarness(t, WithSessionCatalog(catalog))
				session := createSession(t, h)
				attachmentPath := writeSessionAttachmentFixture(t, h, session.ID, "delete-me")

				if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}

				if _, err := os.Stat(session.SessionDir()); err != nil {
					t.Fatalf("Stat(session dir before delete) error = %v", err)
				}
				events, cancel, err := h.manager.SubscribeSessionCatalogEvents(
					testutil.Context(t),
					CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
				)
				if err != nil {
					t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
				}
				defer cancel()

				if err := h.manager.Delete(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Delete() error = %v", err)
				}

				if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Stat(session dir after delete) error = %v, want os.ErrNotExist", err)
				}
				if _, err := os.Stat(attachmentPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Stat(attachment after delete) error = %v, want os.ErrNotExist", err)
				}
				if _, err := h.manager.Status(testutil.Context(t), session.ID); !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("Status(after delete) error = %v, want %v", err, ErrSessionNotFound)
				}

				infos, err := h.manager.ListAll(testutil.Context(t))
				if err != nil {
					t.Fatalf("ListAll() error = %v", err)
				}
				for _, info := range infos {
					if info != nil && info.ID == session.ID {
						t.Fatalf("ListAll() still returned deleted session %q", session.ID)
					}
				}
				assertDeletedUserSessionCatalogTruth(t, catalog, events, h.workspaceID, session.ID)
			},
		},
		{
			name: "Should stop and delete an active user session from durable counts",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				h := newHarness(t, WithSessionCatalog(catalog))
				session := createSession(t, h)
				events, cancel, err := h.manager.SubscribeSessionCatalogEvents(
					testutil.Context(t),
					CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
				)
				if err != nil {
					t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
				}
				defer cancel()

				if got := h.driver.stopCalls; got != 0 {
					t.Fatalf("driver stop calls before delete = %d, want 0", got)
				}

				if err := h.manager.Delete(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Delete(active) error = %v", err)
				}

				if got := h.driver.stopCalls; got != 1 {
					t.Fatalf("driver stop calls after delete = %d, want 1", got)
				}
				if _, ok := h.manager.Get(session.ID); ok {
					t.Fatalf("Get(%q) after delete = found, want missing", session.ID)
				}
				if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Stat(session dir after delete) error = %v, want os.ErrNotExist", err)
				}
				assertDeletedUserSessionCatalogTruth(t, catalog, events, h.workspaceID, session.ID)
			},
		},
		{
			name: "Should wait for active stored readers before committing deletion",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				catalog.requireExistingUpdates()
				h := newHarness(
					t,
					WithSessionCatalog(catalog),
					withDefaultQueryStoreRuntime(),
				)
				shutdownQueryStoreRuntimeForTest(t, h.manager)
				session := createSession(t, h)
				ctx := testutil.Context(t)

				reader, err := h.manager.queryStoreRuntime.Open(
					ctx,
					testSessionDBOwner(session.ID, session.WorkspaceID),
					session.DBPath(),
				)
				if err != nil {
					t.Fatalf("Open(stored reader) error = %v", err)
				}
				t.Cleanup(func() {
					if closeErr := reader.Close(testutil.Context(t)); closeErr != nil {
						t.Errorf("Close(stored reader cleanup) error = %v", closeErr)
					}
				})

				deleteDone := make(chan error, 1)
				go func() {
					deleteDone <- h.manager.Delete(ctx, session.ID)
				}()

				for {
					probe, openErr := h.manager.queryStoreRuntime.Open(
						ctx,
						testSessionDBOwner(session.ID, session.WorkspaceID),
						session.DBPath(),
					)
					if errors.Is(openErr, sessiondb.ErrReadOnlyPoolQuiescing) {
						break
					}
					if openErr != nil {
						t.Fatalf("Open(quiescence probe) error = %v", openErr)
					}
					if closeErr := probe.Close(ctx); closeErr != nil {
						t.Fatalf("Close(quiescence probe) error = %v", closeErr)
					}
					select {
					case deleteErr := <-deleteDone:
						t.Fatalf("Delete() returned before stored reader closed: %v", deleteErr)
					default:
						runtime.Gosched()
					}
				}

				select {
				case deleteErr := <-deleteDone:
					t.Fatalf("Delete() returned while stored reader was active: %v", deleteErr)
				default:
				}
				if _, err := os.Stat(session.SessionDir()); err != nil {
					t.Fatalf("Stat(session dir while deletion quiesced) error = %v", err)
				}
				if _, ok := catalog.get(session.ID); !ok {
					t.Fatalf("catalog lost session %q while deletion quiesced", session.ID)
				}
				if err := reader.Close(ctx); err != nil {
					t.Fatalf("Close(stored reader) error = %v", err)
				}
				select {
				case deleteErr := <-deleteDone:
					if deleteErr != nil {
						t.Fatalf("Delete() error = %v", deleteErr)
					}
				case <-ctx.Done():
					t.Fatalf("Delete() did not finish after stored reader closed: %v", ctx.Err())
				}

				if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Stat(session dir after delete) error = %v, want os.ErrNotExist", err)
				}
				if _, ok := catalog.get(session.ID); ok {
					t.Fatalf("catalog still returned deleted session %q", session.ID)
				}
			},
		},
		{
			name: "Should refuse a foreign database family before staging deletion",
			run: func(t *testing.T) {
				h := newHarness(t)
				target := createSession(t, h)
				foreign := createSession(t, h)
				if err := h.manager.Stop(testutil.Context(t), target.ID); err != nil {
					t.Fatalf("Stop(target) error = %v", err)
				}
				if err := h.manager.Stop(testutil.Context(t), foreign.ID); err != nil {
					t.Fatalf("Stop(foreign) error = %v", err)
				}

				substituteManagerSessionDBFamily(t, target.DBPath(), foreign.DBPath())
				before := readManagerSessionDBFamilyDigest(t, target.DBPath())
				err := h.manager.Delete(testutil.Context(t), target.ID)
				if !errors.Is(err, sessiondb.ErrSessionDBOwnerMismatch) {
					t.Fatalf("Delete(foreign family) error = %v, want owner mismatch", err)
				}
				assertManagerSessionDBFamilyUnchanged(t, target.DBPath(), before)
				if _, statErr := os.Stat(target.SessionDir()); statErr != nil {
					t.Fatalf("Stat(target session directory after refusal) error = %v", statErr)
				}
			},
		},
		{
			name: "Should refuse metadata relabeled as another session without touching either directory",
			run: func(t *testing.T) {
				h := newHarness(t)
				target := createSession(t, h)
				foreign := createSession(t, h)
				if err := h.manager.Stop(testutil.Context(t), target.ID); err != nil {
					t.Fatalf("Stop(target) error = %v", err)
				}
				if err := h.manager.Stop(testutil.Context(t), foreign.ID); err != nil {
					t.Fatalf("Stop(foreign) error = %v", err)
				}

				metaPath := store.SessionMetaFile(target.SessionDir())
				meta, err := store.ReadSessionMeta(metaPath)
				if err != nil {
					t.Fatalf("ReadSessionMeta(target) error = %v", err)
				}
				meta.ID = foreign.ID
				meta.WorkspaceID = foreign.WorkspaceID
				if meta.Lineage != nil {
					meta.Lineage.RootSessionID = foreign.ID
				}
				encodedMeta, err := json.Marshal(meta)
				if err != nil {
					t.Fatalf("json.Marshal(relabeled target metadata) error = %v", err)
				}
				if err := os.WriteFile(metaPath, encodedMeta, 0o600); err != nil {
					t.Fatalf("os.WriteFile(relabeled target metadata) error = %v", err)
				}
				targetBefore := readManagerSessionDBFamilyDigest(t, target.DBPath())
				foreignBefore := readManagerSessionDBFamilyDigest(t, foreign.DBPath())

				err = h.manager.Delete(testutil.Context(t), target.ID)
				if !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("Delete(relabeled metadata) error = %v, want ErrSessionNotFound", err)
				}
				assertManagerSessionDBFamilyUnchanged(t, target.DBPath(), targetBefore)
				assertManagerSessionDBFamilyUnchanged(t, foreign.DBPath(), foreignBefore)
				for _, sessionDir := range []string{target.SessionDir(), foreign.SessionDir()} {
					if _, statErr := os.Stat(sessionDir); statErr != nil {
						t.Fatalf("Stat(%q after refusal) error = %v", sessionDir, statErr)
					}
				}
			},
		},
		{
			name: "Should return session not found when catalog and artifacts are absent",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				h := newHarness(t, WithSessionCatalog(catalog))

				err := h.manager.Delete(testutil.Context(t), "sess-missing-delete")
				if !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("Delete(missing) error = %v, want ErrSessionNotFound", err)
				}
			},
		},
		{
			name: "Should ignore concurrent stop races that report session not found",
			run: func(t *testing.T) {
				called := false

				accepted, err := stopSessionBeforeDelete(
					testutil.Context(t),
					"sess-race",
					func(context.Context, string, StopCause, string) (bool, error) {
						called = true
						return false, ErrSessionNotFound
					},
				)
				if err != nil || accepted {
					t.Fatalf("stopSessionBeforeDelete() = %t, %v, want false, nil", accepted, err)
				}
				if !called {
					t.Fatal("stopSessionBeforeDelete() did not call the stop function")
				}
			},
		},
		{
			name: "Should wrap stop errors with delete context",
			run: func(t *testing.T) {
				h := newHarness(t)
				cleanupTestManager(t, h.manager)
				session := createSession(t, h)
				stopErr := errors.New("driver stop failed")
				h.driver.stopHook = func(*fakeProcess) error {
					return stopErr
				}
				h.driver.cancelHook = h.driver.stopHook
				h.driver.killHook = h.driver.stopHook
				t.Cleanup(h.driver.lastProcess().exit)

				err := h.manager.Delete(testutil.Context(t), session.ID)
				if !errors.Is(err, stopErr) {
					t.Fatalf("Delete() error = %v, want wrapped stop error", err)
				}
				if !strings.Contains(err.Error(), `session: stop "`) {
					t.Fatalf("Delete() error = %q, want stop context", err.Error())
				}
				if meta := readMeta(t, session.MetaPath()); meta.State != string(StateStopping) {
					t.Fatal("failed termination removed history or persisted a false terminal state")
				}
			},
		},
		{
			name: "Should restore the staged directory when catalog deletion fails",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				h := newHarness(
					t,
					WithSessionCatalog(catalog),
					withDefaultQueryStoreRuntime(),
					WithQueryQuiesceTimeout(100*time.Millisecond),
				)
				shutdownQueryStoreRuntimeForTest(t, h.manager)
				session := createSession(t, h)
				attachmentPath := writeSessionAttachmentFixture(t, h, session.ID, "restore-me")
				// Invariant: deletion rollback restores history without resurrecting stopped execution.
				// Owner: session deletion; canonical manager deletion rollback case.
				var goalCanceled atomic.Bool
				h.manager.SetGoalCommandHandler(&stopGoalHandler{stop: func(_ context.Context, info *Info) error {
					if info.ID != session.ID || info.StopCause != CauseUserRequested {
						t.Errorf("deletion stop identity = %#v", info)
					}
					goalCanceled.Store(true)
					return nil
				}})
				deleteErr := errors.New("catalog delete failed")
				deleteCtx, cancelDelete := context.WithCancel(testutil.Context(t))
				defer cancelDelete()
				// A slow catalog failure must leave rollback alive past the reader-wait budget.
				catalog.deleteHook = func(ctx context.Context, _ string) error {
					select {
					case <-time.After(200 * time.Millisecond):
						// Cancellation at the catalog failure must not strand staged history.
						cancelDelete()
						return deleteErr
					case <-ctx.Done():
						return ctx.Err()
					}
				}

				err := h.manager.Delete(deleteCtx, session.ID)
				if !errors.Is(err, deleteErr) {
					t.Fatalf("Delete() error = %v, want %v", err, deleteErr)
				}
				if !goalCanceled.Load() || session.Info().State != StateStopped {
					t.Fatal("catalog rollback resurrected execution or omitted Goal cancellation")
				}
				if _, err := os.Stat(session.SessionDir()); err != nil {
					t.Fatalf("Stat(restored session dir) error = %v", err)
				}
				if payload, err := os.ReadFile(attachmentPath); err != nil || string(payload) != "restore-me" {
					t.Fatalf("ReadFile(restored attachment) = %q, %v", payload, err)
				}
				listed, err := catalog.ListSessions(testutil.Context(t), store.SessionListQuery{
					WorkspaceID: h.workspaceID,
					SessionType: string(SessionTypeUser),
				})
				if err != nil {
					t.Fatalf("ListSessions() error = %v", err)
				}
				if len(listed) != 1 || listed[0].ID != session.ID {
					t.Fatalf("ListSessions() = %#v, want preserved session %q", listed, session.ID)
				}
				entries, err := os.ReadDir(h.homePaths.SessionsDir)
				if err != nil {
					t.Fatalf("ReadDir(sessions) error = %v", err)
				}
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
						t.Fatalf("rollback left deletion tombstone %q", entry.Name())
					}
				}
				reopened, err := h.manager.queryStoreRuntime.Open(
					testutil.Context(t),
					testSessionDBOwner(session.ID, session.WorkspaceID),
					session.DBPath(),
				)
				if err != nil {
					t.Fatalf("Open(stored reader after catalog failure) error = %v", err)
				}
				if err := reopened.Close(testutil.Context(t)); err != nil {
					t.Fatalf("Close(reopened stored reader) error = %v", err)
				}
			},
		},
		{
			name: "Should keep a staged tombstone leased until catalog rollback restores it",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				catalog := newRecordingSessionCatalog()
				h := newHarness(t, WithSessionCatalog(catalog), withDefaultQueryStoreRuntime())
				shutdownQueryStoreRuntimeForTest(t, h.manager)
				session := createSession(t, h)
				if err := h.manager.Stop(ctx, session.ID); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}

				deleteEntered := make(chan struct{})
				releaseDelete := make(chan struct{})
				catalogErr := errors.New("catalog delete interrupted")
				catalog.deleteHook = func(hookCtx context.Context, id string) error {
					if id != session.ID {
						return fmt.Errorf("unexpected catalog delete id %q", id)
					}
					close(deleteEntered)
					select {
					case <-releaseDelete:
						return catalogErr
					case <-hookCtx.Done():
						return hookCtx.Err()
					}
				}

				deleteDone := make(chan error, 1)
				go func() {
					deleteDone <- h.manager.Delete(ctx, session.ID)
				}()
				select {
				case <-deleteEntered:
				case <-ctx.Done():
					t.Fatalf("Delete() did not reach catalog mutation: %v", ctx.Err())
				}

				tombstonePath, tombstoneName := findSessionDeleteTombstone(t, h.homePaths.SessionsDir)
				cleanupAttempted := make(chan struct{})
				cleanupManager := &Manager{
					homePaths:      h.homePaths,
					sessionCatalog: catalog,
					removeAllPath:  nil,
					lifecycleCtx:   ctx,
					acquireSessionDBFamilyLease: func(
						acquireCtx context.Context,
						path string,
					) (*sessiondb.FamilyLease, error) {
						close(cleanupAttempted)
						return sessiondb.AcquireFamilyLease(acquireCtx, path)
					},
				}
				cleanupDone := make(chan error, 1)
				go func() {
					cleanupDone <- cleanupManager.cleanupSessionDeleteTombstone(tombstonePath, tombstoneName)
				}()
				select {
				case <-cleanupAttempted:
				case <-ctx.Done():
					t.Fatalf("concurrent cleanup did not attempt the family lease: %v", ctx.Err())
				}
				select {
				case cleanupErr := <-cleanupDone:
					t.Fatalf("concurrent cleanup crossed the held family lease: %v", cleanupErr)
				default:
				}

				close(releaseDelete)
				select {
				case deleteErr := <-deleteDone:
					if !errors.Is(deleteErr, catalogErr) {
						t.Fatalf("Delete() error = %v, want %v", deleteErr, catalogErr)
					}
				case <-ctx.Done():
					t.Fatalf("Delete() did not roll back after catalog failure: %v", ctx.Err())
				}
				select {
				case cleanupErr := <-cleanupDone:
					if cleanupErr == nil {
						t.Fatal("concurrent cleanup error = nil after rollback removed its tombstone")
					}
				case <-ctx.Done():
					t.Fatalf("concurrent cleanup did not finish after rollback released the lease: %v", ctx.Err())
				}

				if _, err := os.Stat(session.SessionDir()); err != nil {
					t.Fatalf("Stat(restored session directory) error = %v", err)
				}
				assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
				reader, err := sessiondb.OpenSessionDBReadOnly(
					ctx,
					testSessionDBOwner(session.ID, session.WorkspaceID),
					session.DBPath(),
				)
				if err != nil {
					t.Fatalf("OpenSessionDBReadOnly(restored) error = %v", err)
				}
				if err := reader.Close(ctx); err != nil {
					t.Fatalf("Close(restored reader) error = %v", err)
				}
			},
		},
		{
			name: "Should recover an interrupted staged tombstone from every catalog state",
			run: func(t *testing.T) {
				tests := []struct {
					name           string
					missingMeta    bool
					catalogKnown   bool
					catalogPresent bool
					wantRestored   bool
				}{
					{
						name:         "Should restore conservatively when catalog ownership is unknown",
						wantRestored: true,
					},
					{
						name:           "Should restore when the catalog still owns the session",
						catalogKnown:   true,
						catalogPresent: true,
						wantRestored:   true,
					},
					{
						name:         "Should finish deletion when the catalog no longer owns the session",
						catalogKnown: true,
					},
				}
				for _, present := range []bool{false, true} {
					tests = append(tests, struct {
						name                                                    string
						missingMeta, catalogKnown, catalogPresent, wantRestored bool
					}{
						name:        fmt.Sprintf("Should recover missing metadata with catalog present=%t", present),
						missingMeta: true, catalogKnown: true, catalogPresent: present, wantRestored: present,
					})
				}
				for _, test := range tests {
					t.Run(test.name, func(t *testing.T) {
						t.Parallel()

						ctx := testutil.Context(t)
						catalog := newRecordingSessionCatalog()
						managerOptions := []Option(nil)
						if test.catalogKnown {
							managerOptions = append(managerOptions, WithSessionCatalog(catalog))
						}
						h := newHarness(t, managerOptions...)
						session := createSession(t, h)
						attachmentPath := writeSessionAttachmentFixture(t, h, session.ID, "recover-me")
						if err := h.manager.Stop(ctx, session.ID); err != nil {
							t.Fatalf("Stop() error = %v", err)
						}

						info, err := h.manager.Status(ctx, session.ID)
						if err != nil {
							t.Fatalf("Status() error = %v", err)
						}
						if test.missingMeta {
							if err := os.Remove(session.MetaPath()); err != nil {
								t.Fatal(err)
							}
						}
						staged, err := h.manager.stageSessionDirectoryDelete(ctx, session.ID, info)
						if err != nil {
							t.Fatalf("stageSessionDirectoryDelete() error = %v", err)
						}
						if err := errors.Join(staged.capabilities.Release(), staged.attachments.Release()); err != nil {
							t.Fatalf("release(staged crash simulation) error = %v", err)
						}
						if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("Stat(original before recovery) error = %v, want os.ErrNotExist", err)
						}
						if test.catalogKnown && !test.catalogPresent {
							if err := catalog.DeleteSession(ctx, session.ID); err != nil {
								t.Fatalf("DeleteSession(catalog crash state) error = %v", err)
							}
						}

						managerOptions = append(
							managerOptions,
							WithLogger(slog.New(slog.NewTextHandler(os.Stderr, nil))),
						)
						recoveryManager := newManagerWithHarness(t, h, managerOptions...)
						shutdownQueryStoreRuntimeForTest(t, recoveryManager)
						_, statErr := os.Stat(session.SessionDir())
						if test.wantRestored {
							if statErr != nil {
								t.Fatalf("Stat(restored staged session) error = %v", statErr)
							}
							reader, err := sessiondb.OpenSessionDBReadOnly(
								ctx,
								testSessionDBOwner(session.ID, session.WorkspaceID),
								session.DBPath(),
							)
							if err != nil {
								t.Fatalf("OpenSessionDBReadOnly(restored staged session) error = %v", err)
							}
							if err := reader.Close(ctx); err != nil {
								t.Fatalf("Close(restored staged reader) error = %v", err)
							}
							if payload, err := os.ReadFile(
								attachmentPath,
							); err != nil ||
								string(payload) != "recover-me" {
								t.Fatalf("ReadFile(restored staged attachment) = %q, %v", payload, err)
							}
						} else if !errors.Is(statErr, os.ErrNotExist) {
							t.Fatalf("Stat(deleted staged session) error = %v, want os.ErrNotExist", statErr)
						}
						if !test.wantRestored {
							if _, err := os.Stat(attachmentPath); !errors.Is(err, os.ErrNotExist) {
								t.Fatalf("Stat(deleted staged attachment) error = %v, want os.ErrNotExist", err)
							}
						}
						assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
					})
				}
			},
		},
		{
			name: "Should retain cleanup tombstones without reporting a partial deletion",
			run: func(t *testing.T) {
				catalog := newRecordingSessionCatalog()
				h := newHarness(
					t,
					WithSessionCatalog(catalog),
					withDefaultQueryStoreRuntime(),
				)
				shutdownQueryStoreRuntimeForTest(t, h.manager)
				session := createSession(t, h)
				if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}
				removeErr := errors.New("cleanup unavailable")
				h.manager.removeAllPath = func(string) error { return removeErr }

				if err := h.manager.Delete(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Delete() error = %v, want logical deletion with deferred cleanup", err)
				}
				if _, err := h.manager.Status(testutil.Context(t), session.ID); !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("Status(after logical delete) error = %v, want %v", err, ErrSessionNotFound)
				}
				entries, err := os.ReadDir(h.homePaths.SessionsDir)
				if err != nil {
					t.Fatalf("ReadDir(sessions) error = %v", err)
				}
				foundTombstone := false
				for _, entry := range entries {
					foundTombstone = foundTombstone || strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix)
				}
				if !foundTombstone {
					t.Fatal("deferred cleanup did not retain a deletion tombstone")
				}
				recoveryManager := newManagerWithHarness(t, h, WithSessionCatalog(catalog))
				shutdownQueryStoreRuntimeForTest(t, recoveryManager)
				assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
				reader, openErr := h.manager.queryStoreRuntime.Open(
					testutil.Context(t),
					testSessionDBOwner(session.ID, session.WorkspaceID),
					session.DBPath(),
				)
				if errors.Is(openErr, sessiondb.ErrReadOnlyPoolQuiescing) {
					t.Fatal("stored reader pool remained quiesced after logical deletion")
				}
				if openErr == nil {
					if err := reader.Close(testutil.Context(t)); err != nil {
						t.Fatalf("Close(stored reader after logical delete) error = %v", err)
					}
				}
			},
		},
		{
			name: "Should reject workspace removal while a session start is reserved",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				db, err := openSessionTestGlobalDB(ctx, filepath.Join(t.TempDir(), "global.db"))
				if err != nil {
					t.Fatalf("OpenGlobalDB() error = %v", err)
				}
				t.Cleanup(func() {
					if err := db.Close(testutil.Context(t)); err != nil {
						t.Errorf("Close() error = %v", err)
					}
				})
				h := newHarness(t, WithSessionCatalog(db))
				now := time.Date(2026, 7, 14, 9, 0, 0, 0, time.UTC)
				if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
					ID: h.workspaceID, RootDir: h.workspace, Name: h.workspaceName,
					CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					t.Fatalf("InsertWorkspace() error = %v", err)
				}
				resolver, err := workspacepkg.NewResolver(
					db,
					workspacepkg.WithHomePaths(h.homePaths),
					workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return h.cfg, nil }),
				)
				if err != nil {
					t.Fatalf("NewResolver() error = %v", err)
				}
				resolver.SetUnregisterPreparer(
					func(ctx context.Context, workspace workspacepkg.Workspace) (workspacepkg.UnregisterPreparation, error) {
						return h.manager.PrepareWorkspaceRemoval(ctx, workspace.ID)
					},
				)

				startEntered := make(chan struct{})
				releaseStart := make(chan struct{})
				h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
					close(startEntered)
					<-releaseStart
					return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-starting"), nil
				}
				type createResult struct {
					session *Session
					err     error
				}
				created := make(chan createResult, 1)
				go func() {
					session, createErr := h.manager.Create(ctx, new(CreateOpts{
						AgentName: "coder", Workspace: h.workspaceID,
					}))
					created <- createResult{session: session, err: createErr}
				}()
				select {
				case <-startEntered:
				case <-ctx.Done():
					t.Fatalf("Create() did not reach provider start: %v", ctx.Err())
				}

				unregisterErr := resolver.Unregister(ctx, h.workspaceID)
				if !errors.Is(unregisterErr, workspacepkg.ErrWorkspaceHasActiveSessions) {
					t.Fatalf(
						"Unregister(starting workspace) error = %v, want %v",
						unregisterErr,
						workspacepkg.ErrWorkspaceHasActiveSessions,
					)
				}
				if _, err := db.GetWorkspace(ctx, h.workspaceID); err != nil {
					t.Fatalf("GetWorkspace(after rejected unregister) error = %v", err)
				}
				metaPath := store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, "sess-1"))
				meta, err := store.ReadSessionMeta(metaPath)
				if err != nil {
					t.Fatalf("ReadSessionMeta(starting) error = %v", err)
				}
				if meta.State != string(StateStarting) || meta.WorkspaceID != h.workspaceID {
					t.Fatalf("starting session metadata = %#v", meta)
				}

				close(releaseStart)
				var result createResult
				select {
				case result = <-created:
				case <-ctx.Done():
					t.Fatalf("Create() did not finish after release: %v", ctx.Err())
				}
				if result.err != nil || result.session == nil || result.session.Info().State != StateActive {
					t.Fatalf("Create() result = session:%#v error:%v", result.session, result.err)
				}
				t.Cleanup(func() {
					if err := h.manager.Stop(testutil.Context(t), result.session.ID); err != nil {
						t.Errorf("Stop() cleanup error = %v", err)
					}
				})
			},
		},
		{
			name: "Should retain a missing workspace until explicit staged removal",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				db, err := openSessionTestGlobalDB(ctx, filepath.Join(t.TempDir(), "global.db"))
				if err != nil {
					t.Fatalf("OpenGlobalDB() error = %v", err)
				}
				t.Cleanup(func() {
					if err := db.Close(testutil.Context(t)); err != nil {
						t.Errorf("Close() error = %v", err)
					}
				})
				h := newHarness(t, WithSessionCatalog(db))
				h.manager.attachmentScopeLease = &nonReentrantAttachmentScopeLease{}
				now := time.Date(2026, 7, 14, 8, 0, 0, 0, time.UTC)
				if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
					ID:        h.workspaceID,
					RootDir:   h.workspace,
					Name:      h.workspaceName,
					CreatedAt: now,
					UpdatedAt: now,
				}); err != nil {
					t.Fatalf("InsertWorkspace() error = %v", err)
				}
				session := createSession(t, h)
				attachmentPath := writeSessionAttachmentFixture(t, h, session.ID, "workspace-session")
				orphanPath := filepath.Join(
					h.homePaths.SessionAttachmentsDir,
					h.workspaceID,
					"orphan-session",
					"orphan.bin",
				)
				if err := os.MkdirAll(filepath.Dir(orphanPath), 0o700); err != nil {
					t.Fatalf("MkdirAll(orphan attachment) error = %v", err)
				}
				if err := os.WriteFile(orphanPath, []byte("orphan"), 0o600); err != nil {
					t.Fatalf("WriteFile(orphan attachment) error = %v", err)
				}
				if err := h.manager.Stop(ctx, session.ID); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}
				// Supervision proves the stopped session settled before its workspace goes.
				for range 2 {
					if _, _, err := h.manager.StoredStatusUnlessSettled(ctx, session.ID); err != nil {
						t.Fatalf("StoredStatusUnlessSettled() error = %v", err)
					}
				}
				if _, settled, err := h.manager.StoredStatusUnlessSettled(ctx, session.ID); err != nil || !settled {
					t.Fatalf("settled proof before workspace removal = %v, %v", settled, err)
				}
				if _, err := db.DB().ExecContext(
					ctx,
					`INSERT INTO permission_log (
						id, session_id, agent_name, action, resource, decision, policy_used, timestamp
					) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					"perm-workspace-prune",
					session.ID,
					"coder",
					"invoke",
					"compozy__task_run_complete",
					"allow",
					"test",
					now.Format(time.RFC3339Nano),
				); err != nil {
					t.Fatalf("Insert permission_log error = %v", err)
				}
				if _, err := db.DB().ExecContext(
					ctx,
					`INSERT INTO token_stats (
						id, session_id, agent_name, turn_count, updated_at
					) VALUES (?, ?, ?, ?, ?)`,
					"tokens-workspace-prune",
					session.ID,
					"coder",
					1,
					now.Format(time.RFC3339Nano),
				); err != nil {
					t.Fatalf("Insert token_stats error = %v", err)
				}

				resolver, err := workspacepkg.NewResolver(
					db,
					workspacepkg.WithHomePaths(h.homePaths),
					workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return h.cfg, nil }),
				)
				if err != nil {
					t.Fatalf("NewResolver() error = %v", err)
				}
				resolver.SetUnregisterPreparer(
					func(ctx context.Context, workspace workspacepkg.Workspace) (workspacepkg.UnregisterPreparation, error) {
						return h.manager.PrepareWorkspaceRemoval(ctx, workspace.ID)
					},
				)
				if err := os.RemoveAll(h.workspace); err != nil {
					t.Fatalf("RemoveAll(workspace) error = %v", err)
				}

				workspaces, err := resolver.List(ctx)
				if err != nil {
					t.Fatalf("List() error = %v", err)
				}
				if len(workspaces) != 1 || !workspaces[0].RootMissing {
					t.Fatalf("List() = %#v, want flagged missing workspace", workspaces)
				}
				if _, err := db.GetWorkspace(ctx, h.workspaceID); err != nil {
					t.Fatalf("missing workspace registration lost: %v", err)
				}
				if _, err := os.Stat(session.SessionDir()); err != nil {
					t.Fatalf("missing workspace session history lost: %v", err)
				}
				if err := resolver.Unregister(ctx, h.workspaceID); err != nil {
					t.Fatalf("explicit Unregister() error = %v", err)
				}
				if _, err := db.GetWorkspace(ctx, h.workspaceID); !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
					t.Fatalf("GetWorkspace() error = %v, want %v", err, workspacepkg.ErrWorkspaceNotFound)
				}
				if _, err := os.Stat(session.SessionDir()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("Stat(session dir after prune) error = %v, want os.ErrNotExist", err)
				}
				h.manager.settledStatus.mu.Lock()
				_, keptProof := h.manager.settledStatus.entries[session.ID]
				h.manager.settledStatus.mu.Unlock()
				if keptProof {
					t.Fatal("workspace removal kept the deleted session's settled proof")
				}
				for _, path := range []string{attachmentPath, orphanPath} {
					if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("Stat(workspace attachment %q) error = %v, want os.ErrNotExist", path, err)
					}
				}
				for _, table := range []string{"permission_log", "token_stats"} {
					var count int
					if err := db.DB().QueryRowContext(
						ctx,
						"SELECT COUNT(*) FROM "+table+" WHERE session_id = ?",
						session.ID,
					).Scan(&count); err != nil {
						t.Fatalf("Count %s error = %v", table, err)
					}
					if count != 0 {
						t.Fatalf("%s rows after workspace prune = %d, want 0", table, count)
					}
				}
			},
		},
		{
			name: "Should finish a partially committed workspace deletion on an in-process retry",
			run: func(t *testing.T) {
				ctx := testutil.Context(t)
				db, err := openSessionTestGlobalDB(ctx, filepath.Join(t.TempDir(), "global.db"))
				if err != nil {
					t.Fatalf("OpenGlobalDB() error = %v", err)
				}
				t.Cleanup(func() {
					if err := db.Close(testutil.Context(t)); err != nil {
						t.Errorf("Close() error = %v", err)
					}
				})
				h := newHarness(t, WithSessionCatalog(db), withDefaultQueryStoreRuntime())
				cleanupTestManager(t, h.manager)
				now := time.Date(2026, 8, 28, 9, 0, 0, 0, time.UTC)
				if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
					ID: h.workspaceID, RootDir: h.workspace, Name: h.workspaceName,
					CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					t.Fatalf("InsertWorkspace() error = %v", err)
				}
				sessions := []*Session{createSession(t, h), createSession(t, h)}
				for _, session := range sessions {
					if err := h.manager.Stop(ctx, session.ID); err != nil {
						t.Fatalf("Stop(%q) error = %v", session.ID, err)
					}
				}

				resolver, err := workspacepkg.NewResolver(
					db,
					workspacepkg.WithHomePaths(h.homePaths),
					workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return h.cfg, nil }),
				)
				if err != nil {
					t.Fatalf("NewResolver() error = %v", err)
				}
				resolver.SetUnregisterPreparer(
					func(ctx context.Context, workspace workspacepkg.Workspace) (workspacepkg.UnregisterPreparation, error) {
						return h.manager.PrepareWorkspaceRemoval(ctx, workspace.ID)
					},
				)

				cleanupErr := errors.New("session tombstone cleanup interrupted")
				cleanupCalls := make(map[string]int)
				failedPath := ""
				h.manager.removeAllPath = func(path string) error {
					cleanupCalls[path]++
					if failedPath == "" {
						failedPath = path
						return cleanupErr
					}
					return os.RemoveAll(path)
				}

				if err := resolver.Unregister(ctx, h.workspaceID); !errors.Is(err, cleanupErr) {
					t.Fatalf("Unregister(first attempt) error = %v, want %v", err, cleanupErr)
				}
				if len(cleanupCalls) != len(sessions) {
					t.Fatalf(
						"session cleanup paths after first attempt = %d, want %d",
						len(cleanupCalls),
						len(sessions),
					)
				}
				for path, calls := range cleanupCalls {
					if calls != 1 {
						t.Fatalf("cleanup calls for %q after first attempt = %d, want 1", path, calls)
					}
				}
				if _, err := os.Stat(failedPath); err != nil {
					t.Fatalf("Stat(retained committed tombstone) error = %v", err)
				}
				if _, err := db.GetWorkspace(ctx, h.workspaceID); !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
					t.Fatalf(
						"GetWorkspace(after logical delete) error = %v, want %v",
						err,
						workspacepkg.ErrWorkspaceNotFound,
					)
				}
				if _, err := db.GetWorkspaceDeletionIntent(ctx, h.workspaceID); err != nil {
					t.Fatalf("GetWorkspaceDeletionIntent(after partial commit) error = %v", err)
				}

				if err := resolver.Unregister(ctx, h.workspaceID); err != nil {
					t.Fatalf("Unregister(retry) error = %v", err)
				}
				for path, calls := range cleanupCalls {
					want := 1
					if path == failedPath {
						want = 2
					}
					if calls != want {
						t.Fatalf("cleanup calls for %q after retry = %d, want %d", path, calls, want)
					}
				}
				assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
				if _, err := db.GetWorkspaceDeletionIntent(
					ctx,
					h.workspaceID,
				); !errors.Is(err, workspacepkg.ErrWorkspaceDeletionIntentNotFound) {
					t.Fatalf(
						"GetWorkspaceDeletionIntent(after retry) error = %v, want %v",
						err,
						workspacepkg.ErrWorkspaceDeletionIntentNotFound,
					)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.run(t)
		})
	}
}

// Invariant: a committed deletion always ends without windows, files and attachments, and it never holds
// the work of another session.
func TestDeletedSessionCleanup(t *testing.T) {
	t.Parallel()

	t.Run("Should reconcile deleted session windows only after catalog commit", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		var reconciled []string
		h := newHarness(t, WithSessionCatalog(catalog), WithWindowReconciler(sessionWindowReconcilerFunc(
			func(_ context.Context, sessionIDs []string) error {
				for _, id := range sessionIDs {
					if _, exists := catalog.get(id); exists {
						t.Errorf("window reconciliation ran before catalog deletion for %q", id)
					}
				}
				reconciled = append(reconciled, sessionIDs...)
				return nil
			},
		)))
		cleanupTestManager(t, h.manager)
		h.manager.StartDeletedSessionCleanup()
		deleted := createStoppedSession(t, h)
		if err := h.manager.Delete(testutil.Context(t), deleted.ID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if !slices.Equal(reconciled, []string{deleted.ID}) {
			t.Fatalf("reconciled sessions = %v, want %q", reconciled, deleted.ID)
		}
		assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)

		reconciled = nil
		failure := errors.New("catalog delete failed")
		catalog.deleteErr = failure
		retained := createStoppedSession(t, h)
		if err := h.manager.Delete(testutil.Context(t), retained.ID); !errors.Is(err, failure) {
			t.Fatalf("Delete(failure case) error = %v, want %v", err, failure)
		}
		if len(reconciled) != 0 {
			t.Fatalf("reconciled sessions after catalog rollback = %v, want none", reconciled)
		}
	})

	t.Run("Should erase the transcript and retry while the windows of a session cannot be removed",
		func(t *testing.T) {
			t.Parallel()
			reconciler := newHeldWindowReconciler(errors.New("temporary window-manager failure"))
			h := newHarness(t, WithSessionCatalog(newRecordingSessionCatalog()), WithWindowReconciler(reconciler))
			cleanupTestManager(t, h.manager)
			h.manager.StartDeletedSessionCleanup()
			deleted := createStoppedSession(t, h)
			attachment := writeSessionAttachmentFixture(t, h, deleted.ID, "private")
			if err := h.manager.Delete(testutil.Context(t), deleted.ID); err != nil {
				t.Fatalf("Delete() error = %v", err)
			}
			second := testutil.Receive(t, "second window pass", 5*time.Second, reconciler.held)
			if !slices.Equal(second, []string{deleted.ID}) {
				t.Fatalf("second pass sessions = %v, want %q", second, deleted.ID)
			}
			tombstone, _ := findSessionDeleteTombstone(t, h.homePaths.SessionsDir)
			if entries, err := os.ReadDir(tombstone); err != nil || len(entries) != 0 {
				t.Fatalf("retained deletion content = %v, %v, want an empty folder", entries, err)
			}
			if _, err := os.Stat(attachment); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Stat(attachment) error = %v, want os.ErrNotExist", err)
			}
			close(reconciler.release)
			eventuallyNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
		})

	t.Run("Should retry the windows of a session without files", func(t *testing.T) {
		t.Parallel()
		reconciler := newHeldWindowReconciler(errors.New("temporary window-manager failure"))
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithWindowReconciler(reconciler) })
		cleanupTestManager(t, h.manager)
		h.manager.StartDeletedSessionCleanup()
		deleted := createStoppedSession(t, h.harness)
		if err := os.RemoveAll(deleted.SessionDir()); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Delete(testutil.Context(t), deleted.ID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		second := testutil.Receive(t, "second window pass", 5*time.Second, reconciler.held)
		if !slices.Equal(second, []string{deleted.ID}) {
			t.Fatalf("second pass sessions = %v, want %q", second, deleted.ID)
		}
		close(reconciler.release)
	})

	t.Run("Should start another session while a layout holds the window cleanup", func(t *testing.T) {
		t.Parallel()
		reconciler := newHeldWindowReconciler(nil)
		h := newHarness(t, WithSessionCatalog(newRecordingSessionCatalog()), WithWindowReconciler(reconciler))
		cleanupTestManager(t, h.manager)
		h.manager.StartDeletedSessionCleanup()
		deleted := createStoppedSession(t, h)
		ctx := testutil.Context(t)
		done := make(chan error, 1)
		go func() { done <- h.manager.Delete(ctx, deleted.ID) }()
		testutil.Receive(t, "window pass", 5*time.Second, reconciler.held)
		other := createSession(t, h)
		close(reconciler.release)
		if err := testutil.Receive(t, "session deletion", 5*time.Second, done); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if err := h.manager.Stop(testutil.Context(t), other.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
	})

	t.Run("Should finish the retained deletions of a previous daemon with one pass after the start",
		func(t *testing.T) {
			t.Parallel()
			catalog := newRecordingSessionCatalog()
			h := newHarness(t, WithSessionCatalog(catalog), WithWindowReconciler(sessionWindowReconcilerFunc(
				func(context.Context, []string) error { return nil },
			)))
			var deleted []string
			for range 3 {
				session := createStoppedSession(t, h)
				if err := h.manager.Delete(testutil.Context(t), session.ID); err != nil {
					t.Fatalf("Delete() error = %v", err)
				}
				deleted = append(deleted, session.ID)
			}
			if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
				t.Fatalf("Shutdown(initial manager) error = %v", err)
			}
			slices.Sort(deleted)

			reconciler := newHeldWindowReconciler(nil)
			restarted := newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithWindowReconciler(reconciler))
			cleanupTestManager(t, restarted)
			if _, _, err := sessionDeleteTombstoneForTest(h.homePaths.SessionsDir); err != nil {
				t.Fatalf("deletion tombstone before the start: %v", err)
			}
			restarted.StartDeletedSessionCleanup()
			if pass := testutil.Receive(
				t,
				"window pass",
				5*time.Second,
				reconciler.held,
			); !slices.Equal(
				pass,
				deleted,
			) {
				t.Fatalf("window pass sessions = %v, want %v", pass, deleted)
			}
			close(reconciler.release)
			eventuallyNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
			if got := reconciler.passes.Load(); got != 1 {
				t.Fatalf("window passes = %d, want 1", got)
			}
		})

	for _, test := range []struct {
		name   string
		remove func(string) bool
	}{
		{
			name:   "Should finish a committed deletion without an event store",
			remove: func(name string) bool { return strings.HasPrefix(name, store.SessionDatabaseName) },
		},
		{
			name:   "Should finish a committed deletion without metadata",
			remove: func(name string) bool { return name == store.SessionMetaName },
		},
		{
			name:   "Should finish a committed deletion with an empty folder",
			remove: func(string) bool { return true },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			catalog := newRecordingSessionCatalog()
			h := newHarness(t, WithSessionCatalog(catalog))
			h.manager.removeAllPath = func(string) error { return errors.New("removal interrupted") }
			deleted := createStoppedSession(t, h)
			if err := h.manager.Delete(testutil.Context(t), deleted.ID); err != nil {
				t.Fatalf("Delete() error = %v", err)
			}
			tombstone, _ := findSessionDeleteTombstone(t, h.homePaths.SessionsDir)
			entries, err := os.ReadDir(tombstone)
			if err != nil {
				t.Fatal(err)
			}
			removed := 0
			for _, entry := range entries {
				if !test.remove(entry.Name()) {
					continue
				}
				if err := os.RemoveAll(filepath.Join(tombstone, entry.Name())); err != nil {
					t.Fatal(err)
				}
				removed++
			}
			if removed == 0 {
				t.Fatalf("no file to remove in %v", entries)
			}
			cleanupTestManager(t, newManagerWithHarness(t, h, WithSessionCatalog(catalog)))
			assertNoSessionDeleteTombstones(t, h.homePaths.SessionsDir)
		})
	}

	t.Run("Should finish the folder removals that a forced stop interrupted", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		scope := filepath.Join(h.homePaths.SessionAttachmentsDir, h.workspaceID)
		kept := filepath.Join(scope, "sess-kept", "attachment.bin")
		interrupted := []string{
			filepath.Join(h.homePaths.SessionsDir, ".compozy-remove-session"),
			filepath.Join(h.homePaths.SessionAttachmentsDir, ".compozy-remove-scope"),
			filepath.Join(scope, ".compozy-remove-attachments"),
		}
		files := []string{kept}
		for _, folder := range interrupted {
			files = append(files, filepath.Join(folder, "candidate", "private.bin"))
		}
		for _, file := range files {
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("private"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cleanupTestManager(t, newManagerWithHarness(t, h))
		for _, folder := range interrupted {
			if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("Stat(%q) error = %v, want os.ErrNotExist", folder, err)
			}
		}
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("Stat(attachment of another session) error = %v", err)
		}
	})
}

// Invariant: one worker serves all committed deletions with bounded passes and summary logs.
func TestDeletedSessionWorker(t *testing.T) {
	t.Parallel()

	transient := errors.New("temporary window-manager failure")
	unavailable := fmt.Errorf("%w: layout version is not supported", ErrWindowPartitionsUnavailable)
	for _, tc := range []struct {
		name      string
		path      string
		failure   func(elapsed time.Duration) error
		minPasses int32
		maxPasses int32
		warnings  int
	}{
		{
			name:      "Should back off to rare passes while layouts stay unavailable",
			path:      "folder",
			failure:   func(time.Duration) error { return unavailable },
			minPasses: 10,
			maxPasses: 20,
			warnings:  1,
		},
		{
			name:      "Should keep more frequent passes for a deletion without a folder",
			failure:   func(time.Duration) error { return unavailable },
			minPasses: 100,
			maxPasses: 150,
			warnings:  1,
		},
		{
			name:      "Should back off from a transient failure",
			path:      "folder",
			failure:   func(time.Duration) error { return transient },
			minPasses: 100,
			maxPasses: 150,
			warnings:  1,
		},
		{
			name: "Should report the new failure and use its delay after the failure changes",
			path: "folder",
			failure: func(elapsed time.Duration) error {
				if elapsed < time.Hour {
					return unavailable
				}
				return transient
			},
			minPasses: 40,
			maxPasses: 100,
			warnings:  2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				worker, logs := newTestDeletedSessionWorker(t)
				started := time.Now()
				var passes atomic.Int32
				worker.sweep = func(context.Context, []string) error {
					passes.Add(1)
					return tc.failure(time.Since(started))
				}
				worker.enqueue(&deletedSession{id: "deleted", path: tc.path, phase: deletedSessionSweep})
				worker.start()
				time.Sleep(2 * time.Hour)
				synctest.Wait()
				if got := passes.Load(); got < tc.minPasses || got > tc.maxPasses {
					t.Errorf("passes in two hours = %d, want %d to %d", got, tc.minPasses, tc.maxPasses)
				}
				worker.stop()
				if err := worker.wait(t.Context()); err != nil {
					t.Fatalf("wait() error = %v", err)
				}
				if got := strings.Count(logs.String(), "level=WARN"); got != tc.warnings {
					t.Errorf("warnings = %d, want %d:\n%s", got, tc.warnings, logs.String())
				}
			})
		})
	}

	t.Run("Should serve a new request while another deletion waits for a rare retry", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			worker, _ := newTestDeletedSessionWorker(t)
			failure := unavailable
			var passes [][]string
			worker.sweep = func(_ context.Context, ids []string) error {
				passes = append(passes, ids)
				return failure
			}
			worker.enqueue(&deletedSession{id: "old", path: "old", phase: deletedSessionSweep})
			worker.start()
			time.Sleep(time.Hour)
			synctest.Wait()
			passes, failure = nil, nil
			requested := time.Now()
			if id, err := worker.finish(
				&deletedSession{id: "new", path: "new", phase: deletedSessionSweep},
				&deletedSession{id: "new-without-folder", phase: deletedSessionSweep},
			); err != nil {
				t.Fatalf("finish() = %q, %v", id, err)
			}
			if elapsed := time.Since(requested); elapsed != 0 {
				t.Errorf("finish() waited %v for the retry of another deletion", elapsed)
			}
			if want := [][]string{{"new", "new-without-folder", "old"}}; !slices.EqualFunc(passes, want, slices.Equal) {
				t.Errorf("passes = %v, want %v", passes, want)
			}
		})
	})

	t.Run("Should limit the wait of a request when a pass does not end", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			worker, _ := newTestDeletedSessionWorker(t)
			worker.sweep = func(ctx context.Context, _ []string) error {
				<-ctx.Done()
				return ctx.Err()
			}
			worker.start()
			requested := time.Now()
			id, err := worker.finish(&deletedSession{id: "deleted", path: "folder", phase: deletedSessionSweep})
			if id != "deleted" || !errors.Is(err, errDeletedSessionCleanupContinues) {
				t.Errorf("finish() = %q, %v, want a deletion that continues", id, err)
			}
			if elapsed := time.Since(requested); elapsed != deletedSessionFinishTimeout {
				t.Errorf("finish() waited %v, want %v", elapsed, deletedSessionFinishTimeout)
			}
			worker.stop()
			if err := worker.wait(t.Context()); err != nil {
				t.Errorf("wait() after a stop during a pass = %v", err)
			}
		})
	})

	t.Run("Should summarize the failures of many folders and report their end", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			worker, logs := newTestDeletedSessionWorker(t)
			attempts := make(map[string]int)
			worker.finishFiles = func(_ context.Context, path string, _ bool) error {
				if attempts[path]++; attempts[path] < 3 {
					return fmt.Errorf("remove %q", path)
				}
				return nil
			}
			for _, path := range []string{"a", "b", "c"} {
				worker.enqueue(&deletedSession{id: path, path: path, phase: deletedSessionSweep})
			}
			worker.start()
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := strings.Count(logs.String(), "level=WARN"); got != 1 {
				t.Errorf("warnings = %d, want 1:\n%s", got, logs.String())
			}
			if got := strings.Count(logs.String(), "level=INFO"); got != 2 {
				t.Errorf("information lines = %d, want a start and an end:\n%s", got, logs.String())
			}
			if attempts["a"] != 3 || attempts["b"] != 3 || attempts["c"] != 3 {
				t.Errorf("attempts = %v, want 3 for each folder", attempts)
			}
		})
	})
}

func newTestDeletedSessionWorker(t *testing.T) (*deletedSessionWorker, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	worker := newDeletedSessionWorker(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)))
	worker.sweep = func(context.Context, []string) error { return nil }
	worker.finishFiles = func(context.Context, string, bool) error { return nil }
	worker.eraseFiles = func(context.Context, string) error { return nil }
	t.Cleanup(worker.stop)
	return worker, &logs
}

// heldWindowReconciler fails its first pass with failure, when it is set. The next pass reports its
// sessions and waits for release.
type heldWindowReconciler struct {
	failure error
	held    chan []string
	release chan struct{}
	passes  atomic.Int32
}

func newHeldWindowReconciler(failure error) *heldWindowReconciler {
	return &heldWindowReconciler{failure: failure, held: make(chan []string, 1), release: make(chan struct{})}
}

func (r *heldWindowReconciler) ReconcileDeletedSessions(ctx context.Context, sessionIDs []string) error {
	pass := r.passes.Add(1)
	if r.failure != nil {
		pass--
	}
	switch pass {
	case 0:
		return r.failure
	case 1:
		r.held <- sessionIDs
	}
	select {
	case <-r.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func createStoppedSession(t *testing.T, h *harness) *Session {
	t.Helper()
	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	return session
}

func eventuallyNoSessionDeleteTombstones(t *testing.T, sessionsDir string) {
	t.Helper()
	testutil.Eventually(t, "removal of the deletion tombstones", 5*time.Second, func() bool {
		_, _, err := sessionDeleteTombstoneForTest(sessionsDir)
		return errors.Is(err, os.ErrNotExist)
	})
}

func withDefaultQueryStoreRuntime() Option {
	return func(manager *Manager) {
		manager.openQueryStore = nil
		manager.queryStoreExplicit = false
	}
}

func shutdownQueryStoreRuntimeForTest(t *testing.T, manager *Manager) {
	t.Helper()
	t.Cleanup(func() {
		if err := manager.shutdownQueryStoreRuntime(testutil.Context(t)); err != nil {
			t.Errorf("shutdownQueryStoreRuntime() error = %v", err)
		}
	})
}

func findSessionDeleteTombstone(t *testing.T, sessionsDir string) (string, string) {
	t.Helper()
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		t.Fatalf("ReadDir(sessions) error = %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
			return filepath.Join(sessionsDir, entry.Name()), entry.Name()
		}
	}
	t.Fatal("session deletion tombstone was not found")
	return "", ""
}

func sessionDeleteTombstoneForTest(sessionsDir string) (string, string, error) {
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		return "", "", err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
			return filepath.Join(sessionsDir, entry.Name()), entry.Name(), nil
		}
	}
	return "", "", os.ErrNotExist
}

func assertNoSessionDeleteTombstones(t *testing.T, sessionsDir string) {
	t.Helper()
	entries, err := os.ReadDir(sessionsDir)
	if err != nil {
		t.Fatalf("ReadDir(sessions) error = %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
			t.Fatalf("unexpected session deletion tombstone %q", entry.Name())
		}
	}
}

func writeSessionAttachmentFixture(t *testing.T, h *harness, sessionID string, contents string) string {
	t.Helper()
	path := filepath.Join(h.homePaths.SessionAttachmentsDir, h.workspaceID, sessionID, "attachment.bin")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(attachment fixture) error = %v", err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("WriteFile(attachment fixture) error = %v", err)
	}
	return path
}

func assertDeletedUserSessionCatalogTruth(
	t *testing.T,
	catalog *recordingSessionCatalog,
	events <-chan CatalogEvent,
	workspaceID string,
	sessionID string,
) {
	t.Helper()

	listed, err := catalog.ListSessions(testutil.Context(t), store.SessionListQuery{
		WorkspaceID: workspaceID,
		SessionType: string(SessionTypeUser),
	})
	if err != nil {
		t.Fatalf("ListSessions(after delete) error = %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ListSessions(after delete) = %#v, want exact count 0", listed)
	}
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("catalog event stream closed before delete event")
			}
			if event.Kind != CatalogEventDeleted {
				continue
			}
			if event.WorkspaceID != workspaceID || event.SessionID != sessionID {
				t.Fatalf("deleted catalog event = %#v, want workspace %q session %q", event, workspaceID, sessionID)
			}
			return
		default:
			t.Fatalf("deleted catalog event missing for session %q", sessionID)
		}
	}
}

type instanceProtectedCatalog struct{ *recordingSessionCatalog }

var _ instanceMainGuard = (*instanceProtectedCatalog)(nil)

func (*instanceProtectedCatalog) GuardInstanceMain(context.Context, string) error {
	return store.ErrSessionIsInstanceMain
}

func TestInstanceMainRuntimeGuard(t *testing.T) {
	t.Run("Should refuse archive with stop and delete before stopping an instance main", func(t *testing.T) {
		t.Parallel()
		catalog := &instanceProtectedCatalog{recordingSessionCatalog: newRecordingSessionCatalog()}
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		if err := h.manager.Delete(t.Context(), active.ID); !errors.Is(err, store.ErrSessionIsInstanceMain) {
			t.Fatalf("delete: %v", err)
		}
		if _, err := h.manager.ArchiveWithStop(
			t.Context(),
			active.WorkspaceID,
			active.ID,
		); !errors.Is(
			err,
			store.ErrSessionIsInstanceMain,
		) {
			t.Fatalf("archive: %v", err)
		}
		if _, ok := h.manager.Get(active.ID); !ok {
			t.Fatal("refused operation stopped the instance main")
		}
	})
}
