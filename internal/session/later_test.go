package session

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store"
)

// Invariant: Move to Later stops and parks a whole hierarchy tree, keeps it out of
// the default catalog, queues agent messages without resuming it, refuses
// non-operator resumes, and brings the root back into the normal flow at its
// return time while children stay parked; an operator prompt resumes it.
// Owner: session lifecycle (Later).
func TestManagerLaterLifecycle(t *testing.T) {
	t.Parallel()

	// Invariant: existing receipts replay and new agent messages cannot queue on a parked predecessor.
	// Owner: daemon prompt admission. Suite: TestManagerLaterLifecycle.
	t.Run("Should reject new Later input after replacement and replay a completed prompt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		original := SendPromptOpts{
			Message: "Final turn before the switch", MessageID: "before-switch", IdempotencyKey: "idem-before-switch",
		}
		prompt, err := h.manager.SendPrompt(ctx, source.ID, original)
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, prompt.Events)
		if _, err := h.manager.MoveToLater(ctx, h.workspaceID, source.ID, LaterRequest{Reason: "Waiting"}); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(source, "parked-replacement")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession(parked) = %+v, %v", replacement, err)
		}
		replay, err := h.manager.SendPrompt(ctx, source.ID, original)
		if err != nil || !replay.Replayed || replay.NewTurnID != prompt.NewTurnID {
			t.Fatalf("SendPrompt(replay) = %+v, %v, want the original turn", replay, err)
		}
		_, err = h.manager.SendPrompt(ctx, source.ID, SendPromptOpts{
			Message: "Another message", MessageID: "after-switch", IdempotencyKey: "idem-after-switch",
			Origin: &acp.PromptOriginMeta{
				Kind: "session", SessionID: replacement.Child.ID, WorkspaceID: h.workspaceID, Hop: 1,
			},
		})
		if replaced, ok := errors.AsType[*store.SessionReplacedError](
			err,
		); !ok ||
			replaced.SuccessorID != replacement.Child.ID {
			t.Fatalf("SendPrompt(new message) error = %v, want successor %s", err, replacement.Child.ID)
		}
	})

	// Invariant: changing Later membership follows the visible parent and never releases work through a frozen root.
	// Owner: daemon Later lifecycle. Suite: TestManagerLaterLifecycle.
	t.Run("Should park the carried worker only through the current session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		worker := createSession(t, h.harness)
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, worker.ID, source.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(ctx, worker.ID); err != nil {
			t.Fatal(err)
		}
		opts := h.continueOpts(source, "later-replacement")
		opts.ReplaceSource = true
		replacement, err := h.manager.ContinueSession(ctx, opts)
		if err != nil || replacement.Child == nil {
			t.Fatalf("ContinueSession() = %+v, %v", replacement, err)
		}
		if _, err := h.manager.Resume(ctx, worker.ID); err != nil {
			t.Fatal(err)
		}
		releaser := &recordingLaterReleaser{}
		h.manager.SetLaterProcessReleaser(releaser)
		request := LaterRequest{Reason: "Waiting"}
		_, err = h.manager.MoveToLater(ctx, h.workspaceID, source.ID, request)
		if replaced, ok := errors.AsType[*store.SessionReplacedError](
			err,
		); !ok ||
			replaced.SuccessorID != replacement.Child.ID {
			t.Fatalf("MoveToLater(predecessor) error = %v", err)
		}
		status, err := h.manager.Status(ctx, worker.ID)
		if err != nil || status.State != StateActive || status.Later != nil || len(releaser.terminatedIDs()) != 0 {
			t.Fatalf("worker changed after predecessor refusal: %+v, %v", status, err)
		}
		if _, err := h.manager.MoveToLater(ctx, h.workspaceID, replacement.Child.ID, request); err != nil {
			t.Fatal(err)
		}
		status, err = h.manager.Status(ctx, worker.ID)
		if err != nil || status.State != StateStopped || status.Later == nil {
			t.Fatalf("worker not parked through successor: %+v, %v", status, err)
		}
	})

	// Invariant: a canceled Later move releases family locks while an admitted spawn is still pending.
	// Owner: daemon Later lifecycle. Suite: TestManagerLaterLifecycle.
	t.Run("Should release family locks when Later is canceled during a spawn", func(t *testing.T) {
		t.Parallel()
		h, _ := newMentionHarness(t)
		parent := createSession(t, h)
		releaser := &recordingLaterReleaser{}
		h.manager.SetLaterProcessReleaser(releaser)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		h.manager.spawnMu.Lock()
		done := make(chan error, 1)
		var workers sync.WaitGroup
		defer func() {
			h.manager.spawnMu.Unlock()
			workers.Wait()
		}()
		workers.Go(func() {
			_, err := h.manager.MoveToLater(ctx, h.workspaceID, parent.ID, LaterRequest{})
			done <- err
		})
		waitForCondition(t, "Later releasing the parent", func() bool {
			return slices.Equal(releaser.terminatedIDs(), []string{parent.ID})
		})
		_, unlock, err := h.manager.lockConversationOperation(ctx, parent.ID)
		if err != nil {
			t.Fatalf("parent lock remained held during the spawn wait: %v", err)
		}
		unlock()
		if err := ctx.Err(); err != nil {
			t.Fatalf("spawn wait held the parent lock until the request deadline: %v", err)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("MoveToLater() = %v, want cancellation", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("MoveToLater waited for the spawn after cancellation")
		}
		deleteCtx, cancelDelete := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancelDelete()
		if err := h.manager.Delete(deleteCtx, parent.ID); err != nil {
			t.Fatalf("Delete() after canceled Later move = %v", err)
		}
	})

	t.Run("Should refuse Later before releasing a live main, its child or its monitor", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, db := newMentionHarness(t)
		releaser := &recordingLaterReleaser{}
		h.manager.SetLaterProcessReleaser(releaser)
		main := createSession(t, h)
		child, err := h.manager.Spawn(ctx, &SpawnOpts{ParentSessionID: main.ID, AgentName: "coder", TTL: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Instances().Adopt(ctx, agentinstance.Instance{
			ProfileID: main.Info().ProfileID, AgentName: main.Info().AgentName, WorkspaceID: h.workspaceID,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		monitors := newMoveMonitorService(t, db, h.manager, time.Now().UTC())
		timer, err := monitors.Create(ctx, monitor.Spec{
			SessionID: main.ID, WorkspaceID: h.workspaceID, ProfileID: main.Info().ProfileID,
			Kind: monitor.KindTimer, Description: "Check build", Delay: time.Hour,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.manager.MoveToLater(ctx, h.workspaceID, main.ID, LaterRequest{})
		if !errors.Is(err, ErrSessionLaterInstanceMain) {
			t.Fatalf("MoveToLater(main) = %v", err)
		}
		for _, id := range []string{main.ID, child.ID} {
			info, err := h.manager.Status(ctx, id)
			if err != nil || info.State != StateActive || info.Later != nil {
				t.Fatalf("session %s after refusal = %+v, %v", id, info, err)
			}
		}
		if ids := releaser.terminatedIDs(); len(ids) != 0 || h.notifier.stoppedCount() != 0 {
			t.Fatalf("released %v, stopped %d", ids, h.notifier.stoppedCount())
		}
		rows, err := db.LoadMonitors(ctx)
		if err != nil || len(rows) != 1 || rows[0].Monitor.ID != timer.ID ||
			rows[0].Monitor.Status != monitor.StatusActive {
			t.Fatalf("monitors after refusal = %+v, %v", rows, err)
		}
	})

	t.Run("Should park a session tree and return it at its return time", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var clockMu sync.Mutex
		now := time.Now().UTC()
		clock := func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return now }
		h, _ := newMentionHarness(t, WithNow(clock))
		releaser := &recordingLaterReleaser{}
		h.manager.SetLaterProcessReleaser(releaser)
		parent := createSession(t, h)
		child, err := h.manager.Spawn(ctx, &SpawnOpts{ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour})
		if err != nil {
			t.Fatalf("Spawn() error = %v", err)
		}

		returnAt := now.Add(time.Hour)
		parked, err := h.manager.MoveToLater(ctx, h.workspaceID, parent.ID, LaterRequest{
			Reason: " revisit after the billing spec ", ReturnAt: &returnAt,
		})
		if err != nil {
			t.Fatalf("MoveToLater() error = %v", err)
		}
		if parked.Later == nil || parked.Later.Reason != "revisit after the billing spec" ||
			parked.Later.ReturnAt == nil || !parked.Later.ReturnAt.Equal(returnAt) {
			t.Fatalf("MoveToLater() later = %#v, want trimmed reason and return time", parked.Later)
		}
		for _, id := range []string{parent.ID, child.ID} {
			info, statusErr := h.manager.Status(ctx, id)
			if statusErr != nil {
				t.Fatalf("Status(%s) error = %v", id, statusErr)
			}
			if info.State != StateStopped || info.Later == nil {
				t.Fatalf("Status(%s) = state %q later %#v, want stopped and parked", id, info.State, info.Later)
			}
		}
		if got := releaser.terminatedIDs(); !slices.Equal(got, []string{parent.ID, child.ID}) {
			t.Fatalf("terminated processes for %v, want parent then child", got)
		}
		assertLaterCatalog(t, h, LaterExclude, nil)
		assertLaterCatalog(t, h, LaterOnly, []string{parent.ID, child.ID})

		result, err := h.manager.SendPrompt(ctx, parent.ID, SendPromptOpts{
			Message: "status?", MessageID: "msg-later", IdempotencyKey: "idem-later",
			Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: child.ID, WorkspaceID: h.workspaceID, Hop: 1},
		})
		if err != nil {
			t.Fatalf("SendPrompt(agent) error = %v", err)
		}
		if got := result.Outcome().Disposition; got != DispositionLater {
			t.Fatalf("SendPrompt(agent) disposition = %q, want %q", got, DispositionLater)
		}
		retry, err := h.manager.SendPrompt(ctx, parent.ID, SendPromptOpts{
			Message: "status?", MessageID: "msg-later", IdempotencyKey: "idem-later",
			Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: child.ID, WorkspaceID: h.workspaceID, Hop: 1},
		})
		if err != nil || !retry.Replayed || retry.Outcome().Disposition != DispositionLater {
			t.Fatalf("SendPrompt(agent retry) = %+v, %v, want the replayed Later result", retry, err)
		}
		info, err := h.manager.Status(ctx, parent.ID)
		if err != nil || info.State != StateStopped || info.Later == nil || info.Later.PendingMessages != 1 {
			t.Fatalf("Status(after agent message) = %#v, %v, want parked with one pending message", info, err)
		}
		if _, err := h.manager.Resume(ctx, parent.ID); !errors.Is(err, ErrSessionInLater) {
			t.Fatalf("Resume(parked) error = %v, want ErrSessionInLater", err)
		}
		orphan := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, orphan.ID) })
		if _, err := h.manager.AdoptSession(ctx, h.workspaceID, orphan.ID, parent.ID); !errors.Is(
			err, ErrSessionReparentRefused,
		) {
			t.Fatalf("AdoptSession(parked parent) error = %v, want a reparent refusal", err)
		}

		clockMu.Lock()
		now = returnAt
		clockMu.Unlock()
		returned, err := h.manager.ReturnDueLaterSessions(ctx)
		if err != nil || returned != 1 {
			t.Fatalf("ReturnDueLaterSessions() = %d, %v, want the parent", returned, err)
		}
		info, err = h.manager.Status(ctx, parent.ID)
		if err != nil || info.Later != nil || info.LaterReturnedAt == nil {
			t.Fatalf("Status(returned) = %#v, %v, want back from Later", info, err)
		}
		if got := BadgeForInfo(info); got != BadgeNeedsAttention {
			t.Fatalf("BadgeForInfo(returned) = %q, want %q so it lands in Needs you", got, BadgeNeedsAttention)
		}
		childInfo, err := h.manager.Status(ctx, child.ID)
		if err != nil || childInfo.Later == nil {
			t.Fatalf("Status(child after return) = %#v, %v, want child still parked", childInfo, err)
		}
		if _, err := h.manager.ResumeFromLater(ctx, h.workspaceID, parent.ID, true); err != nil {
			t.Fatalf("ResumeFromLater(with children) error = %v", err)
		}
		if childInfo, err = h.manager.Status(ctx, child.ID); err != nil || childInfo.Later != nil {
			t.Fatalf("Status(child after Back from Later) = %#v, %v, want it out of Later", childInfo, err)
		}
	})

	t.Run("Should resume a parked session for an operator prompt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, _ := newMentionHarness(t)
		sess := createSession(t, h)
		if _, err := h.manager.MoveToLater(ctx, h.workspaceID, sess.ID, LaterRequest{}); err != nil {
			t.Fatalf("MoveToLater() error = %v", err)
		}
		result, err := h.manager.SendPrompt(ctx, sess.ID, SendPromptOpts{
			Message: "back to work", Caller: PromptCaller{Kind: "human", ID: "operator"},
		})
		if err != nil {
			t.Fatalf("SendPrompt(operator) error = %v", err)
		}
		collectEvents(t, result.Events)
		info, err := h.manager.Status(ctx, sess.ID)
		if err != nil || info.State != StateActive || info.Later != nil {
			t.Fatalf("Status(after operator prompt) = %#v, %v, want active and out of Later", info, err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
	})

	t.Run("Should keep a multi-line Markdown reason and reject one past the limit", func(t *testing.T) {
		t.Parallel()
		h, _ := newMentionHarness(t)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		_, err := h.manager.MoveToLater(t.Context(), h.workspaceID, sess.ID, LaterRequest{
			Reason: strings.Repeat("a", MaxLaterReasonLength+1),
		})
		if !errors.Is(err, ErrSessionLaterInvalid) {
			t.Fatalf("MoveToLater(too long) error = %v, want ErrSessionLaterInvalid", err)
		}
		atLimit := strings.Repeat("a", MaxLaterReasonLength)
		parked, err := h.manager.MoveToLater(t.Context(), h.workspaceID, sess.ID, LaterRequest{Reason: atLimit})
		if err != nil || parked.Later == nil || parked.Later.Reason != atLimit {
			t.Fatalf("MoveToLater(at limit) = %#v, %v, want the reason kept", parked, err)
		}
		parked, err = h.manager.MoveToLater(t.Context(), h.workspaceID, sess.ID, LaterRequest{
			Reason: " Waiting on **review**\r\n\r\n- rerun the gate\r\n- ping the owner ",
		})
		if err != nil {
			t.Fatalf("MoveToLater(multi-line) error = %v", err)
		}
		want := "Waiting on **review**\n\n- rerun the gate\n- ping the owner"
		if parked.Later == nil || parked.Later.Reason != want {
			t.Fatalf("MoveToLater(multi-line) later = %#v, want reason %q", parked.Later, want)
		}
	})
}

