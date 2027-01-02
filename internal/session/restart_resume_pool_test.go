package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

// Invariant: restart recovery resumes eligible ordinary sessions with bounded concurrency while
// instance mains go first, a parent settles before its child, and sessions sharing a worktree keep
// their serial order. Owner: session restart continuation.
func TestRestartResumePool(t *testing.T) {
	t.Parallel()
	const skipped = "[COMPOZY ANSWER - QUESTION FROM BEFORE A RESTART]\n" +
		"You asked: Which currency?\nThe operator skipped this question.\n"
	const instruction = "Continue the interrupted work without an answer. Do not ask any skipped question again. " +
		"Verify the current state before you repeat an action."
	const skipMessage = skipped + instruction
	for _, tc := range []struct {
		name, decision, proof, input string
		crashes                      int
		replay                       bool
	}{
		{name: "Should carry an unconfirmed operator message", input: "finish the work"},
		{name: "Should carry the original message once after two more crashes", crashes: 2, input: "finish the work"},
		{name: "Should keep the continuation unchanged after provider output", proof: acp.EventTypeAgentMessage},
		{name: "Should keep the continuation unchanged after a prompt response", proof: acp.EventTypePromptDelivery},
		{name: "Should carry the question and answer after two crashes", decision: "answer", crashes: 2,
			input: "[COMPOZY ANSWER - QUESTION FROM BEFORE A RESTART]\nYou asked: Which currency?\n" +
				"The operator answered: BRL\nContinue the interrupted work. Verify the current state before you repeat an action."},
		{name: "Should continue once without Skip after expiry and a crash", decision: "expire",
			proof: acp.EventTypeAgentMessage, crashes: 1},
		{name: "Should deliver Skip on the first continuation", decision: "skip", input: skipMessage},
		{name: "Should list each skipped question", decision: "skip batch",
			input: skipped + "You asked: Which account?\nThe operator skipped this question.\n" + instruction},
		{name: "Should retry Skip after failure before the input event", decision: "retry skip", input: skipMessage},
		{name: "Should carry Skip after a crash", decision: "skip", crashes: 1, input: skipMessage},
		{name: "Should carry Skip once after two crashes", decision: "skip", crashes: 2, input: skipMessage},
		{name: "Should replay Skip once on a new thread", decision: "skip", replay: true,
			crashes: 1, input: skipMessage},
		{name: "Should leave the original message in replay on a new thread", replay: true, crashes: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, target := interruptedRestartWithBudget(t, compozyconfig.DefaultSessionRestartConfig(), nil,
				func(h *harness, target *Session) {
					if tc.proof != "" {
						event := acp.AgentEvent{
							TurnID:    target.CurrentTurnID(),
							Type:      tc.proof,
							Text:      "accepted",
							Timestamp: h.manager.now(),
						}
						if err := h.manager.recordEvent(ctx, target, event); err != nil {
							t.Fatal(err)
						}
					}
					if tc.decision != "" {
						at := h.manager.now().UTC()
						request := toolspkg.ClarifyPending{
							RequestID: "refund", SessionID: target.ID, AgentName: target.Info().AgentName,
							WorkspaceID: h.workspaceID, Mode: toolspkg.ClarifyModeBlocking,
							Question: "Which currency?", AskedAt: at, Deadline: at.Add(time.Hour),
						}
						if tc.decision == "skip batch" {
							request.Questions = []toolspkg.ClarifyItem{
								{Question: request.Question}, {Question: "Which account?"},
							}
						}
						if err := h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
							Status: toolspkg.ClarifyStatusPending, Request: request, At: at,
						}); err != nil {
							t.Fatal(err)
						}
					}
				})
			m := h.manager
			if _, err := m.ExpireRestartInteractions(ctx, target.ID); err != nil {
				t.Fatal(err)
			}
			decision := tc.decision
			for range tc.crashes {
				crashAfterRestartInput(t, m, target.ID, decision)
				decision = ""
			}
			if tc.replay {
				h.driver.mu.Lock()
				h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
					if opts.ResumeSessionID != "" {
						return nil, acp.ErrAgentDoesNotSupportSession
					}
					return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-replay"), nil
				}
				h.driver.mu.Unlock()
			}
			switch decision {
			case "skip", "skip batch":
				scope := toolspkg.Scope{
					Operator:    true,
					SessionID:   target.ID,
					WorkspaceID: h.workspaceID,
					AgentName:   target.Info().AgentName,
				}
				result, err := m.ResolveOrphanedClarification(
					ctx,
					scope,
					"refund",
					toolspkg.ClarifyAnswerRequest{Cancel: true},
				)
				if err != nil || !result.Canceled {
					t.Fatalf("skip = %+v, %v", result, err)
				}
			case "retry skip":
				row, err := m.interruptions().SessionInterruption(ctx, target.ID, "")
				if err != nil || row == nil {
					t.Fatalf("interruption = %+v, %v", row, err)
				}
				retryRestartQuestion(t, m, row, &store.PendingInteractionTransition{
					InteractionID: row.QuestionID, At: m.now(), ResolvedBy: "operator:control",
					Status: store.PendingInteractionStatusCanceled, Resolution: restartQuestionSkipped,
				}, false, false, false)
			default:
				if started, err := m.ResumeInterruptedSession(ctx, target.ID); err != nil || !started {
					t.Fatalf("continuation = %t, %v", started, err)
				}
			}
			waitForCondition(t, "one continuation", func() bool { return len(managerPromptCalls(h)) >= 2 })
			if err := m.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			calls := managerPromptCalls(h)
			if len(calls) != 2 || calls[1].TurnID == calls[0].TurnID {
				t.Fatalf("provider prompts = %+v", calls)
			}
			message := calls[1].Message
			if tc.replay {
				if strings.Count(message, "finish the work") != 1 || !strings.Contains(message, resumeReplayOpenTag) {
					t.Fatalf("replay = %q", message)
				}
				if tc.decision == "skip" {
					encoded, err := json.Marshal(tc.input)
					if err != nil || !strings.Contains(message, string(encoded)) ||
						strings.Count(message, "The operator skipped this question.") != 1 {
						t.Fatalf("Skip in replay = %q, %v", message, err)
					}
				}
				_, message, _ = strings.Cut(message, "\n\nUser request:\n\n")
			}
			want := restartContinueMessage
			if decision != "" {
				want = tc.input
			} else if tc.input != "" && !tc.replay {
				want += "\n\nYou may not have received the following message before the restart. " +
					"Do not repeat work that you already completed.\n\n" + tc.input
			}
			if message != want {
				t.Fatalf("continuation = %q, want %q", message, want)
			}
			rows, err := m.Events(ctx, target.ID, store.EventQuery{
				Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 10, Forward: true,
			})
			if err != nil || len(rows) != 2+tc.crashes || rows[0].Type != acp.EventTypeUserMessage {
				t.Fatalf("recorded inputs = %d, %v", len(rows), err)
			}
			recorded := tc.input
			if tc.decision == "expire" {
				recorded = restartContinueMessage
			}
			for i, row := range rows[1:] {
				event, err := transcript.UnmarshalAgentEvent(row.Content)
				if err != nil || row.Type != acp.EventTypeSyntheticReentry ||
					strings.Contains(event.Text, restartUncertainInput) {
					t.Fatalf("duplicate input = %+v, %v", row, err)
				}
				if i == 0 && tc.decision != "" && event.Text != recorded {
					t.Fatalf("recorded continuation = %q, want %q", event.Text, recorded)
				}
			}
		})
	}
	t.Run("Should preserve the replay metadata of an attachment without creating a new upload", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, target := interruptedRestartSession(t)
		event := acp.AgentEvent{Type: acp.EventTypeUserMessage, TurnID: "turn-file", Timestamp: h.manager.now()}
		event = event.WithAttachments([]acp.EventAttachment{{
			ID: "att-notes", Name: "notes.txt", MIMEType: "text/plain", Bytes: 4, Kind: "file",
		}})
		if _, err := h.manager.recordInactivePromptInputEvent(ctx, target.ID, event, "", ""); err != nil {
			t.Fatal(err)
		}
		got, err := h.manager.restartInputContext(ctx, target.ID, event.TurnID)
		if err != nil {
			t.Fatal(err)
		}
		_, raw, ok := strings.Cut(got, "Attachments\n")
		var refs []acp.EventAttachment
		if !ok || json.Unmarshal([]byte(raw), &refs) != nil || !slices.Equal(refs, event.Attachments()) {
			t.Fatalf("recovered attachment = %q", got)
		}
	})
	t.Run("Should continue an upgraded turn once after admission opens", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var gate admission.Gate
		h, target := interruptedRestartSession(t, WithWorkAdmissionChecker(&gate))
		m := h.manager
		m.SetRestartPolicy(m.now(), time.Time{}, false)
		db := m.inputQueueStore.(*globaldb.GlobalDB)
		_, err := db.DB().ExecContext(ctx, `UPDATE session_interruptions SET
 id = 'upgrade-' || session_id, turn_id = '', restart_id = '', state = 'unchecked', reason = ''
 WHERE session_id = ? AND state = 'held'`, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		lease, err := gate.Acquire("update")
		if err != nil {
			t.Fatal(err)
		}
		if err := m.RunInterruptionUpgrade(ctx); err != nil {
			t.Fatal(err)
		}
		row, err := db.SessionInterruption(ctx, target.ID, "")
		if err != nil || row == nil || row.State != store.InterruptionHeld || row.TurnID == "" {
			t.Fatalf("upgraded interruption = %+v, %v", row, err)
		}
		attempts := func(want int) {
			t.Helper()
			rows, err := m.Events(ctx, target.ID, store.EventQuery{Type: restartAttemptEvent, Limit: 2})
			if err != nil || len(rows) != want {
				t.Fatalf("attempts = %d, want %d, error = %v", len(rows), want, err)
			}
		}
		attempts(0)
		if _, live := m.Get(target.ID); live || len(managerPromptCalls(h)) != 1 {
			t.Fatal("provider received work during drain")
		}
		if !lease.Release() {
			t.Fatal("lost drain lease")
		}
		m.ResumeQueuedInputDispatch()
		m.ResumeQueuedInputDispatch()
		waitForCondition(t, "upgraded continuation", func() bool { return len(managerPromptCalls(h)) >= 2 })
		if err := m.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := m.bootResumeAttempt(ctx, target.ID, false, &restartAttempt{number: 1}); err != nil {
			t.Fatal(err)
		}
		attempts(1)
		calls := managerPromptCalls(h)
		if len(calls) != 2 || !strings.Contains(calls[1].Message, "The daemon restarted") {
			t.Fatalf("provider calls = %+v", calls)
		}
	})
	// Recovery owns dispatch order even when input arrives before a provider exists.
	for _, tc := range []struct {
		name                                                                        string
		interrupted, disabled, stopped, paused, completedDuringDrain, operatorQueue bool
	}{
		{name: "Should keep inactive work open to manual input after an explicit stop", interrupted: true, stopped: true},
		{name: "Should accept a queued operator message after a daemon stop", interrupted: true, stopped: true, operatorQueue: true},
		{name: "Should admit manual input during a recovery pause", interrupted: true, paused: true},
		{name: "Should deliver queued input when the captured turn completes during drain", completedDuringDrain: true},
		{name: "Should reopen a settled shutdown session for queued work without repeating its turn"},
		{name: "Should continue the interrupted turn before queued input after two shutdowns", interrupted: true},
		{
			name:        "Should admit manual input before the pool when automatic continuation is disabled",
			interrupted: true, disabled: true,
		},
	} {
		interruptedTurn := tc.interrupted
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: time.Millisecond}),
				WithDaemonShutdownTurnGrace(
					daemonShutdownTurnTerminalGrace,
				),
				WithSessionPromptAdmissionStore(db),
				WithSessionInputQueueStore(db),
			)
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			if interruptedTurn {
				h.driver.promptHook = restartPromptUntilProcessExit(t)
			}
			stream, err := h.manager.Prompt(ctx, target.ID, "initial work")
			if err != nil {
				t.Fatal(err)
			}
			if !interruptedTurn {
				collectEvents(t, stream)
				if tc.completedDuringDrain {
					meta := target.Meta()
					if err := h.manager.appendRestartEvent(
						ctx,
						&meta,
						restartInterruptedEvent,
						*meta.RestartBoundary,
						"Interrupted.",
					); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			if interruptedTurn {
				collectEvents(t, stream)
			}
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			simulateDaemonRestart(h.manager)
			if tc.stopped || tc.paused {
				var cutoff time.Time
				if tc.stopped {
					if err := h.manager.PrepareDaemonShutdown(ctx, false); err != nil {
						t.Fatal(err)
					}
					cutoff = h.manager.now()
					simulateDaemonRestart(h.manager)
				}
				h.manager.SetRestartPolicy(h.manager.now(), cutoff, tc.paused)
			}
			if tc.disabled {
				h.resolver.mu.Lock()
				for key, workspace := range h.resolver.byRef {
					workspace.Config.Session.Restart.AutoContinue = false
					h.resolver.byRef[key] = workspace
				}
				h.resolver.mu.Unlock()
			}
			infos, err := h.manager.ListAll(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.CaptureRestartInterruptions(ctx, infos); err != nil {
				t.Fatal(err)
			}
			if tc.stopped || tc.paused {
				if _, held := h.manager.restartInputsHeld.Load(target.ID); held {
					t.Fatal("boot reserved input for a deferred interruption")
				}
				if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
				if settled, err := h.manager.RestartInterruptionSettled(ctx, target.ID); err != nil || settled {
					t.Fatalf("deferred interruption settled = %t, %v", settled, err)
				}
				if _, live := h.manager.Get(target.ID); live {
					t.Fatal("automatic recovery reopened a deferred session")
				}
			}
			if tc.disabled || tc.stopped || tc.paused {
				opts := SendPromptOpts{Message: "manual work"}
				if tc.operatorQueue {
					// A message from an agent or one that targets an old turn cannot reopen the session.
					for _, blocked := range []SendPromptOpts{
						{Message: "agent work", Caller: PromptCaller{Kind: "agent"}, Mode: BusyInputModeQueue},
						{Message: "stale work", Caller: PromptCaller{Kind: "human"}, Mode: BusyInputModeQueue, ExpectedTurnID: "old"},
					} {
						if _, err := h.manager.SendPrompt(
							ctx,
							target.ID,
							blocked,
						); !errors.Is(
							err,
							ErrSessionNotActive,
						) {
							t.Fatalf("explicit queue mode for %+v = %v", blocked.Caller, err)
						}
					}
					opts.Caller, opts.Mode = PromptCaller{Kind: "human"}, BusyInputModeQueue
				}
				result, err := h.manager.SendPrompt(ctx, target.ID, opts)
				if err != nil || result.Events == nil {
					t.Fatalf("manual input = %+v, %v", result, err)
				}
				collectEvents(t, result.Events)
				if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
					t.Fatal(err)
				}
				calls := managerPromptCalls(h)
				if len(calls) != 2 || !strings.Contains(calls[1].Message, "manual work") {
					t.Fatalf("unexpected provider calls: %+v", calls)
				}
				return
			}
			if interruptedTurn {
				_, err = h.manager.SendPrompt(
					ctx,
					target.ID,
					SendPromptOpts{Message: "stale work", Mode: BusyInputModeInterrupt, ExpectedTurnID: "turn-stale"},
				)
				if !errors.Is(err, ErrPromptNotInProgress) {
					t.Fatalf("turn-fenced input error = %v", err)
				}
				result, err := h.manager.SendPrompt(ctx, target.ID, SendPromptOpts{Message: "queued work"})
				if err != nil || result.Status != store.SessionPromptResultStatusQueued {
					t.Fatalf("boot input = %+v, %v", result, err)
				}
				if _, active := h.manager.Get(target.ID); active {
					t.Fatal("input reopened the provider before recovery")
				}
				if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
					t.Fatal(err)
				}
				simulateDaemonRestart(h.manager)
				if err := h.manager.CaptureRestartInterruptions(ctx, infos); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
					ID: "restart-queued", SessionID: target.ID, Text: "queued work", QueueCap: 3, Now: h.manager.now(),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.manager.ResumeInterruptedSessions(ctx, CheckpointResumeFilter{}); err != nil {
				t.Fatal(err)
			}
			attempts, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: restartAttemptEvent, Limit: 2})
			if err != nil || len(attempts) != 1 {
				t.Fatalf("restart attempts = %d, %v", len(attempts), err)
			}
			want := []string{"initial work", "queued work"}
			if interruptedTurn {
				want = []string{"initial work", "The daemon restarted", "queued work"}
			}
			waitForCondition(
				t,
				"restart queue dispatch",
				func() bool { return len(managerPromptCalls(h)) >= len(want) },
			)
			if err := h.manager.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			calls := managerPromptCalls(h)
			if len(calls) != len(want) {
				t.Fatalf("provider calls = %d, want %d", len(calls), len(want))
			}
			for index, message := range want {
				if !strings.Contains(calls[index].Message, message) {
					t.Fatalf("prompt %d = %q, want %q", index, calls[index].Message, message)
				}
			}
		})
	}
	interrupted := func(id string, mutate ...func(*Info)) *Info {
		info := &Info{ID: id, Type: SessionTypeUser, StopReason: store.StopShutdown}
		for _, apply := range mutate {
			apply(info)
		}
		return info
	}
	childOf := func(parent string) func(*Info) {
		return func(info *Info) { info.Lineage = &store.SessionLineage{ParentSessionID: parent} }
	}
	inWorktree := func(id string) func(*Info) { return func(info *Info) { info.WorktreeID = id } }
	instanceMain := func(info *Info) { info.InstanceID = "inst-1" }

	t.Run("Should order mains first and record parent and worktree dependencies", func(t *testing.T) {
		t.Parallel()
		items := planRestartResumes([]*Info{
			interrupted("child", childOf("parent"), inWorktree("wt-1")),
			interrupted("plain"),
			nil,
			{ID: "explicit-stop", Type: SessionTypeUser, StopReason: store.StopUserCanceled},
			{ID: "spawned", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{ParentSessionID: "parent", SpawnRole: DefaultSpawnRole}},
			{ID: "delegated", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{SpawnRole: store.SubagentSpawnRole}},
			{ID: "internal", Type: SessionTypeSpawned, StopReason: store.StopShutdown,
				Lineage: &store.SessionLineage{SpawnRole: SpawnRoleAutoTitle}},
			interrupted("parent", inWorktree("wt-1")),
			interrupted("main", instanceMain),
			interrupted("sibling", inWorktree("wt-1")),
		})
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.id)
		}
		if want := []string{"main", "plain", "parent", "sibling", "child", "spawned"}; !slices.Equal(ids, want) {
			t.Fatalf("resume order = %v, want %v", ids, want)
		}
		wantAfter := [][]int{nil, nil, nil, {2}, {2, 3}, {2}}
		for index, item := range items {
			if !slices.Equal(item.after, wantAfter[index]) {
				t.Fatalf("item %q waits for %v, want %v", item.id, item.after, wantAfter[index])
			}
		}
	})

	t.Run("Should keep monitor owners under one unplanned parent in series", func(t *testing.T) {
		t.Parallel()
		items := planMonitorOwnerResumes([]*Info{
			interrupted("first", childOf("absent")),
			interrupted("alone"),
			interrupted("second", childOf("absent"), inWorktree("wt-1")),
			interrupted("third", childOf("absent"), inWorktree("wt-1")),
		})
		wantAfter := map[string][]int{"first": nil, "alone": nil, "second": {0}, "third": {2}}
		if len(items) != len(wantAfter) {
			t.Fatalf("planned items = %+v, want %d", items, len(wantAfter))
		}
		for _, item := range items {
			if !slices.Equal(item.after, wantAfter[item.id]) {
				t.Fatalf("owner %q waits for %v, want %v", item.id, item.after, wantAfter[item.id])
			}
		}
	})

	t.Run("Should bound concurrency and start dependents only after their owners settle", func(t *testing.T) {
		t.Parallel()
		items := []restartResumeItem{
			{id: "a"}, {id: "b"}, {id: "c"}, {id: "d", after: []int{0}}, {id: "e", after: []int{3}},
		}
		var mu sync.Mutex
		running, peak := 0, 0
		var settled []string
		release := make(chan struct{})
		entered := make(chan string, len(items))
		done := make(chan error, 1)
		go func() {
			done <- runRestartResumes(t.Context(), items, 2, func(_ context.Context, id string) {
				mu.Lock()
				running++
				peak = max(peak, running)
				for _, item := range items {
					if item.id != id {
						continue
					}
					for _, dependency := range item.after {
						if !slices.Contains(settled, items[dependency].id) {
							t.Errorf("%q started before %q settled", id, items[dependency].id)
						}
					}
				}
				mu.Unlock()
				entered <- id
				<-release
				mu.Lock()
				running--
				settled = append(settled, id)
				mu.Unlock()
			})
		}()
		first, second := <-entered, <-entered
		if got := []string{first, second}; !slices.Contains(got, "a") || !slices.Contains(got, "b") {
			t.Fatalf("first resumes = %v, want the two highest-priority sessions", got)
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatalf("runRestartResumes() error = %v", err)
		}
		if peak != 2 || len(settled) != len(items) {
			t.Fatalf("peak concurrency = %d, settled = %v; want 2 in flight and every session settled", peak, settled)
		}
	})

	t.Run("Should stop starting sessions once canceled", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		var resumed []string
		err := runRestartResumes(ctx, []restartResumeItem{{id: "a"}, {id: "b"}}, 1,
			func(_ context.Context, id string) {
				resumed = append(resumed, id)
				cancel()
			})
		if !errors.Is(err, context.Canceled) || !slices.Equal(resumed, []string{"a"}) {
			t.Fatalf("runRestartResumes() = %v after resuming %v; want cancellation after the first", err, resumed)
		}
	})
}

