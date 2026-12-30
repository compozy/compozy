package sessionsearch

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
)

const waitBudget = 20 * time.Second

func TestScheduleJoinsMarks(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_000, 0)

	t.Run("Should read a session one time for a burst of marks", func(t *testing.T) {
		t.Parallel()
		marks := newSchedule(markJoinDelay, runningTurnInterval)
		for _, after := range []time.Duration{0, 500 * time.Millisecond, 1900 * time.Millisecond} {
			marks.mark("sess-a", start.Add(after))
		}
		if id, ok := marks.take(start.Add(markJoinDelay - time.Millisecond)); ok {
			t.Fatalf("take() = %q before the join delay", id)
		}
		if id, ok := marks.take(start.Add(markJoinDelay)); !ok || id != "sess-a" {
			t.Fatalf("take() = %q, %t, want sess-a after the join delay", id, ok)
		}
		if id, ok := marks.take(start.Add(time.Hour)); ok {
			t.Fatalf("take() = %q, want one read for the burst", id)
		}
		if saved := marks.takeUnsaved(); !slices.Equal(saved, []string{"sess-a"}) {
			t.Fatalf("takeUnsaved() = %v, want one durable mark", saved)
		}
	})

	t.Run("Should read a running turn each 30 seconds", func(t *testing.T) {
		t.Parallel()
		marks := newSchedule(markJoinDelay, runningTurnInterval)
		now := start
		for range 3 {
			marks.again("sess-a", now)
			if wait, ok := marks.wait(now); !ok || wait != 30*time.Second {
				t.Fatalf("wait() = %s, %t, want 30s", wait, ok)
			}
			now = now.Add(30 * time.Second)
			if id, ok := marks.take(now); !ok || id != "sess-a" {
				t.Fatalf("take() = %q, %t after 30 seconds", id, ok)
			}
		}
	})

	t.Run("Should read a settled turn before its next interval", func(t *testing.T) {
		t.Parallel()
		marks := newSchedule(markJoinDelay, runningTurnInterval)
		marks.again("sess-a", start)
		marks.mark("sess-a", start.Add(time.Second))
		if wait, ok := marks.wait(start.Add(time.Second)); !ok || wait != markJoinDelay {
			t.Fatalf("wait() = %s, %t, want %s", wait, ok, markJoinDelay)
		}
	})
}

func TestIndexerPlansRunningTurn(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a running turn pending and plan its next read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "first answer")
		library.setPrompting("sess-a", true)
		path := searchPath(t)
		x := newTestIndexer(path, library, func(x *Indexer) { x.timing.running = runningTurnInterval })
		finishStep(t, x)
		x.mu.Lock()
		wait, planned := x.marks.wait(time.Now())
		x.mu.Unlock()
		status, err := x.Status(t.Context())
		x.shutdown(t.Context())
		if err != nil || status.IndexedSessions != 1 {
			t.Fatalf("Status() = %#v, %v, want the finished messages of the running turn", status, err)
		}
		if !planned || wait <= runningTurnInterval-waitBudget || wait > runningTurnInterval {
			t.Fatalf("next read in %s, %t, want about %s", wait, planned, runningTurnInterval)
		}
		if session := readIndex(t, path, "sess-a"); session.State != searchdb.StatePending {
			t.Fatalf("state = %q, want pending while the turn runs", session.State)
		}
	})
}

