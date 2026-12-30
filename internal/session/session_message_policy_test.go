package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type sessionMessageFixture struct {
	h                *harness
	db               *globaldb.GlobalDB
	sender, peer, cc *Session
}

func newSessionMessageFixture(t *testing.T, opts ...Option) sessionMessageFixture {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, append([]Option{WithSessionInputQueueStore(db), WithSessionCatalog(db)}, opts...)...)
	registerManagerInputQueueWorkspace(t, db, h)
	cleanupTestManager(t, h.manager)
	f := sessionMessageFixture{
		h: h, db: db, sender: createSession(t, h), peer: createSession(t, h), cc: createSession(t, h),
	}
	t.Cleanup(func() {
		for _, sess := range []*Session{f.sender, f.peer, f.cc} {
			if _, live := h.manager.Get(sess.ID); live {
				if err := h.manager.Stop(context.Background(), sess.ID); err != nil {
					t.Error(err)
				}
			}
		}
	})
	return f
}

// driveTurn starts the sender's active turn from meta, as a dispatched message or wake would.
func (f sessionMessageFixture) driveTurn(t *testing.T, meta acp.PromptMeta) {
	t.Helper()
	_, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	turnID := "message-turn"
	if _, err := f.sender.beginExclusivePromptSetupForRequest(
		promptRequest{turnID: turnID, turnSource: TurnSourceUser, meta: meta},
		cancel,
	); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.sender.finishPromptSetup()
		clearPromptState(f.sender, turnID)
	})
}

// runTurn runs fn inside one sender turn started from meta and settles the turn afterwards, so a test can
// chain several turns of the same session.
func (f sessionMessageFixture) runTurn(t *testing.T, turnID string, meta acp.PromptMeta, fn func()) {
	t.Helper()
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := f.sender.beginExclusivePromptSetupForRequest(
		promptRequest{turnID: turnID, turnSource: TurnSourceUser, meta: meta},
		cancel,
	); err != nil {
		t.Fatal(err)
	}
	defer func() {
		f.sender.finishPromptSetup()
		clearPromptState(f.sender, turnID)
	}()
	fn()
}