// The session manager owns qualification. SQLite arbitrates the queue entry and the receipt.
func TestRestartClaimCompetition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                     string
		refused, output, planned bool
	}{
		{name: "Should retry a saved continuation after a delivery cursor read fails"},
		{name: "Should keep Continue after a failed cursor read and a planned restart", planned: true},
		{name: "Should capture a dispatch with provider output on a planned restart", refused: true, output: true, planned: true},
		{name: "Should retry a saved continuation after the provider refuses the prompt", refused: true},
		{name: "Should refuse a retry after provider output despite a dispatch failure", refused: true, output: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testRecordedRestartFailure(t, tc.refused, tc.output, tc.planned)
		})
	}
	for _, tc := range []restartDispatchCrash{
		{name: "Should require one explicit retry after a crash without a continuation input"},
		{name: "Should retry after saving only the continuation boundary", boundary: true},
		{name: "Should retry after two crashes between the boundary and the input", boundary: true, retryBoundaries: []bool{true}},
		{name: "Should retry after a second crash before the boundary write", boundary: true, retryBoundaries: []bool{false}},
		{name: "Should retry after two more crashes before either boundary write", boundary: true, retryBoundaries: []bool{false, false}},
		{name: "Should refuse a boundary from another turn", foreign: true},
		{name: "Should refuse a failed dispatch after later input", boundary: true, later: true},
		{name: "Should settle the first receipt before capturing the second interruption", boundary: true, proof: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testRestartDispatchCrash(t, tc)
		})
	}
	for _, claimed := range []bool{false, true} {
		name := "Should repair a held interruption from its saved refusal"
		if claimed {
			name = "Should preserve a claim that won before refusal repair"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testRestartRefusalRepair(t, claimed)
		})
	}
	for _, replace := range []bool{false, true} {
		name := "Should admit one continuation during competing boot and Continue requests (UT-006)"
		if replace {
			name = "Should cancel the claimed input when an operator message wins before dispatch (UT-006)"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionPromptAdmissionStore(db), WithSessionInputQueueStore(db))
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			registerManagerInputQueueSession(t, db, h, target)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			meta := target.Meta()
			cp := restartCheckpointFromMeta(&meta, "turn-interrupted")
			cp.InterruptedAt = h.manager.now()
			update := h.manager.interruptionUpdate(&meta, cp)
			if err := db.ProjectInterruption(ctx, update); err != nil {
				t.Fatal(err)
			}
			h.manager.reserveRestartInput(target.ID)
			defer h.manager.releaseBootReservations()
			var wg sync.WaitGroup
			for _, actor := range []string{"boot", "retry", "operator", "agent"} {
				wg.Go(func() {
					result, err := h.manager.admitRestartContinuation(
						ctx,
						target,
						cp,
						InterruptionClaim{Actor: actor, SessionID: target.ID, InterruptionID: update.ID},
					)
					if err != nil || result.QueueEntryID == "" {
						t.Errorf("%s admission = %+v, %v", actor, result, err)
					}
				})
			}
			wg.Wait()
			row, err := db.SessionInterruption(ctx, target.ID, "")
			if err != nil || row == nil || row.State != "claimed" || row.InputID == "" {
				t.Fatalf("claim = %+v, %v", row, err)
			}
			var count int
			if err := db.DB().
				QueryRowContext(ctx, "SELECT count(*) FROM session_input_queue WHERE session_id=? AND message_id=?", target.ID, "interruption:"+row.ID).
				Scan(&count); err != nil ||
				count != 1 {
				t.Fatalf("queue count = %d, %v", count, err)
			}
			t.Run(
				"Should reject an earlier interruption without changing the current claim (UT-008)",
				func(t *testing.T) {
					_, err := h.manager.ClaimInterruption(
						ctx,
						InterruptionClaim{SessionID: target.ID, Actor: "operator", InterruptionID: "int-older"},
					)
					refused, ok := errors.AsType[*InterruptionError](err)
					if !ok || refused.Code != "stale_interruption" {
						t.Fatalf("old claim = %v", err)
					}
					after, err := db.SessionInterruption(ctx, target.ID, "")
					if err != nil || after == nil || *after != *row {
						t.Fatalf("current interruption changed: %+v, %v", after, err)
					}
				},
			)
			if replace {
				result, err := h.manager.SendPrompt(
					ctx,
					target.ID,
					SendPromptOpts{
						Caller:         PromptCaller{Kind: "human"},
						Message:        "new work",
						MessageID:      "human-message",
						IdempotencyKey: "new-message",
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if result.Events != nil {
					collectEvents(t, result.Events)
				}
				after, err := db.SessionInterruption(ctx, target.ID, row.ID)
				if err != nil || after == nil || after.Reason != "superseded" {
					t.Fatalf("supersession = %+v, %v", after, err)
				}
				var status string
				if err := db.DB().
					QueryRowContext(ctx, "SELECT status FROM session_input_queue WHERE id=?", row.InputID).
					Scan(&status); err != nil ||
					status != "canceled" {
					t.Fatalf("queue status = %s, %v", status, err)
				}
			}
		})
	}
}

