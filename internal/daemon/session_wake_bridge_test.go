package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/heartbeat"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

type sessionWakeManagerStub struct {
	mu          sync.Mutex
	status      *session.Info
	statusErr   error
	promptErr   error
	promptID    string
	promptOpts  session.SyntheticPromptOpts
	promptCalls int
	ctxErr      error
	admitted    map[string]bool
	ledgerErr   error
}

func (stub *sessionWakeManagerStub) Status(ctx context.Context, _ string) (*session.Info, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.ctxErr = ctx.Err()
	return stub.status, stub.statusErr
}

func (stub *sessionWakeManagerStub) SyntheticWakeAdmitted(_ context.Context, id, messageID string) (bool, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	return stub.admitted[messageID] || stub.admitted[id+":"+messageID], stub.ledgerErr
}

func (stub *sessionWakeManagerStub) EnqueueSyntheticWake(
	ctx context.Context,
	id string,
	opts session.SyntheticPromptOpts,
) (store.SessionInputQueueEntry, error) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.ctxErr = ctx.Err()
	stub.promptID = id
	stub.promptOpts = opts
	stub.promptCalls++
	if stub.admitted != nil && stub.promptErr == nil {
		stub.admitted[opts.MessageID] = true
	}
	return store.SessionInputQueueEntry{ID: "inq-1"}, stub.promptErr
}