// admit commits a direct prompt so that the receiver can prove delivery.
func (f sessionMessageFixture) admit(
	t *testing.T,
	target *Session,
	messageID string,
	origin *acp.PromptOriginMeta,
	at time.Time,
) {
	t.Helper()
	var raw json.RawMessage
	if origin != nil {
		encoded, err := json.Marshal(origin)
		if err != nil {
			t.Fatal(err)
		}
		raw = encoded
	}
	if _, _, err := f.db.ClaimSessionPromptAdmission(t.Context(), store.SessionPromptAdmissionRequest{
		ID: "pad-" + messageID, WorkspaceID: f.h.workspaceID, SessionID: target.ID, MessageID: messageID,
		IdempotencyKey: "key-" + messageID, Operation: store.SessionPromptOperationPrompt,
		FingerprintVersion: "test/v1", RequestFingerprint: "fp-" + messageID,
		Mode: store.SessionInputQueueModeQueue, AuthoredText: "message", Origin: raw,
		TurnID: "turn-" + messageID, EventID: "event-" + messageID, Now: at,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.CommitSessionPromptDispatch(
		t.Context(),
		f.h.workspaceID,
		target.ID,
		"key-"+messageID,
		at,
	); err != nil {
		t.Fatal(err)
	}
}

func (f sessionMessageFixture) origin(sender *Session, hop int) *acp.PromptOriginMeta {
	return &acp.PromptOriginMeta{
		Kind: acp.PromptOriginKindSession, SessionID: sender.ID, WorkspaceID: f.h.workspaceID, Hop: hop,
	}
}

func (f sessionMessageFixture) send(
	t *testing.T,
	target *Session,
	inReplyTo string,
) (*acp.PromptOriginMeta, error) {
	t.Helper()
	return f.h.manager.SessionMessageOrigin(t.Context(), MessageOriginRequest{
		SenderSessionID: f.sender.ID, AgentName: "coder", TargetSessionID: target.ID, InReplyTo: inReplyTo,
	})
}

// Invariant: hop measures forwarding depth, so answering the session that drives the current turn (by its
// message, its reply wake, or an explicit in_reply_to) keeps the hop, a reply wake restores the sender's own
// hop so sequential orchestration never accumulates, while forwarding to a third session adds one and stays
// bounded by the configured limit. Owner: session message policy (issue #760 item 4).
func TestSessionMessageOriginHop(t *testing.T) {
	t.Parallel()
	t.Run("Should admit the configured hop and refuse the next forward", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.MaxHops = 12
		f := newSessionMessageFixture(t, WithSessionMessagingConfig(cfg))
		f.runTurn(t, "before-limit", acp.PromptMeta{Origin: f.origin(f.peer, 11)}, func() {
			got, err := f.send(t, f.cc, "")
			if err != nil || got.Hop != 12 {
				t.Fatalf("last allowed forward = %+v, %v", got, err)
			}
		})
		f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.peer, 12)})
		if _, err := f.send(t, f.cc, ""); !errors.Is(err, ErrSessionMessageHopLimit) ||
			err.Error() != "Message chain limit reached (12 hops). Ask the operator to continue." {
			t.Fatalf("forward over the limit = %v", err)
		}
		if got, err := f.send(t, f.peer, ""); err != nil || got.Hop != 12 {
			t.Fatalf("answer at the limit = %+v, %v", got, err)
		}
	})
	t.Run("Should preserve a stored hop above the active limit without allowing another forward", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.admit(t, f.sender, "deep", f.origin(f.peer, 16), time.Now().UTC())
		found, origin, err := f.h.manager.PromptAdmissionReplayOrigin(
			t.Context(), f.h.workspaceID, f.sender.ID, "deep", "key-deep",
		)
		if err != nil || !found || origin == nil || origin.Hop != 16 {
			t.Fatalf("stored origin = %+v, found = %t, error = %v", origin, found, err)
		}
		f.driveTurn(t, acp.PromptMeta{Origin: origin})
		if _, err := f.send(t, f.cc, ""); !errors.Is(err, ErrSessionMessageHopLimit) {
			t.Fatalf("forward after a lower limit = %v", err)
		}
	})
	t.Run("Should keep the hop when answering the session that started the turn", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.peer, 3)})
		answer, err := f.send(t, f.peer, "")
		if err != nil || answer.Hop != 3 || answer.SessionID != f.sender.ID ||
			answer.ProfileID != store.DefaultProfileID ||
			answer.TitleAtSend == "" {
			t.Fatalf("answer origin = %+v, %v; want hop 3 stamped from the sender", answer, err)
		}
		forward, err := f.send(t, f.cc, "")
		if err != nil || forward.Hop != 4 {
			t.Fatalf("forward origin = %+v, %v; want hop 4", forward, err)
		}
	})
	t.Run("Should keep the hop when a reply wake drives the turn", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{Synthetic: &acp.PromptSyntheticMeta{
			Kind: acp.PromptSyntheticKindSessionReply, Reason: store.ReplyOutcomeCompleted,
			ChildSessionID: f.peer.ID, Hop: 2,
		}})
		next, err := f.send(t, f.peer, "")
		if err != nil || next.Hop != 2 {
			t.Fatalf("follow-up origin = %+v, %v; want the wake's hop 2", next, err)
		}
	})
	t.Run("Should never accumulate hops across sequential wake and dispatch stages", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		var wake *acp.PromptSyntheticMeta
		for stage := range 20 {
			child := []*Session{f.peer, f.cc}[stage%2]
			meta := acp.PromptMeta{Synthetic: wake}
			var dispatched *acp.PromptOriginMeta
			f.runTurn(t, fmt.Sprintf("stage-%d", stage), meta, func() {
				origin, err := f.send(t, child, "")
				if err != nil {
					t.Fatalf("stage %d dispatch error = %v, want no hop limit", stage, err)
				}
				dispatched = origin
			})
			if dispatched.Hop != 1 {
				t.Fatalf("stage %d dispatch hop = %d, want 1", stage, dispatched.Hop)
			}
			wake = &acp.PromptSyntheticMeta{
				Kind: acp.PromptSyntheticKindSessionReply, Reason: store.ReplyOutcomeCompleted,
				ChildSessionID: child.ID, Hop: replyWakeHop(store.ReplyWatch{Hop: dispatched.Hop}),
			}
		}
	})
	t.Run("Should still bound a genuine forwarding chain", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		var inbound *acp.PromptOriginMeta
		for hop := 1; ; hop++ {
			var (
				forwarded *acp.PromptOriginMeta
				err       error
			)
			f.runTurn(t, fmt.Sprintf("forward-%d", hop), acp.PromptMeta{Origin: inbound}, func() {
				forwarded, err = f.send(t, f.cc, "")
			})
			if hop > compozyconfig.DefaultSessionMessageHops {
				if !errors.Is(err, ErrSessionMessageHopLimit) {
					t.Fatalf("forward %d error = %v, want ErrSessionMessageHopLimit", hop, err)
				}
				return
			}
			if err != nil || forwarded.Hop != hop {
				t.Fatalf("forward %d origin = %+v, %v; want hop %d", hop, forwarded, err, hop)
			}
			// The next turn is driven by another session forwarding the same chain onward.
			inbound = f.origin(f.peer, hop)
		}
	})
	t.Run("Should keep the hop for an explicit in_reply_to answer", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.admit(t, f.sender, "plan-from-peer", f.origin(f.peer, 1), f.h.manager.now())
		f.admit(t, f.sender, "note-from-cc", f.origin(f.cc, 1), f.h.manager.now())
		f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.cc, 5)})
		reply, err := f.send(t, f.peer, "plan-from-peer")
		if err != nil || reply.Hop != 5 || reply.InReplyTo != "plan-from-peer" {
			t.Fatalf("reply origin = %+v, %v; want hop 5 with in_reply_to", reply, err)
		}
		mismatched, err := f.send(t, f.peer, "note-from-cc")
		if err != nil || mismatched.Hop != 6 || mismatched.InReplyTo != "note-from-cc" {
			t.Fatalf("mismatched reply origin = %+v, %v; want a forwarded hop 6", mismatched, err)
		}
	})
	t.Run("Should bound forwarding depth but still allow the answer at the limit", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.cc, compozyconfig.DefaultSessionMessageHops)})
		if answer, err := f.send(t, f.cc, ""); err != nil || answer.Hop != compozyconfig.DefaultSessionMessageHops {
			t.Fatalf("answer at limit = %+v, %v", answer, err)
		}
		if _, err := f.send(t, f.peer, ""); !errors.Is(err, ErrSessionMessageHopLimit) {
			t.Fatalf("forward past limit error = %v, want ErrSessionMessageHopLimit", err)
		}
	})
	t.Run("Should refuse self targeting and malformed in_reply_to", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		if _, err := f.send(t, f.sender, ""); !errors.Is(err, ErrSessionMessageSelfTarget) {
			t.Fatalf("self target error = %v", err)
		}
		if _, err := f.send(t, f.peer, "has space"); !errors.Is(err, acp.ErrInvalidPromptMetadata) {
			t.Fatalf("malformed in_reply_to error = %v", err)
		}
	})
	t.Run(
		"Should keep coordinated group delivery across many rounds while bounding peer and external loops",
		func(t *testing.T) {
			t.Parallel()
			f := newSessionMessageFixture(t, WithSessionMessagingConfig(compozyconfig.SessionMessagingConfig{
				RateLimitMessages: compozyconfig.SessionMessagingRateLimitDisabled,
			}))
			annotate := func(sess *Session, kind, name string) {
				t.Helper()
				if err := f.db.CompareAndSetSessionAnnotation(t.Context(), store.SessionAnnotationUpdate{
					SessionID:   sess.ID,
					WorkspaceID: f.h.workspaceID,
					ProfileID:   store.DefaultProfileID,
					Namespace:   "swarm",
					Annotation: &store.SessionAnnotation{
						Namespace: "swarm", Key: "sw_rounds", Kind: kind, Name: name,
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			createMember := func(parent *Session, name string) *Session {
				t.Helper()
				member, err := f.h.manager.Create(t.Context(), new(CreateOpts{
					AgentName: "coder", Name: name, Workspace: f.h.workspaceID,
					Lineage: &store.SessionLineage{ParentSessionID: parent.ID, Kind: store.LineageKindProvenance},
				}))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if _, live := f.h.manager.Get(member.ID); live {
						reportSessionStop(t, f.h, member.ID)
					}
				})
				annotate(member, "member", name)
				return member
			}
			annotate(f.sender, "lead", "lead")
			api := createMember(f.sender, "api")
			ui := createMember(f.sender, "ui")
			verifier := createMember(f.sender, "verifier")
			members := []*Session{api, ui, verifier}

			var inbound *acp.PromptOriginMeta
			for round := range 20 {
				target := members[round%len(members)]
				var origin *acp.PromptOriginMeta
				f.runTurn(t, fmt.Sprintf("swarm-round-%d", round), acp.PromptMeta{Origin: inbound}, func() {
					var err error
					origin, err = f.h.manager.SessionMessageOrigin(t.Context(), MessageOriginRequest{
						SenderSessionID: f.sender.ID, AgentName: "coder", TargetSessionID: target.ID,
						CoordinatedNamespace: "swarm",
					})
					if err != nil {
						t.Fatalf("round %d lead -> %s error = %v", round, target.Name, err)
					}
				})
				if origin.Hop != 1 {
					t.Fatalf("round %d lead -> %s hop = %d, want 1", round, target.Name, origin.Hop)
				}
				// Simulate a member -> verifier -> lead report arriving at hop 3 on the next round.
				inbound = f.origin(members[(round+1)%len(members)], 3)
			}

			// Runaway member-to-member forwarding without the lead still stops at hop 9.
			_, cancelMember := context.WithCancel(t.Context())
			defer cancelMember()
			if _, err := api.beginExclusivePromptSetupForRequest(
				promptRequest{
					turnID:     "member-hop8",
					turnSource: TurnSourceUser,
					meta:       acp.PromptMeta{Origin: f.origin(verifier, compozyconfig.DefaultSessionMessageHops)},
				},
				cancelMember,
			); err != nil {
				t.Fatal(err)
			}
			defer func() {
				api.finishPromptSetup()
				clearPromptState(api, "member-hop8")
			}()
			if _, err := f.h.manager.SessionMessageOrigin(t.Context(), MessageOriginRequest{
				SenderSessionID: api.ID, AgentName: "coder", TargetSessionID: ui.ID,
				CoordinatedNamespace: "swarm",
			}); !errors.Is(err, ErrSessionMessageHopLimit) {
				t.Fatalf("member-to-member hop 9 error = %v, want ErrSessionMessageHopLimit", err)
			}

			// An external hop-8 chain entering the lead cannot reset through a swarm wake.
			f.runTurn(
				t,
				"external-hop8",
				acp.PromptMeta{Origin: f.origin(f.peer, compozyconfig.DefaultSessionMessageHops)},
				func() {
					if _, err := f.h.manager.SessionMessageOrigin(t.Context(), MessageOriginRequest{
						SenderSessionID: f.sender.ID, AgentName: "coder", TargetSessionID: api.ID,
						CoordinatedNamespace: "swarm",
					}); !errors.Is(err, ErrSessionMessageHopLimit) {
						t.Fatalf("external hop 8 -> lead -> member error = %v, want ErrSessionMessageHopLimit", err)
					}
				},
			)
		},
	)
}

// Invariant: each sender→target pair has a durable admission budget per window; an exhausted pair refuses
// with the typed rate error while other pairs and expired admissions do not count.
// Owner: session message policy (issue #760 item 4).
func TestSessionMessageOriginRateBudget(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse an exhausted sender to target budget and keep other pairs open", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
		cfg := compozyconfig.SessionMessagingConfig{RateLimitMessages: 2, RateLimitWindow: 10 * time.Minute}
		f := newSessionMessageFixture(t, WithNow(func() time.Time { return now }), WithSessionMessagingConfig(cfg))
		f.admit(t, f.peer, "old", f.origin(f.sender, 1), now.Add(-time.Hour))
		f.admit(t, f.peer, "operator", nil, now.Add(-time.Minute))
		f.admit(t, f.peer, "other-sender", f.origin(f.cc, 1), now.Add(-time.Minute))
		f.admit(t, f.peer, "first", f.origin(f.sender, 1), now.Add(-4*time.Minute))
		if _, err := f.send(t, f.peer, ""); err != nil {
			t.Fatalf("send within budget error = %v", err)
		}
		f.admit(t, f.peer, "second", f.origin(f.sender, 1), now.Add(-time.Minute))
		_, err := f.send(t, f.peer, "")
		limit, ok := errors.AsType[*MessageRateLimitError](err)
		if !ok || !errors.Is(err, ErrSessionMessageRateLimited) {
			t.Fatalf("exhausted budget error = %v, want MessageRateLimitError", err)
		}
		if limit.Limit != 2 || limit.Window != 10*time.Minute || limit.RetryAfter != 6*time.Minute ||
			limit.TargetSessionID != f.peer.ID {
			t.Fatalf("rate limit = %+v, want 2 per 10m retrying when the oldest admission leaves the window", limit)
		}
		if _, err := f.send(t, f.cc, ""); err != nil {
			t.Fatalf("other target error = %v, want an independent budget", err)
		}
	})
}