func TestIndexerBuild(t *testing.T) {
	t.Parallel()

	t.Run("Should continue a build after a restart", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		for index := range 3 {
			library.say(fmt.Sprintf("sess-%d", index), "needle in every session")
		}
		path := searchPath(t)
		first := newTestIndexer(path, library)
		finishStep(t, first)
		status, err := first.Status(t.Context())
		first.shutdown(t.Context())
		if err != nil || status.State != StateBuilding || status.IndexedSessions != 1 || status.TotalSessions != 3 {
			t.Fatalf("Status() = %#v, %v, want one of three sessions during the build", status, err)
		}
		second := startIndexer(t, path, library)
		waitForState(t, second, StateReady)
		closeIndexer(t, second)
		for index := range 3 {
			id := fmt.Sprintf("sess-%d", index)
			assertIndexed(t, path, id, "needle in every session")
			if reads := library.reads(id); reads != 1 {
				t.Fatalf("session %s was read %d times, want 1", id, reads)
			}
		}
		if _, ready := library.events(); len(ready) != 1 || ready[0].Sessions != 3 || ready[0].Failed != 0 {
			t.Fatalf("ready events = %#v, want one complete build", ready)
		}
	})

	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, path string)
		reason  string
	}{
		{"Should replace a damaged file", damageFile, searchdb.ResetDamaged},
		{"Should replace the file of a newer daemon", advanceSchema, searchdb.ResetNewerSchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			library.say("sess-a", "text that survives")
			path := searchPath(t)
			tc.prepare(t, path)
			x := startIndexer(t, path, library)
			waitForState(t, x, StateReady)
			closeIndexer(t, x)
			assertIndexed(t, path, "sess-a", "text that survives")
			if resets, _ := library.events(); !slices.Equal(resets, []string{tc.reason}) {
				t.Fatalf("reset events = %v, want %q", resets, tc.reason)
			}
		})
	}

	t.Run("Should finish a build with a session that cannot be read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-bad", "text that cannot be read")
		library.say("sess-good", "text that can be read")
		library.fail("sess-bad", fmt.Errorf("read projection: %w", transcript.ErrProjectionCorrupt))
		path := searchPath(t)
		x := startIndexer(t, path, library)
		waitForState(t, x, StateDegraded)
		status, err := x.Status(t.Context())
		if err != nil || status.IndexedSessions != 1 || status.FailedSessions != 1 ||
			status.TotalSessions != 2 || status.LastErrorCode != failureDamaged || status.SizeBytes == 0 {
			t.Fatalf("Status() = %#v, %v, want one failed session", status, err)
		}
		// The failure concerns only a caller that can read the failed session.
		for _, tc := range []struct {
			scope   fixedScope
			exclude string
			want    Status
		}{
			{scope: topLevel("sess-bad", "sess-good"), want: Status{
				State: StateDegraded, IndexedSessions: 1, TotalSessions: 2, FailedSessions: 1, LastErrorCode: failureDamaged,
			}},
			{scope: topLevel("sess-good"), want: Status{State: StateReady, IndexedSessions: 1, TotalSessions: 1}},
			{scope: topLevel("sess-bad", "sess-good"), exclude: "sess-bad", want: Status{
				State: StateReady, IndexedSessions: 1, TotalSessions: 1,
			}},
		} {
			result, err := x.Search(t.Context(), Request{
				Text: "read", Limit: DefaultLimit, Scope: tc.scope, ExcludeSessionID: tc.exclude,
			})
			if err != nil || result.Index != tc.want {
				t.Fatalf("index of the answer without %q = %+v, %v, want %+v", tc.exclude, result.Index, err, tc.want)
			}
		}
		library.fail("sess-bad", nil)
		x.MarkPending(t.Context(), "sess-bad")
		testutil.Eventually(t, "second read of the failed session", waitBudget, func() bool {
			status, err := x.Status(t.Context())
			return err == nil && status.State == StateReady && status.IndexedSessions == 2
		})
		closeIndexer(t, x)
		assertIndexed(t, path, "sess-good", "text that can be read")
		assertIndexed(t, path, "sess-bad", "text that cannot be read")
	})

	t.Run("Should not record a slow read as damage", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-slow", "text that comes late")
		library.fail("sess-slow", fmt.Errorf("%w: %w", transcript.ErrProjectionCorrupt, context.DeadlineExceeded))
		x := startIndexer(t, searchPath(t), library)
		waitForState(t, x, StateDegraded)
		status, err := x.Status(t.Context())
		if err != nil || status.FailedSessions != 1 || status.LastErrorCode != failureTimeout {
			t.Fatalf("Status() = %#v, %v, want one session that timed out", status, err)
		}
	})

	t.Run("Should not end a build before a session that timed out is read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "text that comes late")
		library.fail("sess-a", context.DeadlineExceeded)
		x := newTestIndexer(searchPath(t), library)
		finishStep(t, x)
		status, err := x.Status(t.Context())
		if _, ready := library.events(); err != nil || status.State != StateBuilding || len(ready) != 0 {
			t.Fatalf("Status() = %#v, %v with ready events %v, want a build that continues", status, err, ready)
		}
		library.fail("sess-a", nil)
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		waitForState(t, x, StateReady)
		assertFinds(t, x, library, "text that comes late", "sess-a")
		closeIndexer(t, x)
		if _, ready := library.events(); len(ready) != 1 || ready[0].Sessions != 1 || ready[0].Failed != 0 {
			t.Fatalf("ready events = %#v, want one complete build", ready)
		}
	})

	t.Run("Should index a new message while the build waits for a large session", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-large", "text of a large history")
		entered, release := library.pauseRead(t, "sess-large")
		x := startIndexer(t, searchPath(t), library)
		// The worker cannot stop during the read, so a failed check must release it too.
		t.Cleanup(release)
		<-entered
		library.say("sess-live", "text of a new prompt")
		x.MarkPending(t.Context(), "sess-live")
		testutil.Eventually(t, "new prompt in the search", waitBudget, func() bool {
			result, err := x.Search(t.Context(), Request{
				Text: "new prompt", Limit: DefaultLimit, Scope: topLevel("sess-large", "sess-live"),
			})
			return err == nil && slices.Equal(messageRows(&result), []string{"sess-live"}) &&
				result.Index.State == StateBuilding
		})
		release()
		waitForState(t, x, StateReady)
		assertFinds(t, x, library, "large history", "sess-large")
		if reads := library.reads("sess-large"); reads != 1 {
			t.Fatalf("large session was read %d times, want 1", reads)
		}
	})

	t.Run("Should index a new message while the build and a changed session wait for slow reads", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-build", "text of a large history")
		buildEntered, releaseBuild := library.pauseRead(t, "sess-build")
		slowEntered, releaseSlow := library.pauseRead(t, "sess-slow")
		x := startIndexer(t, searchPath(t), library)
		t.Cleanup(releaseBuild)
		t.Cleanup(releaseSlow)
		<-buildEntered
		library.say("sess-slow", "text of a slow change")
		x.MarkPending(t.Context(), "sess-slow")
		<-slowEntered
		library.say("sess-live", "text of a new prompt")
		x.MarkPending(t.Context(), "sess-live")
		testutil.Eventually(t, "new prompt in the search", waitBudget, func() bool {
			result, err := x.Search(t.Context(), Request{
				Text: "new prompt", Limit: DefaultLimit, Scope: topLevel("sess-build", "sess-slow", "sess-live"),
			})
			return err == nil && slices.Equal(messageRows(&result), []string{"sess-live"}) &&
				result.Index.State == StateBuilding
		})
		releaseSlow()
		releaseBuild()
		waitForState(t, x, StateReady)
		testutil.Eventually(t, "slow change in the search", waitBudget, func() bool {
			result, err := x.Search(t.Context(), Request{
				Text: "slow change", Limit: DefaultLimit, Scope: topLevel("sess-slow"),
			})
			return err == nil && len(result.Messages) == 1
		})
		assertFinds(t, x, library, "large history", "sess-build")
	})

	t.Run("Should keep the number of reads at the same time fixed", func(t *testing.T) {
		t.Parallel()
		const changed = 2 * liveReads
		library := newLibrary()
		library.say("sess-build", "needle in every session")
		entered, resume := make(chan string, changed+1), make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		library.afterRead = func(id string) {
			entered <- id
			<-resume
		}
		x := newTestIndexer(searchPath(t), library)
		x.step(t.Context())
		want := []string{"sess-build"}
		for index := range changed {
			id := fmt.Sprintf("sess-%d", index)
			want = append(want, id)
			library.say(id, "needle in every session")
			x.mu.Lock()
			x.marks.at(id, time.Now())
			x.mu.Unlock()
		}
		t.Cleanup(release)
		for range changed + 1 {
			x.step(t.Context())
		}
		for range liveReads + 1 {
			<-entered
		}
		if active := len(x.reading); active != liveReads+1 {
			t.Fatalf("reads at the same time = %d, want %d", active, liveReads+1)
		}
		release()
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		testutil.Eventually(t, "every session in the search", waitBudget, func() bool {
			result, err := x.Search(t.Context(), Request{
				Text: "needle", Limit: DefaultLimit, Scope: topLevel(want...),
			})
			return err == nil && len(result.Messages) == len(want)
		})
	})

	t.Run("Should read a large session in pages and let a changed session go between them", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		texts := make([]string, 2*pageEntries+1)
		for index := range texts {
			texts[index] = fmt.Sprintf("message %d of a large history", index)
		}
		library.say("sess-large", texts...)
		path := searchPath(t)
		x := newTestIndexer(path, library)
		finishStep(t, x)
		library.say("sess-live", "text of a new prompt")
		x.mu.Lock()
		x.marks.at("sess-live", time.Now())
		x.mu.Unlock()
		finishStep(t, x)
		if large, live := library.reads("sess-large"), library.reads("sess-live"); large != 1 || live != 1 {
			t.Fatalf("reads = %d of the large session and %d of the changed one, want 1 and 1", large, live)
		}
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		waitForState(t, x, StateReady)
		closeIndexer(t, x)
		assertIndexed(t, path, "sess-large", texts...)
		if reads := library.reads("sess-large"); reads != 3 {
			t.Fatalf("large session was read %d times, want one read for each page", reads)
		}
	})

	t.Run("Should read a session again when it changes during its read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "first message")
		entered, release := library.pauseRead(t, "sess-a")
		x := startIndexer(t, searchPath(t), library)
		t.Cleanup(release)
		<-entered
		library.say("sess-a", "second message")
		x.MarkPending(t.Context(), "sess-a")
		testutil.Eventually(t, "mark of the session in its read", waitBudget, func() bool {
			x.mu.Lock()
			defer x.mu.Unlock()
			return x.reading["sess-a"].repeat
		})
		release()
		testutil.Eventually(t, "second message in the search", waitBudget, func() bool {
			result, err := x.Search(t.Context(), Request{
				Text: "second message", Limit: DefaultLimit, Scope: topLevel("sess-a"),
			})
			return err == nil && len(result.Messages) == 1
		})
	})

	t.Run("Should read a session again after a restart when it changed during its read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "first message")
		entered, release := library.pauseRead(t, "sess-a")
		path := searchPath(t)
		x := startIndexer(t, path, library, func(x *Indexer) { x.timing.join = time.Hour })
		t.Cleanup(release)
		<-entered
		library.say("sess-a", "second message")
		x.MarkPending(t.Context(), "sess-a")
		testutil.Eventually(t, "durable mark", waitBudget, func() bool {
			x.mu.Lock()
			defer x.mu.Unlock()
			return len(x.marks.unsaved) == 0
		})
		release()
		testutil.Eventually(t, "end of the older read", waitBudget, func() bool {
			x.mu.Lock()
			defer x.mu.Unlock()
			return len(x.reading) == 0
		})
		closeIndexer(t, x)
		assertIndexed(t, path, "sess-a", "first message")

		restarted := startIndexer(t, path, library)
		waitForState(t, restarted, StateReady)
		assertFinds(t, restarted, library, "second message", "sess-a")
	})

	t.Run("Should not end a build before the text that a rewind keeps is read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "text that stays", "text that goes away")
		library.fail("sess-a", context.DeadlineExceeded)
		x := newTestIndexer(searchPath(t), library)
		finishStep(t, x)
		assertBuilding := func(when string) {
			t.Helper()
			x.step(t.Context())
			status, err := x.Status(t.Context())
			if _, ready := library.events(); err != nil || status.State != StateBuilding || len(ready) != 0 {
				t.Fatalf("Status() %s = %#v, %v with ready events %v, want a build that continues",
					when, status, err, ready)
			}
		}
		removeText(t, x, "sess-a")
		library.rewind("sess-a", 1)
		library.fail("sess-a", nil)
		assertBuilding("after the removal")
		x.marks.join = time.Hour
		x.MarkPending(t.Context(), "sess-a")
		assertBuilding("before the mark is due")
		x.marks.join = 0
		x.MarkPending(t.Context(), "sess-a")
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		waitForState(t, x, StateReady)
		assertFinds(t, x, library, "text that stays", "sess-a")
		closeIndexer(t, x)
		if _, ready := library.events(); len(ready) != 1 || ready[0].Sessions != 1 || ready[0].Failed != 0 {
			t.Fatalf("ready events = %#v, want one build with the session", ready)
		}
	})

	t.Run("Should end a build when the session that it waits for is removed", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "text that goes away")
		library.fail("sess-a", context.DeadlineExceeded)
		x := newTestIndexer(searchPath(t), library)
		finishStep(t, x)
		removeText(t, x, "sess-a")
		library.remove("sess-a")
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		waitForState(t, x, StateReady)
	})

	t.Run("Should accept a rebuild and read every session again", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "text that survives")
		path := searchPath(t)
		x := newTestIndexer(path, library)
		finishStep(t, x)
		if err := x.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}
		if err := x.Rebuild(t.Context()); err != nil {
			t.Fatalf("second Rebuild() error = %v", err)
		}
		if status, err := x.Status(t.Context()); err != nil || status.State != StateBuilding {
			t.Fatalf("Status() = %#v, %v, want an accepted build", status, err)
		}
		x.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, x) })
		waitForState(t, x, StateReady)
		closeIndexer(t, x)
		assertIndexed(t, path, "sess-a", "text that survives")
		if resets, _ := library.events(); !slices.Equal(resets, []string{resetRequested}) {
			t.Fatalf("reset events = %v, want one requested reset", resets)
		}
		if reads := library.reads("sess-a"); reads != 2 {
			t.Fatalf("session was read %d times, want 2", reads)
		}
	})

	t.Run("Should schedule WAL cleanup for removed memory text", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := searchPath(t)
		x := newTestIndexer(path, newLibrary())
		defer x.shutdown(ctx)
		x.step(ctx)
		index := x.MemoryIndex()
		if index == nil {
			t.Fatal("memory index unavailable")
		}
		scope := searchdb.MemoryScope{ProfileID: "profile", Origin: "user", Agent: "triage"}
		syncNotes := func(ids ...string) {
			t.Helper()
			var notes []searchdb.MemoryNote
			for _, id := range ids {
				notes = append(notes, searchdb.MemoryNote{Digest: id, Text: "memory " + id})
			}
			if _, err := index.SyncMemory(ctx, scope, notes); err != nil {
				t.Fatal(err)
			}
		}
		scrub := func(id string) {
			t.Helper()
			if x.scrubAt.IsZero() {
				t.Fatal("no WAL cleanup request after memory deletion")
			}
			x.step(ctx)
			assertNoText(t, path, "memory "+id)
		}
		syncNotes("one")
		syncNotes("one", "two")
		if !x.scrubAt.IsZero() {
			t.Fatal("append scheduled a WAL cleanup")
		}
		syncNotes("one", "three")
		scrub("two")
		syncNotes("one")
		scrub("three")
		if err := index.DeleteProfileMemoryNotes(ctx, scope.ProfileID); err != nil {
			t.Fatal(err)
		}
		scrub("one")
	})

	t.Run("Should reconcile memory after open and transient failures", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		directory := filepath.Join(t.TempDir(), "missing")
		x := newTestIndexer(filepath.Join(directory, "search.db"), newLibrary())
		defer x.shutdown(ctx)
		x.timing.retry = 0
		var builds int
		x.rebuildMemory = func(ctx context.Context) error {
			builds++
			index := x.MemoryIndex()
			if index == nil {
				t.Fatal("memory rebuild cannot reach the recovering index")
			}
			return index.DeleteProfileMemoryNotes(ctx, "deleted")
		}
		x.step(ctx)
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
		x.step(ctx)
		index := x.MemoryIndex()
		if builds != 1 || index == nil {
			t.Fatalf("rebuilds after open = %d, index = %p", builds, index)
		}
		scope := searchdb.MemoryScope{ProfileID: "deleted", Origin: "user", Agent: "triage"}
		if _, err := index.SyncMemory(ctx, scope, []searchdb.MemoryNote{{Digest: "old", Text: "secret"}}); err != nil {
			t.Fatal(err)
		}
		x.fail(ctx, context.DeadlineExceeded)
		if x.MemoryIndex() != nil {
			t.Fatal("the failing index is still available")
		}
		x.step(ctx)
		x.step(ctx)
		profiles, err := index.IndexedMemoryProfiles(ctx)
		if err != nil || len(profiles) != 0 || builds != 2 {
			t.Fatalf("profiles = %v, rebuilds = %d, error = %v", profiles, builds, err)
		}
	})

	t.Run("Should report an unavailable file and recover without a restart", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "text that survives")
		directory := filepath.Join(t.TempDir(), "missing")
		path := filepath.Join(directory, "search.db")
		x := startIndexer(t, path, library)
		waitForState(t, x, StateUnavailable)
		x.MarkPending(t.Context(), "sess-a")
		if status, err := x.Status(t.Context()); err != nil || status.TotalSessions != 1 {
			t.Fatalf("Status() = %#v, %v, want totals without a database", status, err)
		}
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
		waitForState(t, x, StateReady)
		closeIndexer(t, x)
		assertIndexed(t, path, "sess-a", "text that survives")
	})

	t.Run("Should record a prompt while the log of a failure cannot write", func(t *testing.T) {
		t.Parallel()
		log := pausedLog{entered: make(chan struct{}), release: make(chan struct{})}
		path := filepath.Join(t.TempDir(), "missing", "search.db")
		x := newTestIndexer(path, newLibrary(), WithLogger(slog.New(log)))
		stepped, marked := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stepped)
			x.step(t.Context())
		}()
		<-log.entered
		go func() {
			defer close(marked)
			x.MarkPending(t.Context(), "sess-a")
		}()
		select {
		case <-marked:
		case <-time.After(waitBudget):
			t.Error("MarkPending() waited for the log")
		}
		close(log.release)
		<-stepped
		<-marked
	})
}