// Invariant: surfaces that cannot render Markdown (the back-from-Later
// notification) read a Later reason as one plain line, and plain reasons stay
// unchanged. Owner: session lifecycle (Later).
func TestLaterReasonPlainText(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve the name and the plain reason as the translatable notice context", func(t *testing.T) {
		t.Parallel()
		returned := store.SessionLaterReturn{Name: "Release", Reason: "**waiting** for notes"}
		if got := laterReturnNotificationBody(returned); got != "Release — waiting for notes" {
			t.Fatalf("later notification body = %q", got)
		}
	})

	cases := []struct {
		name   string
		reason string
		want   string
	}{
		{
			name:   "Should keep a plain reason",
			reason: "revisit after the billing spec",
			want:   "revisit after the billing spec",
		},
		{
			name:   "Should drop inline Markdown delimiters and keep link text",
			reason: "Waiting on **review** of *the* `gate` in ~~old~~ [the spec](https://compozy.com) 3 \\* 4",
			want:   "Waiting on review of the gate in old the spec 3 * 4",
		},
		{
			name:   "Should join list items and paragraphs into one line",
			reason: "Blocked:\n\n- rerun the gate\n2. ping the owner",
			want:   "Blocked: · rerun the gate · ping the owner",
		},
		{name: "Should keep snake_case words", reason: "fix later_return_at", want: "fix later_return_at"},
		{
			name:   "Should keep Markdown characters inside code spans literal",
			reason: "Run `echo **ready**` first",
			want:   "Run echo **ready** first",
		},
		{name: "Should restore escaped characters literally", reason: `\*important\*`, want: "*important*"},
		{
			name:   "Should drop link destinations with nested parentheses",
			reason: "see [spec](https://example.com/a_(v2)) and [docs](https://example.com/a_(b(c)))",
			want:   "see spec and docs",
		},
		{name: "Should strip underscore emphasis", reason: "Waiting on _review_", want: "Waiting on review"},
		{name: "Should strip nested block markers", reason: "> - rerun gate", want: "rerun gate"},
		{name: "Should keep a double-backtick code span literal", reason: "run ``**go**`` now", want: "run **go** now"},
		{
			name:   "Should read table rows as their cells",
			reason: "| step | owner |\n| --- | --- |\n| gate | **me** |\n| ship | ops |",
			want:   "step · owner · gate · me · ship · ops",
		},
		{name: "Should break words at a line-break tag", reason: "first<br>second", want: "first · second"},
		{
			name:   "Should decode character references outside code and escapes",
			reason: "AT&amp;T `a&amp;b` \\&amp; &#169;",
			want:   "AT&T a&amp;b &amp; ©",
		},
		{
			name:   "Should decode each character reference once",
			reason: "&#38;copy; &amp;amp; &copy",
			want:   "&copy; &amp; &copy",
		},
		{
			name:   "Should drop raw HTML and keep the text between inline tags",
			reason: "<b>urgent</b> first\n\n<div>\nhidden\n</div>\n\nthen ship",
			want:   "urgent first · then ship",
		},
		{
			name:   "Should read fenced code lines without their fences",
			reason: "Blocked:\n\n```\nrun gate\n```",
			want:   "Blocked: · run gate",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := LaterReasonPlainText(tc.reason); got != tc.want {
				t.Fatalf("LaterReasonPlainText(%q) = %q, want %q", tc.reason, got, tc.want)
			}
		})
	}
}