func testRecordedRestartFailure(t *testing.T, refused, output, planned bool) {
	t.Helper()
	ctx := t.Context()
	h, target := interruptedRestartSession(t)
	m := h.manager
	row, err := m.interruptions().SessionInterruption(ctx, target.ID, "")
	if err != nil || row == nil {
		t.Fatalf("interruption = %+v, %v", row, err)
	}
	active, entry := leaseRestartInput(t, m, row, nil)
	wantCalls := 2 // The original prompt and one successful continuation.
	if refused {
		wantCalls++
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			if output {
				event := acp.AgentEvent{
					TurnID:    req.TurnID,
					Type:      acp.EventTypeAgentMessage,
					Text:      "received",
					Timestamp: m.now(),
				}
				if err := m.recordEvent(ctx, active, event); err != nil {
					t.Fatal(err)
				}
			}
			return nil, errors.New("provider refused the prompt")
		}
		h.driver.mu.Unlock()
	}
	failed := failRecordedRestartInput(t, m, active, &entry, !refused)
	h.driver.mu.Lock()
	h.driver.promptHook = nil
	h.driver.mu.Unlock()
	if planned {
		restartAfterFailedInput(t, m, failed, &entry, output)
	}
	if output {
		_, err := m.ClaimInterruption(ctx, InterruptionClaim{
			SessionID: target.ID, Actor: restartOperator, InterruptionID: row.ID,
		})
		refusal, ok := errors.AsType[*InterruptionError](err)
		if !ok || refusal.Code != StaleInterruptionCode || len(managerPromptCalls(h)) != 2 {
			t.Fatalf("accepted dispatch = %v, calls = %+v", err, managerPromptCalls(h))
		}
		return
	}
	retryFailedRestart(t, m, failed)
	waitForCondition(t, "one accepted continuation", func() bool { return len(managerPromptCalls(h)) >= wantCalls })
	if err := m.WaitForPromptDrains(ctx); err != nil {
		t.Fatal(err)
	}
	calls := managerPromptCalls(h)
	if len(calls) != wantCalls || calls[wantCalls-1].TurnID != restartDispatchTurn(row.TurnID, entry.ID) ||
		calls[wantCalls-1].Message != restartUncertainInput+"finish the work" {
		t.Fatalf("provider calls = %+v", calls)
	}
}