// pausedLog holds its one record until release closes.
type pausedLog struct{ entered, release chan struct{} }

func (l pausedLog) Enabled(context.Context, slog.Level) bool { return true }

func (l pausedLog) Handle(context.Context, slog.Record) error {
	close(l.entered)
	<-l.release
	return nil
}

func (l pausedLog) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l pausedLog) WithGroup(string) slog.Handler { return l }

func TestIndexerRemoval(t *testing.T) {
	t.Parallel()
	const removed, kept = "zebra crossing", "remaining sentence"

	for _, tc := range []struct {
		name string
		// change is what a session operation does between Remove and the next mark.
		change   func(library *library)
		wantText []string
		// wantFound has the sessions that a search for the kept text gives after the change.
		wantFound []string
	}{
		{name: "Should give nothing after a delete", change: func(l *library) { l.remove("sess-a") }},
		{name: "Should give nothing after a clear", change: func(l *library) { l.clear("sess-a") }},
		{
			name:      "Should give only the kept text after a rewind",
			change:    func(l *library) { l.rewind("sess-a", 1) },
			wantText:  []string{kept},
			wantFound: []string{"sess-a"},
		},
		{
			name: "Should give only the new session after a profile move",
			change: func(l *library) {
				l.remove("sess-a")
				l.say("sess-moved", kept)
			},
			wantFound: []string{"sess-moved"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			library.say("sess-a", kept, removed)
			path := searchPath(t)
			x := startIndexer(t, path, library)
			waitForState(t, x, StateReady)
			if err := x.Remove(t.Context(), "sess-a"); err != nil {
				t.Fatalf("Remove() error = %v", err)
			}
			if reads := library.reads("sess-a"); reads != 1 {
				t.Fatalf("session was read %d times before the change, want 1", reads)
			}
			assertFinds(t, x, library, removed)
			assertFinds(t, x, library, kept)
			tc.change(library)
			x.MarkPending(t.Context(), "sess-a")
			closeIndexer(t, x)

			restarted := startIndexer(t, path, library)
			waitForState(t, restarted, StateReady)
			assertFinds(t, restarted, library, removed)
			assertNoPreview(t, restarted, removed)
			assertFinds(t, restarted, library, kept, tc.wantFound...)
			closeIndexer(t, restarted)
			assertIndexed(t, path, "sess-a", tc.wantText...)
			assertNoText(t, path, removed)
		})
	}

	t.Run("Should not read a session again before the change that removes its text", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", removed)
		path := searchPath(t)
		x := newTestIndexer(path, library)
		finishStep(t, x)
		if err := x.Remove(t.Context(), "sess-a"); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if read := x.begin("sess-a", false); read != nil {
			t.Fatal("begin() gave a read, want the session held until its next mark")
		}
		x.MarkPending(t.Context(), "sess-a")
		read := x.begin("sess-a", false)
		if read == nil {
			t.Fatal("begin() gave no read after the change")
		}
		x.end(read, false)
		x.shutdown(t.Context())
	})

	t.Run("Should cancel a page that was read before a removal", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", removed)
		path := searchPath(t)
		x := newTestIndexer(path, library)
		library.afterRead = func(id string) {
			if err := x.Remove(context.Background(), id); err != nil {
				t.Errorf("Remove() error = %v", err)
			}
		}
		finishStep(t, x)
		x.shutdown(t.Context())
		assertIndexed(t, path, "sess-a")
	})

	for _, tc := range []struct {
		name    string
		failure error
		change  func(library *library, x *Indexer)
	}{
		{"Should not record the damage of a session that was deleted", transcript.ErrProjectionCorrupt,
			func(l *library, _ *Indexer) { l.remove("sess-a") }},
		{"Should not count a timeout from before a rewind", context.DeadlineExceeded,
			func(l *library, x *Indexer) {
				l.rewind("sess-a", 1)
				x.MarkPending(context.Background(), "sess-a")
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			library.say("sess-a", kept, removed)
			library.fail("sess-a", tc.failure)
			x := newTestIndexer(searchPath(t), library)
			readStep(t, x)
			removeText(t, x, "sess-a")
			tc.change(library, x)
			x.step(t.Context())
			status, err := x.Status(t.Context())
			if err != nil || status.FailedSessions != 0 || len(x.attempts) != 0 || x.lastError != "" {
				t.Fatalf("Status() = %#v, %v with attempts %v and last error %q, want no failure",
					status, err, x.attempts, x.lastError)
			}
			x.shutdown(t.Context())
		})
	}

	t.Run("Should clean the files before a removal reports success", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", slices.Repeat([]string{removed}, 200)...)
		path := searchPath(t)
		x := newTestIndexer(path, library)
		finishStep(t, x)
		if !filesHaveText(t, path, removed) {
			t.Fatal("the text did not reach the files, so its removal proves nothing")
		}
		// No worker runs, so only the removal can clean the files.
		removeText(t, x, "sess-a")
		assertNoText(t, path, removed)
		x.shutdown(t.Context())
	})

	t.Run("Should clean the files after a restart when a reader blocked the removal", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", slices.Repeat([]string{removed}, 200)...)
		path := searchPath(t)
		x := startIndexer(t, path, library)
		waitForState(t, x, StateReady)
		transaction := holdTransaction(t, path, "BEGIN")
		var messages int
		if err := transaction.conn.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM messages").
			Scan(&messages); err != nil || messages != 200 {
			t.Fatalf("messages of the reader = %d, %v, want 200", messages, err)
		}
		removeText(t, x, "sess-a")
		library.remove("sess-a")
		closeIndexer(t, x)
		// The open connection keeps the WAL file, so the close cannot delete the text with it.
		transaction.end()
		if !filesHaveText(t, path, removed) {
			t.Fatal("the reader did not block the removal")
		}
		restarted := startIndexer(t, path, library)
		testutil.Eventually(t, "removed text out of the files", waitBudget, func() bool {
			return !filesHaveText(t, path, removed)
		})
		closeIndexer(t, restarted)
	})

	t.Run("Should hide a session until a failed removal is repaired", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", removed)
		library.say("sess-b", kept)
		path := searchPath(t)
		x := startIndexer(t, path, library, func(x *Indexer) { x.timing.removeTimeout = 50 * time.Millisecond })
		waitForState(t, x, StateReady)
		if !x.Serves("sess-a") {
			t.Fatal("Serves() = false for an indexed session")
		}
		transaction := holdTransaction(t, path, "BEGIN IMMEDIATE")
		if err := x.Remove(t.Context(), "sess-a"); err != nil {
			t.Fatalf("Remove() error = %v, want a durable mark", err)
		}
		library.remove("sess-a")
		if x.Serves("sess-a") || !x.Serves("sess-b") {
			t.Fatal("Serves() must refuse only the session that waits for repair")
		}
		assertFinds(t, x, library, removed)
		assertFinds(t, x, library, kept, "sess-b")
		assertNoPreview(t, x, removed)
		closeIndexer(t, x)

		restarted := newTestIndexer(path, library)
		if _, hidden := restarted.hidden["sess-a"]; !hidden {
			t.Fatal("the restart lost the hidden session")
		}
		transaction.end()
		restarted.Start(t.Context())
		t.Cleanup(func() { closeIndexer(t, restarted) })
		waitForState(t, restarted, StateReady)
		if _, err := os.Stat(hiddenPath(path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("hidden session file remains after the repair: %v", err)
		}
		testutil.Eventually(t, "removed text out of the files", waitBudget, func() bool {
			return !filesHaveText(t, path, removed)
		})
		closeIndexer(t, restarted)
		assertIndexed(t, path, "sess-a")
		assertIndexed(t, path, "sess-b", kept)
	})

	t.Run("Should build again when the hidden session file is not readable", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", kept)
		path := searchPath(t)
		if err := os.WriteFile(hiddenPath(path), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		x := startIndexer(t, path, library)
		waitForState(t, x, StateReady)
		closeIndexer(t, x)
		if resets, _ := library.events(); !slices.Equal(resets, []string{searchdb.ResetDamaged}) {
			t.Fatalf("reset events = %v, want a new file", resets)
		}
	})
}