func assertLaterCatalog(t *testing.T, h *harness, filter store.SessionLaterFilter, want []string) {
	t.Helper()
	page, err := h.manager.ListPage(t.Context(), ListQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: h.workspaceID,
		Later:       filter,
		Limit:       10,
	})
	if err != nil {
		t.Fatalf("ListPage(later=%s) error = %v", filter, err)
	}
	got := make([]string, 0, len(page.Sessions))
	for _, info := range page.Sessions {
		got = append(got, info.ID)
	}
	slices.Sort(got)
	expected := slices.Clone(want)
	slices.Sort(expected)
	if !slices.Equal(got, expected) || page.Total != len(expected) {
		t.Fatalf("ListPage(later=%s) = %v total=%d, want %v", filter, got, page.Total, expected)
	}
}

// recordingLaterReleaser stands in for daemon process attribution at the
// session layer's I/O boundary.
type recordingLaterReleaser struct {
	mu         sync.Mutex
	terminated []string
}

func (r *recordingLaterReleaser) CaptureSessionProcesses(context.Context) error { return nil }

func (r *recordingLaterReleaser) TerminateSessionProcesses(_ context.Context, info *Info) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.terminated = append(r.terminated, info.ID)
	return nil
}

func (r *recordingLaterReleaser) terminatedIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.terminated)
}