// Invariant: reply authority belongs only to the recipient and original sender of a durable admission.
// Owning layer: session message policy; canonical suite: session_message_policy_test.go.
func TestSessionMessageReplyAuthority(t *testing.T) {
	t.Parallel()
	t.Run("Should omit an unproved queue ID when an agent answers a pending request UT-007", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		ctx := WithActingSession(t.Context(), f.peer.ID)
		input, err := f.h.manager.prepareInteractionContinuation(ctx, store.PendingInteraction{
			SessionID: f.sender.ID, Title: "Continue?",
		}, "yes")
		if err != nil {
			t.Fatal(err)
		}
		entry, _, err := f.db.EnqueueSessionInput(ctx, *input)
		if err != nil {
			t.Fatal(err)
		}
		req, err := f.h.manager.newQueuedInputPromptRequest(f.sender.ID, queuedInputFromEntry(&entry))
		if err != nil {
			t.Fatal(err)
		}
		f.deliverQueuedMessage(t, entry.ID)
		header := promptOriginMessage(req.meta.Origin, req.message)
		want := fmt.Sprintf("To reply, call compozy__session_prompt with session_id %q.]\n\n%s", f.peer.ID, input.Text)
		if !strings.HasSuffix(header, want) {
			t.Fatalf("answer = %q, want suffix %q", header, want)
		}
		if ok, err := f.h.manager.CanReplyToSession(ctx, f.sender.ID, f.peer.ID, entry.ID); err != nil || ok {
			t.Fatalf("reply with queue ID = %t, %v, want false", ok, err)
		}
	})

	f := newSessionMessageFixture(t)
	f.admit(t, f.sender, "peer-question", f.origin(f.peer, 1), f.h.manager.now())
	for _, tc := range []struct {
		name, sender, target, message string
		allowed                       bool
	}{
		{"Should authorize the admitted peer", f.sender.ID, f.peer.ID, "peer-question", true},
		{"Should reject another target", f.sender.ID, f.cc.ID, "peer-question", false},
		{"Should reject another recipient", f.cc.ID, f.peer.ID, "peer-question", false},
		{"Should reject an unknown message", f.sender.ID, f.peer.ID, "unknown", false},
		{"Should reject an unsolicited message", f.sender.ID, f.peer.ID, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed, err := f.h.manager.CanReplyToSession(t.Context(), tc.sender, tc.target, tc.message)
			if err != nil || allowed != tc.allowed {
				t.Fatalf("reply authority = %v, %v; want %v", allowed, err, tc.allowed)
			}
		})
	}
}