func searchPath(t *testing.T) string {
	t.Helper()
	return searchdb.Path(filepath.Join(t.TempDir(), "compozy.db"))
}

// newTestIndexer uses short delays, so that a test waits for work and not for a clock.
func newTestIndexer(path string, library *library, options ...Option) *Indexer {
	defaults := []Option{
		WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		func(x *Indexer) {
			x.timing = timing{
				join: time.Millisecond, running: 20 * time.Millisecond, pause: time.Millisecond,
				retry: 20 * time.Millisecond, removeTimeout: 5 * time.Second,
			}
		},
	}
	return New(path, library, library, library, append(defaults, options...)...)
}

// finishStep starts one read and writes its page, for a test without a worker.
func finishStep(t *testing.T, x *Indexer) {
	t.Helper()
	readStep(t, x)
	x.step(t.Context())
}

// readStep starts one read and waits for its page. The next step writes the page.
func readStep(t *testing.T, x *Indexer) {
	t.Helper()
	x.step(t.Context())
	select {
	case read := <-x.pages:
		x.pages <- read
	case <-time.After(waitBudget):
		t.Fatal("the step did not start a read")
	}
}

func startIndexer(t *testing.T, path string, library *library, options ...Option) *Indexer {
	t.Helper()
	x := newTestIndexer(path, library, options...)
	x.Start(t.Context())
	t.Cleanup(func() { closeIndexer(t, x) })
	return x
}