func TestSessionWakeBridge(t *testing.T) {
	t.Parallel()
	// Invariant: rotation cannot replay an admitted wake when its coverage append failed.
	// Owner: daemon admission deduplication; canonical session wake bridge suite.
	t.Run("Should retain the predecessor admission when retrying after rotation", func(t *testing.T) {
		t.Parallel()
		manager := &sessionWakeManagerStub{admitted: map[string]bool{"predecessor:wake-child": true}}
		admitted, err := childWakeAdmitted(t.Context(), manager, "successor", "wake-child", "predecessor")
		if err != nil || !admitted {
			t.Fatalf("rotated wake admitted=%v err=%v, want predecessor receipt retained", admitted, err)
		}
	})

	t.Run("Should suppress admitted attention revisions but deliver new child information", func(t *testing.T) {
		t.Parallel()
		manager := &sessionWakeManagerStub{
			status:   &session.Info{ID: "parent", State: session.StateActive},
			admitted: make(map[string]bool),
		}
		bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if stopErr := bridge.shutdown(testutil.Context(t)); stopErr != nil {
				t.Error(stopErr)
			}
		})
		event := session.SpawnWakeEvent{
			ChildSessionID: "child", Reason: session.SpawnWakeReasonNeedsAttention,
			Badge: session.BadgeWaitingForInput, WakeEventID: "session-wake:child:1:1:needs_attention",
		}
		for range 3 {
			if wakeErr := bridge.WakeSpawnCreator(t.Context(), "parent", event); wakeErr != nil {
				t.Fatal(wakeErr)
			}
		}
		if err := bridge.shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		bridge, err = newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatal(err)
		}
		if err := bridge.WakeSpawnCreator(t.Context(), "parent", event); err != nil {
			t.Fatal(err)
		}
		manager.mu.Lock()
		calls, messageID := manager.promptCalls, manager.promptOpts.MessageID
		manager.mu.Unlock()
		if calls != 1 || messageID != event.WakeEventID {
			t.Fatalf("replayed revision admitted %d prompts", calls)
		}
		event.WakeEventID = "session-wake:child:1:2:needs_attention"
		if wakeErr := bridge.WakeSpawnCreator(t.Context(), "parent", event); wakeErr != nil {
			t.Fatal(wakeErr)
		}
		manager.mu.Lock()
		calls = manager.promptCalls
		ledgerErr := errors.New("ledger unavailable")
		manager.ledgerErr = ledgerErr
		manager.mu.Unlock()
		if calls != 2 {
			t.Fatal("new attention revision was suppressed")
		}
		if wakeErr := bridge.WakeSpawnCreator(t.Context(), "parent", event); !errors.Is(wakeErr, ledgerErr) {
			t.Fatalf("uncertain admission was silently acknowledged: %v", wakeErr)
		} else if !errors.Is(wakeErr, session.ErrSpawnWakeRetryable) {
			t.Fatalf("pre-dispatch lookup error does not permit retry: %v", wakeErr)
		}
		t.Log("same attention revision: 3 deliveries -> 1 admission; new revision: 1 -> 1")
	})

	t.Run("Should deliver detached bounded metadata", func(t *testing.T) {
		t.Parallel()

		manager := &sessionWakeManagerStub{
			status: &session.Info{ID: "parent-1", State: session.StateActive},
		}
		bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatalf("newSessionWakeBridge() error = %v", err)
		}
		canceledCtx, cancel := context.WithCancel(testutil.Context(t))
		cancel()
		event := session.SpawnWakeEvent{
			ChildSessionID: "child-1",
			ChildAgentName: "researcher",
			Reason:         session.SpawnWakeReasonNeedsAttention,
			Badge:          session.BadgeWaitingForInput,
			Detail:         "Include vendored packages? compozy_claim_private-token" + strings.Repeat("界", 300),
			WakeEventID:    "wake-1",
		}

		if err := bridge.WakeSpawnCreator(canceledCtx, "parent-1", event); err != nil {
			t.Fatalf("WakeSpawnCreator() error = %v", err)
		}
		manager.mu.Lock()
		promptOpts := manager.promptOpts
		promptID := manager.promptID
		promptCalls := manager.promptCalls
		ctxErr := manager.ctxErr
		manager.mu.Unlock()
		if ctxErr != nil {
			t.Fatalf("delivery context error = %v, want detached context", ctxErr)
		}
		if promptCalls != 1 || promptID != "parent-1" || promptOpts.SkipIfBusy {
			t.Fatalf(
				"prompt delivery = calls %d id %q opts %#v, want one queued wake",
				promptCalls,
				promptID,
				promptOpts,
			)
		}
		if got := len([]rune(promptOpts.Message)); got > 240 {
			t.Fatalf("wake prompt runes = %d, want <= 240", got)
		}
		if strings.Contains(promptOpts.Message, "compozy_claim_private-token") {
			t.Fatalf("wake prompt leaked claim token: %q", promptOpts.Message)
		}
		if !strings.Contains(promptOpts.Message, "compozy__session_clarify_answer") ||
			!strings.Contains(promptOpts.Message, "compozy__session_events") ||
			!strings.Contains(promptOpts.Message, "compozy__notify") {
			t.Fatalf("wake prompt = %q, want actionable native tools and escalation hint", promptOpts.Message)
		}
		if promptOpts.Metadata.ChildSessionID != "child-1" ||
			promptOpts.Metadata.ChildAgentName != "researcher" ||
			promptOpts.Metadata.Badge != string(session.BadgeWaitingForInput) ||
			promptOpts.Metadata.WakeEventID != "wake-1" {
			t.Fatalf("synthetic metadata = %#v, want exact child identity", promptOpts.Metadata)
		}
		if err := bridge.shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("shutdown() error = %v", err)
		}
	})

	t.Run("Should keep compozy__notify guidance within 240 runes for long child agent names", func(t *testing.T) {
		t.Parallel()

		prompt := sessionWakePromptMessage(session.SpawnWakeEvent{
			ChildSessionID: "sess_0123456789abcdef012345",
			ChildAgentName: strings.Repeat("agent-name-", 10),
			Reason:         session.SpawnWakeReasonNeedsAttention,
			Badge:          session.BadgeWaitingForInput,
			Detail:         strings.Repeat("waiting for confirmation ", 10),
		}, true)
		if got := len([]rune(prompt)); got > 240 {
			t.Fatalf("wake prompt runes = %d, want <= 240 (%q)", got, prompt)
		}
		if !strings.Contains(prompt, "compozy__notify to escalate.") ||
			!strings.Contains(prompt, "compozy__session_clarify_answer") {
			t.Fatalf("wake prompt = %q, want full escalation and clarify guidance preserved", prompt)
		}
	})

	t.Run(
		"Should instruct child wake recipients to report to their parent instead of compozy__notify",
		func(t *testing.T) {
			t.Parallel()

			cases := []struct {
				name           string
				recipient      *session.Info
				wantEscalation string
				forbidNotify   bool
			}{
				{
					name:           "root recipient",
					recipient:      &session.Info{ID: "parent-root", State: session.StateActive},
					wantEscalation: "compozy__notify to escalate.",
				},
				{
					name: "spawned child recipient",
					recipient: &session.Info{
						ID:    "parent-child",
						State: session.StateActive,
						Lineage: &store.SessionLineage{
							ParentSessionID: "parent-root",
							Kind:            store.LineageKindSpawn,
						},
					},
					wantEscalation: "report to your parent.",
					forbidNotify:   true,
				},
			}
			for _, tc := range cases {
				t.Run("Should classify "+tc.name, func(t *testing.T) {
					t.Parallel()
					manager := &sessionWakeManagerStub{
						status: tc.recipient,
					}
					bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
					if err != nil {
						t.Fatalf("newSessionWakeBridge() error = %v", err)
					}
					t.Cleanup(func() {
						if err := bridge.shutdown(testutil.Context(t)); err != nil {
							t.Errorf("shutdown() error = %v", err)
						}
					})
					err = bridge.WakeSpawnCreator(testutil.Context(t), tc.recipient.ID, session.SpawnWakeEvent{
						ChildSessionID: "sess-grandchild",
						ChildAgentName: "worker",
						Reason:         session.SpawnWakeReasonNeedsAttention,
						Badge:          session.BadgeWaitingForAuth,
						Detail:         "needs deploy approval",
						WakeEventID:    "wake-classify-" + tc.recipient.ID,
					})
					if err != nil {
						t.Fatalf("WakeSpawnCreator() error = %v", err)
					}
					manager.mu.Lock()
					prompt := manager.promptOpts.Message
					manager.mu.Unlock()
					if !strings.Contains(prompt, tc.wantEscalation) {
						t.Fatalf("%s wake prompt = %q, want %q", tc.name, prompt, tc.wantEscalation)
					}
					if tc.forbidNotify && strings.Contains(prompt, "compozy__notify") {
						t.Fatalf("%s wake prompt = %q, must not suggest compozy__notify", tc.name, prompt)
					}
				})
			}
		},
	)

	earlyStopWakePrompt := func(t *testing.T, event session.SpawnWakeEvent) string {
		t.Helper()
		manager := &sessionWakeManagerStub{
			status: &session.Info{ID: "parent-1", State: session.StateActive},
		}
		bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatalf("newSessionWakeBridge() error = %v", err)
		}
		t.Cleanup(func() {
			if err := bridge.shutdown(testutil.Context(t)); err != nil {
				t.Errorf("shutdown() error = %v", err)
			}
		})
		event.ChildSessionID = cmp.Or(event.ChildSessionID, "child-1")
		event.Reason, event.Badge = session.SpawnWakeReasonNeedsAttention, session.BadgeNeedsAttention
		event.Detail, event.EndedEarly = "Turn ended with no open work.", true
		event.WakeEventID = "wake-early"
		if err := bridge.WakeSpawnCreator(testutil.Context(t), "parent-1", event); err != nil {
			t.Fatalf("WakeSpawnCreator() error = %v", err)
		}
		manager.mu.Lock()
		defer manager.mu.Unlock()
		if manager.promptOpts.Metadata.Kind != session.SpawnWakeKindEndedEarly {
			t.Fatalf("wake kind = %q, want a revision-fenced early-stop wake", manager.promptOpts.Metadata.Kind)
		}
		return manager.promptOpts.Message
	}

	t.Run("Should carry the early-stopped child's final answer in the wake prompt", func(t *testing.T) {
		t.Parallel()

		answer := "Delivery incomplete; next step is to push the branch. " + strings.Repeat("detail ", 60)
		message := earlyStopWakePrompt(t, session.SpawnWakeEvent{FinalAnswer: answer})
		if !strings.Contains(message, "Final answer:\n---\n"+strings.TrimSpace(answer)) ||
			!strings.Contains(message, "compozy__session_stop") ||
			!strings.Contains(message, "Detail: Turn ended with no open work.") {
			t.Fatalf("wake prompt = %q, want the full bounded final answer and next actions", message)
		}
	})

	t.Run("Should truncate an early-stop final answer above the bound", func(t *testing.T) {
		t.Parallel()

		answer := strings.Repeat("reply ", 1000) + "end"
		// The bound is 4000 runes, including the 3-rune "..." suffix.
		want := string([]rune(answer)[:4000-3]) + "..."
		message := earlyStopWakePrompt(t, session.SpawnWakeEvent{FinalAnswer: answer})
		if !strings.HasSuffix(message, "Final answer:\n---\n"+want) || strings.Contains(message, answer) {
			t.Fatalf("wake prompt = %q, want the final answer truncated to the bound", message)
		}
	})

	t.Run("Should keep the early-stop guidance when the final answer is unreadable", func(t *testing.T) {
		t.Parallel()

		message := earlyStopWakePrompt(t, session.SpawnWakeEvent{})
		if !strings.Contains(message, "final answer is unavailable") ||
			!strings.Contains(message, "compozy__session_history") ||
			!strings.Contains(message, "compozy__session_events") ||
			!strings.Contains(message, "compozy__session_stop") || strings.Contains(message, "Final answer:") {
			t.Fatalf("wake prompt = %q, want the continue-or-stop guidance without an answer block", message)
		}
	})

	t.Run("Should redact child identifiers in the early-stop wake prompt", func(t *testing.T) {
		t.Parallel()

		message := earlyStopWakePrompt(t, session.SpawnWakeEvent{
			ChildAgentName: "compozy_claim_private-token", FinalAnswer: "partial",
		})
		if strings.Contains(message, "compozy_claim_private-token") || !strings.Contains(message, "child-1") {
			t.Fatalf("wake prompt = %q, want the child identity with the claim token redacted", message)
		}
	})

	t.Run("Should classify a stopped or blocked creator as not live", func(t *testing.T) {
		t.Parallel()

		manager := &sessionWakeManagerStub{status: &session.Info{ID: "parent-1", State: session.StateStopped}}
		bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatalf("newSessionWakeBridge() error = %v", err)
		}
		t.Cleanup(func() {
			if shutdownErr := bridge.shutdown(testutil.Context(t)); shutdownErr != nil {
				t.Errorf("shutdown() error = %v", shutdownErr)
			}
		})

		err = bridge.WakeSpawnCreator(testutil.Context(t), "parent-1", validSessionWakeEvent())
		if !errors.Is(err, session.ErrSpawnWakeSessionNotLive) {
			t.Fatalf("WakeSpawnCreator() error = %v, want ErrSpawnWakeSessionNotLive", err)
		}
		manager.status.State = session.StateActive
		event := validSessionWakeEvent()
		event.Automatic = true
		ctx := session.NewCheckpointResumeFilter("parent-1").WithContext(t.Context())
		if err := bridge.WakeSpawnCreator(ctx, "parent-1", event); !errors.Is(err, session.ErrSpawnWakeSessionNotLive) {
			t.Fatalf("blocked creator wake = %v, want ErrSpawnWakeSessionNotLive", err)
		}
		if manager.promptCalls != 0 {
			t.Fatalf("EnqueueSyntheticWake() calls = %d, want 0", manager.promptCalls)
		}
	})

	t.Run("Should reject wake admission after shutdown starts", func(t *testing.T) {
		t.Parallel()

		manager := &sessionWakeManagerStub{status: &session.Info{ID: "parent-1", State: session.StateActive}}
		bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
		if err != nil {
			t.Fatalf("newSessionWakeBridge() error = %v", err)
		}
		if err := bridge.shutdown(testutil.Context(t)); err != nil {
			t.Fatalf("shutdown() error = %v", err)
		}
		if err := bridge.WakeSpawnCreator(
			testutil.Context(t),
			"parent-1",
			validSessionWakeEvent(),
		); err == nil ||
			!strings.Contains(err.Error(), "stopping") || !errors.Is(err, session.ErrSpawnWakeRetryable) {
			t.Fatalf("WakeSpawnCreator() error = %v, want stopping rejection", err)
		}
	})

	// Invariant: results of several children share one queue row of the creator, and an alarm that must
	// still hold at dispatch keeps its own row.
	for _, tc := range []struct {
		name  string
		event session.SpawnWakeEvent
		key   string
	}{
		{
			name: "Should merge a completed child", key: session.SpawnWakeCoalesceKey,
			event: session.SpawnWakeEvent{Reason: session.SpawnWakeReasonCompleted, Badge: session.BadgeDone},
		},
		{
			name: "Should merge a stopped child", key: session.SpawnWakeCoalesceKey,
			event: session.SpawnWakeEvent{Reason: session.SpawnWakeReasonStopped, Badge: session.BadgeStopped},
		},
		{
			name: "Should merge a failed child", key: session.SpawnWakeCoalesceKey,
			event: session.SpawnWakeEvent{Reason: session.SpawnWakeReasonFailed, Badge: session.BadgeFailed},
		},
		{
			name: "Should keep a request for input separate",
			event: session.SpawnWakeEvent{
				Reason: session.SpawnWakeReasonNeedsAttention, Badge: session.BadgeWaitingForInput,
			},
		},
		{
			name: "Should keep an early stop separate",
			event: session.SpawnWakeEvent{
				Reason: session.SpawnWakeReasonNeedsAttention, Badge: session.BadgeNeedsAttention, EndedEarly: true,
			},
		},
		{
			name: "Should keep a wake of an always-on main separate",
			event: session.SpawnWakeEvent{
				Reason: session.SpawnWakeReasonCompleted, Badge: session.BadgeDone, Automatic: true,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager := &sessionWakeManagerStub{status: &session.Info{ID: "parent-1", State: session.StateActive}}
			bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
			if err != nil {
				t.Fatal(err)
			}
			tc.event.ChildSessionID, tc.event.WakeEventID = "child-1", "wake-1"
			if err := bridge.WakeSpawnCreator(testutil.Context(t), "parent-1", tc.event); err != nil {
				t.Fatalf("WakeSpawnCreator() error = %v", err)
			}
			opts := manager.promptOpts
			if opts.CoalesceKey != tc.key || (opts.Coalesce != nil) != (tc.key != "") {
				t.Fatalf("coalesce = %q %+v, want key %q", opts.CoalesceKey, opts.Coalesce, tc.key)
			}
			if opts.Coalesce != nil && opts.Coalesce.MaxMembers < 2 {
				t.Fatalf("coalesce members = %d, want room for several children", opts.Coalesce.MaxMembers)
			}
		})
	}

	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{
			name: "Should keep a wake that a full queue refused",
			err:  &store.SessionInputQueueFullError{SessionID: "parent-1", Cap: 10, Count: 10},
			want: session.ErrSpawnWakeRetryable,
		},
		{
			name: "Should drop a wake whose creator stopped before admission",
			err:  session.ErrSessionNotActive, want: session.ErrSpawnWakeSessionNotLive,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manager := &sessionWakeManagerStub{
				status: &session.Info{ID: "parent-1", State: session.StateActive}, promptErr: tc.err,
			}
			bridge, err := newSessionWakeBridge(func() sessionWakeSessionManager { return manager })
			if err != nil {
				t.Fatal(err)
			}
			err = bridge.WakeSpawnCreator(testutil.Context(t), "parent-1", validSessionWakeEvent())
			if !errors.Is(err, tc.want) {
				t.Fatalf("WakeSpawnCreator() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func validSessionWakeEvent() session.SpawnWakeEvent {
	return session.SpawnWakeEvent{
		ChildSessionID: "child-1",
		Reason:         session.SpawnWakeReasonStopped,
		Badge:          session.BadgeStopped,
		WakeEventID:    "wake-1",
	}
}

type monitorWakeManagerStub struct {
	statusFn    func(context.Context, string) (*session.Info, error)
	status      *session.Info
	statusErr   error
	enqueueErr  error
	admitted    bool
	admittedErr error
	calls       int
	id          string
	opts        session.SyntheticPromptOpts
}

func (stub *monitorWakeManagerStub) Status(ctx context.Context, id string) (*session.Info, error) {
	if stub.statusFn != nil {
		return stub.statusFn(ctx, id)
	}
	return stub.status, stub.statusErr
}

func (stub *monitorWakeManagerStub) SyntheticWakeAdmitted(context.Context, string, string) (bool, error) {
	return stub.admitted, stub.admittedErr
}

func (stub *monitorWakeManagerStub) EnqueueSyntheticWake(
	_ context.Context,
	id string,
	opts session.SyntheticPromptOpts,
) (store.SessionInputQueueEntry, error) {
	stub.calls++
	stub.id, stub.opts = id, opts
	return store.SessionInputQueueEntry{ID: "inq-1"}, stub.enqueueErr
}

// Invariant: delivered wakes never change the check digest, including after retention.
func TestMonitorDigestFact(t *testing.T) {
	t.Parallel()
	for _, kind := range []monitorpkg.Kind{monitorpkg.KindTerminal, monitorpkg.KindTimer, monitorpkg.KindSession, monitorpkg.KindPullRequest} {
		t.Run("Should ignore delivered and expired retained wakes of kind "+string(kind), func(t *testing.T) {
			t.Parallel()
			scope := heartbeat.CollectorScope{MainSessionID: "main"}
			baseline, err := heartbeat.CollectDigest(scope, heartbeat.CollectorFacts{}, nil, "policy", "guidance")
			if err != nil {
				t.Fatal(err)
			}
			for _, status := range []monitorpkg.Status{monitorpkg.StatusActive, monitorpkg.StatusDelivering, monitorpkg.StatusFired, monitorpkg.StatusCanceled} {
				fact := monitorDigestFact(monitorpkg.Monitor{ID: "mon", SessionID: "main", Kind: kind, Status: status})
				digest, err := heartbeat.CollectDigest(
					scope,
					heartbeat.CollectorFacts{Monitors: []heartbeat.MonitorFact{fact}},
					nil,
					"policy",
					"guidance",
				)
				if err != nil {
					t.Fatal(err)
				}
				if digest.Fingerprint != baseline.Fingerprint || len(digest.Items) != 0 {
					t.Fatalf("status %s changed digest: %+v", status, digest)
				}
			}
		})
	}
	for _, status := range []monitorpkg.Status{monitorpkg.StatusUndelivered, monitorpkg.StatusInterrupted} {
		t.Run("Should collect delivery failure "+string(status), func(t *testing.T) {
			t.Parallel()
			fact := monitorDigestFact(monitorpkg.Monitor{ID: "mon", SessionID: "main", Status: status})
			if !fact.NeedsAttention {
				t.Fatalf("fact = %+v", fact)
			}
		})
	}
}

// Invariant: only a current successful lookup reaches the monitor as facts.
func TestMonitorPullRequestObservation(t *testing.T) {
	t.Parallel()

	number, open := 7, "open"
	facts := &worktree.ForgeStatus{
		PRNumber: &number, PRState: &open, PRURL: "https://forge.test/pull/7", HeadSHA: "head-a",
		Base: "main", Mergeable: "conflicting",
		Checks: &worktree.ForgeChecks{State: "failing", Failed: 1, FailedNames: []string{"lint"}},
		Reviews: &worktree.ForgeReviews{
			Items: []worktree.ForgeReview{
				{ID: "r1", Author: "reviewer", State: "commented", Commit: "head-a"},
			},
			Threads:           []worktree.ForgeReviewThread{{ID: "t1", Commit: "head-a"}},
			UnresolvedThreads: 2, Truncated: true,
		},
	}
	t.Run("Should map a current lookup", func(t *testing.T) {
		t.Parallel()

		got := monitorPullRequestObservation(worktree.PullRequestEntry{LookupState: "ok", Facts: facts}, nil)
		if got.Lookup != monitorpkg.PullRequestFound || got.Number != 7 || got.Head != "head-a" ||
			got.Base != "main" || got.Mergeable != "conflicting" ||
			got.Checks == nil || got.Checks.Failed != 1 || got.Reviews == nil ||
			got.Reviews.UnresolvedThreads != 2 || got.Reviews.Items[0].ID != "r1" ||
			got.Reviews.Threads[0] != (monitorpkg.PullRequestThread{ID: "t1", Commit: "head-a"}) {
			t.Fatalf("observation = %+v", got)
		}
	})
	t.Run("Should not trust the facts an error entry retains", func(t *testing.T) {
		t.Parallel()

		got := monitorPullRequestObservation(
			worktree.PullRequestEntry{LookupState: "error", LookupCause: "rate_limited", Facts: facts}, nil)
		if got.Lookup != monitorpkg.PullRequestFailed || got.Cause != "rate_limited" || got.Checks != nil {
			t.Fatalf("observation = %+v", got)
		}
	})
	t.Run("Should treat a refresh error as a failed lookup", func(t *testing.T) {
		t.Parallel()

		got := monitorPullRequestObservation(
			worktree.PullRequestEntry{LookupState: "ok", Facts: facts},
			errors.New("boom"),
		)
		if got.Lookup != monitorpkg.PullRequestFailed || got.Cause != "provider_failed" {
			t.Fatalf("observation = %+v", got)
		}
	})
	t.Run("Should tell a failed review read from a forge without reviews", func(t *testing.T) {
		t.Parallel()

		partial := *facts
		partial.Reviews, partial.ReviewsUnavailable = nil, true
		got := monitorPullRequestObservation(worktree.PullRequestEntry{LookupState: "ok", Facts: &partial}, nil)
		if got.Lookup != monitorpkg.PullRequestFound || got.Reviews != nil || !got.ReviewsFailed {
			t.Fatalf("observation = %+v", got)
		}
	})
	t.Run("Should wait while no pull request is known", func(t *testing.T) {
		t.Parallel()

		for _, entry := range []worktree.PullRequestEntry{
			{LookupState: "pending"}, {LookupState: "incomplete"},
			{LookupState: "ok", Facts: &worktree.ForgeStatus{}},
		} {
			if got := monitorPullRequestObservation(entry, nil); got.Lookup != monitorpkg.PullRequestAbsent {
				t.Fatalf("entry %+v observed as %+v", entry, got)
			}
		}
	})
	t.Run("Should leave unknown checks and absent reviews unobservable", func(t *testing.T) {
		t.Parallel()

		partial := *facts
		partial.Checks, partial.Reviews = &worktree.ForgeChecks{State: "unknown"}, nil
		got := monitorPullRequestObservation(worktree.PullRequestEntry{LookupState: "ok", Facts: &partial}, nil)
		if got.Lookup != monitorpkg.PullRequestFound || got.Checks != nil || got.Reviews != nil {
			t.Fatalf("observation = %+v", got)
		}
	})
}

type monitorTargetManagerStub struct {
	later    map[string]*session.Info
	reads    map[string]int
	infos    map[string]*session.Info
	errs     map[string]error
	queues   map[string]int
	queueErr error
	events   chan session.CatalogEvent
	scope    session.CatalogScope
}

func (stub *monitorTargetManagerStub) Status(_ context.Context, id string) (*session.Info, error) {
	stub.reads[id]++
	if later := stub.later[id]; later != nil && stub.reads[id] > 1 {
		return later, nil
	}
	return stub.infos[id], stub.errs[id]
}

func (stub *monitorTargetManagerStub) InputQueueSummary(
	_ context.Context,
	id string,
) (session.InputQueueSummary, error) {
	return session.InputQueueSummary{PendingInputs: stub.queues[id]}, stub.queueErr
}

func (stub *monitorTargetManagerStub) SubscribeSessionCatalogEvents(
	_ context.Context,
	scope session.CatalogScope,
) (<-chan session.CatalogEvent, func(), error) {
	stub.scope = scope
	return stub.events, func() {}, nil
}

type monitorBindingCatalog struct {
	store.SessionCatalog
	reads            atomic.Int64
	ownerUnavailable atomic.Bool
}

func (c *monitorBindingCatalog) ListSessions(context.Context, store.SessionListQuery) ([]store.SessionInfo, error) {
	if c.ownerUnavailable.Load() {
		return nil, store.ErrClosed
	}
	return []store.SessionInfo{{ID: "sess-stored", WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID}}, nil
}

func (c *monitorBindingCatalog) SessionInstanceID(context.Context, string) (string, error) {
	c.reads.Add(1)
	return "", nil
}

type routedMonitorManager struct{ *session.Manager }

func (*routedMonitorManager) Status(_ context.Context, id string) (*session.Info, error) {
	return &session.Info{ID: id, Name: "Routed", State: session.StateStarting}, nil
}

type countingMCPAuthority struct{ reads atomic.Int64 }

func (c *countingMCPAuthority) EffectiveMCPAuthority(
	context.Context, string,
) (store.SessionPermissionPolicy, error) {
	c.reads.Add(1)
	return store.SessionPermissionPolicy{}, nil
}

func TestMonitorSessionTargets(t *testing.T) {
	t.Parallel()

	// Invariant: a side-specific catalog edge immediately signals a monitor targeting that side.
	t.Run("Should forward changes whose side identity matches the monitor target", func(t *testing.T) {
		t.Parallel()
		events := make(chan session.CatalogEvent, 2)
		events <- session.CatalogEvent{SessionID: "other-source", SideSessionID: "other-side"}
		events <- session.CatalogEvent{Name: session.CatalogEventNameSide, SessionID: "source", SideSessionID: "side"}
		close(events)
		changes := make(chan struct{}, 2)
		forwardMonitorTargetChanges(t.Context(), events, []string{"side"}, changes)
		if len(changes) != 1 {
			t.Fatalf("side target signals = %d, want 1", len(changes))
		}
	})

	t.Run("Should read each target from its live badge and fold final states", func(t *testing.T) {
		t.Parallel()

		stub := &monitorTargetManagerStub{
			reads: map[string]int{},
			infos: map[string]*session.Info{
				"sess-idle": {ID: "sess-idle", Name: "Idle", State: session.StateActive},
				"sess-busy": {ID: "sess-busy", State: session.StateStarting},
				"sess-auth": {ID: "sess-auth", State: session.StateStopped, PendingPermission: true},
				"sess-next": {ID: "sess-next", State: session.StateActive},
				"sess-down": {ID: "sess-down", State: session.StateStopped, StopReason: store.StopShutdown},
				"sess-failed": {ID: "sess-failed", State: session.StateActive,
					EndedEarlyTurnID: store.FailedTurnMark("turn-1")},
				"sess-again": {ID: "sess-again", State: session.StateActive,
					EndedEarlyTurnID: store.FailedTurnMark("turn-1")},
			},
			queues: map[string]int{"sess-next": 1, "sess-again": 1},
			errs: map[string]error{
				"sess-gone":  session.ErrSessionNotFound,
				"sess-moved": store.ErrSessionSuperseded,
				"sess-flaky": errors.New("database is busy"),
			},
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		got := targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{
			Targets: []string{
				"sess-idle",
				"sess-busy",
				"sess-auth",
				"sess-next",
				"sess-down",
				"sess-gone",
				"sess-moved",
				"sess-flaky",
				"sess-failed",
				"sess-again",
			},
		})
		want := []monitorpkg.TargetStatus{
			{SessionID: "sess-idle", Name: "Idle", State: monitorpkg.TargetStateIdle},
			{SessionID: "sess-busy", State: string(session.BadgeRunning)},
			{SessionID: "sess-auth", State: monitorpkg.TargetStateStopped},
			{SessionID: "sess-next", State: string(session.BadgeRunning)},
			{SessionID: "sess-down", State: monitorpkg.TargetStateInterrupted},
			{SessionID: "sess-gone", State: monitorpkg.TargetStateGone},
			{SessionID: "sess-moved", State: monitorpkg.TargetStateGone},
			{SessionID: "sess-flaky", State: monitorpkg.TargetStateUnknown},
			{SessionID: "sess-failed", State: monitorpkg.TargetStateFailed, TurnFailed: true},
			{SessionID: "sess-again", State: string(session.BadgeRunning)},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("ReadTargets() = %+v, want %+v", got, want)
		}
	})

	t.Run("Should never observe a target outside the run scope", func(t *testing.T) {
		t.Parallel()

		const secret = "sk-proj-AbCdEf0123456789xyzQRS"
		stub := &monitorTargetManagerStub{
			reads: map[string]int{},
			infos: map[string]*session.Info{
				"sess-mine": {ID: "sess-mine", Name: "Mine", WorkspaceID: "ws-1", ProfileID: "p",
					State: session.StateActive},
				"sess-foreign": {ID: "sess-foreign", Name: "Deploy " + secret, WorkspaceID: "ws-2",
					ProfileID: "p", State: session.StateActive},
			},
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		got := targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{
			WorkspaceID: "ws-1", ProfileID: "p", Targets: []string{"sess-mine", "sess-foreign"},
		})
		want := []monitorpkg.TargetStatus{
			{SessionID: "sess-mine", Name: "Mine", State: monitorpkg.TargetStateIdle},
			{SessionID: "sess-foreign", State: monitorpkg.TargetStateUnknown},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("ReadTargets() = %+v, want %+v", got, want)
		}

		got = targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{
			WorkspaceID: "ws-1", ProfileID: "p", Targets: []string{"sess-foreign"},
			TargetScopes: []monitorpkg.TargetScope{
				{SessionID: "sess-foreign", WorkspaceID: "ws-2", ProfileID: "p"},
			},
		})
		if len(got) != 1 || got[0].State != monitorpkg.TargetStateIdle ||
			got[0].Name == "" || strings.Contains(got[0].Name, secret[:12]) ||
			!strings.Contains(got[0].Name, "REDACTED") {
			t.Fatalf("authorized cross-scope target = %+v, want idle with a redacted name", got)
		}
	})

	t.Run("Should read an orphaned target as gone and hide it outside the scope", func(t *testing.T) {
		t.Parallel()

		// Invariant: an orphaned row has no process and no runtime, so it reads as gone for a
		// monitor that may observe it, and stays unknown for a scope that may not.
		for _, testCase := range []struct {
			name string
			spec monitorpkg.Spec
			want []monitorpkg.TargetStatus
		}{
			{
				name: "Should read an in-scope orphaned target as gone",
				spec: monitorpkg.Spec{
					WorkspaceID: "ws-1", ProfileID: "p", Targets: []string{"sess-orphan", "sess-foreign-orphan"},
				},
				want: []monitorpkg.TargetStatus{
					{SessionID: "sess-orphan", State: monitorpkg.TargetStateGone},
					{SessionID: "sess-foreign-orphan", State: monitorpkg.TargetStateUnknown},
				},
			},
			{
				name: "Should read an authorized cross-scope orphaned target as gone",
				spec: monitorpkg.Spec{
					WorkspaceID: "ws-1", ProfileID: "p", Targets: []string{"sess-foreign-orphan"},
					TargetScopes: []monitorpkg.TargetScope{
						{SessionID: "sess-foreign-orphan", WorkspaceID: "ws-2", ProfileID: "p"},
					},
				},
				want: []monitorpkg.TargetStatus{
					{SessionID: "sess-foreign-orphan", State: monitorpkg.TargetStateGone},
				},
			},
		} {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				// Each case owns its stub: the stub counts reads in a map the
				// read path writes without a lock, so two parallel cases cannot
				// share one.
				stub := &monitorTargetManagerStub{
					reads: map[string]int{},
					infos: map[string]*session.Info{
						"sess-orphan": {ID: "sess-orphan", Name: "Orphan", WorkspaceID: "ws-1", ProfileID: "p",
							State: session.StateOrphaned},
						"sess-foreign-orphan": {ID: "sess-foreign-orphan", Name: "Foreign", WorkspaceID: "ws-2",
							ProfileID: "p", State: session.StateOrphaned},
					},
				}
				targets := monitorSessionTargets{sessions: func() any { return stub }}
				got := targets.ReadTargets(testutil.Context(t), testCase.spec)
				if !slices.Equal(got, testCase.want) {
					t.Fatalf("ReadTargets() = %+v, want %+v", got, testCase.want)
				}
			})
		}
	})

	t.Run("Should read again when a queued turn starts between the first read and the queue read", func(t *testing.T) {
		t.Parallel()

		stub := &monitorTargetManagerStub{
			reads: map[string]int{},
			infos: map[string]*session.Info{"sess-a": {ID: "sess-a", State: session.StateActive}},
			later: map[string]*session.Info{"sess-a": {ID: "sess-a", State: session.StateStarting}},
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		got := targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{Targets: []string{"sess-a"}})
		if got[0].State != string(session.BadgeRunning) {
			t.Fatalf("state = %q, want running from the second read", got[0].State)
		}
	})

	t.Run("Should keep the name of a target that reads as running from its queue", func(t *testing.T) {
		t.Parallel()

		stub := &monitorTargetManagerStub{
			reads:  map[string]int{},
			infos:  map[string]*session.Info{"sess-a": {ID: "sess-a", Name: "Worker", State: session.StateActive}},
			queues: map[string]int{"sess-a": 1},
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		got := targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{Targets: []string{"sess-a"}})
		if got[0].Name != "Worker" || got[0].State != string(session.BadgeRunning) {
			t.Fatalf("status = %+v, want the running target with its name", got[0])
		}
	})

	t.Run("Should not report a settled state when the input queue cannot be read", func(t *testing.T) {
		t.Parallel()

		stub := &monitorTargetManagerStub{
			reads:    map[string]int{},
			infos:    map[string]*session.Info{"sess-a": {ID: "sess-a", State: session.StateActive}},
			queueErr: errors.New("database is busy"),
		}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		got := targets.ReadTargets(testutil.Context(t), monitorpkg.Spec{Targets: []string{"sess-a"}})
		if got[0].State != monitorpkg.TargetStateUnknown {
			t.Fatalf("state = %q, want unknown", got[0].State)
		}
	})

	t.Run("Should use a wrapper's Status even when it embeds a session manager", func(t *testing.T) {
		t.Parallel()
		wrapper := &routedMonitorManager{Manager: &session.Manager{}}
		got := readMonitorTarget(t.Context(), wrapper, "sess-a", monitorpkg.Spec{})
		if got.Name != "Routed" || got.State != string(session.BadgeRunning) {
			t.Fatalf("target = %+v, want the running session from the wrapper", got)
		}
	})

	// Invariant: daemon decisions about a session never pay for its display-only MCP authority.
	t.Run("Should read session state without resolving display authority", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		homePaths := testHomePaths(t)
		now := time.Now().UTC()
		if err := store.WriteSessionMeta(
			store.SessionMetaFile(filepath.Join(homePaths.SessionsDir, "sess-stored")),
			&store.SessionMeta{
				ID: "sess-stored", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1",
				AgentName: "coder", Provider: "mock", State: string(session.StateStopped),
				RuntimeStatus:            store.SessionRuntimeUnbound,
				EffectiveWorkspaceAccess: workspaceaccess.Unrestricted,
				CreatedAt:                now, UpdatedAt: now,
			},
		); err != nil {
			t.Fatal(err)
		}
		catalog := &monitorBindingCatalog{}
		manager, err := session.NewManager(
			session.WithHomePaths(homePaths), session.WithLogger(discardLogger()), session.WithSessionCatalog(catalog),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(context.Background()); err != nil {
				t.Errorf("shutdown manager: %v", err)
			}
		})
		authority := &countingMCPAuthority{}
		manager.SetMCPAuthorityResolver(authority)

		targets := monitorSessionTargets{sessions: func() any { return manager }}
		spec := monitorpkg.Spec{
			WorkspaceID: "ws-1", ProfileID: store.DefaultProfileID, Targets: []string{"sess-stored"},
		}
		got := targets.ReadTargets(ctx, spec)
		if len(got) != 1 || got[0].State != monitorpkg.TargetStateStopped {
			t.Fatalf("targets = %+v, want one stopped target", got)
		}
		if reads := catalog.reads.Load(); reads != 0 {
			t.Fatalf("monitor binding reads = %d, want 0", reads)
		}
		profileID, err := daemonSessionProfileResolver(manager, "unavailable")(ctx, "sess-stored")
		if err != nil || profileID != store.DefaultProfileID {
			t.Fatalf("profile = %q, %v; want %q", profileID, err, store.DefaultProfileID)
		}
		native := &daemonNativeTools{deps: &daemonNativeToolsDeps{Sessions: manager}}
		if err := native.requireWorkspaceLayoutAuthority(
			ctx, "compozy__workspace_move", toolspkg.Scope{SessionID: "sess-stored"},
		); err != nil {
			t.Fatalf("layout authority error = %v, want the stored unrestricted access", err)
		}
		if reads := authority.reads.Load(); reads != 0 {
			t.Fatalf("display authority reads = %d, want 0", reads)
		}
		catalog.ownerUnavailable.Store(true)
		if got := targets.ReadTargets(ctx, spec); len(got) != 1 || got[0].State != monitorpkg.TargetStateUnknown {
			t.Fatalf("targets = %+v, want unknown when the catalog cannot confirm ownership", got)
		}
	})

	t.Run("Should signal only target changes and close when the catalog drops the subscriber", func(t *testing.T) {
		t.Parallel()

		stub := &monitorTargetManagerStub{events: make(chan session.CatalogEvent, 2)}
		targets := monitorSessionTargets{sessions: func() any { return stub }}
		changes, stop, err := targets.TargetChanges(testutil.Context(t), monitorpkg.Spec{
			WorkspaceID: "ws-1", Targets: []string{"sess-a"},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		if !stub.scope.AllWorkspaces || !stub.scope.ReadScope.AllProfiles || !stub.scope.ExcludeOperatorNotifications {
			t.Fatalf("scope = %+v, want internal target change signals across workspaces and profiles", stub.scope)
		}
		stub.events <- session.CatalogEvent{SessionID: "sess-other"}
		stub.events <- session.CatalogEvent{SessionID: "sess-a"}
		if _, open := <-changes; !open {
			t.Fatal("changes closed, want a signal for the target")
		}
		close(stub.events)
		if _, open := <-changes; open {
			t.Fatal("changes delivered an unrelated signal, want it closed")
		}
	})
}

func TestMonitorSessionWaker(t *testing.T) {
	t.Parallel()
	t.Run("Should redact foreign names and withhold states after access is revoked", func(t *testing.T) {
		t.Parallel()
		const secret = "sk-proj-AbCdEf0123456789xyzQRS"
		owner := &session.Info{ID: "sess-owner", WorkspaceID: "ws-own", ProfileID: "p-own", State: session.StateActive}
		manager := &monitorWakeManagerStub{statusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id == owner.ID {
				return owner, nil
			}
			return &session.Info{ID: id, WorkspaceID: "ws-other", ProfileID: "p-other", Name: secret}, nil
		}}
		policy := &recordingNativeWorkspaceAccessPolicy{decision: workspaceaccess.Decision{Allowed: true}}
		waker := &monitorSessionWaker{
			sessions:        func() monitorSessionManager { return manager },
			workspaceAccess: func() workspaceaccess.Policy { return policy },
		}
		wake := monitorpkg.Notification{
			Monitor: monitorpkg.Monitor{
				ID:        "mon-test",
				SessionID: owner.ID,
				Kind:      monitorpkg.KindSession,
				Until:     "all",
			},
			Outcome: monitorpkg.Outcome{Reason: monitorpkg.ReasonConditionMet, Targets: []monitorpkg.TargetStatus{
				{SessionID: "sess-target", Name: "Deploy " + secret, State: "idle", Matched: true},
			}},
		}
		if err := waker.WakeSession(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(manager.opts.Message, secret) || !strings.Contains(manager.opts.Message, "REDACTED") {
			t.Fatalf("wake exposed a secret: %s", manager.opts.Message)
		}
		if !policy.last.ReadOnly {
			t.Fatal("watch target must be authorized as a read")
		}
		policy.decision.Allowed = false
		if err := waker.WakeSession(t.Context(), wake); err != nil {
			t.Fatal(err)
		}
		for _, message := range []string{manager.opts.Message, manager.opts.Coalesce.CompactText} {
			if strings.Contains(message, "Deploy") || strings.Contains(message, "<state>idle") ||
				strings.Contains(message, "reached the condition") ||
				!strings.Contains(message, "access_denied") ||
				!strings.Contains(message, "<state>unknown") {
				t.Fatalf("revoked wake leaked target data: %s", message)
			}
		}
	})

	// Invariant: immutable target ownership keeps deleted local targets readable and foreign targets revocable.
	// Owner: wake boundary; canonical suite: TestMonitorSessionWaker.
	t.Run("Should preserve deleted local targets and recheck saved foreign monitor grants", func(t *testing.T) {
		t.Parallel()
		for _, statusErr := range []error{session.ErrSessionNotFound, errors.New("temporary read failure")} {
			t.Run(statusErr.Error(), func(t *testing.T) {
				t.Parallel()
				owner := &session.Info{ID: "sess-owner", AgentName: "coder", WorkspaceID: "ws-own", ProfileID: "p-own",
					State: session.StateActive}
				manager := &monitorWakeManagerStub{statusFn: func(_ context.Context, id string) (*session.Info, error) {
					if id == owner.ID {
						return owner, nil
					}
					return nil, statusErr
				}}
				policy := &recordingNativeWorkspaceAccessPolicy{
					decision: workspaceaccess.Decision{PromptEligible: true},
				}
				grants := &recordingApprovalGrantStore{}
				waker := &monitorSessionWaker{sessions: func() monitorSessionManager { return manager },
					workspaceAccess: func() workspaceaccess.Policy { return policy },
					approvalGrants:  func() toolspkg.ApprovalGrantStore { return grants }}
				wake := monitorpkg.Notification{Monitor: monitorpkg.Monitor{ID: "mon-test", SessionID: owner.ID,
					Kind: monitorpkg.KindSession, Until: "all", TargetScopes: []monitorpkg.TargetScope{
						{SessionID: "sess-target", WorkspaceID: owner.WorkspaceID, ProfileID: owner.ProfileID},
					}}, Outcome: monitorpkg.Outcome{Reason: monitorpkg.ReasonConditionMet, Targets: []monitorpkg.TargetStatus{
					{SessionID: "sess-target", State: monitorpkg.TargetStateGone, Matched: true},
				}}}
				requireWake := func(wantVisible bool) {
					t.Helper()
					if err := waker.WakeSession(t.Context(), wake); err != nil {
						t.Fatal(err)
					}
					for _, message := range []string{manager.opts.Message, manager.opts.Coalesce.CompactText} {
						if strings.Contains(message, "access_denied") == wantVisible ||
							strings.Contains(message, "<state>gone") != wantVisible {
							t.Fatalf("wake = %s, want visible %t", message, wantVisible)
						}
					}
				}
				requireWake(true)
				wake.Monitor.TargetScopes[0].WorkspaceID = "ws-other"
				requireWake(false)
				key := toolspkg.WorkspaceAccessReadGrantKey(
					toolspkg.Scope{
						WorkspaceID: owner.WorkspaceID, ProfileID: owner.ProfileID, AgentName: owner.AgentName,
					},
					toolspkg.CallRequest{},
					toolspkg.Descriptor{ID: toolspkg.ToolIDMonitorCreate, ReadOnly: true},
					workspaceaccess.ActorRef{
						AgentName: owner.AgentName,
					},
					workspaceaccess.ScopeTarget("ws-other", owner.ProfileID),
				)
				if key == nil {
					t.Fatal("missing monitor read grant key")
				}
				grants.grants = []toolspkg.ApprovalGrant{
					{ApprovalGrantKey: *key, Decision: toolspkg.ApprovalGrantAllow},
				}
				requireWake(true)
				grants.grants = nil
				requireWake(false)
			})
		}
	})
	fired := monitorpkg.Notification{
		Monitor: monitorpkg.Monitor{
			ID: "mon-0123456789ab", SessionID: "sess-1", Kind: monitorpkg.KindTerminal,
			Description: "release workflow", TerminalID: "term-0123456789ab",
		},
		Outcome: monitorpkg.Outcome{Reason: monitorpkg.ReasonExit, Output: "done"},
	}
	wakerFor := func(manager *monitorWakeManagerStub) *monitorSessionWaker {
		return &monitorSessionWaker{sessions: func() monitorSessionManager { return manager }}
	}

	t.Run("Should admit one attributed, idempotent monitor wake for an active session", func(t *testing.T) {
		t.Parallel()

		manager := &monitorWakeManagerStub{status: &session.Info{ID: "sess-1", State: session.StateActive}}
		if err := wakerFor(manager).WakeSession(testutil.Context(t), fired); err != nil {
			t.Fatalf("WakeSession() error = %v", err)
		}
		if manager.calls != 1 || manager.id != "sess-1" || manager.opts.MessageID != "monitor:mon-0123456789ab" {
			t.Fatalf("admission = calls %d id %q opts %#v, want one idempotent wake", manager.calls,
				manager.id, manager.opts)
		}
		meta := manager.opts.Metadata
		if meta.Kind != acp.PromptSyntheticKindMonitor || meta.Reason != "monitor_exit" ||
			meta.WakeEventID != "mon-0123456789ab" || meta.Summary != "release workflow" {
			t.Fatalf("synthetic metadata = %#v, want monitor attribution", meta)
		}
		if !strings.Contains(manager.opts.Message, "NOT USER INPUT") {
			t.Fatalf("wake message = %q, want automated-wake header", manager.opts.Message)
		}
		coalesce := manager.opts.Coalesce
		if manager.opts.CoalesceKey == "" || coalesce == nil || coalesce.MaxMembers <= 0 ||
			!strings.Contains(coalesce.CompactText, "exited") || strings.Contains(coalesce.CompactText, "done") {
			t.Fatalf("coalesce = %q %#v, want a bounded wake whose compact form keeps the outcome only",
				manager.opts.CoalesceKey, coalesce)
		}
	})

	t.Run("Should give every pull_request fire its own message id", func(t *testing.T) {
		t.Parallel()

		manager := &monitorWakeManagerStub{status: &session.Info{ID: "sess-1", State: session.StateActive}}
		wake := monitorpkg.Notification{
			Monitor: monitorpkg.Monitor{
				ID: "mon-0123456789ab", SessionID: "sess-1", Kind: monitorpkg.KindPullRequest,
				Description: "watch my PR", Branch: "feat/x", FireCount: 4,
			},
			Outcome:     monitorpkg.Outcome{Reason: monitorpkg.ReasonPullRequestChanged},
			PullRequest: &monitorpkg.PullRequestChanges{Wake: true, Number: 7, State: "open"},
		}
		if err := wakerFor(manager).WakeSession(testutil.Context(t), wake); err != nil {
			t.Fatalf("WakeSession() error = %v", err)
		}
		if manager.opts.MessageID != "monitor:mon-0123456789ab:4" ||
			manager.opts.Metadata.Reason != "monitor_pull_request_changed" {
			t.Fatalf("admission opts = %#v", manager.opts)
		}
	})

	t.Run("Should not admit a wake again when its queue entry was already admitted", func(t *testing.T) {
		t.Parallel()

		manager := &monitorWakeManagerStub{
			status:   &session.Info{ID: "sess-1", State: session.StateActive},
			admitted: true,
		}
		if err := wakerFor(manager).WakeSession(testutil.Context(t), fired); err != nil {
			t.Fatalf("WakeSession() error = %v", err)
		}
		if manager.calls != 0 {
			t.Fatalf("enqueue calls = %d, want none for an already admitted wake", manager.calls)
		}
	})

	t.Run("Should permanently drop a moved session wake with the move id", func(t *testing.T) {
		t.Parallel()
		manager := &movedMonitorWakeManager{monitorWakeManagerStub: &monitorWakeManagerStub{
			status: &session.Info{ID: "sess-1", State: session.StateStopped},
		}}
		waker := &monitorSessionWaker{sessions: func() monitorSessionManager { return manager }}
		err := waker.WakeSession(t.Context(), fired)
		if !errors.Is(err, monitorpkg.ErrSessionGone) || !strings.Contains(err.Error(), "mv_fixture") ||
			manager.calls != 0 {
			t.Fatalf("moved wake error = %v, calls = %d", err, manager.calls)
		}
	})

	t.Run("Should not enqueue when the wake ledger cannot be read", func(t *testing.T) {
		t.Parallel()

		manager := &monitorWakeManagerStub{
			status:      &session.Info{ID: "sess-1", State: session.StateActive},
			admittedErr: errors.New("ledger unavailable"),
		}
		err := wakerFor(manager).WakeSession(testutil.Context(t), fired)
		if err == nil || errors.Is(err, monitorpkg.ErrSessionGone) ||
			!strings.Contains(err.Error(), "read monitor wake ledger") || manager.calls != 0 {
			t.Fatalf("WakeSession() error = %v calls = %d, want a ledger-read error and no enqueue", err, manager.calls)
		}
	})

	t.Run("Should refuse permanently for a stopped or missing session without admitting", func(t *testing.T) {
		t.Parallel()

		for name, manager := range map[string]*monitorWakeManagerStub{
			"stopped": {status: &session.Info{ID: "sess-1", State: session.StateStopped}},
			"missing": {statusErr: session.ErrSessionNotFound},
			"removed": {statusErr: fmt.Errorf("read session meta: %w", store.ErrSessionNotFound)},
		} {
			err := wakerFor(manager).WakeSession(testutil.Context(t), fired)
			if !errors.Is(err, monitorpkg.ErrSessionGone) || manager.calls != 0 {
				t.Fatalf("%s: WakeSession() error = %v calls = %d, want ErrSessionGone and no admission",
					name, err, manager.calls)
			}
		}
	})

	t.Run("Should report a full input queue as transient", func(t *testing.T) {
		t.Parallel()

		manager := &monitorWakeManagerStub{
			status:     &session.Info{ID: "sess-1", State: session.StateActive},
			enqueueErr: store.ErrSessionInputQueueFull,
		}
		err := wakerFor(manager).WakeSession(testutil.Context(t), fired)
		if !errors.Is(err, store.ErrSessionInputQueueFull) || errors.Is(err, monitorpkg.ErrSessionGone) {
			t.Fatalf("WakeSession() error = %v, want transient ErrSessionInputQueueFull", err)
		}
	})

	t.Run("Should cancel a session's monitors when it stops", func(t *testing.T) {
		t.Parallel()

		monitors, err := monitorpkg.NewService(testutil.Context(t), nil, wakerFor(&monitorWakeManagerStub{}))
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if err := monitors.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		if _, err := monitors.Create(testutil.Context(t), monitorpkg.Spec{
			WorkspaceID: "ws-1", SessionID: "sess-1", Kind: monitorpkg.KindTimer,
			Description: "check CI", Delay: time.Hour,
		}); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		monitorLifecycleObserver{
			monitors: monitors,
		}.OnSessionStopped(
			testutil.Context(t),
			&session.Session{ID: "sess-1"},
		)
		if listed := monitors.List("sess-1"); len(listed) != 0 {
			t.Fatalf("List() after stop = %+v, want empty", listed)
		}
	})

	t.Run("Should keep a monitor durable when a daemon restart interrupts its owner", func(t *testing.T) {
		t.Parallel()

		durable := &monitorStoreStub{records: map[string]monitorpkg.Record{}}
		monitors, err := monitorpkg.NewService(
			testutil.Context(t), nil, wakerFor(&monitorWakeManagerStub{}), monitorpkg.WithStore(durable),
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		t.Cleanup(func() {
			if err := monitors.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		if _, err := monitors.Create(testutil.Context(t), monitorpkg.Spec{
			WorkspaceID: "ws-1", SessionID: "sess-1", Kind: monitorpkg.KindTimer,
			Description: "check CI", Delay: time.Hour,
		}); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		observer := monitorLifecycleObserver{monitors: monitors}
		observer.release("sess-1", true)
		if counts := monitors.ActiveCounts([]string{"sess-1"}); len(counts) != 0 {
			t.Fatalf("ActiveCounts() after interruption = %+v, want the watch stopped", counts)
		}
		for _, record := range durable.records {
			if record.Monitor.Status != monitorpkg.StatusActive {
				t.Fatalf("durable record = %+v, want it left active for Recover", record)
			}
		}
		if len(durable.records) != 1 {
			t.Fatalf("durable records = %d, want 1", len(durable.records))
		}
	})
}

type monitorStoreStub struct {
	mu      sync.Mutex
	records map[string]monitorpkg.Record
}

func (m *monitorStoreStub) SaveMonitor(_ context.Context, record monitorpkg.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.records[record.Monitor.ID]; !ok || existing.Version < record.Version {
		m.records[record.Monitor.ID] = record
	}
	return nil
}

func (m *monitorStoreStub) record(id string) monitorpkg.Record {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.records[id]
}

func (m *monitorStoreStub) LoadMonitors(context.Context) ([]monitorpkg.Record, error) {
	return nil, nil
}

func (m *monitorStoreStub) PruneFinishedMonitors(context.Context, time.Time) error { return nil }

type movedMonitorWakeManager struct{ *monitorWakeManagerStub }

func (*movedMonitorWakeManager) GuardMonitorMoveWake(ctx context.Context, _ string) (context.Context, func(), error) {
	return ctx, nil, &session.ErrSessionMoved{MoveID: "mv_fixture", Computer: "devbox"}
}

type deferringMonitorWakeManager struct {
	*monitorWakeManagerStub
	mu       sync.Mutex
	guardErr error
	checks   int
}

func (m *deferringMonitorWakeManager) GuardMonitorMoveWake(
	ctx context.Context,
	_ string,
) (context.Context, func(), error) {
	m.mu.Lock()
	m.checks++
	if m.guardErr != nil {
		err := m.guardErr
		m.mu.Unlock()
		return ctx, nil, err
	}
	return ctx, m.mu.Unlock, nil
}

func (m *deferringMonitorWakeManager) observations() (checks, calls int, messageID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checks, m.calls, m.opts.MessageID
}

func TestMonitorSessionMoveWake(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		commit bool
		failed bool
	}{
		{name: "Should retry the same wake after the stopped source resumes"},
		{name: "Should permanently refuse a deferred wake after a failed resume", failed: true},
		{name: "Should cancel a deferred wake on commit and permanently refuse a racing wake", commit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				owner := &session.Info{ID: "sess-1", State: session.StateStopped, StopReason: store.StopSessionMove}
				manager := &deferringMonitorWakeManager{
					monitorWakeManagerStub: &monitorWakeManagerStub{status: owner},
					guardErr:               session.ErrSessionMoveInProgress,
				}
				waker := &monitorSessionWaker{sessions: func() monitorSessionManager { return manager }}
				durable := &monitorStoreStub{records: map[string]monitorpkg.Record{}}
				service, err := monitorpkg.NewService(ctx, nil, waker, monitorpkg.WithStore(durable))
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := service.Shutdown(ctx); err != nil {
						t.Error(err)
					}
				}()
				delay := monitorpkg.MinTimerDelay
				created, err := service.Create(ctx, monitorpkg.Spec{
					SessionID: owner.ID, WorkspaceID: "ws-1", Kind: monitorpkg.KindTimer,
					Description: "Check build", Delay: delay,
				})
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				time.Sleep(delay)
				synctest.Wait()
				checks, calls, _ := manager.observations()
				deferred := durable.record(created.ID)
				if checks != 1 || calls != 0 || deferred.Monitor.Status != monitorpkg.StatusDelivering {
					t.Fatalf(
						"deferred wake checks = %d, admission calls = %d, durable row = %+v",
						checks,
						calls,
						deferred,
					)
				}

				// The next attempt still sees a stopped owner while runtime_resume is pending.
				time.Sleep(3 * time.Second)
				synctest.Wait()
				retries, calls, _ := manager.observations()
				pending := durable.record(created.ID)
				if retries <= checks || calls != 0 || pending.Monitor.Status != monitorpkg.StatusDelivering {
					t.Fatalf(
						"pending wake checks = %d, admission calls = %d, durable row = %+v",
						retries,
						calls,
						pending,
					)
				}

				wantCalls, wantStatus := 1, monitorpkg.StatusFired
				manager.mu.Lock()
				manager.guardErr = nil
				switch {
				case tc.commit:
					wantCalls, wantStatus = 0, monitorpkg.StatusCanceled
					manager.guardErr = &session.ErrSessionMoved{MoveID: "mv_fixture", Computer: "devbox"}
				case tc.failed:
					wantCalls, wantStatus = 0, monitorpkg.StatusUndelivered
				default:
					owner.State = session.StateActive
				}
				manager.mu.Unlock()
				if tc.commit {
					if count := service.CancelSession(owner.ID); count != 1 {
						t.Fatalf("CancelSession() = %d, want 1", count)
					}
				}
				if tc.commit || tc.failed {
					if err := waker.WakeSession(
						ctx,
						monitorpkg.Notification{Monitor: created},
					); !errors.Is(
						err,
						monitorpkg.ErrSessionGone,
					) {
						t.Fatalf("terminal move wake error = %v, want ErrSessionGone", err)
					}
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				_, calls, messageID := manager.observations()
				resolved := durable.record(created.ID)
				if calls != wantCalls || resolved.Monitor.Status != wantStatus {
					t.Fatalf(
						"wake admission calls = %d, durable row = %+v, want %d calls and %s",
						calls,
						resolved,
						wantCalls,
						wantStatus,
					)
				}
				if wantCalls == 1 && messageID != "monitor:"+created.ID {
					t.Fatalf("wake message ID = %q, want monitor:%s", messageID, created.ID)
				}
			})
		})
	}
}