// UT-008. The session ledger and queue must isolate identical session IDs on different computers.
func TestRemoteSessionMessagePolicy(t *testing.T) {
	t.Parallel()
	t.Run("Should enforce the forwarding limit independently on each computer", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.DefaultSessionMessagingConfig()
		cfg.MaxHops = 16
		source := newSessionMessageFixture(t, WithSessionMessagingConfig(cfg))
		source.driveTurn(t, acp.PromptMeta{Origin: source.origin(source.peer, 8)})
		hop, _, err := source.h.manager.RemoteMessageHop(t.Context(), source.sender.ID, &toolspkg.CallRequest{
			ToolID: toolspkg.ToolIDSessionPrompt, ForwardComputer: "target",
			Input: []byte(`{"session_id":"worker","message":"forward"}`),
		})
		if err != nil || hop != 8 {
			t.Fatalf("source hop = %d, %v", hop, err)
		}
		caller := remoteMessageCaller("source")
		caller.Hop = hop
		target := newSessionMessageFixture(t)
		_, err = target.tryRemoteSend(t, caller, "deep", BusyInputModeQueue, false)
		if !errors.Is(err, ErrSessionMessageHopLimit) {
			t.Fatalf("receiver refusal = %v", err)
		}
		origin, err := source.h.manager.RemoteMessageOrigin(&caller, "", false)
		if err != nil || origin.Hop != 9 {
			t.Fatalf("receiver with higher limit = %+v, %v", origin, err)
		}
	})
	t.Run("Should preserve the wake hop only for the remote child address", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		meta := acp.PromptMeta{Synthetic: &acp.PromptSyntheticMeta{
			Kind: acp.PromptSyntheticKindSessionReply, Reason: store.ReplyOutcomeCompleted,
			ChildSessionID: f.peer.ID, ChildComputerID: "remote", Hop: 2,
		}}
		f.driveTurn(t, meta)
		for computer, want := range map[string]int{"remote": 1, "other": 2} {
			hop, _, err := f.h.manager.RemoteMessageHop(t.Context(), f.sender.ID, &toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDSessionPrompt, ForwardComputer: computer,
				Input: []byte(`{"session_id":"` + f.peer.ID + `"}`),
			})
			if err != nil || hop != want {
				t.Fatalf("hop for %s = %d, %v", computer, hop, err)
			}
		}
		local, err := f.send(t, f.peer, "")
		if err != nil || local.Hop != 3 {
			t.Fatalf("local forward = %+v, %v", local, err)
		}
		var live turnHopState
		live.recordMeta(meta)
		var turn turnMessageContext
		live.applyTo(&turn)
		if turn.senderHops[remoteAddress("remote", f.peer.ID)] != 2 || turn.senderHops[f.peer.ID] != 0 {
			t.Fatalf("live hop floors = %v", turn.senderHops)
		}
	})
	t.Run("Should commit a direct device receipt without a public computer address", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		c := remoteMessageCaller("")
		result := f.remoteSend(t, c, "one", BusyInputModeQueue, false)
		if result.Events == nil {
			t.Fatalf("expected a direct prompt, got %v", result.Status)
		}
		for range result.Events {
			continue
		}
		if err := f.h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		item := store.SessionMessageReceiptID("msg:" + f.sender.ID + ":" + result.MessageID)
		got, err := f.db.GetSessionMessageReceipt(t.Context(), item)
		if err != nil || got.SenderKey != c.SenderKey() || got.SenderKind != "device" || got.SenderComputerID != "" ||
			got.SenderComputerName != c.DisplayName ||
			got.SenderSessionID != c.SessionID {
			t.Fatalf("device receipt = %+v, %v", got, err)
		}
	})
	t.Run("Should retain the sender across admission, replay, budget and proof", func(t *testing.T) {
		t.Parallel()
		cfg := compozyconfig.SessionMessagingConfig{RateLimitMessages: 1, RateLimitWindow: 10 * time.Minute}
		f := newSessionMessageFixture(t, WithSessionMessagingConfig(cfg))
		a, b := remoteMessageCaller("a"), remoteMessageCaller("b")
		f.driveTurn(t, acp.PromptMeta{})
		first := f.remoteSend(t, a, "one", BusyInputModeQueue, false)
		if ok, err := f.h.manager.CanReplyToSession(
			t.Context(),
			f.sender.ID,
			a.SenderKey(),
			first.MessageID,
		); err != nil ||
			ok {
			t.Fatalf("undelivered proof = %t, %v", ok, err)
		}
		other := f.remoteSend(t, b, "one", BusyInputModeQueue, false)
		if first.MessageID == other.MessageID || first.IdempotencyKey == other.IdempotencyKey ||
			first.QueueEntryID == other.QueueEntryID {
			t.Fatalf("shared admission %v / %v", first, other)
		}
		retry := f.remoteSend(t, a, "one", BusyInputModeQueue, false)
		if !retry.Replayed || retry.QueueEntryID != first.QueueEntryID {
			t.Fatalf("retry = %+v", retry)
		}
		if _, err := f.tryRemoteSend(
			t,
			a,
			"two",
			BusyInputModeQueue,
			false,
		); !errors.Is(
			err,
			ErrSessionMessageRateLimited,
		) {
			t.Fatalf("budget = %v", err)
		}
		raw, found, err := f.db.LookupSessionPromptAdmissionByMessageID(
			t.Context(), f.h.workspaceID, f.sender.ID, first.MessageID,
		)
		if err != nil || !found || raw.OriginSenderKey != a.SenderKey() || raw.HumanIngress {
			t.Fatalf("admission = %+v, %v", raw, err)
		}
		f.deliverQueuedMessage(t, first.QueueEntryID)
		for _, tc := range []struct {
			computer, session, extra string
			allowed                  bool
		}{
			{"a", a.SessionID, "", true},
			{"a", a.SessionID, `,"mode":"steer"`, true}, {"a", a.SessionID, `,"mode":"queue"`, true},
			{"b", a.SessionID, "", false}, {"a", "other", "", false}, {"a", a.SessionID, `,"attachments":[]`, false},
			{"a", a.SessionID, `,"runtime":{}`, false}, {"a", a.SessionID, `,"mode":"interrupt"`, false},
			{"a", a.SessionID, `,"mode":null`, false},
			{"a", a.SessionID, `,"wait":false`, false}, {"a", a.SessionID, `,"workspace":"other"`, false},
		} {
			input := fmt.Sprintf(
				`{"session_id":%q,"message":"ok","message_id":"m","idempotency_key":"k","in_reply_to":%q%s}`,
				tc.session,
				first.MessageID,
				tc.extra,
			)
			ok, err := f.h.manager.CanReplyToRemoteSession(t.Context(), f.sender.ID, tc.computer, []byte(input))
			if err != nil || ok != tc.allowed {
				t.Fatalf("proof for %+v = %v, %v", tc, ok, err)
			}
		}
		if ok, err := f.h.manager.CanReplyToSession(
			t.Context(),
			f.sender.ID,
			a.SessionID,
			first.MessageID,
		); err != nil ||
			ok {
			t.Fatalf("local proof = %v, %v", ok, err)
		}
	})
	t.Run("Should pass the verified watch identity only to the admission transaction", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		c := remoteMessageCaller("studio")
		c.ReplyRequestID = "private-request"
		c.Hop = 3
		ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
		origin, err := f.h.manager.RemoteMessageOrigin(&c, "", true)
		if err != nil {
			t.Fatal(err)
		}
		id, key := RemoteMessageIDs(&c, "message", "key")
		prep, _, err := f.h.manager.preparePromptIngress(ctx, f.sender.ID, SendPromptOpts{
			Origin: origin, Message: "report", MessageID: id, IdempotencyKey: key, NotifyOnComplete: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := f.h.manager.newPromptAdmissionRequest(
			f.h.workspaceID, prep.request, store.SessionPromptOperationPrompt, prep.mode,
		)
		if err != nil {
			t.Fatal(err)
		}
		frozen, err := decodePromptOrigin(req.Origin)
		if err != nil || !frozen.IsSessionMessage() || frozen.Hop != 4 ||
			frozen.ReplyWatchID != store.ReplyWatchID(f.sender.ID, id) ||
			req.OriginSenderKey != c.SenderKey() || req.ReplyRequestID != c.ReplyRequestID ||
			!req.RemoteVerifiedAt.Equal(c.VerifiedAt) ||
			strings.Contains(
				string(req.Origin),
				c.ReplyRequestID,
			) || strings.Contains(string(req.Origin), c.SenderKey()) {
			t.Fatalf("watch origin = %+v, %v", frozen, err)
		}
	})
	t.Run("Should refuse a new admission after the verification window", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{})
		c := remoteMessageCaller("a")
		c.VerifiedAt = time.Now().Add(-3 * time.Minute)
		if _, err := f.tryRemoteSend(
			t,
			c,
			"late",
			BusyInputModeQueue,
			false,
		); !errors.Is(
			err,
			context.DeadlineExceeded,
		) {
			t.Fatalf("late admission = %v", err)
		}
	})
	t.Run("Should stop forwarding at hop eight and address only the proved sender", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		c := remoteMessageCaller("a")
		c.Hop = 7
		c.SessionID = f.peer.ID
		origin, err := f.h.manager.RemoteMessageOrigin(&c, "", false)
		if err != nil || origin.Hop != 8 {
			t.Fatalf("origin = %+v, %v", origin, err)
		}
		f.driveTurn(t, acp.PromptMeta{Origin: origin})
		if _, err := f.send(t, f.peer, ""); !errors.Is(err, ErrSessionMessageHopLimit) {
			t.Fatalf("local alias = %v", err)
		}
		req := toolspkg.CallRequest{
			ToolID:          toolspkg.ToolIDSessionPrompt,
			ForwardComputer: "a",
			Input:           json.RawMessage(fmt.Sprintf(`{"session_id":%q,"message":"answer"}`, c.SessionID)),
		}
		got, proved, err := f.h.manager.RemoteMessageHop(t.Context(), f.sender.ID, &req)
		if err != nil || got != 7 || proved {
			t.Fatalf("current sender hop = %d, proof = %t, %v", got, proved, err)
		}
		req.ForwardComputer = "b"
		if _, _, err := f.h.manager.RemoteMessageHop(
			t.Context(),
			f.sender.ID,
			&req,
		); !errors.Is(
			err,
			ErrSessionMessageHopLimit,
		) {
			t.Fatalf("other computer = %v", err)
		}
		c.Hop = 8
		if _, err := f.h.manager.RemoteMessageOrigin(&c, "", false); !errors.Is(err, ErrSessionMessageHopLimit) {
			t.Fatalf("hop nine = %v", err)
		}
	})
	t.Run("Should keep a slash command as text and show only a proved address", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		for _, computer := range []string{"a", ""} {
			c := remoteMessageCaller(computer)
			ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
			origin, err := f.h.manager.RemoteMessageOrigin(&c, "", false)
			if err != nil {
				t.Fatal(err)
			}
			id, key := RemoteMessageIDs(&c, "one", "retry")
			prep, result, err := f.h.manager.preparePromptIngress(ctx, f.sender.ID, SendPromptOpts{
				Origin: origin, Message: "/goal stop",
				Mode: BusyInputModeInterrupt, MessageID: id, IdempotencyKey: key,
			})
			if err != nil || result != nil || prep.mode != BusyInputModeSteer || prep.request.humanIngress ||
				prep.request.authoredMessage != "/goal stop" || len(prep.request.skillInvocations) > 0 {
				t.Fatalf("ingress mode %q, result %+v, error %v", prep.mode, result, err)
			}
			header := promptOriginMessage(originWithMessageID(origin, id), prep.request.authoredMessage)
			if !strings.Contains(header, c.DisplayName) || !strings.Contains(header, id) ||
				strings.Contains(header, c.DeviceID) ||
				strings.Contains(header, "in_reply_to") != (computer != "") ||
				strings.Contains(header, "direct reply is not possible") != (computer == "") {
				t.Fatalf("header = %s", header)
			}
			continuation, err := f.h.manager.prepareInteractionContinuation(ctx, store.PendingInteraction{
				SessionID: f.sender.ID, Title: "Continue?",
			}, "yes")
			if err != nil {
				t.Fatal(err)
			}
			restored, err := decodePromptOrigin(continuation.Origin)
			if err != nil || !restored.IsSessionMessage() || restored.ComputerID != computer || restored.Hop != 1 ||
				continuation.MessageID == "" || continuation.OriginSenderKey != c.SenderKey() || strings.Contains(string(continuation.Origin), c.DeviceID) {
				t.Fatalf("answer origin = %+v, %v", restored, err)
			}
		}
	})
}