func closeIndexer(t *testing.T, x *Indexer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), waitBudget)
	defer cancel()
	if err := x.Close(ctx); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func waitForState(t *testing.T, x *Indexer, want State) {
	t.Helper()
	testutil.Eventually(t, "index state "+string(want), waitBudget, func() bool {
		status, err := x.Status(t.Context())
		return err == nil && status.State == want
	})
}

func openIndex(t *testing.T, path string) *searchdb.Store {
	t.Helper()
	database, err := searchdb.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	return database
}

func closeIndex(t *testing.T, database *searchdb.Store) {
	t.Helper()
	if err := database.Close(context.Background()); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func readIndex(t *testing.T, path, sessionID string) searchdb.Session {
	t.Helper()
	database := openIndex(t, path)
	defer closeIndex(t, database)
	session, _, err := database.Session(t.Context(), sessionID)
	if err != nil {
		t.Fatalf("Session() error = %v", err)
	}
	return session
}

func assertIndexed(t *testing.T, path, sessionID string, want ...string) {
	t.Helper()
	database := openIndex(t, path)
	defer closeIndex(t, database)
	messages, err := database.Messages(t.Context(), sessionID)
	if err != nil {
		t.Fatalf("Messages() error = %v", err)
	}
	got := make([]string, len(messages))
	for index := range messages {
		got[index] = messages[index].Content
	}
	if !slices.Equal(got, want) {
		t.Fatalf("indexed text of %s = %q, want %q", sessionID, got, want)
	}
}

func assertNoText(t *testing.T, path, text string) {
	t.Helper()
	if filesHaveText(t, path, text) {
		t.Fatalf("the files have a copy of the removed text %q", text)
	}
}

func filesHaveText(t *testing.T, path, text string) bool {
	t.Helper()
	for _, suffix := range []string{"", "-wal"} {
		contents, err := os.ReadFile(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(contents), text) {
			return true
		}
	}
	return false
}

func damageFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 1024)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func advanceSchema(t *testing.T, path string) {
	t.Helper()
	closeIndex(t, openIndex(t, path))
	execute(t, path, `INSERT INTO goose_db_version_search (version_id, is_applied) VALUES (999, 1)`)
}

