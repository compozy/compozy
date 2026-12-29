//go:build integration

package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

func TestSessionDBLifecyclePersistsAcrossReopen(t *testing.T) {
	t.Parallel()

	t.Run("Should finalize only legacy rewinds with audit evidence during migration", testLegacyRewindMigration)

	t.Run("Should persist events and usage across reopen", func(t *testing.T) {
		t.Parallel()

		sessionDir := t.TempDir()
		path := filepath.Join(sessionDir, SessionDatabaseName)
		owner := testSessionDBOwner("sess-integration")
		ctx := testutil.Context(t)

		sessionDB, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		sessionDB.now = func() time.Time {
			return time.Date(2026, 4, 3, 19, 0, 0, 0, time.UTC)
		}

		if err := sessionDB.Record(ctx, SessionEvent{
			TurnID:    "turn-1",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   `{"text":"hello"}`,
		}); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if err := sessionDB.RecordTokenUsage(ctx, TokenUsage{
			TurnID:       "turn-1",
			OutputTokens: new(int64(42)),
		}); err != nil {
			t.Fatalf("RecordTokenUsage() error = %v", err)
		}
		if err := sessionDB.Close(ctx); err != nil {
			t.Fatalf("Close() error = %v", err)
		}

		reopened, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatalf("OpenSessionDB(reopen) error = %v", err)
		}
		defer func() {
			if closeErr := reopened.Close(ctx); closeErr != nil {
				t.Fatalf("Close() error = %v", closeErr)
			}
		}()

		events, err := reopened.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(events), 1; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
		if events[0].Sequence != 1 || events[0].TurnID != "turn-1" {
			t.Fatalf("events[0] = %#v, want sequence=1 turn-1", events[0])
		}
	})
}

func TestSessionDBSupportsConcurrentReadersWithSingleWriter(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve each event while reads and writes overlap idle cache release", func(t *testing.T) {
		t.Parallel()
		db := openTestSessionDB(t, "sess-release-race")
		ctx := t.Context()
		seedWriterPages(t, db)
		const count = 40
		start := make(chan struct{})
		var workers sync.WaitGroup
		workers.Go(func() {
			<-start
			for i := range count {
				if err := db.Record(ctx, SessionEvent{
					TurnID: fmt.Sprintf("turn-%d", i), Type: "agent_message", AgentName: "coder",
					Content: fmt.Sprintf(`{"text":"event-%d"}`, i),
				}); err != nil {
					t.Errorf("record %d: %v", i, err)
					return
				}
			}
		})
		workers.Go(func() {
			<-start
			for range count {
				if _, err := db.Query(ctx, EventQuery{}); err != nil {
					t.Errorf("query: %v", err)
					return
				}
			}
		})
		close(start)
		for range count {
			if err := store.ShrinkIdleSQLiteCaches(ctx, db.db); err != nil {
				t.Errorf("cache release: %v", err)
				break
			}
		}
		workers.Wait()
		events, err := db.Query(ctx, EventQuery{})
		if err != nil || len(events) != count {
			t.Fatalf("events = %d, error = %v", len(events), err)
		}
		for i, event := range events {
			if event.Sequence != int64(i+1) || event.TurnID != fmt.Sprintf("turn-%d", i) {
				t.Fatalf("event %d = %+v", i, event)
			}
		}
	})

	t.Run("Should support concurrent readers with a single writer", func(t *testing.T) {
		t.Parallel()

		sessionDB := openTestSessionDB(t, "sess-concurrency")
		ctx := testutil.Context(t)

		const (
			readerCount = 6
			eventCount  = 150
		)

		errCh := make(chan error, readerCount+1)
		var writerWG sync.WaitGroup
		writerWG.Go(func() {
			for i := range eventCount {
				if err := sessionDB.Record(ctx, SessionEvent{
					TurnID:    fmt.Sprintf("turn-%03d", i),
					Type:      "agent_message",
					AgentName: "coder",
					Content:   fmt.Sprintf(`{"index":%d}`, i),
				}); err != nil {
					errCh <- fmt.Errorf("writer: %w", err)
					return
				}
			}
		})

		var readersWG sync.WaitGroup
		for range readerCount {
			readersWG.Go(func() {
				for range eventCount {
					events, err := sessionDB.Query(ctx, EventQuery{Limit: 10})
					if err != nil {
						errCh <- fmt.Errorf("reader: %w", err)
						return
					}
					if len(events) > 10 {
						errCh <- fmt.Errorf("reader: len(events) = %d, want <= 10", len(events))
						return
					}
				}
			})
		}

		writerWG.Wait()
		readersWG.Wait()
		close(errCh)

		for err := range errCh {
			if err != nil {
				t.Fatal(err)
			}
		}

		events, err := sessionDB.Query(ctx, EventQuery{})
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got, want := len(events), eventCount; got != want {
			t.Fatalf("len(events) = %d, want %d", got, want)
		}
	})
}

func TestReadOnlyPoolLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should read active and discarded checkpoints through a pooled lease", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		writer := openTestSessionDB(t, "sess-checkpoint-pool")
		at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		keep := saveTestCheckpoint(t, writer, "keep", at)
		discard := saveTestCheckpoint(t, writer, "discard", at.Add(time.Minute))
		if _, err := writer.RewindConversation(ctx, rewindRequest(t, writer, discard.MessageID)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatal(err)
		}
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{})
		t.Cleanup(func() {
			if err := pool.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		lease, err := pool.Open(ctx, writer.owner, writer.path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := lease.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		reader, ok := lease.(store.CheckpointReader)
		if !ok {
			t.Fatalf("missing checkpoint reader on %T", lease)
		}
		list, err := reader.ListCheckpoints(ctx, "prompt", 0, 5)
		if err != nil || len(list) != 1 || list[0].MessageID != keep.MessageID {
			t.Fatalf("list = %+v, %v", list, err)
		}
		item, found, err := reader.Checkpoint(ctx, keep.MessageID)
		if err != nil || !found || item != list[0] {
			t.Fatalf("checkpoint = %+v, %v, %v", item, found, err)
		}
		item, found, err = reader.CheckpointForTurn(ctx, keep.TurnID)
		if err != nil || !found || item != list[0] {
			t.Fatalf("turn = %+v, %v, %v", item, found, err)
		}
		refs, err := reader.CheckpointRefs(ctx)
		if err != nil || len(refs) != 2 || !refs[0].Rewound || refs[1] != keep {
			t.Fatalf("refs = %+v, %v", refs, err)
		}
		pending, found, err := reader.PendingRewind(ctx)
		if err != nil || !found || pending.TargetMessageID != discard.MessageID {
			t.Fatalf("pending = %+v, %v, %v", pending, found, err)
		}
	})

	// Invariant: stopped-session pooled readers expose search and outline over
	// retained history. Owner: read-only pool; canonical suite: TestReadOnlyPoolLifecycle.
	t.Run("Should preserve navigation reads through a real pooled lease", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		owner := testSessionDBOwner("sess-navigation-pool")
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Record(
			ctx,
			store.SessionEvent{
				ID:        "event-guide",
				TurnID:    "turn-guide",
				Type:      "user_message",
				AgentName: "coder",
				Content:   `{"type":"user_message","message_id":"msg-guide","text":"Retain the recovery guide"}`,
			},
		); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatal(err)
		}
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{})
		t.Cleanup(func() {
			if err := pool.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		lease, err := pool.Open(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := lease.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		metadataReader, ok := lease.(store.EventMetadataReader)
		if !ok {
			t.Fatalf("pooled history has no event metadata reader: %T", lease)
		}
		metadata, err := metadataReader.QueryEventMetadata(ctx, store.EventQuery{AfterSequence: 0})
		if err != nil || len(metadata) != 1 || metadata[0].SessionID != owner.SessionID ||
			metadata[0].Sequence != 1 || metadata[0].TurnID != "turn-guide" || metadata[0].ID != "event-guide" {
			t.Fatalf("pooled metadata=%#v/%v", metadata, err)
		}
		maximum, err := metadataReader.MaxEventSequence(ctx)
		if err != nil || maximum != 1 {
			t.Fatalf("pooled maximum sequence=%d/%v", maximum, err)
		}
		reader, ok := lease.(transcript.NavigationReader)
		if !ok {
			t.Fatalf("pooled history cannot navigate: %T", lease)
		}
		matches, err := reader.TranscriptSearch(ctx, transcript.SearchQuery{Query: "recovery guide"})
		if err != nil || len(matches.Matches) != 1 || matches.Matches[0].Sequence != 1 ||
			matches.Matches[0].TurnID != "turn-guide" {
			t.Fatalf("pooled search=%#v/%v", matches, err)
		}
		outline, err := reader.TranscriptOutline(ctx)
		if err != nil || len(outline.Entries) != 1 || outline.Entries[0].Sequence != 1 ||
			outline.Entries[0].TurnID != "turn-guide" ||
			outline.Entries[0].Preview != "Retain the recovery guide" {
			t.Fatalf("pooled outline=%#v/%v", outline, err)
		}
	})

	t.Run("Should preserve conversation rewind reads through a pooled lease", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				return &readOnlyPoolTestReader{}, nil
			},
		})
		lease, err := pool.Open(ctx, testSessionDBOwner("sess-rewind-reader"), "rewind.db")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		reader, ok := lease.(store.ConversationRewindReader)
		if !ok {
			t.Fatalf("pooled lease = %T, want ConversationRewindReader", lease)
		}
		target, err := reader.ConversationRewindTarget(ctx, "msg-rewind")
		if err != nil {
			t.Fatalf("ConversationRewindTarget() error = %v", err)
		}
		if target.MessageID != "msg-rewind" {
			t.Fatalf("ConversationRewindTarget() = %#v", target)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should bound and release the detached opener context", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		observed := make(chan context.Context, 1)
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(openingCtx context.Context, _ store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
				observed <- openingCtx
				return &readOnlyPoolTestReader{}, nil
			},
		})
		lease, err := pool.Open(context.WithoutCancel(ctx), testSessionDBOwner("sess-bounded-opener"), "bounded.db")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		openingCtx := <-observed
		if _, ok := openingCtx.Deadline(); !ok {
			t.Error("read-only pool opener context has no deadline")
		}
		if !errors.Is(openingCtx.Err(), context.Canceled) {
			t.Errorf("read-only pool opener context error = %v, want context.Canceled after opening", openingCtx.Err())
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should preserve an earlier caller deadline on the detached opener", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		callerDeadline := time.Now().Add(time.Second)
		callerCtx, cancel := context.WithDeadline(context.WithoutCancel(ctx), callerDeadline)
		t.Cleanup(cancel)
		observed := make(chan context.Context, 1)
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(openingCtx context.Context, _ store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
				observed <- openingCtx
				return &readOnlyPoolTestReader{}, nil
			},
		})
		lease, err := pool.Open(callerCtx, testSessionDBOwner("sess-earlier-opener-deadline"), "earlier.db")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		openingCtx := <-observed
		openingDeadline, ok := openingCtx.Deadline()
		if !ok || !openingDeadline.Equal(callerDeadline) {
			t.Errorf("read-only pool opener deadline = %v, %v, want %v", openingDeadline, ok, callerDeadline)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should keep the same session path isolated by workspace owner", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		var openCount atomic.Int64
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				openCount.Add(1)
				return &readOnlyPoolTestReader{}, nil
			},
		})
		first, err := pool.Open(ctx, store.SessionDBOwner{
			SessionID: "sess-shared", WorkspaceID: "ws-first",
		}, path)
		if err != nil {
			t.Fatalf("Open(first workspace) error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first workspace lease) error = %v", err)
		}
		second, err := pool.Open(ctx, store.SessionDBOwner{
			SessionID: "sess-shared", WorkspaceID: "ws-second",
		}, path)
		if err != nil {
			t.Fatalf("Open(second workspace) error = %v", err)
		}
		if err := second.Close(ctx); err != nil {
			t.Fatalf("Close(second workspace lease) error = %v", err)
		}
		if got := openCount.Load(); got != 2 {
			t.Fatalf("pool opener calls = %d, want 2 workspace-isolated entries", got)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should close the longest idle handles above the idle limit", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
		var opened, closed []string
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			MaxIdle: 2,
			Now:     func() time.Time { return now },
			Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
				opened = append(opened, owner.SessionID)
				return &readOnlyPoolTestReader{onClose: func(context.Context) error {
					closed = append(closed, owner.SessionID)
					return nil
				}}, nil
			},
		})
		open := func(sessionID string) store.EventReadCloser {
			t.Helper()
			lease, err := pool.Open(ctx, testSessionDBOwner(sessionID), sessionID+".db")
			if err != nil {
				t.Fatalf("Open(%s) error = %v", sessionID, err)
			}
			return lease
		}
		release := func(lease store.EventReadCloser) {
			t.Helper()
			now = now.Add(time.Millisecond)
			if err := lease.Close(ctx); err != nil {
				t.Fatalf("Close(lease) error = %v", err)
			}
		}
		leased := open("sess-leased")
		for _, sessionID := range []string{"sess-a", "sess-b", "sess-c"} {
			release(open(sessionID))
		}
		release(open("sess-a"))
		if len(closed) != 0 || len(opened) != 4 {
			t.Fatalf("reopened oldest handle: opened = %v, closed = %v, want reuse", opened, closed)
		}
		release(open("sess-d"))
		if want := []string{"sess-b"}; !slices.Equal(closed, want) {
			t.Fatalf("closed handles = %v, want %v", closed, want)
		}
		release(leased)
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
		if len(closed) != len(opened) {
			t.Fatalf("closed handles = %v, want every opened handle %v", closed, opened)
		}
	})

	t.Run("Should admit a different session while an opener re-enters the pool", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				if sessionID == "sess-read-only-reentrant" {
					lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-independent"), path+".independent")
					if err != nil {
						return nil, fmt.Errorf("open re-entrant independent reader: %w", err)
					}
					if err := lease.Close(ctx); err != nil {
						return nil, fmt.Errorf("close re-entrant independent reader lease: %w", err)
					}
				}
				return &readOnlyPoolTestReader{}, nil
			},
		})

		result := make(chan error, 1)
		go func() {
			lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-reentrant"), "reentrant.db")
			if err == nil {
				err = lease.Close(ctx)
			}
			result <- err
		}()

		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("Open(re-entrant) error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("Open(re-entrant) did not admit an unrelated key: %v", ctx.Err())
		}

		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should admit a different session while an expired recorder close re-enters the pool", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Now: func() time.Time {
				return now
			},
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				reader := &readOnlyPoolTestReader{}
				if sessionID == "sess-read-only-expired" {
					reader.onClose = func(ctx context.Context) error {
						lease, err := pool.Open(
							ctx,
							testSessionDBOwner("sess-read-only-independent"),
							path+".independent",
						)
						if err != nil {
							return fmt.Errorf("open independent reader during expired close: %w", err)
						}
						if err := lease.Close(ctx); err != nil {
							return fmt.Errorf("close independent reader lease during expired close: %w", err)
						}
						return nil
					}
				}
				return reader, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-expired"), "expired.db")
		if err != nil {
			t.Fatalf("Open(expired) error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(expired lease) error = %v", err)
		}
		now = now.Add(2 * time.Second)

		result := make(chan error, 1)
		go func() {
			result <- pool.CloseExpired(ctx)
		}()

		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("CloseExpired() error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("CloseExpired() did not admit an unrelated key: %v", ctx.Err())
		}

		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should reject a re-entrant open without holding the mutex during pool close", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				reader := &readOnlyPoolTestReader{}
				if sessionID == "sess-read-only-close" {
					reader.onClose = func(ctx context.Context) error {
						lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-after-close"), path+".after")
						if !errors.Is(err, errReadOnlyPoolClosed) {
							return fmt.Errorf("Open(after close) error = %v, want errReadOnlyPoolClosed", err)
						}
						if lease != nil {
							return errors.New("Open(after close) lease = non-nil, want nil")
						}
						return nil
					}
				}
				return reader, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-close"), "close.db")
		if err != nil {
			t.Fatalf("Open(close) error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(close lease) error = %v", err)
		}

		result := make(chan error, 1)
		go func() {
			result <- pool.Close(ctx)
		}()

		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("Close(pool) did not release the mutex for a re-entrant open: %v", ctx.Err())
		}
	})

	t.Run("Should complete shutdown when recorder close re-enters pool close", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		closeErr := errors.New("re-entrant close sentinel")
		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
					if err := pool.Close(ctx); err != nil {
						return err
					}
					return closeErr
				}}, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-close-self"), "close-self.db")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}

		if err := pool.Close(ctx); !errors.Is(err, closeErr) {
			t.Fatalf("Close(pool) error = %v, want re-entrant close sentinel", err)
		}
	})

	t.Run("Should join another recorder close from re-entrant shutdown", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		blockedCloseStarted := make(chan struct{})
		reentrantCloseStarted := make(chan struct{})
		releaseBlockedClose := make(chan struct{})
		closeErr := errors.New("joined close sentinel")
		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Now: func() time.Time {
				return now
			},
			Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				reader := &readOnlyPoolTestReader{}
				switch sessionID {
				case "sess-read-only-blocked-close":
					reader.onClose = func(ctx context.Context) error {
						close(blockedCloseStarted)
						select {
						case <-releaseBlockedClose:
							return closeErr
						case <-ctx.Done():
							return ctx.Err()
						}
					}
				case "sess-read-only-reentrant-close":
					reader.onClose = func(ctx context.Context) error {
						close(reentrantCloseStarted)
						return pool.Close(ctx)
					}
				}
				return reader, nil
			},
		})

		blockedLease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-blocked-close"), "blocked-close.db")
		if err != nil {
			t.Fatalf("Open(blocked close) error = %v", err)
		}
		if err := blockedLease.Close(ctx); err != nil {
			t.Fatalf("Close(blocked lease) error = %v", err)
		}
		reentrantLease, err := pool.Open(
			ctx, testSessionDBOwner(

				"sess-read-only-reentrant-close"),

			"reentrant-close.db")

		if err != nil {
			t.Fatalf("Open(re-entrant close) error = %v", err)
		}
		now = now.Add(2 * time.Second)

		expiryResult := make(chan error, 1)
		go func() {
			expiryResult <- pool.CloseExpired(ctx)
		}()
		select {
		case <-blockedCloseStarted:
		case <-ctx.Done():
			t.Fatalf("CloseExpired() did not start recorder close: %v", ctx.Err())
		}
		if err := reentrantLease.Close(ctx); err != nil {
			t.Fatalf("Close(re-entrant lease) error = %v", err)
		}

		shutdownResult := make(chan error, 1)
		go func() {
			shutdownResult <- pool.Close(ctx)
		}()
		select {
		case <-reentrantCloseStarted:
		case <-ctx.Done():
			t.Fatalf("Close(pool) did not start re-entrant recorder close: %v", ctx.Err())
		}
		select {
		case err := <-shutdownResult:
			t.Fatalf("Close(pool) returned before the other recorder close: %v", err)
		default:
		}

		close(releaseBlockedClose)
		select {
		case err := <-expiryResult:
			if !errors.Is(err, closeErr) {
				t.Fatalf("CloseExpired() error = %v, want joined close sentinel", err)
			}
		case <-ctx.Done():
			t.Fatalf("CloseExpired() did not complete: %v", ctx.Err())
		}
		select {
		case err := <-shutdownResult:
			if !errors.Is(err, closeErr) {
				t.Fatalf("Close(pool) error = %v, want joined close sentinel", err)
			}
		case <-ctx.Done():
			t.Fatalf("Close(pool) did not join the other recorder close: %v", ctx.Err())
		}
	})

	t.Run("Should execute a reserved recorder close with its owner context", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		ownerCtx := context.WithValue(ctx, readOnlyPoolTestContextKey{}, "owner")
		waiterCtx := context.WithValue(ctx, readOnlyPoolTestContextKey{}, "waiter")
		observedContext := make(chan string, 1)
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{})
		key := readOnlyPoolKey{
			owner: testSessionDBOwner("sess-read-only-close-context"),
			path:  "close-context.db",
		}
		reader := &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
			value, ok := ctx.Value(readOnlyPoolTestContextKey{}).(string)
			if !ok {
				return errors.New("close context owner is missing")
			}
			observedContext <- value
			return nil
		}}

		pool.mu.Lock()
		reserved := pool.startCloseLocked(ownerCtx, key, reader, "close context-owned recorder")
		pool.mu.Unlock()
		executing := &readOnlyPoolClose{ready: make(chan struct{}), started: true}
		reentrantWaiterCtx := context.WithValue(
			waiterCtx,
			readOnlyPoolCloseContextKey{},
			readOnlyPoolCloseExecution{pool: pool, operation: executing},
		)
		if err := pool.waitForCloseOperations(reentrantWaiterCtx, []*readOnlyPoolClose{reserved}); err != nil {
			t.Fatalf("waitForCloseOperations() error = %v", err)
		}
		select {
		case got := <-observedContext:
			if want := "owner"; got != want {
				t.Fatalf("recorder close context owner = %q, want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatalf("recorder close did not publish its context owner: %v", ctx.Err())
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should quiesce the same session from its expired recorder close", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		const (
			sessionID = "sess-read-only-quiesce-self"
			path      = "quiesce-self.db"
		)
		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Now: func() time.Time {
				return now
			},
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
					release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
					if err != nil {
						return fmt.Errorf("quiesce session from recorder close: %w", err)
					}
					release()
					return nil
				}}, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}
		now = now.Add(2 * time.Second)

		if err := pool.CloseExpired(ctx); err != nil {
			t.Fatalf("CloseExpired() error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should complete quiescence when its recorder close re-enters the same session", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		const (
			sessionID = "sess-read-only-owned-quiescence"
			path      = "owned-quiescence.db"
		)
		var pool *ReadOnlyPool
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
					release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
					if err != nil {
						return fmt.Errorf("re-enter owned quiescence: %w", err)
					}
					release()
					return nil
				}}, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}

		release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
		if err != nil {
			t.Fatalf("Quiesce() error = %v", err)
		}
		release()
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should keep quiescence blocked by an active close after a no-op re-entry", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			const (
				activeSessionID  = "sess-read-only-active-close"
				activePath       = "active-close.db"
				waitingSessionID = "sess-read-only-waiting-close"
				waitingPath      = "waiting-close.db"
			)
			noOpReentryReturned := make(chan struct{})
			allowActiveClose := make(chan struct{})
			waitingQuiescenceStarted := make(chan struct{})
			waitingQuiescenceReturned := make(chan struct{})
			var pool *ReadOnlyPool
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
					sessionID := owner.SessionID
					switch sessionID {
					case activeSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							if err := pool.CloseExpired(ctx); err != nil {
								return fmt.Errorf("no-op close-expired re-entry: %w", err)
							}
							close(noOpReentryReturned)
							<-allowActiveClose
							return nil
						}}, nil
					case waitingSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(waitingQuiescenceStarted)
							release, err := pool.Quiesce(ctx, testSessionDBOwner(activeSessionID), activePath)
							if err != nil {
								return fmt.Errorf("quiesce active recorder close: %w", err)
							}
							release()
							close(waitingQuiescenceReturned)
							return nil
						}}, nil
					default:
						return nil, fmt.Errorf("unexpected session id %q", sessionID)
					}
				},
			})

			activeLease, err := pool.Open(ctx, testSessionDBOwner(activeSessionID), activePath)
			if err != nil {
				t.Fatalf("Open(active) error = %v", err)
			}
			waitingLease, err := pool.Open(ctx, testSessionDBOwner(waitingSessionID), waitingPath)
			if err != nil {
				t.Fatalf("Open(waiting) error = %v", err)
			}
			if err := activeLease.Close(ctx); err != nil {
				t.Fatalf("Close(active lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)

			expiryResult := make(chan error, 1)
			go func() {
				expiryResult <- pool.CloseExpired(ctx)
			}()
			<-noOpReentryReturned

			if err := waitingLease.Close(ctx); err != nil {
				t.Fatalf("Close(waiting lease) error = %v", err)
			}
			type quiescenceResult struct {
				release func()
				err     error
			}
			waitingResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(waitingSessionID), waitingPath)
				waitingResult <- quiescenceResult{release: release, err: err}
			}()
			<-waitingQuiescenceStarted
			synctest.Wait()
			returnedBeforeActiveClose := false
			select {
			case <-waitingQuiescenceReturned:
				returnedBeforeActiveClose = true
			default:
			}

			close(allowActiveClose)
			if err := <-expiryResult; err != nil {
				t.Fatalf("CloseExpired() error = %v", err)
			}
			result := <-waitingResult
			if result.err != nil {
				t.Fatalf("Quiesce(waiting) error = %v", result.err)
			}
			result.release()
			if returnedBeforeActiveClose {
				t.Fatal("same-session quiescence succeeded before the active recorder close completed")
			}
			if err := pool.Close(ctx); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should fail closed when re-entrant quiescences form a real close cycle", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			const (
				firstSessionID  = "sess-read-only-cycle-first"
				firstPath       = "cycle-first.db"
				secondSessionID = "sess-read-only-cycle-second"
				secondPath      = "cycle-second.db"
			)
			firstCloseStarted := make(chan struct{})
			allowFirstQuiescence := make(chan struct{})
			secondQuiescenceStarted := make(chan struct{})
			firstQuiescenceSucceeded := make(chan struct{})
			secondQuiescenceSucceeded := make(chan struct{})
			var pool *ReadOnlyPool
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
					sessionID := owner.SessionID
					switch sessionID {
					case firstSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(firstCloseStarted)
							<-allowFirstQuiescence
							release, err := pool.Quiesce(ctx, testSessionDBOwner(secondSessionID), secondPath)
							if err != nil {
								return fmt.Errorf("quiesce second close: %w", err)
							}
							release()
							close(firstQuiescenceSucceeded)
							return nil
						}}, nil
					case secondSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(secondQuiescenceStarted)
							release, err := pool.Quiesce(ctx, testSessionDBOwner(firstSessionID), firstPath)
							if err != nil {
								return fmt.Errorf("quiesce first close: %w", err)
							}
							release()
							close(secondQuiescenceSucceeded)
							return nil
						}}, nil
					default:
						return nil, fmt.Errorf("unexpected session id %q", sessionID)
					}
				},
			})

			firstLease, err := pool.Open(ctx, testSessionDBOwner(firstSessionID), firstPath)
			if err != nil {
				t.Fatalf("Open(first) error = %v", err)
			}
			secondLease, err := pool.Open(ctx, testSessionDBOwner(secondSessionID), secondPath)
			if err != nil {
				t.Fatalf("Open(second) error = %v", err)
			}
			if err := firstLease.Close(ctx); err != nil {
				t.Fatalf("Close(first lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)

			firstResult := make(chan error, 1)
			go func() {
				firstResult <- pool.CloseExpired(ctx)
			}()
			<-firstCloseStarted
			if err := secondLease.Close(ctx); err != nil {
				t.Fatalf("Close(second lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)

			secondResult := make(chan error, 1)
			go func() {
				secondResult <- pool.CloseExpired(ctx)
			}()
			<-secondQuiescenceStarted
			synctest.Wait()
			close(allowFirstQuiescence)
			synctest.Wait()

			var firstErr, secondErr error
			firstCompleted := false
			secondCompleted := false
			select {
			case firstErr = <-firstResult:
				firstCompleted = true
			default:
			}
			select {
			case secondErr = <-secondResult:
				secondCompleted = true
			default:
			}
			if !firstCompleted || !secondCompleted {
				cancel()
				synctest.Wait()
				if !firstCompleted {
					firstErr = <-firstResult
				}
				if !secondCompleted {
					secondErr = <-secondResult
				}
				t.Error("re-entrant quiescence cycle required cancellation to complete")
			}
			if !errors.Is(firstErr, errReadOnlyPoolCloseDependencyCycle) {
				t.Errorf("CloseExpired(first) error = %v, want dependency-cycle sentinel", firstErr)
			}
			if !errors.Is(secondErr, errReadOnlyPoolCloseDependencyCycle) {
				t.Errorf("CloseExpired(second) error = %v, want dependency-cycle sentinel", secondErr)
			}
			select {
			case <-firstQuiescenceSucceeded:
				t.Error("first quiescence succeeded while the second recorder close remained active")
			default:
			}
			select {
			case <-secondQuiescenceSucceeded:
				t.Error("second quiescence succeeded while the first recorder close remained active")
			default:
			}
			if err := pool.Close(t.Context()); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should fail a cycle when a close joins an existing quiescence", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			const (
				firstSessionID  = "sess-read-only-joined-cycle-first"
				firstPath       = "joined-cycle-first.db"
				secondSessionID = "sess-read-only-joined-cycle-second"
				secondPath      = "joined-cycle-second.db"
			)
			type quiescenceResult struct {
				release func()
				err     error
			}
			firstCloseStarted := make(chan struct{})
			allowFirstJoin := make(chan struct{})
			secondCloseStarted := make(chan struct{})
			firstJoinResult := make(chan quiescenceResult, 1)
			secondJoinResult := make(chan quiescenceResult, 1)
			firstJoinSucceeded := make(chan struct{})
			secondJoinSucceeded := make(chan struct{})
			var pool *ReadOnlyPool
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
					sessionID := owner.SessionID
					switch sessionID {
					case firstSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(firstCloseStarted)
							<-allowFirstJoin
							release, err := pool.Quiesce(ctx, testSessionDBOwner(secondSessionID), secondPath)
							firstJoinResult <- quiescenceResult{release: release, err: err}
							if err != nil {
								return fmt.Errorf("first close join second quiescence: %w", err)
							}
							close(firstJoinSucceeded)
							release()
							return nil
						}}, nil
					case secondSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(secondCloseStarted)
							release, err := pool.Quiesce(ctx, testSessionDBOwner(firstSessionID), firstPath)
							secondJoinResult <- quiescenceResult{release: release, err: err}
							if err != nil {
								return fmt.Errorf("second close join first quiescence: %w", err)
							}
							close(secondJoinSucceeded)
							release()
							return nil
						}}, nil
					default:
						return nil, fmt.Errorf("unexpected session id %q", sessionID)
					}
				},
			})

			firstLease, err := pool.Open(ctx, testSessionDBOwner(firstSessionID), firstPath)
			if err != nil {
				t.Fatalf("Open(first) error = %v", err)
			}
			secondLease, err := pool.Open(ctx, testSessionDBOwner(secondSessionID), secondPath)
			if err != nil {
				t.Fatalf("Open(second) error = %v", err)
			}
			if err := firstLease.Close(ctx); err != nil {
				t.Fatalf("Close(first lease) error = %v", err)
			}
			if err := secondLease.Close(ctx); err != nil {
				t.Fatalf("Close(second lease) error = %v", err)
			}

			firstExternalResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(firstSessionID), firstPath)
				firstExternalResult <- quiescenceResult{release: release, err: err}
			}()
			<-firstCloseStarted

			secondExternalResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(secondSessionID), secondPath)
				secondExternalResult <- quiescenceResult{release: release, err: err}
			}()
			<-secondCloseStarted
			synctest.Wait()
			close(allowFirstJoin)
			synctest.Wait()

			var firstExternal, secondExternal quiescenceResult
			firstCompleted := false
			secondCompleted := false
			select {
			case firstExternal = <-firstExternalResult:
				firstCompleted = true
			default:
			}
			select {
			case secondExternal = <-secondExternalResult:
				secondCompleted = true
			default:
			}
			if !firstCompleted || !secondCompleted {
				cancel()
				synctest.Wait()
				if !firstCompleted {
					firstExternal = <-firstExternalResult
				}
				if !secondCompleted {
					secondExternal = <-secondExternalResult
				}
				t.Error("joined quiescence cycle required cancellation to complete")
			}

			for name, result := range map[string]quiescenceResult{
				"first external":  firstExternal,
				"second external": secondExternal,
				"first joined":    <-firstJoinResult,
				"second joined":   <-secondJoinResult,
			} {
				if !errors.Is(result.err, errReadOnlyPoolCloseDependencyCycle) {
					t.Errorf("%s Quiesce() error = %v, want dependency-cycle sentinel", name, result.err)
				}
				if result.release != nil {
					t.Errorf("%s Quiesce() release is non-nil after dependency cycle", name)
					result.release()
				}
			}
			select {
			case <-firstJoinSucceeded:
				t.Error("first joined quiescence succeeded during the dependency cycle")
			default:
			}
			select {
			case <-secondJoinSucceeded:
				t.Error("second joined quiescence succeeded during the dependency cycle")
			default:
			}
			if err := pool.Close(t.Context()); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should wait for peer close when joining its own quiescence", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			const (
				sessionID = "sess-read-only-self-joined-peer"
				path      = "self-joined-peer.db"
			)
			type quiescenceResult struct {
				release func()
				err     error
			}
			peerCloseStarted := make(chan struct{})
			allowPeerClose := make(chan struct{})
			selfJoinStarted := make(chan struct{})
			allowSelfCloseReturn := make(chan struct{})
			selfJoinResult := make(chan quiescenceResult, 1)
			var (
				openCount atomic.Int64
				pool      *ReadOnlyPool
			)
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
					if openCount.Add(1) == 1 {
						return &readOnlyPoolTestReader{onClose: func(context.Context) error {
							close(peerCloseStarted)
							<-allowPeerClose
							return nil
						}}, nil
					}
					return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
						close(selfJoinStarted)
						release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
						selfJoinResult <- quiescenceResult{release: release, err: err}
						<-allowSelfCloseReturn
						if err != nil {
							return fmt.Errorf("join own quiescence with peer: %w", err)
						}
						return nil
					}}, nil
				},
			})

			firstLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(first) error = %v", err)
			}
			if err := firstLease.Close(ctx); err != nil {
				t.Fatalf("Close(first lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)
			peerCloseResult := make(chan error, 1)
			go func() {
				peerCloseResult <- pool.CloseExpired(ctx)
			}()
			<-peerCloseStarted

			secondLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(second) error = %v", err)
			}
			if err := secondLease.Close(ctx); err != nil {
				t.Fatalf("Close(second lease) error = %v", err)
			}
			externalResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
				externalResult <- quiescenceResult{release: release, err: err}
			}()
			<-selfJoinStarted
			synctest.Wait()

			var joined quiescenceResult
			returnedBeforePeer := false
			select {
			case joined = <-selfJoinResult:
				returnedBeforePeer = true
			default:
			}
			close(allowPeerClose)
			if err := <-peerCloseResult; err != nil {
				t.Fatalf("CloseExpired(peer) error = %v", err)
			}
			if !returnedBeforePeer {
				joined = <-selfJoinResult
			}
			if joined.err != nil {
				t.Errorf("joined Quiesce() error = %v", joined.err)
			}
			if joined.release == nil {
				t.Error("joined Quiesce() release is nil after peer publication")
			} else {
				joined.release()
			}
			close(allowSelfCloseReturn)

			external := <-externalResult
			if external.err != nil {
				t.Fatalf("external Quiesce() error = %v", external.err)
			}
			if external.release == nil {
				t.Fatal("external Quiesce() release is nil")
			}
			external.release()
			if returnedBeforePeer {
				t.Error("self-joined Quiesce() returned before the peer recorder close published")
			}
			if got, want := openCount.Load(), int64(2); got != want {
				t.Errorf("opener call count = %d, want %d", got, want)
			}
			if err := pool.Close(ctx); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should carry a self-joined quiescence across an active lease and successor close", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			const (
				sessionID = "sess-read-only-self-joined-active-lease"
				path      = "self-joined-active-lease.db"
			)
			type quiescenceResult struct {
				release func()
				err     error
			}
			oldCloseStarted := make(chan struct{})
			allowOldJoin := make(chan struct{})
			newCloseStarted := make(chan struct{})
			allowNewClose := make(chan struct{})
			selfJoinResult := make(chan quiescenceResult, 1)
			var (
				openCount     atomic.Int64
				newCloseCount atomic.Int64
				pool          *ReadOnlyPool
			)
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
					if openCount.Add(1) == 1 {
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(oldCloseStarted)
							<-allowOldJoin
							release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
							selfJoinResult <- quiescenceResult{release: release, err: err}
							if err != nil {
								return fmt.Errorf("join quiescence across active lease: %w", err)
							}
							return nil
						}}, nil
					}
					return &readOnlyPoolTestReader{onClose: func(context.Context) error {
						newCloseCount.Add(1)
						close(newCloseStarted)
						<-allowNewClose
						return nil
					}}, nil
				},
			})

			oldLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(old) error = %v", err)
			}
			if err := oldLease.Close(ctx); err != nil {
				t.Fatalf("Close(old lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)

			oldCloseResult := make(chan error, 1)
			go func() {
				oldCloseResult <- pool.CloseExpired(ctx)
			}()
			<-oldCloseStarted

			activeLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(active) error = %v", err)
			}
			aliasLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(active alias) error = %v", err)
			}
			externalResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
				externalResult <- quiescenceResult{release: release, err: err}
			}()
			synctest.Wait()
			probe, probeErr := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if !errors.Is(probeErr, ErrReadOnlyPoolQuiescing) {
				t.Fatalf("Open(quiescence probe) error = %v, want ErrReadOnlyPoolQuiescing", probeErr)
			}
			if probe != nil {
				t.Fatalf("Open(quiescence probe) lease = %v, want nil", probe)
			}
			waitingCtx, cancelWaiting := context.WithCancel(ctx)
			canceledResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(waitingCtx, testSessionDBOwner(sessionID), path)
				canceledResult <- quiescenceResult{release: release, err: err}
			}()
			synctest.Wait()
			cancelWaiting()
			canceled := <-canceledResult
			if !errors.Is(canceled.err, context.Canceled) {
				t.Errorf("canceled joined Quiesce() error = %v, want context.Canceled", canceled.err)
			}
			if canceled.release != nil {
				t.Error("canceled joined Quiesce() release is non-nil")
				canceled.release()
			}

			close(allowOldJoin)
			synctest.Wait()
			var joined quiescenceResult
			joinedReturned := false
			select {
			case joined = <-selfJoinResult:
				joinedReturned = true
			default:
			}
			returnedBeforeLeaseDrain := joinedReturned
			if err := pool.CloseExpired(ctx); err != nil {
				t.Fatalf("CloseExpired(active responsibility) error = %v", err)
			}

			if err := activeLease.Close(ctx); err != nil {
				t.Fatalf("Close(active lease) error = %v", err)
			}
			synctest.Wait()
			select {
			case <-newCloseStarted:
				t.Fatal("successor recorder close started while an alias lease remained active")
			default:
			}
			select {
			case joined = <-selfJoinResult:
				joinedReturned = true
			default:
			}
			if joinedReturned {
				t.Error("self-joined Quiesce() returned while an alias lease remained active")
			}
			if err := aliasLease.Close(ctx); err != nil {
				t.Fatalf("Close(active alias lease) error = %v", err)
			}
			<-newCloseStarted
			synctest.Wait()
			if !joinedReturned {
				select {
				case joined = <-selfJoinResult:
					joinedReturned = true
				default:
				}
			}
			returnedBeforeSuccessorTerminal := joinedReturned

			close(allowNewClose)
			if !joinedReturned {
				joined = <-selfJoinResult
			}
			if joined.err != nil {
				t.Errorf("self-joined Quiesce() error = %v", joined.err)
			}
			if joined.release == nil {
				t.Error("self-joined Quiesce() release is nil")
			} else {
				joined.release()
			}
			if err := <-oldCloseResult; err != nil {
				t.Errorf("CloseExpired(old) error = %v", err)
			}
			external := <-externalResult
			if external.err != nil {
				t.Errorf("external Quiesce() error = %v", external.err)
			}
			if external.release == nil {
				t.Error("external Quiesce() release is nil")
			} else {
				external.release()
			}
			if returnedBeforeLeaseDrain {
				t.Error("self-joined Quiesce() returned before the active lease drained")
			}
			if returnedBeforeSuccessorTerminal {
				t.Error("self-joined Quiesce() returned before the successor recorder close published")
			}
			if got, want := openCount.Load(), int64(2); got != want {
				t.Errorf("opener call count = %d, want %d", got, want)
			}
			if got, want := newCloseCount.Load(), int64(1); got != want {
				t.Errorf("successor recorder close count = %d, want %d", got, want)
			}
			if err := pool.Close(ctx); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should fail a cycle created by late close materialization without cancellation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			const (
				firstSessionID  = "sess-read-only-late-cycle-first"
				firstPath       = "late-cycle-first.db"
				secondSessionID = "sess-read-only-late-cycle-second"
				secondPath      = "late-cycle-second.db"
			)
			type quiescenceResult struct {
				release func()
				err     error
			}
			firstCloseStarted := make(chan struct{})
			allowFirstJoin := make(chan struct{})
			firstJoinStarted := make(chan struct{})
			secondCloseStarted := make(chan struct{})
			firstJoinResult := make(chan quiescenceResult, 1)
			secondJoinResult := make(chan quiescenceResult, 1)
			firstJoinSucceeded := make(chan struct{})
			secondJoinSucceeded := make(chan struct{})
			var pool *ReadOnlyPool
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
					sessionID := owner.SessionID
					switch sessionID {
					case firstSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(firstCloseStarted)
							<-allowFirstJoin
							close(firstJoinStarted)
							release, err := pool.Quiesce(ctx, testSessionDBOwner(secondSessionID), secondPath)
							firstJoinResult <- quiescenceResult{release: release, err: err}
							if err != nil {
								return fmt.Errorf("first close join second quiescence: %w", err)
							}
							close(firstJoinSucceeded)
							if release != nil {
								release()
							}
							return nil
						}}, nil
					case secondSessionID:
						return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
							close(secondCloseStarted)
							release, err := pool.Quiesce(ctx, testSessionDBOwner(firstSessionID), firstPath)
							secondJoinResult <- quiescenceResult{release: release, err: err}
							if err != nil {
								return fmt.Errorf("second close join first close: %w", err)
							}
							close(secondJoinSucceeded)
							if release != nil {
								release()
							}
							return nil
						}}, nil
					default:
						return nil, fmt.Errorf("unexpected session id %q", sessionID)
					}
				},
			})

			firstLease, err := pool.Open(ctx, testSessionDBOwner(firstSessionID), firstPath)
			if err != nil {
				t.Fatalf("Open(first) error = %v", err)
			}
			if err := firstLease.Close(ctx); err != nil {
				t.Fatalf("Close(first lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)
			firstCloseResult := make(chan error, 1)
			go func() {
				firstCloseResult <- pool.CloseExpired(ctx)
			}()
			<-firstCloseStarted

			activeLease, err := pool.Open(ctx, testSessionDBOwner(secondSessionID), secondPath)
			if err != nil {
				t.Fatalf("Open(second active) error = %v", err)
			}
			secondKey, err := normalizeReadOnlyPoolKey(testSessionDBOwner(secondSessionID), secondPath)
			if err != nil {
				t.Fatalf("normalizeReadOnlyPoolKey(second) error = %v", err)
			}
			// Hold the public Quiesce lifecycle between admission and its idle
			// continuation so CloseExpired deterministically materializes the
			// successor close before the quiescence owner resumes.
			secondStart, joined, err := pool.beginQuiescence(secondKey)
			if err != nil {
				t.Fatalf("beginQuiescence(second) error = %v", err)
			}
			if joined {
				t.Fatal("beginQuiescence(second) joined an unexpected state")
			}
			probe, probeErr := pool.Open(ctx, testSessionDBOwner(secondSessionID), secondPath)
			if !errors.Is(probeErr, ErrReadOnlyPoolQuiescing) {
				t.Fatalf("Open(quiescence probe) error = %v, want ErrReadOnlyPoolQuiescing", probeErr)
			}
			if probe != nil {
				t.Fatalf("Open(quiescence probe) lease = %v, want nil", probe)
			}

			close(allowFirstJoin)
			<-firstJoinStarted
			synctest.Wait()

			if err := activeLease.Close(ctx); err != nil {
				t.Fatalf("Close(second active lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)
			secondCloseResult := make(chan error, 1)
			go func() {
				secondCloseResult <- pool.CloseExpired(ctx)
			}()
			<-secondCloseStarted
			synctest.Wait()

			externalResult := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.closeQuiescedEntry(ctx, secondKey, secondStart)
				externalResult <- quiescenceResult{release: release, err: err}
			}()
			synctest.Wait()

			var (
				firstJoined, secondJoined, external quiescenceResult
				firstCloseErr, secondCloseErr       error
				firstJoinedDone, secondJoinedDone   bool
				externalDone, firstCloseDone        bool
				secondCloseDone                     bool
			)
			select {
			case firstJoined = <-firstJoinResult:
				firstJoinedDone = true
			default:
			}
			select {
			case secondJoined = <-secondJoinResult:
				secondJoinedDone = true
			default:
			}
			select {
			case external = <-externalResult:
				externalDone = true
			default:
			}
			select {
			case firstCloseErr = <-firstCloseResult:
				firstCloseDone = true
			default:
			}
			select {
			case secondCloseErr = <-secondCloseResult:
				secondCloseDone = true
			default:
			}
			if !firstJoinedDone || !secondJoinedDone || !externalDone || !firstCloseDone || !secondCloseDone {
				cancel()
				synctest.Wait()
				if !firstJoinedDone {
					firstJoined = <-firstJoinResult
				}
				if !secondJoinedDone {
					secondJoined = <-secondJoinResult
				}
				if !externalDone {
					external = <-externalResult
				}
				if !firstCloseDone {
					firstCloseErr = <-firstCloseResult
				}
				if !secondCloseDone {
					secondCloseErr = <-secondCloseResult
				}
				t.Error("late-materialization dependency cycle required cancellation to complete")
			}

			for name, result := range map[string]quiescenceResult{
				"first joined":  firstJoined,
				"second joined": secondJoined,
				"external":      external,
			} {
				if !errors.Is(result.err, errReadOnlyPoolCloseDependencyCycle) {
					t.Errorf("%s Quiesce() error = %v, want dependency-cycle sentinel", name, result.err)
				}
				if result.release != nil {
					t.Errorf("%s Quiesce() release is non-nil after dependency cycle", name)
					result.release()
				}
			}
			if !errors.Is(firstCloseErr, errReadOnlyPoolCloseDependencyCycle) {
				t.Errorf("CloseExpired(first) error = %v, want dependency-cycle sentinel", firstCloseErr)
			}
			if !errors.Is(secondCloseErr, errReadOnlyPoolCloseDependencyCycle) {
				t.Errorf("CloseExpired(second) error = %v, want dependency-cycle sentinel", secondCloseErr)
			}
			select {
			case <-firstJoinSucceeded:
				t.Error("first joined quiescence succeeded during the late dependency cycle")
			default:
			}
			select {
			case <-secondJoinSucceeded:
				t.Error("second joined quiescence succeeded during the late dependency cycle")
			default:
			}
			if err := pool.Close(t.Context()); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should retain a terminal close error across idle-to-close responsibility", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			closeErr := errors.New("idle-to-close terminal sentinel")
			const (
				sessionID = "sess-read-only-idle-close-error"
				path      = "idle-close-error.db"
			)
			pool := NewReadOnlyPool(ReadOnlyPoolConfig{
				TTL: time.Second,
				Now: func() time.Time {
					return now
				},
				Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
					return &readOnlyPoolTestReader{onClose: func(context.Context) error {
						return closeErr
					}}, nil
				},
			})

			activeLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(active) error = %v", err)
			}
			key, err := normalizeReadOnlyPoolKey(testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("normalizeReadOnlyPoolKey() error = %v", err)
			}
			// Pause Quiesce at the idle handoff to deterministically prove that a
			// close completed by CloseExpired remains part of its terminal result.
			start, joined, err := pool.beginQuiescence(key)
			if err != nil {
				t.Fatalf("beginQuiescence() error = %v", err)
			}
			if joined {
				t.Fatal("beginQuiescence() joined an unexpected state")
			}
			probe, probeErr := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if !errors.Is(probeErr, ErrReadOnlyPoolQuiescing) {
				t.Fatalf("Open(quiescence probe) error = %v, want ErrReadOnlyPoolQuiescing", probeErr)
			}
			if probe != nil {
				t.Fatalf("Open(quiescence probe) lease = %v, want nil", probe)
			}

			if err := activeLease.Close(ctx); err != nil {
				t.Fatalf("Close(active lease) error = %v", err)
			}
			now = now.Add(2 * time.Second)
			expiredErr := pool.CloseExpired(ctx)
			release, quiescenceErr := pool.closeQuiescedEntry(ctx, key, start)
			if !errors.Is(expiredErr, closeErr) {
				t.Errorf("CloseExpired() error = %v, want idle-to-close terminal sentinel", expiredErr)
			}
			if !errors.Is(quiescenceErr, closeErr) {
				t.Errorf("Quiesce() error = %v, want idle-to-close terminal sentinel", quiescenceErr)
			}
			if release != nil {
				t.Error("Quiesce() release is non-nil after idle-to-close terminal failure")
				release()
			}
			if err := pool.Close(t.Context()); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should quiesce the same session from a rejected opener recorder close", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			const (
				sessionID = "sess-read-only-rejected-opening-quiesce"
				path      = "rejected-opening-quiesce.db"
			)
			openErr := errors.New("opener sentinel")
			closeErr := errors.New("rejected opener close sentinel")
			reentrantQuiescenceReturned := make(chan struct{})
			allowRecorderClose := make(chan struct{})
			var (
				closeCount atomic.Int64
				openCount  atomic.Int64
				pool       *ReadOnlyPool
			)
			pool = NewReadOnlyPool(ReadOnlyPoolConfig{
				Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
					if openCount.Add(1) > 1 {
						return &readOnlyPoolTestReader{}, nil
					}
					return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
						closeCount.Add(1)
						release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
						if err != nil {
							return fmt.Errorf("quiesce rejected opener: %w", err)
						}
						release()
						close(reentrantQuiescenceReturned)
						<-allowRecorderClose
						return closeErr
					}}, openErr
				},
			})

			type openResult struct {
				lease store.EventReadCloser
				err   error
			}
			openResultCh := make(chan openResult, 1)
			go func() {
				lease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
				openResultCh <- openResult{lease: lease, err: err}
			}()
			<-reentrantQuiescenceReturned

			admissionResultCh := make(chan openResult, 1)
			go func() {
				lease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
				admissionResultCh <- openResult{lease: lease, err: err}
			}()
			synctest.Wait()
			var admissionResult openResult
			admissionReturnedWhileActive := false
			select {
			case admissionResult = <-admissionResultCh:
				admissionReturnedWhileActive = true
			default:
			}

			type quiescenceResult struct {
				release func()
				err     error
			}
			quiescenceResultCh := make(chan quiescenceResult, 1)
			go func() {
				release, err := pool.Quiesce(ctx, testSessionDBOwner(sessionID), path)
				quiescenceResultCh <- quiescenceResult{release: release, err: err}
			}()
			synctest.Wait()
			select {
			case result := <-quiescenceResultCh:
				t.Fatalf("joined Quiesce() completed before recorder close publication: %v", result.err)
			default:
			}

			close(allowRecorderClose)
			result := <-quiescenceResultCh
			if !errors.Is(result.err, closeErr) {
				t.Fatalf("joined Quiesce() error = %v, want rejected opener close sentinel", result.err)
			}
			if result.release != nil {
				t.Fatal("joined Quiesce() release is non-nil after close failure")
			}
			if !admissionReturnedWhileActive {
				admissionResult = <-admissionResultCh
				t.Error("Open() remained pending instead of rejecting admission during quiescence")
			}
			if !errors.Is(admissionResult.err, ErrReadOnlyPoolQuiescing) {
				t.Errorf("Open(during close) error = %v, want ErrReadOnlyPoolQuiescing", admissionResult.err)
			}
			if admissionResult.lease != nil {
				t.Errorf("Open(during close) lease = %v, want nil", admissionResult.lease)
				if err := admissionResult.lease.Close(ctx); err != nil {
					t.Errorf("Close(unexpected admission lease) error = %v", err)
				}
			}
			if got, want := openCount.Load(), int64(1); got != want {
				t.Errorf("opener call count before quiescence terminal state = %d, want %d", got, want)
			}
			opened := <-openResultCh
			if !errors.Is(opened.err, openErr) {
				t.Fatalf("Open() error = %v, want opener sentinel", opened.err)
			}
			if !errors.Is(opened.err, closeErr) {
				t.Fatalf("Open() error = %v, want rejected opener close sentinel", opened.err)
			}
			if opened.lease != nil {
				t.Fatalf("Open() lease = %v, want nil", opened.lease)
			}
			if got, want := closeCount.Load(), int64(1); got != want {
				t.Fatalf("recorder close count = %d, want %d", got, want)
			}
			resumedLease, err := pool.Open(ctx, testSessionDBOwner(sessionID), path)
			if err != nil {
				t.Fatalf("Open(after close terminal state) error = %v", err)
			}
			if resumedLease == nil {
				t.Fatal("Open(after close terminal state) lease is nil")
			}
			if err := resumedLease.Close(ctx); err != nil {
				t.Fatalf("Close(resumed lease) error = %v", err)
			}
			if got, want := openCount.Load(), int64(2); got != want {
				t.Fatalf("opener call count after quiescence terminal state = %d, want %d", got, want)
			}
			if err := pool.Close(ctx); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should serialize configured clock callbacks", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			fixedNow := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			var (
				active     int
				concurrent atomic.Bool
				enabled    atomic.Bool
			)
			pool := NewReadOnlyPool(ReadOnlyPoolConfig{
				Now: func() time.Time {
					if !enabled.Load() {
						return fixedNow
					}
					active++
					runtime.Gosched()
					if active > 1 {
						concurrent.Store(true)
					}
					runtime.Gosched()
					active--
					return fixedNow
				},
				Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
					return &readOnlyPoolTestReader{}, nil
				},
			})

			lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-clock"), "clock.db")
			if err != nil {
				t.Fatalf("Open() error = %v", err)
			}
			enabled.Store(true)

			const operationCount = 32
			start := make(chan struct{})
			operationErrors := make(chan error, operationCount)
			var operationWG sync.WaitGroup
			for index := range operationCount {
				operationWG.Go(func() {
					<-start
					if index == 0 {
						operationErrors <- lease.Close(ctx)
						return
					}
					operationErrors <- pool.CloseExpired(ctx)
				})
			}
			close(start)
			operationWG.Wait()
			close(operationErrors)
			for operationErr := range operationErrors {
				if operationErr != nil {
					t.Fatalf("clock-bearing pool operation error = %v", operationErr)
				}
			}
			if concurrent.Load() {
				t.Fatal("configured Now callbacks overlapped")
			}

			enabled.Store(false)
			if err := pool.Close(ctx); err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		})
	})

	t.Run("Should prefer quiescing admission over unrelated expiry cleanup", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
		closeErr := errors.New("expired close sentinel")
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Now: func() time.Time {
				return now
			},
			Open: func(_ context.Context, owner store.SessionDBOwner, _ string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				reader := &readOnlyPoolTestReader{}
				if sessionID == "sess-read-only-expired-precedence" {
					reader.onClose = func(context.Context) error {
						return closeErr
					}
				}
				return reader, nil
			},
		})

		expiredLease, err := pool.Open(
			ctx,
			testSessionDBOwner("sess-read-only-expired-precedence"),
			"expired-precedence.db",
		)

		if err != nil {
			t.Fatalf("Open(expired) error = %v", err)
		}
		if err := expiredLease.Close(ctx); err != nil {
			t.Fatalf("Close(expired lease) error = %v", err)
		}
		now = now.Add(2 * time.Second)

		releaseQuiescence, err := pool.Quiesce(
			ctx,
			testSessionDBOwner("sess-read-only-quiescing-precedence"),
			"quiescing-precedence.db",
		)

		if err != nil {
			t.Fatalf("Quiesce() error = %v", err)
		}
		lease, openErr := pool.Open(
			ctx,
			testSessionDBOwner("sess-read-only-quiescing-precedence"),
			"quiescing-precedence.db",
		)

		if !errors.Is(openErr, ErrReadOnlyPoolQuiescing) {
			t.Fatalf("Open(quiescing) error = %v, want ErrReadOnlyPoolQuiescing", openErr)
		}
		if lease != nil {
			t.Fatalf("Open(quiescing) lease = %v, want nil", lease)
		}
		releaseQuiescence()

		if err := pool.CloseExpired(ctx); !errors.Is(err, closeErr) {
			t.Fatalf("CloseExpired() error = %v, want expired close sentinel", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should cancel a same-session waiter without canceling the reserved opener", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		started := make(chan struct{})
		release := make(chan struct{})
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				close(started)
				select {
				case <-release:
					return &readOnlyPoolTestReader{}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		})

		type openResult struct {
			lease store.EventReadCloser
			err   error
		}
		firstResult := make(chan openResult, 1)
		go func() {
			lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-waiter"), "waiter.db")
			firstResult <- openResult{lease: lease, err: err}
		}()

		select {
		case <-started:
		case <-ctx.Done():
			t.Fatalf("Open(first) did not reach the opener: %v", ctx.Err())
		}

		waitingCtx, cancelWaiting := context.WithCancel(ctx)
		cancelWaiting()
		waitingLease, waitingErr := pool.Open(waitingCtx, testSessionDBOwner("sess-read-only-waiter"), "waiter.db")
		if !errors.Is(waitingErr, context.Canceled) {
			t.Fatalf("Open(waiting) error = %v, want context.Canceled", waitingErr)
		}
		if waitingLease != nil {
			t.Fatalf("Open(waiting) lease = %v, want nil", waitingLease)
		}

		close(release)
		select {
		case result := <-firstResult:
			if result.err != nil {
				t.Fatalf("Open(first) error = %v", result.err)
			}
			if err := result.lease.Close(ctx); err != nil {
				t.Fatalf("Close(first lease) error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("Open(first) did not complete after release: %v", ctx.Err())
		}

		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should cancel the initiating caller without poisoning the shared opener", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		started := make(chan struct{})
		release := make(chan struct{})
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				close(started)
				select {
				case <-release:
					return &readOnlyPoolTestReader{}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		})

		type openResult struct {
			lease store.EventReadCloser
			err   error
		}
		openingCtx, cancelOpening := context.WithCancel(ctx)
		firstResult := make(chan openResult, 1)
		go func() {
			lease, err := pool.Open(
				openingCtx,
				testSessionDBOwner("sess-read-only-initiator"),
				"initiator.db",
			)
			firstResult <- openResult{lease: lease, err: err}
		}()

		select {
		case <-started:
		case <-ctx.Done():
			t.Fatalf("Open(first) did not reach the opener: %v", ctx.Err())
		}
		secondResult := make(chan openResult, 1)
		go func() {
			lease, err := pool.Open(
				ctx,
				testSessionDBOwner("sess-read-only-initiator"),
				"initiator.db",
			)
			secondResult <- openResult{lease: lease, err: err}
		}()
		cancelOpening()
		close(release)

		first := <-firstResult
		if first.err != nil {
			t.Fatalf("Open(first canceled after shared open) error = %v", first.err)
		}
		if first.lease == nil {
			t.Fatal("Open(first canceled after shared open) lease = nil, want completed recorder")
		}
		if err := first.lease.Close(ctx); err != nil {
			t.Fatalf("Close(first lease) error = %v", err)
		}

		select {
		case second := <-secondResult:
			if second.err != nil {
				t.Fatalf("Open(second) error = %v", second.err)
			}
			if second.lease == nil {
				t.Fatal("Open(second) lease = nil, want shared recorder")
			}
			if err := second.lease.Close(ctx); err != nil {
				t.Fatalf("Close(second lease) error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("Open(second) did not claim the shared opener: %v", ctx.Err())
		}

		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
	})

	t.Run("Should claim a completed opener even when its caller is canceled", func(t *testing.T) {
		t.Parallel()

		closeCtx := testutil.Context(t)
		for iteration := range 32 {
			openCtx, cancelOpen := context.WithCancel(t.Context())
			var closeCount atomic.Int64
			pool := NewReadOnlyPool(ReadOnlyPoolConfig{
				Open: func(
					context.Context,
					store.SessionDBOwner,
					string,
				) (store.EventReadCloser, error) {
					cancelOpen()
					return &readOnlyPoolTestReader{onClose: func(context.Context) error {
						closeCount.Add(1)
						return nil
					}}, nil
				},
			})

			lease, err := pool.Open(
				openCtx,
				testSessionDBOwner(fmt.Sprintf("sess-read-only-completed-cancel-%d", iteration)),
				fmt.Sprintf("completed-cancel-%d.db", iteration),
			)
			if err != nil {
				t.Fatalf("Open(iteration %d) error = %v, want completed recorder", iteration, err)
			}
			if lease == nil {
				t.Fatalf("Open(iteration %d) lease = nil, want completed recorder", iteration)
			}
			if err := lease.Close(closeCtx); err != nil {
				t.Fatalf("Close(lease iteration %d) error = %v", iteration, err)
			}
			if err := pool.Close(closeCtx); err != nil {
				t.Fatalf("Close(pool iteration %d) error = %v", iteration, err)
			}
			if got := closeCount.Load(); got != 1 {
				t.Fatalf("close count iteration %d = %d, want 1", iteration, got)
			}
		}
	})

	t.Run("Should close an in-flight opener exactly once before completing shutdown", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)

		started := make(chan struct{})
		release := make(chan struct{})
		var (
			closeCount atomic.Int64
			pool       *ReadOnlyPool
		)
		pool = NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				if sessionID != "sess-read-only-shutdown-open" {
					return &readOnlyPoolTestReader{}, nil
				}
				close(started)
				select {
				case <-release:
					return &readOnlyPoolTestReader{onClose: func(ctx context.Context) error {
						closeCount.Add(1)
						return pool.Close(ctx)
					}}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		})

		type openResult struct {
			lease store.EventReadCloser
			err   error
		}
		openResultCh := make(chan openResult, 1)
		go func() {
			lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-shutdown-open"), "shutdown-open.db")
			openResultCh <- openResult{lease: lease, err: err}
		}()

		select {
		case <-started:
		case <-ctx.Done():
			t.Fatalf("Open(in-flight) did not reach the opener: %v", ctx.Err())
		}

		closeResult := make(chan error, 1)
		go func() {
			closeResult <- pool.Close(ctx)
		}()

		for {
			probe, probeErr := pool.Open(ctx, testSessionDBOwner("sess-read-only-shutdown-probe"), "shutdown-probe.db")
			if errors.Is(probeErr, errReadOnlyPoolClosed) {
				break
			}
			if probeErr != nil {
				t.Fatalf("Open(shutdown probe) error = %v", probeErr)
			}
			if err := probe.Close(ctx); err != nil {
				t.Fatalf("Close(shutdown probe) error = %v", err)
			}
			runtime.Gosched()
		}

		close(release)
		select {
		case err := <-closeResult:
			if err != nil {
				t.Fatalf("Close(pool) error = %v", err)
			}
		case <-ctx.Done():
			t.Fatalf("Close(pool) did not wait for the in-flight opener: %v", ctx.Err())
		}
		select {
		case result := <-openResultCh:
			if !errors.Is(result.err, errReadOnlyPoolClosed) {
				t.Fatalf("Open(in-flight) error = %v, want errReadOnlyPoolClosed", result.err)
			}
			if result.lease != nil {
				t.Fatalf("Open(in-flight) lease = %v, want nil", result.lease)
			}
		case <-ctx.Done():
			t.Fatalf("Open(in-flight) did not return after shutdown: %v", ctx.Err())
		}
		if got, want := closeCount.Load(), int64(1); got != want {
			t.Fatalf("in-flight recorder close count = %d, want %d", got, want)
		}
	})

	t.Run("Should retain close error identity across repeated shutdown calls", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		closeErr := errors.New("close sentinel")
		var closeCount atomic.Int64
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			Open: func(context.Context, store.SessionDBOwner, string) (store.EventReadCloser, error) {
				return &readOnlyPoolTestReader{onClose: func(context.Context) error {
					closeCount.Add(1)
					return closeErr
				}}, nil
			},
		})

		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-close-error"), "close-error.db")
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}

		firstCloseErr := pool.Close(ctx)
		if !errors.Is(firstCloseErr, closeErr) {
			t.Fatalf("Close(first) error = %v, want close sentinel", firstCloseErr)
		}
		secondCloseErr := pool.Close(ctx)
		if !errors.Is(secondCloseErr, closeErr) {
			t.Fatalf("Close(second) error = %v, want close sentinel", secondCloseErr)
		}
		if got, want := closeCount.Load(), int64(1); got != want {
			t.Fatalf("recorder close count = %d, want %d", got, want)
		}
	})

	t.Run("Should reuse same-session read-only handles until TTL expiry", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-read-only-pool"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		for index := range 3 {
			if err := writer.Record(ctx, SessionEvent{
				TurnID:    fmt.Sprintf("turn-%d", index),
				Type:      "agent_message",
				AgentName: "coder",
				Content:   fmt.Sprintf(`{"text":"message-%d"}`, index),
			}); err != nil {
				t.Fatalf("Record(%d) error = %v", index, err)
			}
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}

		var (
			openCount  atomic.Int64
			closeCount atomic.Int64
			clockMu    sync.Mutex
			now        = time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
		)
		currentTime := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		advanceTime := func(delta time.Duration) {
			clockMu.Lock()
			defer clockMu.Unlock()
			now = now.Add(delta)
		}
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Now: currentTime,
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				sessionID := owner.SessionID
				openCount.Add(1)
				reader, err := OpenSessionDBReadOnly(ctx, testSessionDBOwner(sessionID), path)
				if err != nil {
					return nil, err
				}
				return &closeCountingReader{
					EventReadCloser: reader,
					onClose: func() {
						closeCount.Add(1)
					},
				}, nil
			},
		})
		t.Cleanup(func() {
			if err := pool.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(pool cleanup) error = %v", err)
			}
		})

		const readerCount = 8
		var readersWG sync.WaitGroup
		errCh := make(chan error, readerCount)
		for range readerCount {
			readersWG.Go(func() {
				lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool"), path)
				if err != nil {
					errCh <- fmt.Errorf("Open(pool): %w", err)
					return
				}
				events, err := lease.Query(ctx, EventQuery{Limit: 2})
				if err != nil {
					errCh <- fmt.Errorf("Query(pool): %w", err)
					return
				}
				if got, want := len(events), 2; got != want {
					errCh <- fmt.Errorf("len(events) = %d, want %d", got, want)
					return
				}
				if err := lease.Close(ctx); err != nil {
					errCh <- fmt.Errorf("Close(lease): %w", err)
					return
				}
			})
		}
		readersWG.Wait()
		close(errCh)
		for err := range errCh {
			if err != nil {
				t.Fatal(err)
			}
		}
		if got, want := openCount.Load(), int64(1); got != want {
			t.Fatalf("read-only open count after concurrent reads = %d, want %d", got, want)
		}
		if got, want := closeCount.Load(), int64(0); got != want {
			t.Fatalf("underlying close count before TTL = %d, want %d", got, want)
		}

		advanceTime(2 * time.Second)
		if err := pool.CloseExpired(ctx); err != nil {
			t.Fatalf("CloseExpired() error = %v", err)
		}
		if got, want := closeCount.Load(), int64(1); got != want {
			t.Fatalf("underlying close count after TTL = %d, want %d", got, want)
		}

		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool"), path)
		if err != nil {
			t.Fatalf("Open(pool after TTL) error = %v", err)
		}
		if got, want := openCount.Load(), int64(2); got != want {
			t.Fatalf("read-only open count after TTL = %d, want %d", got, want)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease after TTL) error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
		if got, want := closeCount.Load(), int64(2); got != want {
			t.Fatalf("underlying close count after pool close = %d, want %d", got, want)
		}
	})

	t.Run("Should refuse another session without reusing the owner entry", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-read-only-pool-a"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		if err := writer.Record(ctx, SessionEvent{
			TurnID:    "turn-1",
			Type:      "agent_message",
			AgentName: "coder",
			Content:   `{"text":"message"}`,
		}); err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}

		var (
			openCount  atomic.Int64
			closeCount atomic.Int64
		)
		pool := NewReadOnlyPool(ReadOnlyPoolConfig{
			TTL: time.Second,
			Open: func(ctx context.Context, owner store.SessionDBOwner, path string) (store.EventReadCloser, error) {
				openCount.Add(1)
				reader, err := OpenSessionDBReadOnly(ctx, owner, path)
				if err != nil {
					return nil, err
				}
				return &closeCountingReader{
					EventReadCloser: reader,
					onClose: func() {
						closeCount.Add(1)
					},
				}, nil
			},
		})
		t.Cleanup(func() {
			if err := pool.Close(testutil.Context(t)); err != nil {
				t.Fatalf("Close(pool cleanup) error = %v", err)
			}
		})

		first, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool-a"), path)
		if err != nil {
			t.Fatalf("Open(first) error = %v", err)
		}
		second, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool-b"), path)
		if !errors.Is(err, ErrSessionDBOwnerMismatch) {
			t.Fatalf("Open(second) error = %v, want ErrSessionDBOwnerMismatch", err)
		}
		if second != nil {
			t.Fatal("Open(second) reader = non-nil, want refusal")
		}
		if got, want := openCount.Load(), int64(2); got != want {
			t.Fatalf("read-only open count for distinct sessions = %d, want %d", got, want)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first lease) error = %v", err)
		}
		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
		if got, want := closeCount.Load(), int64(1); got != want {
			t.Fatalf("underlying close count = %d, want %d", got, want)
		}
	})

	t.Run("Should unblock in-flight quiescence when the pool closes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		writer, err := OpenSessionDB(ctx, testSessionDBOwner("sess-read-only-pool-shutdown"), path)
		if err != nil {
			t.Fatalf("OpenSessionDB() error = %v", err)
		}
		if err := writer.Close(ctx); err != nil {
			t.Fatalf("Close(writer) error = %v", err)
		}

		pool := NewReadOnlyPool(ReadOnlyPoolConfig{})
		lease, err := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool-shutdown"), path)
		if err != nil {
			t.Fatalf("Open(pool) error = %v", err)
		}
		quiesceDone := make(chan error, 1)
		go func() {
			_, quiesceErr := pool.Quiesce(ctx, testSessionDBOwner("sess-read-only-pool-shutdown"), path)
			quiesceDone <- quiesceErr
		}()

		for {
			probe, openErr := pool.Open(ctx, testSessionDBOwner("sess-read-only-pool-shutdown"), path)
			if errors.Is(openErr, ErrReadOnlyPoolQuiescing) {
				break
			}
			if openErr != nil {
				t.Fatalf("Open(quiescence probe) error = %v", openErr)
			}
			if closeErr := probe.Close(ctx); closeErr != nil {
				t.Fatalf("Close(quiescence probe) error = %v", closeErr)
			}
			runtime.Gosched()
		}

		if err := pool.Close(ctx); err != nil {
			t.Fatalf("Close(pool) error = %v", err)
		}
		if err := lease.Close(ctx); err != nil {
			t.Fatalf("Close(lease) error = %v", err)
		}
		select {
		case quiesceErr := <-quiesceDone:
			if !errors.Is(quiesceErr, errReadOnlyPoolClosed) {
				t.Fatalf("Quiesce() error = %v, want errReadOnlyPoolClosed", quiesceErr)
			}
		case <-ctx.Done():
			t.Fatalf("Quiesce() did not return after pool close: %v", ctx.Err())
		}
	})
}