func remoteMessageCaller(computer string) toolspkg.RemoteCaller {
	return toolspkg.RemoteCaller{
		ComputerID: computer, DeviceID: "private-device", DisplayName: "Studio", SessionID: "same-session",
		AgentName: "worker", Title: "Build", ProfileID: "profile", VerifiedAt: time.Now(),
	}
}

func (f sessionMessageFixture) tryRemoteSend(
	t *testing.T, c toolspkg.RemoteCaller, id string, mode BusyInputMode, supersede bool,
) (SendPromptResult, error) {
	t.Helper()
	ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
	origin, err := f.h.manager.RemoteMessageOrigin(&c, "", false)
	if err != nil {
		return SendPromptResult{}, err
	}
	messageID, key := RemoteMessageIDs(&c, id, "retry-"+id)
	return f.h.manager.SendPrompt(ctx, f.sender.ID, SendPromptOpts{
		Origin: origin, Message: "text " + id, MessageID: messageID, IdempotencyKey: key,
		Mode: mode, Supersede: supersede,
	})
}

func (f sessionMessageFixture) remoteSend(
	t *testing.T, c toolspkg.RemoteCaller, id string, mode BusyInputMode, supersede bool,
) SendPromptResult {
	t.Helper()
	result, err := f.tryRemoteSend(t, c, id, mode, supersede)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestRemoteSessionQueueOwnership(t *testing.T) {
	t.Parallel()
	t.Run("Should keep separate steer slots and supersede only the same sender", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{})
		a, b := remoteMessageCaller("a"), remoteMessageCaller("b")
		first := f.remoteSend(t, a, "one", BusyInputModeQueue, false)
		other := f.remoteSend(t, b, "one", BusyInputModeQueue, false)
		latest := f.remoteSend(t, a, "two", BusyInputModeQueue, true)
		if latest.CanceledQueuedEntries != 1 {
			t.Fatalf("superseded %d entries", latest.CanceledQueuedEntries)
		}
		for id, want := range map[string]string{
			first.QueueEntryID: store.SessionInputQueueStatusCanceled,
			other.QueueEntryID: store.SessionInputQueueStatusQueued,
		} {
			entry, err := f.db.GetSessionInputQueueEntry(t.Context(), f.sender.ID, id)
			if err != nil || entry.Status != want {
				t.Fatalf("entry %s = %s, %v", id, entry.Status, err)
			}
		}
		for _, c := range []toolspkg.RemoteCaller{a, b} {
			// Stop at reservation. A provider without injection converts a delivered steer to a queue entry.
			ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
			origin, err := f.h.manager.RemoteMessageOrigin(&c, "", false)
			if err != nil {
				t.Fatal(err)
			}
			id, key := RemoteMessageIDs(&c, "steer", "steer")
			prep, _, err := f.h.manager.preparePromptIngress(ctx, f.sender.ID, SendPromptOpts{
				Message: "steer", MessageID: id, IdempotencyKey: key, Origin: origin, Mode: BusyInputModeInterrupt,
			})
			if err != nil {
				t.Fatal(err)
			}
			req, err := f.h.manager.newPromptAdmissionRequest(
				f.h.workspaceID, prep.request, store.SessionPromptOperationPrompt, prep.mode,
			)
			if err != nil {
				t.Fatal(err)
			}
			_, entry, created, err := f.h.manager.inputQueue.StageAdmittedSteer(
				ctx, req, f.sender.CurrentTurnID(), first.QueueGeneration, false,
			)
			if err != nil || !created || entry.OriginSenderKey != c.SenderKey() ||
				entry.Mode != store.SessionInputQueueModeSteer {
				t.Fatalf("steer = %+v, %v", entry, err)
			}
		}
	})
	t.Run("Should preserve agent attribution on replace and promote", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{})
		c := remoteMessageCaller("a")
		ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
		original := f.remoteSend(t, c, "one", BusyInputModeQueue, false)
		replaced, err := f.h.manager.ReplacePendingInput(
			ctx,
			f.sender.ID,
			original.QueueEntryID,
			ReplacePendingInputOpts{
				Text: "edit", MessageID: "edit", IdempotencyKey: "edit",
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		promoted, err := f.h.manager.PromotePendingInputToSteer(ctx, f.sender.ID, replaced.ID, PromotePendingInputOpts{
			Text: "priority", MessageID: "priority", IdempotencyKey: "priority",
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{replaced.ID, promoted.QueueEntryID} {
			entry, err := f.db.GetSessionInputQueueEntry(t.Context(), f.sender.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			origin, err := decodePromptOrigin(entry.Origin)
			if err != nil || !origin.IsSessionMessage() || origin.ComputerID != c.ComputerID ||
				entry.OriginSenderKey != c.SenderKey() || entry.OriginClass != store.SessionInputOriginClassAgent ||
				entry.HumanIngress {
				t.Fatalf("mutation = %+v, %v", entry, err)
			}
		}
	})
	t.Run("Should keep operator and peer entries dispatchable after a remote clear", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		m := f.h.manager
		a, b := remoteMessageCaller("a"), remoteMessageCaller("b")
		ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &a})
		var kept []string
		var receiptID string
		f.runTurn(t, "busy", acp.PromptMeta{}, func() {
			own := f.remoteSend(t, a, "one", BusyInputModeQueue, false)
			other := f.remoteSend(t, b, "one", BusyInputModeQueue, false)
			operator, err := m.SendPrompt(t.Context(), f.sender.ID, SendPromptOpts{
				Message: "operator",
				Mode:    BusyInputModeQueue,
			})
			if err != nil {
				t.Fatal(err)
			}
			receiptID = store.SessionMessageReceiptID("msg:" + f.sender.ID + ":" + other.MessageID)
			kept = []string{operator.QueueEntryID, other.QueueEntryID}
			for _, id := range kept {
				if _, err := m.CancelQueuedPrompt(
					ctx,
					f.sender.ID,
					id,
				); !errors.Is(
					err,
					store.ErrSessionInputProtected,
				) {
					t.Fatalf("cancel = %v", err)
				}
				if _, err := m.ReplacePendingInput(ctx, f.sender.ID, id, ReplacePendingInputOpts{
					Text: "edit", MessageID: "edit", IdempotencyKey: "edit",
				}); !errors.Is(err, store.ErrSessionInputProtected) {
					t.Fatalf("replace = %v", err)
				}
				if _, err := m.PromotePendingInputToSteer(ctx, f.sender.ID, id, PromotePendingInputOpts{
					Text: "edit", MessageID: "edit", IdempotencyKey: "edit",
				}); !errors.Is(err, store.ErrSessionInputProtected) {
					t.Fatalf("promote = %v", err)
				}
			}
			result, err := m.ClearPendingInputs(
				ctx,
				f.sender.ID,
				PromptCaller{Kind: "agent", ID: a.AgentName, Source: "test"},
			)
			if err != nil || result.ClearedCount != 1 || result.QueueGeneration != own.QueueGeneration ||
				len(result.Inputs) != 1 || result.Inputs[0].ID != own.QueueEntryID {
				t.Fatalf("clear = %+v, %v", result, err)
			}
		})
		m.startNextQueuedInputPrompt(f.sender.ID)
		waitForCondition(t, "preserved inputs sent", func() bool {
			for _, id := range kept {
				entry, err := f.db.GetSessionInputQueueEntry(t.Context(), f.sender.ID, id)
				if err != nil || entry.Status != store.SessionInputQueueStatusSent {
					return false
				}
			}
			return true
		})
		got, err := f.db.GetSessionMessageReceipt(t.Context(), receiptID)
		if err != nil || got.SenderKey != b.SenderKey() || got.SenderKind != "computer" ||
			got.SenderComputerID != b.ComputerID || got.SenderSessionID != b.SessionID {
			t.Fatalf("queue receipt = %+v, %v", got, err)
		}
	})
}