func execute(t *testing.T, path, statement string) {
	t.Helper()
	db, err := store.OpenSQLiteDatabase(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), statement); err != nil {
		t.Errorf("execute %q: %v", statement, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// heldTransaction is a transaction of another connection.
type heldTransaction struct {
	conn *sql.Conn
	// end finishes the transaction and keeps the connection open until the test ends.
	end func()
}

func holdTransaction(t *testing.T, path, begin string) heldTransaction {
	t.Helper()
	db, err := store.OpenSQLiteDatabase(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(errors.Join(err, db.Close()))
	}
	if _, err := conn.ExecContext(t.Context(), begin); err != nil {
		t.Fatal(errors.Join(err, conn.Close(), db.Close()))
	}
	end := sync.OnceFunc(func() {
		if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
			t.Errorf("end the transaction: %v", err)
		}
	})
	t.Cleanup(func() {
		end()
		if err := errors.Join(conn.Close(), db.Close()); err != nil {
			t.Errorf("close the database of the transaction: %v", err)
		}
	})
	return heldTransaction{conn: conn, end: end}
}

// library is a set of stored conversations with the read rules of the session databases.
type library struct {
	mu       sync.Mutex
	sessions map[string]*conversation
	resets   []string
	ready    []BuildResult
	// afterRead runs after a page read and before the indexer writes it.
	afterRead func(sessionID string)
}

type conversation struct {
	generation int64
	last       int64
	entries    []transcript.FinishedEntry
	updatedAt  time.Time
	prompting  bool
	failure    error
	reads      int
}

var (
	_ Catalog     = (*library)(nil)
	_ Transcripts = (*library)(nil)
	_ Events      = (*library)(nil)
)

func newLibrary() *library { return &library{sessions: make(map[string]*conversation)} }

func (l *library) say(sessionID string, texts ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	session := l.open(sessionID)
	for _, text := range texts {
		session.add(transcript.EntryKindUser, time.Unix(session.last+1, 0), text)
	}
}

func (l *library) post(sessionID string, kind transcript.EntryKind, at time.Time, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open(sessionID).add(kind, at, text)
}

// open needs the lock of the library.
func (l *library) open(sessionID string) *conversation {
	session := l.sessions[sessionID]
	if session == nil {
		session = &conversation{generation: 1, updatedAt: time.Now().Add(-time.Hour)}
		l.sessions[sessionID] = session
	}
	return session
}

func (c *conversation) add(kind transcript.EntryKind, at time.Time, text string) {
	c.last++
	c.entries = append(c.entries, transcript.FinishedEntry{
		Key: fmt.Sprintf("entry-%d", c.last), StartSequence: c.last, UpdatedSequence: c.last,
		Kind: kind, At: at, Message: textMessage(text),
	})
}

func (l *library) change(sessionID string, change func(*conversation)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change(l.sessions[sessionID])
}

func (l *library) setPrompting(sessionID string, prompting bool) {
	l.change(sessionID, func(session *conversation) { session.prompting = prompting })
}

func (l *library) fail(sessionID string, failure error) {
	l.change(sessionID, func(session *conversation) { session.failure = failure })
}

func (l *library) clear(sessionID string) {
	l.change(sessionID, func(session *conversation) { session.entries, session.last = nil, 0 })
}

func (l *library) rewind(sessionID string, keep int) {
	l.change(sessionID, func(session *conversation) {
		session.generation++
		session.last++
		session.entries = session.entries[:keep]
	})
}

func (l *library) remove(sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sessions, sessionID)
}