func restartAfterFailedInput(
	t *testing.T, m *Manager, failed *store.SessionInterruption, entry *store.SessionInputQueueEntry, accepted bool,
) {
	t.Helper()
	ctx := t.Context()
	db := m.inputQueueStore.(*globaldb.GlobalDB)
	open := func(id string) {
		t.Helper()
		if err := db.OpenRestart(ctx, store.DaemonRestart{ID: id, Kind: "planned"}); err != nil {
			t.Fatal(err)
		}
		if err := db.AttachRestartInterruptions(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	open("rst-original")
	if err := m.PrepareDaemonShutdown(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := m.StopWithCause(
		WithDaemonStopActor(ctx),
		failed.SessionID,
		CauseShutdown,
		daemonRestartStopDetail,
	); err != nil {
		t.Fatal(err)
	}
	simulateDaemonRestart(m)
	m.SetRestartLedger("rst-planned", time.Time{})
	open("rst-planned")
	if err := m.captureStoppedSession(ctx, failed.SessionID); err != nil {
		t.Fatal(err)
	}
	captured, err := m.restartEventExists(ctx, failed.SessionID, entry.TurnID, restartInterruptedEvent)
	if err != nil || captured != accepted {
		t.Fatalf("captured dispatch = %t, provider accepted = %t, %v", captured, accepted, err)
	}
	if accepted {
		return
	}
	if started, err := m.ResumeInterruptedSession(ctx, failed.SessionID); err != nil || started {
		t.Fatalf("automatic retry = %t, %v", started, err)
	}
	row, err := db.SessionInterruption(ctx, failed.SessionID, "")
	if err != nil || row == nil || row.ID != failed.ID || row.InputID != failed.InputID ||
		row.State != store.InterruptionNeedsYou || row.Reason != restartDispatchFailed {
		t.Fatalf("open interruption = %+v, %v", row, err)
	}
	report, err := db.ReadRestartReport(ctx, "rst-planned", nil)
	if err != nil || len(report.Entries) != 1 || report.Entries[0].InterruptionID != failed.ID ||
		report.Entries[0].Outcome != store.InterruptionNeedsYou {
		t.Fatalf("latest report = %+v, %v", report.Entries, err)
	}
}

type restartDispatchCrash struct {
	name                            string
	boundary, proof, foreign, later bool
	retryBoundaries                 []bool
}

// Pause between the queue lease and the sent receipt. A real synthetic event
// distinguishes a new turn from a lease that never reached prompt recording.
func testRestartDispatchCrash(t *testing.T, tc restartDispatchCrash) {
	t.Helper()
	ctx := t.Context()
	h, target := interruptedRestartSession(t)
	m := h.manager
	db := m.inputQueueStore.(*globaldb.GlobalDB)
	openRestart := func(id string) {
		t.Helper()
		m.SetRestartLedger(id, time.Time{})
		if err := db.OpenRestart(ctx, store.DaemonRestart{ID: id, Kind: "crash"}); err != nil {
			t.Fatal(err)
		}
		if err := db.AttachRestartInterruptions(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	openRestart("rst-first")
	row, err := db.SessionInterruption(ctx, target.ID, "")
	if err != nil || row == nil {
		t.Fatalf("first interruption = %+v, %v", row, err)
	}
	active, entry := leaseRestartInput(t, m, row, nil)
	if tc.boundary || tc.foreign {
		turn := entry.TurnID
		if tc.foreign {
			turn = "turn-unrelated"
		}
		if err := m.recordRestartBoundary(active, promptRequest{turnID: turn}); err != nil {
			t.Fatal(err)
		}
	}
	if tc.later {
		if err := m.recordEvent(ctx, active, acp.AgentEvent{
			TurnID: "turn-later", Type: acp.EventTypeUserMessage, Text: "new work", Timestamp: m.now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if tc.proof {
		synthetic, err := syntheticPromptMeta(entry.SyntheticPrompt)
		if err != nil {
			t.Fatal(err)
		}
		event := acp.AgentEvent{TurnID: entry.TurnID, Type: acp.EventTypeSyntheticReentry, Synthetic: synthetic,
			Text: entry.Text, Timestamp: m.now()}
		if err := m.recordEvent(ctx, active, event.WithMessageID(entry.MessageID)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.StopWithCause(WithDaemonStopActor(ctx), target.ID, CauseShutdown, daemonRestartStopDetail); err != nil {
		t.Fatal(err)
	}
	m.releaseBootReservations()
	openRestart("rst-second")
	if err := m.captureStoppedSession(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	if failed, err := m.RecoverStaleInputDispatches(ctx); err != nil || failed != 0 {
		t.Fatalf("later lease pass = %d, %v", failed, err)
	}
	old, err := db.SessionInterruption(ctx, target.ID, row.ID)
	if err != nil || old == nil {
		t.Fatalf("first receipt = %+v, %v", old, err)
	}
	counts, err := db.RestartCounts(ctx, "rst-first")
	if err != nil {
		t.Fatal(err)
	}
	if tc.proof {
		next, err := db.SessionInterruption(ctx, target.ID, "")
		if err != nil || old.State != store.InterruptionContinued || counts.Continued != 1 ||
			next == nil || next.TurnID != entry.TurnID || next.RestartID != "rst-second" || next.State != store.InterruptionHeld {
			t.Fatalf("original = %+v, next = %+v, report = %+v, %v", old, next, counts, err)
		}
		if started, err := m.ResumeInterruptedSession(ctx, target.ID); err != nil || !started {
			t.Fatalf("next continuation = %t, %v", started, err)
		}
	} else {
		if old.State != store.InterruptionNeedsYou || old.Reason != restartDispatchFailed || counts.NeedsYou != 1 {
			t.Fatalf("uncertain dispatch = %+v, report = %+v", old, counts)
		}
		if started, err := m.ResumeInterruptedSession(ctx, target.ID); err != nil || started {
			t.Fatalf("automatic retry = %t, %v", started, err)
		}
		if tc.foreign || tc.later {
			_, err := m.ClaimInterruption(ctx, InterruptionClaim{
				SessionID: target.ID, Actor: restartOperator, InterruptionID: old.ID,
			})
			refusal, ok := errors.AsType[*InterruptionError](err)
			if !ok || refusal.Code != ContinueRefusedCode || refusal.Reason != restartBindingUnknownReason ||
				len(managerPromptCalls(h)) != 1 {
				t.Fatalf("unrelated work: claim = %v, calls = %d", err, len(managerPromptCalls(h)))
			}
			return
		}
		for _, saveBoundary := range tc.retryBoundaries {
			old = crashRestartRetry(t, m, old, saveBoundary)
		}
		retryFailedRestart(t, m, old)
	}
	waitForCondition(
		t,
		"one continuation after the second boot",
		func() bool { return len(managerPromptCalls(h)) >= 2 },
	)
	if err := m.WaitForPromptDrains(ctx); err != nil {
		t.Fatal(err)
	}
	if calls := managerPromptCalls(h); len(calls) != 2 || !strings.Contains(calls[1].Message, restartContinueMessage) {
		t.Fatalf("provider prompts = %+v", calls)
	}
	id := row.ID
	if tc.proof {
		id = interruptionID(target.ID, entry.TurnID)
	}
	final, err := db.SessionInterruption(ctx, target.ID, id)
	if err != nil || final == nil || final.State != store.InterruptionContinued || final.InputID == entry.ID {
		t.Fatalf("last dispatch = %+v, %v", final, err)
	}
}

func crashRestartRetry(
	t *testing.T, m *Manager, row *store.SessionInterruption, saveBoundary bool,
) *store.SessionInterruption {
	t.Helper()
	active, entry := leaseRestartInput(t, m, row, nil)
	if entry.ID == row.InputID || entry.TurnID != restartDispatchTurn(row.TurnID, row.InputID) {
		t.Fatalf("reused failed dispatch: %+v", entry)
	}
	if saveBoundary {
		if err := m.recordRestartBoundary(active, promptRequest{turnID: entry.TurnID}); err != nil {
			t.Fatal(err)
		}
	}
	return captureFailedRestartInput(t, m, row, entry.ID)
}

func captureFailedRestartInput(
	t *testing.T, m *Manager, row *store.SessionInterruption, inputID string,
) *store.SessionInterruption {
	t.Helper()
	ctx := t.Context()
	stopCtx := WithDaemonStopActor(ctx)
	if err := m.StopWithCause(stopCtx, row.SessionID, CauseShutdown, daemonRestartStopDetail); err != nil {
		t.Fatal(err)
	}
	m.releaseBootReservations()
	if err := m.captureStoppedSession(ctx, row.SessionID); err != nil {
		t.Fatal(err)
	}
	failed, err := m.interruptions().SessionInterruption(ctx, row.SessionID, row.ID)
	if err != nil || failed == nil || failed.InputID != inputID || failed.Reason != restartDispatchFailed {
		t.Fatalf("failed receipt = %+v, %v", failed, err)
	}
	return failed
}

// Stop after recording the leased input, before the provider receives it.
func crashAfterRestartInput(t *testing.T, m *Manager, sessionID, decision string) {
	t.Helper()
	ctx := t.Context()
	row, err := m.interruptions().SessionInterruption(ctx, sessionID, "")
	if err != nil || row == nil {
		t.Fatalf("interruption = %+v, %v", row, err)
	}
	var change *store.PendingInteractionTransition
	switch decision {
	case "expire":
		if err := m.expireRestartQuestion(ctx, sessionID, row.QuestionID, m.now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		row, err = m.interruptions().SessionInterruption(ctx, sessionID, row.ID)
		if err != nil || row == nil || row.Reason != store.RestartQuestionExpired || row.QuestionID == "" {
			t.Fatalf("expired interruption = %+v, %v", row, err)
		}
	case "skip", "answer":
		change = &store.PendingInteractionTransition{
			InteractionID: row.QuestionID, At: m.now(), ResolvedBy: "operator:control",
			Status: store.PendingInteractionStatusCanceled, Resolution: restartQuestionSkipped,
		}
		if decision == "answer" {
			answer := toolspkg.ClarifyAnswer{Text: "BRL"}
			change.Status, change.Resolution = store.PendingInteractionStatusResolved, "BRL"
			change.Answer, change.AnswerText = storedClarifyAnswer(answer), clarifyAnswerText(&answer)
		}
	}
	active, entry := leaseRestartInput(t, m, row, change)
	synthetic, err := syntheticPromptMeta(entry.SyntheticPrompt)
	if err != nil {
		t.Fatal(err)
	}
	req := promptRequest{
		target: sessionID, turnID: entry.TurnID, messageID: entry.MessageID,
		message: entry.Text, authoredMessage: entry.Text, turnSource: TurnSourceSynthetic,
		meta: acp.PromptMeta{Synthetic: synthetic, TurnSource: acp.PromptTurnSourceSynthetic},
	}
	if err := m.recordRestartBoundary(active, req); err != nil {
		t.Fatal(err)
	}
	if err := m.recordPromptInputEvent(ctx, active, &req); err != nil {
		t.Fatal(err)
	}
	if err := m.StopWithCause(WithDaemonStopActor(ctx), sessionID, CauseShutdown, daemonRestartStopDetail); err != nil {
		t.Fatal(err)
	}
	m.releaseBootReservations()
	if err := m.captureStoppedSession(ctx, sessionID); err != nil {
		t.Fatal(err)
	}
}

func leaseRestartInput(
	t *testing.T,
	m *Manager,
	row *store.SessionInterruption,
	question *store.PendingInteractionTransition,
) (*Session, store.SessionInputQueueEntry) {
	t.Helper()
	ctx := t.Context()
	m.reserveRestartInput(row.SessionID)
	active, err := m.resume(ctx, row.SessionID, resumeInterruptedTurn)
	if err != nil {
		t.Fatal(err)
	}
	cp := *active.Meta().RestartBoundary
	claim := InterruptionClaim{
		Actor:          restartOperator,
		SessionID:      row.SessionID,
		InterruptionID: row.ID,
		Question:       question,
	}
	if question != nil {
		stored, err := m.interactionForResolution(
			ctx,
			row.SessionID,
			store.PendingInteractionKindClarify,
			row.QuestionID,
		)
		if err != nil {
			t.Fatal(err)
		}
		prompt := storedClarifyQuestion(stored)
		if question.Status == store.PendingInteractionStatusCanceled {
			claim.Message = restartSkipMessage(prompt)
		} else {
			claim.Message = restartAnswerMessage(prompt, question.Resolution)
		}
	}
	if row.Reason == restartDispatchFailed {
		meta := active.Meta()
		original, eligible, err := m.interruptedCheckpoint(ctx, &meta, row)
		if err != nil || !eligible || original.Reason == restartBindingUnknownReason {
			t.Fatalf("retry checkpoint = %+v, eligible = %t, %v", original, eligible, err)
		}
		cp = original
		if err := m.prepareRestartRetry(ctx, row, &claim); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.admitRestartContinuation(ctx, active, cp, claim); err != nil {
		t.Fatal(err)
	}
	entry, ok, err := m.inputQueue.ClaimNext(ctx, row.SessionID)
	if err != nil || !ok || entry.SyntheticPrompt == nil {
		t.Fatalf("leased input = %t, %v", ok, err)
	}
	return active, entry
}

func retryFailedRestart(t *testing.T, m *Manager, row *store.SessionInterruption) {
	t.Helper()
	ctx := t.Context()
	info, err := m.Status(ctx, row.SessionID)
	if err != nil || info.Restart == nil || !info.Restart.CanContinue {
		t.Fatalf("retry status = %+v, %v", info, err)
	}
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			result, err := m.ClaimInterruption(
				ctx,
				InterruptionClaim{Actor: restartOperator, SessionID: row.SessionID, InterruptionID: row.ID},
			)
			if err != nil || result.InputID == "" || result.InputID == row.InputID {
				t.Errorf("new claim = %+v, %v", result, err)
			}
		})
	}
	group.Wait()
}

func testRestartRefusalRepair(t *testing.T, claimed bool) {
	t.Helper()
	ctx := t.Context()
	h, target := interruptedRestartSession(t)
	m := h.manager
	db := m.inputQueueStore.(*globaldb.GlobalDB)
	const restartID = "rst-refusal"
	m.SetRestartLedger(restartID, time.Time{})
	if err := db.OpenRestart(ctx, store.DaemonRestart{ID: restartID, Kind: "crash"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachRestartInterruptions(ctx, restartID, ""); err != nil {
		t.Fatal(err)
	}
	row, err := db.SessionInterruption(ctx, target.ID, "")
	if err != nil || row == nil {
		t.Fatalf("held = %+v, %v", row, err)
	}
	meta := readMeta(t, target.MetaPath())
	cp := *meta.RestartBoundary
	cp.Reason = restartAttemptLimitReason + "_" + restartResumeFailedReason
	raw, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	content, err := marshalAgentEvent(acp.AgentEvent{Type: restartSkippedEvent, SessionID: target.ID,
		TurnID: cp.TurnID, Raw: raw, Timestamp: m.now()})
	if err != nil {
		t.Fatal(err)
	}
	_, inserted, err := m.appendDurableSessionEvent(ctx, target.ID, store.SessionEvent{
		ID: restartEventID(cp.TurnID, restartSkippedEvent), Type: restartSkippedEvent,
		SessionID: target.ID, AgentName: meta.AgentName, TurnID: cp.TurnID, Content: content, Timestamp: m.now(),
	})
	if err != nil || !inserted {
		t.Fatalf("saved refusal = %t, %v", inserted, err)
	}
	if claimed {
		_, entry := leaseRestartInput(t, m, row, nil)
		defer m.releaseBootReservations()
		// The transaction must recheck a read that preceded the winning claim.
		update := m.interruptionUpdate(&meta, cp)
		update.RequireHeld = true
		if err := db.ProjectInterruption(ctx, update); err != nil {
			t.Fatal(err)
		}
		if _, err := m.repairRestartRefusal(ctx, target.ID, row.TurnID); err != nil {
			t.Fatal(err)
		}
		winner, err := db.SessionInterruption(ctx, target.ID, row.ID)
		if err != nil || winner == nil || winner.State != store.InterruptionClaimed || winner.InputID != entry.ID {
			t.Fatalf("winning claim = %+v, %v", winner, err)
		}
		return
	}
	if err := m.captureStoppedSession(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	cp.Reason = restartArchivedReason
	if err := m.appendRestartEvent(ctx, &meta, restartSkippedEvent, cp, ""); err != nil {
		t.Fatal(err)
	}
	info, err := m.Status(ctx, target.ID)
	if err != nil || info.Restart == nil || !info.Restart.CanContinue ||
		info.Restart.Reason != restartPublicAttemptLimit {
		t.Fatalf("repaired status = %+v, %v", info, err)
	}
	counts, err := db.RestartCounts(ctx, restartID)
	if err != nil || counts.NeedsYou != 1 || counts.Pending != 0 {
		t.Fatalf("report = %+v, %v", counts, err)
	}
}