type closeCountingReader struct {
	store.EventReadCloser
	onClose func()
	once    sync.Once
}

func (r *closeCountingReader) Close(ctx context.Context) error {
	err := r.EventReadCloser.Close(ctx)
	r.once.Do(func() {
		if r.onClose != nil {
			r.onClose()
		}
	})
	return err
}

type readOnlyPoolTestReader struct {
	onClose func(context.Context) error
}

type readOnlyPoolTestContextKey struct{}

var _ store.EventReadCloser = (*readOnlyPoolTestReader)(nil)
var _ store.ConversationRewindReader = (*readOnlyPoolTestReader)(nil)

func (r *readOnlyPoolTestReader) Query(
	context.Context,
	store.EventQuery,
) ([]store.SessionEvent, error) {
	return nil, nil
}

func (*readOnlyPoolTestReader) MaxEventSequence(context.Context) (int64, error) {
	return 0, nil
}

func (*readOnlyPoolTestReader) QueryEventMetadata(context.Context, store.EventQuery) ([]store.EventMetadata, error) {
	return nil, nil
}

func (r *readOnlyPoolTestReader) History(
	context.Context,
	store.EventQuery,
) ([]store.TurnHistory, error) {
	return nil, nil
}

func (*readOnlyPoolTestReader) ListTokenUsage(context.Context) ([]store.TokenUsage, error) {
	return nil, nil
}