// pauseRead holds the first page of a session between its read and its answer, until release runs.
func (l *library) pauseRead(t *testing.T, sessionID string) (entered <-chan struct{}, release func()) {
	t.Helper()
	reached, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	previous := l.afterRead
	l.afterRead = func(id string) {
		if previous != nil {
			previous(id)
		}
		if id == sessionID {
			once.Do(func() {
				close(reached)
				<-resume
			})
		}
	}
	return reached, sync.OnceFunc(func() { close(resume) })
}

func (l *library) reads(sessionID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if session := l.sessions[sessionID]; session != nil {
		return session.reads
	}
	return 0
}

func (l *library) events() ([]string, []BuildResult) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.resets), slices.Clone(l.ready)
}

func (l *library) SearchIndexSessions(context.Context) ([]CatalogSession, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	sessions := make([]CatalogSession, 0, len(l.sessions))
	for id, session := range l.sessions {
		sessions = append(sessions, CatalogSession{ID: id, UpdatedAt: session.updatedAt})
	}
	slices.SortFunc(sessions, func(a, b CatalogSession) int { return cmp.Compare(a.ID, b.ID) })
	return sessions, nil
}

func (l *library) SearchIndexSessionExists(_ context.Context, sessionID string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.sessions[sessionID]
	return ok, nil
}