func (f sessionMessageFixture) deliverQueuedMessage(t *testing.T, id string) {
	t.Helper()
	now := f.h.manager.now()
	entry, ok, err := f.db.ClaimNextSessionInput(t.Context(), f.sender.ID, now)
	if err != nil || !ok || entry.ID != id {
		t.Fatalf("claim = %s, %t, %v", entry.ID, ok, err)
	}
	if err := f.db.MarkSessionInputSent(t.Context(), f.sender.ID, id, now); err != nil {
		t.Fatal(err)
	}
}

// UT-008 covers all operations that can carry session text across a computer link.
func TestRemoteMessageHop(t *testing.T) {
	t.Parallel()
	for _, base := range []int{7, 8} {
		t.Run(fmt.Sprintf("Should enforce the limit from hop %d", base), func(t *testing.T) {
			t.Parallel()
			f := newSessionMessageFixture(t)
			f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.peer, base)})
			for _, id := range []toolspkg.ToolID{
				toolspkg.ToolIDSessionContinue, toolspkg.ToolIDSessionFork, toolspkg.ToolIDSessionSpawn,
				toolspkg.ToolIDSessionCreate, toolspkg.ToolIDSessionSideOpen, toolspkg.ToolIDSessionPrompt,
				toolspkg.ToolIDSessionInputReplace, toolspkg.ToolIDSessionInputPromote,
				toolspkg.ToolIDSessionApprove, toolspkg.ToolIDSessionClarifyAnswer,
			} {
				req := toolspkg.CallRequest{
					ToolID:          id,
					ForwardComputer: "other",
					Input: json.RawMessage(
						`{"message":"forward","session_id":"peer","in_reply_to":"unproved"}`,
					),
				}
				if id == toolspkg.ToolIDSessionSpawn {
					req.Input = json.RawMessage(`{"prompt":"forward"}`)
				}
				hop, proved, err := f.h.manager.RemoteMessageHop(t.Context(), f.sender.ID, &req)
				if proved || (base == 7 && (err != nil || hop != base)) ||
					(base == 8 && !errors.Is(err, ErrSessionMessageHopLimit)) {
					t.Fatalf("%s: hop = %d, proof = %t, error = %v", id, hop, proved, err)
				}
			}
		})
	}
}

func TestDeliveredQueueReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should prove only a sent replacement from its exact computer", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{Origin: f.origin(f.peer, 8)})
		c := remoteMessageCaller("studio")
		ctx := WithToolActor(t.Context(), toolspkg.Scope{Operator: true, RemoteCaller: &c})
		first := f.remoteSend(t, c, "initial", BusyInputModeQueue, false)
		edit, err := f.h.manager.ReplacePendingInput(
			ctx,
			f.sender.ID,
			first.QueueEntryID,
			ReplacePendingInputOpts{Text: "revised", MessageID: "revision", IdempotencyKey: "replace"},
		)
		if err != nil {
			t.Fatal(err)
		}
		row, err := f.db.GetSessionInputQueueEntry(ctx, f.sender.ID, edit.ID)
		if err != nil || row.MessageID == first.MessageID {
			t.Fatalf("replacement = %+v, %v", row, err)
		}
		check := func(computer, message string, want bool) {
			t.Helper()
			req := toolspkg.CallRequest{
				ToolID:          toolspkg.ToolIDSessionPrompt,
				ForwardComputer: computer,
				Input: json.RawMessage(
					fmt.Sprintf(`{"session_id":%q,"message":"response","in_reply_to":%q}`, c.SessionID, message),
				),
			}
			hop, proved, err := f.h.manager.RemoteMessageHop(t.Context(), f.sender.ID, &req)
			if proved != want || (want && (err != nil || hop != 7)) ||
				(!want && !errors.Is(err, ErrSessionMessageHopLimit)) {
				t.Fatalf("reply to %s/%s: hop = %d, proof = %t, error = %v", computer, message, hop, proved, err)
			}
		}
		check(c.ComputerID, row.MessageID, false)
		f.deliverQueuedMessage(t, row.ID)
		check(c.ComputerID, first.MessageID, false)
		check("other", row.MessageID, false)
		check(c.ComputerID, row.MessageID, true)
	})
}