func (*readOnlyPoolTestReader) ConversationRewindTarget(
	_ context.Context,
	messageID string,
) (store.ConversationRewindTarget, error) {
	return store.ConversationRewindTarget{MessageID: messageID}, nil
}

func (*readOnlyPoolTestReader) ConversationRewindState(
	context.Context,
) (store.ConversationRewindState, bool, error) {
	return store.ConversationRewindState{}, false, nil
}

func (*readOnlyPoolTestReader) ConversationRewindReceipt(
	context.Context,
	string,
	string,
) (store.ConversationRewindResult, bool, error) {
	return store.ConversationRewindResult{}, false, nil
}

func (r *readOnlyPoolTestReader) Close(ctx context.Context) error {
	if r.onClose != nil {
		return r.onClose(ctx)
	}
	return nil
}

// Invariant: legacy compaction restores only its own spans and invalidates covered rewind baselines.
// Owner: session SQLite migrations; canonical suite: session_db_integration_test.go.
func TestSessionDBUnarchiveCompactionSpans(t *testing.T) {
	t.Parallel()

	// Invariant: archived projections reproduce original routing, completion, identities, and text across ordered context.
	for _, tc := range []struct {
		name                string
		events              []acp.AgentEvent
		entries             int
		originalUpdated     int64
		continuationKey     string
		continuationUpdated int64
		firedBeforeArchive  bool
	}{
		{
			name:    "Should ignore a failed fired attempt before a late routed result and successful archive",
			entries: 4, originalUpdated: 6, firedBeforeArchive: true,
			events: []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, TurnID: "original", Text: "Original question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "original", Text: "Original answer"},
				{Type: acp.EventTypeToolCall, TurnID: "original", ToolCallID: "late-tool", Title: "Read"},
				{Type: acp.EventTypeDone, TurnID: "original"},
				{Type: "session.compaction_fired", TurnID: "failed", Raw: json.RawMessage(`{"from_sequence":1,"to_sequence":4}`)},
				{Type: acp.EventTypeToolResult, TurnID: "original", ToolCallID: "late-tool", Text: "Late output"},
				{Type: acp.EventTypeDone, TurnID: "failed"},
			},
		},
		{
			name:    "Should restore completed text across a late tool result after an intervening system boundary",
			entries: 4, originalUpdated: 6, continuationKey: "g0:s5", continuationUpdated: 7,
			events: []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, TurnID: "original", Text: "Original question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "original", Text: "Original answer"},
				{Type: acp.EventTypeToolCall, TurnID: "original", ToolCallID: "late-tool", Title: "Read"},
				{Type: acp.EventTypeSyntheticReentry, TurnID: "continuation", Text: "System continuation"},
				{Type: acp.EventTypeAgentMessage, TurnID: "continuation", Text: "Continued answer"},
				{Type: acp.EventTypeToolResult, TurnID: "original", ToolCallID: "late-tool", Text: "Late output"},
				{Type: acp.EventTypeDone, TurnID: "continuation"},
			},
		},
		{
			name:    "Should preserve interleaved ordinary chunks and both terminal turns after a prior tool call",
			entries: 4, originalUpdated: 9, continuationKey: "g0:s5", continuationUpdated: 8,
			events: []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, TurnID: "original", Text: "Original question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "original", Text: "Original answer"},
				{Type: acp.EventTypeToolCall, TurnID: "original", ToolCallID: "late-tool", Title: "Read"},
				{Type: acp.EventTypeSyntheticReentry, TurnID: "continuation", Text: "System continuation"},
				{Type: acp.EventTypeAgentMessage, TurnID: "continuation", Text: "Continued answer"},
				{Type: acp.EventTypeToolResult, TurnID: "original", ToolCallID: "late-tool", Text: "Late output"},
				{Type: acp.EventTypeAgentMessage, TurnID: "continuation", Text: " and ordinary chunk"},
				{Type: acp.EventTypeDone, TurnID: "continuation"},
				{Type: acp.EventTypeDone, TurnID: "original"},
			},
		},
		{
			name:    "Should find a completion boundary beyond multiple unrelated following events",
			entries: 6, originalUpdated: 8, continuationKey: "g0:s6", continuationUpdated: 9,
			events: []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, TurnID: "original", Text: "Original question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "original", Text: "Original answer"},
				{Type: acp.EventTypeToolCall, TurnID: "original", ToolCallID: "late-tool", Title: "Read"},
				{Type: acp.EventTypeDone, TurnID: "original"},
				{Type: acp.EventTypeUserMessage, TurnID: "continuation", Text: "Continued question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "continuation", Text: "Continued answer"},
				{Type: acp.EventTypeToolResult, TurnID: "original", ToolCallID: "late-tool", Text: "Late output"},
				{Type: acp.EventTypeDone, TurnID: "original"},
				{Type: acp.EventTypeUserMessage, TurnID: "final", Text: "Final question"},
				{Type: acp.EventTypeAgentMessage, TurnID: "final", Text: "Final answer"},
				{Type: acp.EventTypeDone, TurnID: "final"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			prefix, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			registerTestSQLDBCleanup(t, "interleaved compaction prefix", prefix)
			if err := store.Apply(
				ctx,
				prefix,
				sessionMigrationPrefixBefore(t, "00009_unarchive_compaction_spans.sql"),
			); err != nil {
				t.Fatal(err)
			}
			owner := testSessionDBOwner("sess-interleaved-compaction-upgrade")
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
				owner.SessionID,
				owner.WorkspaceID,
			); err != nil {
				t.Fatal(err)
			}
			if err := initializeTranscriptProjectionState(ctx, prefix); err != nil {
				t.Fatal(err)
			}
			at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
			previous := &SessionDB{db: prefix, readDB: prefix, owner: owner, now: func() time.Time { return at }}
			var input []SessionEvent
			for _, event := range tc.events {
				input = append(input, canonicalStoreEvent(t, event, "coder"))
			}
			persisted := writeInlineTranscriptFixture(t, previous, input)
			if len(persisted) != len(tc.events) {
				t.Fatalf("previous ledger=%#v", persisted)
			}
			if tc.firedBeforeArchive {
				fired := canonicalStoreEvent(t, acp.AgentEvent{
					Type: "session.compaction_fired", TurnID: "successful",
					Raw: json.RawMessage(`{"from_sequence":1,"to_sequence":7}`),
				}, "coder")
				persisted := writeInlineTranscriptFixture(t, previous, []SessionEvent{fired})
				if len(persisted) != 1 || persisted[0].Sequence != 8 {
					t.Fatalf("successful fired ledger=%#v", persisted)
				}
			}
			before := readInlineTranscriptFixture(t, prefix)
			if len(before.Entries) != tc.entries {
				t.Fatalf("previous page=%#v", before)
			}
			identities := make(map[string]transcript.EntryIdentity, len(before.Entries))
			for _, entry := range before.Entries {
				key := fmt.Sprintf("g0:s%d", entry.StartSequence)
				identity, found, err := (projectionSQLResolver{db: prefix}).EntryIdentity(ctx, key)
				if err != nil || !found ||
					(!identity.Complete && !(tc.firedBeforeArchive && entry.StartSequence == 8)) {
					t.Fatalf("previous identity=%#v/%v/%v", identity, found, err)
				}
				identities[key] = identity
			}
			original, found, err := (projectionSQLResolver{db: prefix}).ToolEntryIdentity(ctx, "late-tool")
			if err != nil || !found || original.Key != "g0:s2" || original.UpdatedSequence != tc.originalUpdated {
				t.Fatalf("original identity=%#v/%v/%v", original, found, err)
			}
			if identity := identities[tc.continuationKey]; tc.continuationKey != "" &&
				identity.UpdatedSequence != tc.continuationUpdated {
				t.Fatalf("continuation identity=%#v", identity)
			}
			if _, err := previous.writeArchiveEvents(
				ctx,
				store.EventArchiveRequest{FromSequence: 1, ToSequence: int64(len(tc.events))},
			); err != nil {
				t.Fatal(err)
			}
			archived := readInlineTranscriptFixture(t, prefix)
			remaining := 0
			if tc.firedBeforeArchive {
				remaining = 1
			}
			if len(archived.Entries) != remaining || archived.Generation != 1 {
				t.Fatalf("actual archive page=%#v", archived)
			}
			if !tc.firedBeforeArchive {
				fired := fmt.Sprintf(`{"raw":{"from_sequence":1,"to_sequence":%d}}`, len(tc.events))
				if _, err := prefix.ExecContext(
					ctx,
					`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp) VALUES (?,'legacy-fired','original','session.compaction_fired','coder',?,?)`,
					len(tc.events)+1,
					fired,
					store.FormatTimestamp(at),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := prefix.Close(); err != nil {
				t.Fatal(err)
			}
			for attempt := range 2 {
				reopened, err := OpenSessionDB(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 20})
				if err != nil || len(page.Entries) != tc.entries || page.Generation != 2 {
					t.Fatalf("open %d page=%#v/%v", attempt, page, err)
				}
				for i, entry := range page.Entries {
					key := fmt.Sprintf("g0:s%d", entry.StartSequence)
					identity, found, err := (projectionSQLResolver{db: reopened.db}).EntryIdentity(ctx, key)
					if err != nil || !found || identity != identities[key] {
						t.Fatalf(
							"open %d restored identity=%#v/%v/%v want=%#v",
							attempt,
							identity,
							found,
							err,
							identities[key],
						)
					}
					prior := before.Entries[i]
					if entry.Message.ID != prior.Message.ID || entry.StartSequence != prior.StartSequence ||
						entry.Sequence != prior.Sequence ||
						transcript.UIMessageText(entry.Message) != transcript.UIMessageText(prior.Message) {
						t.Fatalf("changed entry open %d entry=%#v original=%#v", attempt, entry, prior)
					}
					if len(entry.Message.Parts) != len(prior.Message.Parts) {
						t.Fatalf(
							"open %d restored parts=%#v want=%#v",
							attempt,
							entry.Message.Parts,
							prior.Message.Parts,
						)
					}
					for index, part := range entry.Message.Parts {
						if part.Type == "text" && part.State != prior.Message.Parts[index].State {
							t.Fatalf(
								"open %d restored text state=%q want=%q",
								attempt,
								part.State,
								prior.Message.Parts[index].State,
							)
						}
					}
				}
				identity, found, err := (projectionSQLResolver{db: reopened.db}).ToolEntryIdentity(ctx, "late-tool")
				if err != nil || !found || identity != original {
					t.Fatalf("open %d restored route=%#v/%v/%v want=%#v", attempt, identity, found, err, original)
				}
				if err := reopened.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}

	// Invariant: entries archived by different successful compactions restore from one ordered replay with their original identities.
	t.Run("Should restore entries archived by separate compactions with distinct cutoffs", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		prefix, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		registerTestSQLDBCleanup(t, "separate compaction prefix", prefix)
		if err := store.Apply(
			ctx,
			prefix,
			sessionMigrationPrefixBefore(t, "00009_unarchive_compaction_spans.sql"),
		); err != nil {
			t.Fatal(err)
		}
		owner := testSessionDBOwner("sess-separate-compaction-upgrade")
		if _, err := prefix.ExecContext(
			ctx,
			`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
			owner.SessionID,
			owner.WorkspaceID,
		); err != nil {
			t.Fatal(err)
		}
		if err := initializeTranscriptProjectionState(ctx, prefix); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
		previous := &SessionDB{db: prefix, readDB: prefix, owner: owner, now: func() time.Time { return at }}
		write := func(events ...acp.AgentEvent) {
			t.Helper()
			input := make([]SessionEvent, 0, len(events))
			for _, event := range events {
				input = append(input, canonicalStoreEvent(t, event, "coder"))
			}
			writeInlineTranscriptFixture(t, previous, input)
		}
		write(
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "first", Text: "First question"},
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "first", Text: "First answer"},
			acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "first"},
			acp.AgentEvent{Type: "session.compaction_fired", TurnID: "first-compaction",
				Raw: json.RawMessage(`{"from_sequence":1,"to_sequence":3}`)},
			acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "second", Text: "Second question"},
			acp.AgentEvent{Type: acp.EventTypeAgentMessage, TurnID: "second", Text: "Second answer"},
			acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "second"},
		)
		before := readInlineTranscriptFixture(t, prefix)
		identities := make(map[string]transcript.EntryIdentity, len(before.Entries))
		for _, entry := range before.Entries {
			key := fmt.Sprintf("g0:s%d", entry.StartSequence)
			identity, found, err := (projectionSQLResolver{db: prefix}).EntryIdentity(ctx, key)
			if err != nil || !found {
				t.Fatalf("previous identity %q=%#v/%v/%v", key, identity, found, err)
			}
			identities[key] = identity
		}
		for _, archive := range []store.EventArchiveRequest{
			{FromSequence: 1, ToSequence: 3},
			{FromSequence: 5, ToSequence: 7},
		} {
			if _, err := previous.writeArchiveEvents(ctx, archive); err != nil {
				t.Fatal(err)
			}
		}
		archived := readInlineTranscriptFixture(t, prefix)
		for _, entry := range archived.Entries {
			if _, tracked := identities[fmt.Sprintf("g0:s%d", entry.StartSequence)]; tracked &&
				entry.StartSequence != 4 {
				t.Fatalf("archived page still projects %#v", entry)
			}
		}
		write(acp.AgentEvent{Type: "session.compaction_fired", TurnID: "second-compaction",
			Raw: json.RawMessage(`{"from_sequence":5,"to_sequence":7}`)})
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		for attempt := range 2 {
			reopened, err := OpenSessionDB(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 20})
			if err != nil {
				t.Fatal(err)
			}
			restored := 0
			for _, entry := range page.Entries {
				key := fmt.Sprintf("g0:s%d", entry.StartSequence)
				want, tracked := identities[key]
				if !tracked {
					continue
				}
				restored++
				identity, found, err := (projectionSQLResolver{db: reopened.db}).EntryIdentity(ctx, key)
				if err != nil || !found || identity != want {
					t.Fatalf(
						"open %d restored identity %q=%#v/%v/%v want=%#v",
						attempt,
						key,
						identity,
						found,
						err,
						want,
					)
				}
			}
			if restored != len(identities) {
				t.Fatalf("open %d restored %d of %d entries: %#v", attempt, restored, len(identities), page.Entries)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})

	// Invariant: previously projected and physically cut entries regain navigation and routes without changing live identities.
	t.Run("Should restore real archived projections and tool routes with stable rewind exclusions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), SessionDatabaseName)
		prefix, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		registerTestSQLDBCleanup(t, "projected compaction prefix", prefix)
		if err := store.Apply(
			ctx,
			prefix,
			sessionMigrationPrefixBefore(t, "00009_unarchive_compaction_spans.sql"),
		); err != nil {
			t.Fatal(err)
		}
		owner := testSessionDBOwner("sess-projected-compaction-upgrade")
		if _, err := prefix.ExecContext(
			ctx,
			`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
			owner.SessionID,
			owner.WorkspaceID,
		); err != nil {
			t.Fatal(err)
		}
		if err := initializeTranscriptProjectionState(ctx, prefix); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
		previous := &SessionDB{db: prefix, readDB: prefix, owner: owner, now: func() time.Time { return at }}
		var input []SessionEvent
		for _, event := range []acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, TurnID: "old", Text: "Recover the historic guide"},
			{Type: acp.EventTypeAgentMessage, TurnID: "old", Text: "Historic answer"},
			{Type: acp.EventTypeToolCall, TurnID: "old", ToolCallID: "historic-tool", Title: "Read"},
			{Type: acp.EventTypeToolResult, TurnID: "old", ToolCallID: "historic-tool", Text: "Historic tool output"},
			{Type: acp.EventTypeDone, TurnID: "old"},
			{Type: acp.EventTypeUserMessage, TurnID: "middle", Text: "Retain middle question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "middle", Text: "Middle answer"},
			{Type: acp.EventTypeToolCall, TurnID: "middle", ToolCallID: "historic-tool", Title: "Read again"},
			{Type: acp.EventTypeUserMessage, TurnID: "rewound", Text: "Excluded rewind question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "rewound", Text: "Excluded rewind answer"},
			{Type: acp.EventTypeDone, TurnID: "rewound"},
			{Type: acp.EventTypeUserMessage, TurnID: "live", Text: "Current question"},
			{Type: acp.EventTypeAgentMessage, TurnID: "live", Text: "Current live answer"},
		} {
			input = append(input, canonicalStoreEvent(t, event, "coder"))
		}
		writeInlineTranscriptFixture(t, previous, input)
		before := readInlineTranscriptFixture(t, prefix)
		if len(before.Entries) != 8 {
			t.Fatalf("previous page=%#v", before)
		}
		oldIdentity, found, err := (projectionSQLResolver{db: prefix}).ToolEntryIdentity(ctx, "historic-tool")
		if err != nil || !found {
			t.Fatalf("previous route=%#v/%v/%v", oldIdentity, found, err)
		}
		// This is the actual previous compactor's archive path, including entry/route deletion and generation advancement.
		for _, cut := range []store.EventArchiveRequest{{FromSequence: 1, ToSequence: 8}, {FromSequence: 9, ToSequence: 11}} {
			if _, err := previous.writeArchiveEvents(ctx, cut); err != nil {
				t.Fatal(err)
			}
		}
		cut := readInlineTranscriptFixture(t, prefix)
		if len(cut.Entries) != 2 || cut.Generation != 2 {
			t.Fatalf("actual archive page=%#v", cut)
		}
		if _, found, err := (projectionSQLResolver{db: prefix}).ToolEntryIdentity(
			ctx,
			"historic-tool",
		); err != nil ||
			found {
			t.Fatalf("archived route found=%v/%v", found, err)
		}
		if _, err := prefix.ExecContext(
			ctx,
			`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp) VALUES (14,'legacy-fired','old','session.compaction_fired','coder',?,?)`,
			`{"raw":{"from_sequence":1,"to_sequence":11}}`,
			store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := prefix.ExecContext(
			ctx,
			`INSERT INTO conversation_rewind_receipts (idempotency_key,request_hash,target_message_id,archived_from_sequence,archived_to_sequence,archived_event_count,generation,max_sequence,transcript_epoch,draft_text,created_at) VALUES ('rewind','hash',?,9,11,3,2,13,1,'draft',?)`,
			before.Entries[4].Message.ID,
			store.FormatTimestamp(at),
		); err != nil {
			t.Fatal(err)
		}
		if err := prefix.Close(); err != nil {
			t.Fatal(err)
		}
		// Apply SQL first as a migration-only owner would; the reader upgrade must repair the still-missing projection too.
		fixture, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Apply(ctx, fixture, MigrationStream()); err != nil {
			t.Fatal(err)
		}
		if err := fixture.Close(); err != nil {
			t.Fatal(err)
		}
		for attempt := range 2 {
			reopened, err := OpenSessionDBReadOnlyWithProjectionUpgrade(ctx, owner, path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := reopened.TranscriptPage(ctx, transcript.PageQuery{Limit: 20})
			if err != nil || len(page.Entries) != 6 || page.Generation != 3 {
				t.Fatalf("open %d restored page=%#v/%v", attempt, page, err)
			}
			for i, original := range []int{0, 1, 2, 3, 6, 7} {
				if page.Entries[i].Message.ID != before.Entries[original].Message.ID ||
					page.Entries[i].StartSequence != before.Entries[original].StartSequence ||
					page.Entries[i].Sequence != before.Entries[original].Sequence {
					t.Fatalf(
						"changed identity open %d entry=%#v original=%#v",
						attempt,
						page.Entries[i],
						before.Entries[original],
					)
				}
			}
			matches, err := reopened.TranscriptSearch(ctx, transcript.SearchQuery{Query: "Historic answer"})
			if err != nil || len(matches.Matches) != 1 || matches.Matches[0].Sequence != 2 {
				t.Fatalf("restored search=%#v/%v", matches, err)
			}
			outline, err := reopened.TranscriptOutline(ctx)
			if err != nil || len(outline.Entries) != 3 {
				t.Fatalf("restored outline=%#v/%v", outline, err)
			}
			anchor, err := reopened.TranscriptUserAnchor(ctx, before.Entries[0].Message.ID)
			if err != nil || anchor.StartSequence != 1 || anchor.TurnID != "old" {
				t.Fatalf("restored anchor=%#v/%v", anchor, err)
			}
			if _, err := reopened.TranscriptUserAnchor(
				ctx,
				before.Entries[4].Message.ID,
			); !errors.Is(
				err,
				store.ErrTranscriptAnchorNotFound,
			) {
				t.Fatalf("rewind anchor error=%v", err)
			}
			if matches, err := reopened.TranscriptSearch(
				ctx,
				transcript.SearchQuery{Query: "Excluded rewind"},
			); err != nil ||
				len(matches.Matches) != 0 {
				t.Fatalf("rewind search=%#v/%v", matches, err)
			}
			identity, found, err := (projectionSQLResolver{db: reopened.db}).ToolEntryIdentity(ctx, "historic-tool")
			if err != nil || !found || identity != oldIdentity {
				t.Fatalf("restored route=%#v/%v/%v want=%#v", identity, found, err, oldIdentity)
			}
			state, err := loadProjectionState(ctx, reopened.db)
			if err != nil || state.ActiveEntryKey != "g0:s13" {
				t.Fatalf("active state=%#v/%v", state, err)
			}
			if err := reopened.Close(ctx); err != nil {
				t.Fatal(err)
			}
		}
	})

	for _, tc := range []struct {
		name       string
		fired      bool
		archived   bool
		rewind     bool
		rewindFrom int
	}{
		{"Should restore compaction spans while retaining rewind archives across reopen", true, true, true, 150},
		{"Should retain rewind archives overlapping a legacy compaction", true, true, true, 60},
		{"Should leave failed compaction spans unchanged", true, false, false, 150},
		{"Should leave unrelated archives unchanged without compaction", false, true, false, 150},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), SessionDatabaseName)
			prefix, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			registerTestSQLDBCleanup(t, "compaction prefix", prefix)
			if err := store.Apply(
				ctx,
				prefix,
				sessionMigrationPrefixBefore(t, "00009_unarchive_compaction_spans.sql"),
			); err != nil {
				t.Fatal(err)
			}
			owner := testSessionDBOwner("sess-compaction-upgrade")
			if _, err := prefix.ExecContext(
				ctx,
				`INSERT INTO session_db_owner (singleton,session_id,workspace_id) VALUES (1,?,?)`,
				owner.SessionID,
				owner.WorkspaceID,
			); err != nil {
				t.Fatal(err)
			}
			at := "2026-09-01T00:00:00Z"
			for seq := 1; seq <= 200; seq++ {
				archived := 0
				if tc.archived && seq >= 20 && seq <= 80 || tc.rewind && seq >= tc.rewindFrom {
					archived = 1
				}
				content := fmt.Sprintf(`{"type":"user_message","text":"message-%03d","turn_id":"turn-%03d"}`, seq, seq)
				if _, err := prefix.ExecContext(
					ctx,
					`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp,archived) VALUES (?,?,?,?,?,?,?,?)`,
					seq,
					fmt.Sprintf("event-%d", seq),
					fmt.Sprintf("turn-%d", seq),
					"user_message",
					"coder",
					content,
					at,
					archived,
				); err != nil {
					t.Fatal(err)
				}
			}
			if tc.fired {
				fixture, err := os.ReadFile("testdata/legacy_compaction_fired.json")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := prefix.ExecContext(
					ctx,
					`INSERT INTO events (sequence,id,turn_id,type,agent_name,content,timestamp) VALUES (201,'legacy-fired','fixture-turn','session.compaction_fired','coder',?,?)`,
					string(fixture),
					at,
				); err != nil {
					t.Fatal(err)
				}
			}
			if tc.rewind {
				if _, err := prefix.ExecContext(
					ctx,
					`INSERT INTO conversation_rewind_state (singleton,target_message_id,covered_through_sequence,messages_json,updated_at) VALUES (1,'message-150',?,'[]',?)`,
					tc.rewindFrom-1,
					at,
				); err != nil {
					t.Fatal(err)
				}
				if _, err := prefix.ExecContext(
					ctx,
					`INSERT INTO conversation_rewind_receipts (idempotency_key,request_hash,target_message_id,archived_from_sequence,archived_to_sequence,archived_event_count,generation,max_sequence,transcript_epoch,draft_text,created_at) VALUES ('rewind','hash','message-150',?,200,?,1,?,1,'draft',?)`,
					tc.rewindFrom,
					201-tc.rewindFrom,
					tc.rewindFrom-1,
					at,
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := prefix.Close(); err != nil {
				t.Fatal(err)
			}
			for attempt := range 2 {
				db, err := OpenSessionDB(ctx, owner, path)
				if err != nil {
					t.Fatal(err)
				}
				rows, err := db.Query(ctx, store.EventQuery{})
				if err != nil {
					t.Fatal(err)
				}
				wantCount := 200
				if tc.fired {
					wantCount++
				}
				if len(rows) != wantCount {
					t.Fatalf("events=%d want=%d", len(rows), wantCount)
				}
				for _, row := range rows {
					wantArchived := tc.archived && !tc.fired && row.Sequence >= 20 && row.Sequence <= 80 ||
						tc.rewind && row.Sequence >= int64(tc.rewindFrom) && row.Sequence <= 200
					if row.Archived != wantArchived {
						t.Fatalf(
							"open %d sequence %d archived=%v want=%v",
							attempt,
							row.Sequence,
							row.Archived,
							wantArchived,
						)
					}
				}
				state, found, err := db.ConversationRewindState(ctx)
				if err != nil || found != tc.rewind || tc.rewind && !state.BaselineStale {
					t.Fatalf("rewind state=%+v found=%v err=%v", state, found, err)
				}
				if err := db.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func testLegacyRewindMigration(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), SessionDatabaseName)
	owner := testSessionDBOwner("sess-rewind-upgrade")
	prefix := sessionMigrationPrefixBefore(t, "00014_schema.sql")
	before, err := store.OpenSQLiteDatabase(ctx, path, func(ctx context.Context, db *sql.DB) error {
		return store.Apply(ctx, db, prefix)
	})
	if err != nil {
		t.Fatal(err)
	}
	closeBefore := registerTestSQLDBCleanup(t, "rewind predecessor", before)
	for _, statement := range []string{
		`INSERT INTO session_db_owner VALUES (1,'sess-rewind-upgrade','ws-sessiondb-test')`,
		`INSERT INTO events(id,sequence,turn_id,type,agent_name,content,archived,timestamp,transcript_entry_key) VALUES
            ('old',1,'t1','user_message','coder','{"text":"first"}',1,'2026-12-01T10:00:00Z','g0:s1'),
            ('rewind:completed',2,'t1','session.conversation_rewound','coder','{}',1,'2026-12-01T10:01:00Z',''),
            ('later',3,'t2','user_message','coder','{"text":"second"}',1,'2026-12-01T10:02:00Z','g1:s3')`,
		`INSERT INTO conversation_rewind_state(singleton,target_message_id,covered_through_sequence,messages_json,updated_at)
            VALUES (1,'later',2,'[]','2026-12-01T10:03:00Z')`,
		`INSERT INTO conversation_rewind_receipts VALUES
            ('completed','legacy-1','old',1,1,1,1,0,2,'first','2026-12-01T10:01:00Z'),
            ('interrupted','legacy-2','later',3,3,1,2,0,3,'second','2026-12-01T10:03:00Z')`,
	} {
		if _, err := before.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := initializeTranscriptProjectionState(ctx, before); err != nil {
		t.Fatal(err)
	}
	if _, err := before.ExecContext(ctx, "UPDATE transcript_projection_state SET generation = 2"); err != nil {
		t.Fatal(err)
	}
	if err := closeBefore(); err != nil {
		t.Fatal(err)
	}
	for attempt := range 2 {
		db, err := OpenSessionDB(ctx, owner, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		})
		status, err := store.Status(ctx, db.db, MigrationStream())
		if err != nil || status.Version != testSessionMigrationHead || status.AppliedCount != testSessionMigrationHead {
			t.Fatalf("status = %+v, %v", status, err)
		}
		completed, found, err := db.ConversationRewindReceipt(ctx, "completed", "legacy-1")
		if err != nil || !found || !completed.Finalized || !completed.Replayed || completed.Generation != 1 ||
			completed.MaxSequence != 0 || completed.DraftText != "first" || completed.TranscriptEpoch != 2 {
			t.Fatalf("completed = %+v, %v, %v", completed, found, err)
		}
		state, found, err := db.ConversationRewindState(ctx)
		if err != nil || !found || state.TargetMessageID != "later" || state.MessagesJSON != "[]" ||
			state.CoveredThroughSequence != 2 {
			t.Fatalf("state = %+v, %v, %v", state, found, err)
		}
		archived, err := db.Query(ctx, store.EventQuery{Archive: store.EventArchiveArchived})
		if err != nil || len(archived) != 3 || archived[1].ID != "rewind:completed" {
			t.Fatalf("archive = %+v, %v", archived, err)
		}
		pending, found, err := db.PendingRewind(ctx)
		if err != nil || !found || pending.Finalized || pending.IdempotencyKey != "interrupted" ||
			pending.Generation != 2 ||
			pending.DraftText != "second" ||
			pending.TranscriptEpoch != 3 {
			t.Fatalf("pending = %+v, %v, %v", pending, found, err)
		}
		if attempt == 1 {
			if err := db.FinalizeRewind(ctx, pending.IdempotencyKey, 2, 0); err != nil {
				t.Fatal(err)
			}
			recordRewindPrompt(t, db, "t3", "next", "after upgrade")
			if _, err := db.RewindConversation(ctx, rewindRequest(t, db, "next")); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
}