func (l *library) CountSearchIndexSessions(context.Context) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return int64(len(l.sessions)), nil
}

func (l *library) IsPrompting(sessionID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	session := l.sessions[sessionID]
	return session != nil && session.prompting
}

func (l *library) TranscriptFinished(
	_ context.Context, sessionID string, query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	page, err := l.readPage(sessionID, query)
	if err == nil && l.afterRead != nil {
		l.afterRead(sessionID)
	}
	return page, err
}

func (l *library) readPage(sessionID string, query transcript.FinishedQuery) (transcript.FinishedPage, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	session := l.sessions[sessionID]
	if session == nil {
		return transcript.FinishedPage{}, ErrNoTranscript
	}
	session.reads++
	if session.failure != nil {
		return transcript.FinishedPage{}, session.failure
	}
	page := transcript.FinishedPage{
		Generation: session.generation, LastSequence: session.last, Next: query.AfterUpdated,
	}
	for index := range session.entries {
		if session.entries[index].UpdatedSequence > query.AfterUpdated {
			if query.Limit > 0 && len(page.Entries) == query.Limit {
				page.More = true
				break
			}
			page.Entries = append(page.Entries, session.entries[index])
			page.Next = session.entries[index].UpdatedSequence
		}
	}
	return page, nil
}

func (l *library) SearchIndexReset(_ context.Context, reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resets = append(l.resets, reason)
}

func (l *library) SearchIndexReady(_ context.Context, result BuildResult) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ready = append(l.ready, result)
}