func TestPromotedMessageReceipt(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the remote author when an operator promotes a message", func(t *testing.T) {
		t.Parallel()
		f := newSessionMessageFixture(t)
		f.driveTurn(t, acp.PromptMeta{})
		c := remoteMessageCaller("studio")
		first := f.remoteSend(t, c, "original", BusyInputModeQueue, false)
		ctx := t.Context()
		now := f.h.manager.now()
		row, created, err := f.db.PromoteSessionInputToSteer(
			ctx,
			f.sender.ID,
			first.QueueEntryID,
			store.SessionInputQueueInsert{
				ID: "promoted", SessionID: f.sender.ID, TargetTurnID: f.sender.CurrentTurnID(), Text: "text original",
				MessageID: "operator", IdempotencyKey: "operator", QueueCap: 10, Now: now,
			},
		)
		if err != nil || !created || row.OriginClass != store.SessionInputOriginClassHuman ||
			row.OriginSessionID != "" {
			t.Fatalf("promotion = %+v, %v", row, err)
		}
		if _, ok, err := f.db.ReserveSessionSteer(ctx, f.sender.ID, row.ID, now); err != nil || !ok {
			t.Fatalf("reserve = %t, %v", ok, err)
		}
		if _, err := f.db.ResolveSessionSteer(ctx, f.sender.ID, row.ID, store.SteerDeliveryInjected, now); err != nil {
			t.Fatal(err)
		}
		receipt, err := f.db.GetSessionMessageReceipt(
			ctx,
			store.SessionMessageReceiptID("msg:"+f.sender.ID+":"+first.MessageID),
		)
		if err != nil || receipt.SenderKey != c.SenderKey() || receipt.SenderSessionID != c.SessionID {
			t.Fatalf("receipt = %+v, %v", receipt, err)
		}
	})
}
