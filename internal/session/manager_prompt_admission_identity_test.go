package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/transcript"
)

func TestPromptAdmissionFingerprintAttachments(t *testing.T) {
	t.Parallel()

	t.Run("Should change the v4 fingerprint when the attachment set changes", func(t *testing.T) {
		t.Parallel()

		base := promptRequest{messageID: "msg-fingerprint", authoredMessage: "look at this"}
		one := base
		one.attachments = []AttachmentMeta{{
			ID:     "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			SHA256: "digest-a",
		}}
		two := base
		two.attachments = []AttachmentMeta{
			{ID: "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SHA256: "digest-a"},
			{ID: "att_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", SHA256: "digest-b"},
		}
		first, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, one)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(one) error = %v", err)
		}
		second, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, two)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(two) error = %v", err)
		}
		if first == second {
			t.Fatal("fingerprint stayed stable after the attachment set changed")
		}
	})

	t.Run("Should stay stable across attachment digest order", func(t *testing.T) {
		t.Parallel()

		base := promptRequest{messageID: "msg-order", authoredMessage: "look at these"}
		forward := base
		forward.attachments = []AttachmentMeta{
			{SHA256: "digest-b"},
			{SHA256: "digest-a"},
		}
		reverse := base
		reverse.attachments = []AttachmentMeta{
			{SHA256: "digest-a"},
			{SHA256: "digest-b"},
		}
		first, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, forward)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(forward) error = %v", err)
		}
		second, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, reverse)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(reverse) error = %v", err)
		}
		if first != second {
			t.Fatalf("fingerprint = %q vs %q, want order-stable v4 attachment identity", first, second)
		}
	})

	t.Run("Should stay stable when canonical metadata enriches an attachment ID", func(t *testing.T) {
		t.Parallel()

		attachmentID := "att_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		raw := promptRequest{
			messageID: "msg-canonical",
			attachments: []AttachmentMeta{{
				ID: attachmentID,
			}},
		}
		canonical := raw
		canonical.attachments = []AttachmentMeta{{
			ID: attachmentID, SHA256: strings.Repeat("a", 64), Name: "notes.txt", MIMEType: "text/plain",
		}}
		before, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, raw)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(raw) error = %v", err)
		}
		after, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, canonical)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(canonical) error = %v", err)
		}
		if before != after {
			t.Fatalf("fingerprint = %q before canonicalization, %q after", before, after)
		}
	})
}

// UT-003 UT-015 UT-018: bind origin once, preserve replay identity (including supersede and in_reply_to,
// #760), and retain the v4 boundary.
func TestPromptOriginAdmissionIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		origin acp.PromptOriginMeta
		class  string
		sender string
	}{
		{
			name: "a member message",
			origin: acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindSession, SessionID: "member", WorkspaceID: "workspace",
				Hop: 2, AfterTurnOnly: true,
			},
			class: store.SessionInputOriginClassAgent, sender: "member",
		},
		{
			name: "an extension notice",
			origin: acp.PromptOriginMeta{
				Kind: acp.PromptOriginKindExtension, InvocationSessionID: "member", Provenance: "extension:swarm",
				Hop: 2, AfterTurnOnly: true,
			},
			class: store.SessionInputOriginClassSynthetic, sender: "extension:swarm:session:member",
		},
	} {
		t.Run("Should preserve the dispatch class and sender of "+tc.name+" with a replay binding", func(t *testing.T) {
			t.Parallel()
			raw, err := encodeAdmissionOrigin(&tc.origin, new("host-binding"))
			if err != nil {
				t.Fatal(err)
			}
			class, sender := store.SessionInputOriginClassFor("", raw)
			if class != tc.class || sender != tc.sender {
				t.Fatalf("queue origin = %q %q, want %q %q", class, sender, tc.class, tc.sender)
			}
			req, err := bindPromptAdmissionRequest(promptRequest{}, store.SessionPromptAdmission{Origin: raw})
			if err != nil || req.meta.Origin == nil || *req.meta.Origin != tc.origin {
				t.Fatalf("dispatch origin = %+v, %v, want %+v", req.meta.Origin, err, tc.origin)
			}
		})
	}
	t.Run("Should freeze sender origin and scope replay to actor and notify", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		origin := &acp.PromptOriginMeta{
			Kind:        "session",
			SessionID:   "sender-a",
			WorkspaceID: h.workspaceID,
			TitleAtSend: "Original",
			Hop:         2,
		}
		req := promptRequest{
			target:          sess.ID,
			messageID:       "msg-origin",
			idempotencyKey:  "idem-origin",
			authoredMessage: "Q?",
			turnID:          "turn-origin",
			meta:            acp.PromptMeta{Origin: origin},
		}
		request, err := h.manager.newPromptAdmissionRequest(
			h.workspaceID,
			req,
			store.SessionPromptOperationPrompt,
			BusyInputModeQueue,
		)
		if err != nil {
			t.Fatal(err)
		}
		first, created, err := database.ClaimSessionPromptAdmission(t.Context(), request)
		if err != nil || !created || first.FingerprintVersion != "session-prompt/v5" {
			t.Fatal(first, created, err)
		}
		changed := *origin
		changed.TitleAtSend = "Renamed"
		changed.Hop = 7
		req.meta.Origin = &changed
		retry, err := h.manager.newPromptAdmissionRequest(
			h.workspaceID,
			req,
			store.SessionPromptOperationPrompt,
			BusyInputModeQueue,
		)
		if err != nil {
			t.Fatal(err)
		}
		replayed, _, err := database.ClaimSessionPromptAdmission(t.Context(), retry)
		if err != nil {
			t.Fatal(err)
		}
		bound, err := bindPromptAdmissionRequest(req, replayed)
		wantBound := *origin
		wantBound.DeliveryMessageID = "msg-origin"
		if err != nil || bound.meta.Origin == nil || *bound.meta.Origin != wantBound {
			t.Fatal(bound.meta.Origin, err)
		}
		queued, err := h.manager.newQueuedInputPromptRequest(
			sess.ID,
			queuedInput{origin: first.Origin, text: "Q?", turnID: "turn-q"},
		)
		if err != nil || *queued.meta.Origin != *origin {
			t.Fatal(queued.meta.Origin, err)
		}
		replying := *origin
		replying.InReplyTo = "msg-question"
		for _, tc := range []struct {
			name      string
			origin    *acp.PromptOriginMeta
			notify    bool
			supersede bool
		}{
			{"Should reject a different sender", &acp.PromptOriginMeta{Kind: "session", SessionID: "sender-c", WorkspaceID: h.workspaceID, Hop: 1}, false, false},
			{"Should reject operator replay", nil, false, false},
			{"Should reject changed notification", origin, true, false},
			{"Should reject a retry that adds supersede", origin, false, true},
			{"Should reject a retry that adds in_reply_to", &replying, false, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				request := req
				request.meta.Origin = tc.origin
				request.notifyOnComplete = tc.notify
				request.supersede = tc.supersede
				collision, err := h.manager.newPromptAdmissionRequest(
					h.workspaceID,
					request,
					store.SessionPromptOperationPrompt,
					BusyInputModeQueue,
				)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := database.ClaimSessionPromptAdmission(
					t.Context(),
					collision,
				); !errors.Is(
					err,
					store.ErrSessionPromptIdempotencyConflict,
				) {
					t.Fatal(err)
				}
			})
		}
	})
	for _, tc := range []struct {
		name     string
		initial  *acp.PromptOriginMeta
		human    bool
		app      bool
		conflict bool
	}{
		{name: "Should recover a completed background notice from before origin stamping"},
		{name: "Should replay the same extension", initial: acp.ExtensionPromptOrigin("swarm")},
		{name: "Should reject a different extension", initial: acp.ExtensionPromptOrigin("other"), conflict: true},
		{
			name:    "Should refuse to adopt a pre-upgrade operator receipt as an extension notice",
			initial: &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator}, conflict: true,
		},
		{name: "Should reject a human prompt with the same identity and text", human: true, conflict: true},
		{name: "Should reject an app prompt with the same identity and text", app: true, conflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			database := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionInputQueueStore(database))
			registerManagerInputQueueWorkspace(t, database, h)
			sess := createSession(t, h)
			registerManagerInputQueueSession(t, database, h, sess)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			req := promptRequest{
				target: sess.ID, messageID: "notice", idempotencyKey: "notice", turnID: "notice-turn",
				authoredMessage: "[swarm test] Updates for the lead", humanIngress: tc.human, appIngress: tc.app,
				meta: acp.PromptMeta{Origin: tc.initial},
			}
			makeRequest := func() store.SessionPromptAdmissionRequest {
				t.Helper()
				request, err := h.manager.newPromptAdmissionRequest(
					h.workspaceID,
					req,
					store.SessionPromptOperationPrompt,
					BusyInputModeQueue,
				)
				if err != nil {
					t.Fatal(err)
				}
				return request
			}
			first := makeRequest()
			if _, _, err := database.ClaimSessionPromptAdmission(t.Context(), first); err != nil {
				t.Fatal(err)
			}
			status := func() PromptAdmissionStatus {
				t.Helper()
				got, err := h.manager.PromptAdmissionStatus(t.Context(), h.workspaceID, sess.ID, first.IdempotencyKey)
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			if got := status(); got.State != PromptAdmissionUnknown || got.ReceiptMissing || !got.ReservationRetryable {
				t.Fatalf("reserved receipt = %+v", got)
			}
			req.meta.Origin, req.humanIngress, req.appIngress = acp.ExtensionPromptOrigin("swarm"), false, false
			retry := makeRequest()
			if tc.initial != nil && !tc.conflict {
				adopted, created, err := database.ClaimSessionPromptAdmission(t.Context(), retry)
				if err != nil || created || adopted.TurnID != first.TurnID || adopted.ID != first.ID {
					t.Fatalf("reservation adoption = %+v, created %v, %v", adopted, created, err)
				}
			}
			if tc.initial == nil || tc.conflict {
				if _, _, err := database.ReplaySessionPromptAdmission(
					t.Context(),
					retry,
				); !errors.Is(
					err,
					store.ErrSessionPromptIdempotencyConflict,
				) {
					t.Fatalf("incompatible reservation inherited by extension: %v", err)
				}
			}
			if err := database.CommitSessionPromptDispatch(
				t.Context(),
				h.workspaceID,
				sess.ID,
				first.IdempotencyKey,
				h.manager.now(),
			); err != nil {
				t.Fatal(err)
			}
			if got := status(); got.ReceiptMissing || got.ReservationRetryable || got.TurnID != req.turnID {
				t.Fatalf("committed dispatch = %+v", got)
			}
			if _, err := database.CompleteSessionPromptAdmission(
				t.Context(),
				h.workspaceID,
				sess.ID,
				first.IdempotencyKey,
				store.SessionPromptAdmissionResult{
					Status:    "accepted",
					NewTurnID: req.turnID,
				},
				h.manager.now(),
			); err != nil {
				t.Fatal(err)
			}
			replay, found, err := database.ReplaySessionPromptAdmission(t.Context(), retry)
			if tc.conflict {
				if !errors.Is(err, store.ErrSessionPromptIdempotencyConflict) {
					t.Fatalf("replay error = %v", err)
				}
				return
			}
			if err != nil || !found || replay.Result == nil || replay.Result.NewTurnID != req.turnID ||
				string(replay.Origin) != string(first.Origin) {
				t.Fatalf("replay changed the recorded sender or turn: %+v, %v", replay, err)
			}
			req.authoredMessage = "different text"
			if _, _, err := database.ReplaySessionPromptAdmission(
				t.Context(),
				makeRequest(),
			); !errors.Is(
				err,
				store.ErrSessionPromptIdempotencyConflict,
			) {
				t.Fatalf("changed notice replay error = %v", err)
			}
		})
	}
	t.Run("Should replay a v4 admission without inventing attribution", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		req := promptRequest{
			target:          sess.ID,
			messageID:       "legacy-msg",
			idempotencyKey:  "legacy-key",
			authoredMessage: "legacy text",
			turnID:          "legacy-turn",
		}
		request, err := h.manager.newPromptAdmissionRequest(
			h.workspaceID,
			req,
			store.SessionPromptOperationPrompt,
			BusyInputModeQueue,
		)
		if err != nil {
			t.Fatal(err)
		}
		legacy := request
		legacy.FingerprintVersion = "session-prompt/v4"
		legacy.RequestFingerprint = request.LegacyRequestFingerprint
		if _, _, err := database.ClaimSessionPromptAdmission(t.Context(), legacy); err != nil {
			t.Fatal(err)
		}
		if err := database.CommitSessionPromptDispatch(
			t.Context(),
			h.workspaceID,
			sess.ID,
			legacy.IdempotencyKey,
			h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		if _, err := database.CompleteSessionPromptAdmission(
			t.Context(),
			h.workspaceID,
			sess.ID,
			legacy.IdempotencyKey,
			store.SessionPromptAdmissionResult{Status: "accepted", NewTurnID: "legacy-turn"},
			h.manager.now(),
		); err != nil {
			t.Fatal(err)
		}
		req.meta.Origin = &acp.PromptOriginMeta{
			Kind:             "session",
			SessionID:        "sender",
			WorkspaceID:      h.workspaceID,
			Hop:              1,
			NotifyOnComplete: true,
		}
		req.notifyOnComplete = true
		request, err = h.manager.newPromptAdmissionRequest(
			h.workspaceID,
			req,
			store.SessionPromptOperationPrompt,
			BusyInputModeQueue,
		)
		if err != nil {
			t.Fatal(err)
		}
		replayed, found, err := database.ReplaySessionPromptAdmission(t.Context(), request)
		if err != nil || !found || len(replayed.Origin) != 0 || replayed.Result.NewTurnID != "legacy-turn" {
			t.Fatal(replayed, err)
		}
		result, err := sendPromptResultFromAdmission(replayed)
		if err != nil || result.ReplyWatch != nil {
			t.Fatal(result, err)
		}
		watches, err := database.ListReplyWatches(t.Context(), store.ReplyWatchFilter{})
		if err != nil || len(watches) != 0 {
			t.Fatalf("legacy watches = %+v, %v", watches, err)
		}
		request.LegacyRequestFingerprint = "wrong"
		if _, _, err := database.ReplaySessionPromptAdmission(
			t.Context(),
			request,
		); !errors.Is(
			err,
			store.ErrSessionPromptIdempotencyConflict,
		) {
			t.Fatal(err)
		}
	})
}

// Invariant: a retry finds its admitted receipt and frozen origin by idempotency key and message identity.
// Owner: session admission identity suite (review: replay before new-send refusals).
func TestPromptAdmissionReplayOrigin(t *testing.T) {
	t.Parallel()
	h, _, _, sender, target, w := replyWatchFixture(t)
	for _, tc := range []struct {
		name, session, message, key string
		found                       bool
	}{
		{"Should find the admitted message", target.ID, w.MessageID, "reply-key", true},
		{"Should ignore a different message under the same key", target.ID, "other-message", "reply-key", false},
		{"Should report no receipt for an unknown key", target.ID, "reply-message", "missing-key", false},
		{"Should report no receipt on another session", sender.ID, "reply-message", "reply-key", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			found, origin, err := h.manager.PromptAdmissionReplayOrigin(
				t.Context(), h.workspaceID, tc.session, tc.message, tc.key,
			)
			if err != nil || found != tc.found || origin != nil {
				t.Fatalf("replay origin = %t %+v %v, want found=%t without origin", found, origin, err, tc.found)
			}
		})
	}
}

// Invariant: admitted mentions persist on the admission row and are restored on replay, while the
// fingerprint (and its version) stays independent of them because they derive from the authored text.
// Owner: session admission identity suite (IT-008).
func TestPromptAdmissionMentions(t *testing.T) {
	t.Parallel()

	admitted := []mention.Mention{{
		Kind: mention.KindFile, Token: "@a.go", Target: "a.go", Label: "a.go", Start: 5, End: 10,
	}}

	t.Run("Should keep the fingerprint independent of admitted mentions", func(t *testing.T) {
		t.Parallel()

		plain := promptRequest{messageID: "msg-mentions", authoredMessage: "read @a.go"}
		withMentions := plain
		withMentions.mentions = admitted
		first, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, plain)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(plain) error = %v", err)
		}
		second, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, withMentions)
		if err != nil {
			t.Fatalf("promptAdmissionFingerprint(mentions) error = %v", err)
		}
		if first != second || sessionPromptFingerprintVersion != "session-prompt/v5" {
			t.Fatalf("fingerprint = %q vs %q (version %s), want mention-independent v5", first, second,
				sessionPromptFingerprintVersion)
		}
	})

	t.Run("Should persist admitted mentions on the admission request", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		req := promptRequest{target: "sess-mentions", messageID: "msg-1", authoredMessage: "read @a.go"}
		req.mentions = admitted
		admissionReq, err := h.manager.newPromptAdmissionRequest(
			"ws-mentions", req, store.SessionPromptOperationPrompt, BusyInputModeQueue,
		)
		if err != nil {
			t.Fatalf("newPromptAdmissionRequest() error = %v", err)
		}
		want := `[{"kind":"file","token":"@a.go","target":"a.go","label":"a.go","start":5,"end":10}]`
		if admissionReq.MentionsJSON != want {
			t.Fatalf("MentionsJSON = %s, want %s", admissionReq.MentionsJSON, want)
		}
		req.mentions = nil
		plain, err := h.manager.newPromptAdmissionRequest(
			"ws-mentions", req, store.SessionPromptOperationPrompt, BusyInputModeQueue,
		)
		if err != nil || plain.MentionsJSON != store.EmptyMentionsJSON {
			t.Fatalf("mention-free MentionsJSON = %q, %v; want []", plain.MentionsJSON, err)
		}
	})

	t.Run("Should restore admitted mentions when binding a replayed admission", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name, raw string
			want      []mention.Mention
		}{
			{
				name: "Should restore the admitted mentions",
				raw:  `[{"kind":"file","token":"@a.go","target":"a.go","label":"a.go","start":5,"end":10}]`,
				want: admitted,
			},
			{name: "Should restore no mentions for a row recorded before mentions existed", raw: store.EmptyMentionsJSON},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				// Fresh resolution against a changed filesystem must not leak into the replayed request.
				req := promptRequest{mentions: []mention.Mention{{Kind: mention.KindFile, Target: "fresh.go"}}}
				bound, err := bindPromptAdmissionRequest(req, store.SessionPromptAdmission{MentionsJSON: tc.raw})
				if err != nil {
					t.Fatalf("bindPromptAdmissionRequest() error = %v", err)
				}
				if !slices.Equal(bound.mentions, tc.want) {
					t.Fatalf("bound mentions = %#v, want %#v", bound.mentions, tc.want)
				}
			})
		}
	})

	t.Run("Should replay an admitted queued prompt with the mentions it was admitted with", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		writeMentionFixture(t, h.workspace, "a.go")
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		holdMentionActiveTurn(t, h)

		if _, err := h.manager.Prompt(t.Context(), sess.ID, "active"); err != nil {
			t.Fatal(err)
		}
		opts := SendPromptOpts{
			Message: "read @a.go", Mode: BusyInputModeQueue, MessageID: "msg-1", IdempotencyKey: "key-1",
		}
		first, err := h.manager.SendPrompt(t.Context(), sess.ID, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(h.workspace, "a.go")); err != nil {
			t.Fatal(err)
		}
		replayed, err := h.manager.SendPrompt(t.Context(), sess.ID, opts)
		if err != nil || !replayed.Replayed || replayed.QueueEntryID != first.QueueEntryID {
			t.Fatalf("replay = %#v, %v; want the first admission", replayed, err)
		}
		admission, found, err := database.LookupSessionPromptAdmission(t.Context(), h.workspaceID, sess.ID, "key-1")
		if err != nil || !found ||
			!slices.Equal(mentionTargets(storedMentions(admission.MentionsJSON)), []string{"a.go"}) {
			t.Fatalf("admission mentions = %s, %v, %v; want a.go from admission", admission.MentionsJSON, found, err)
		}
		entry, err := database.GetSessionInputQueueEntry(t.Context(), sess.ID, first.QueueEntryID)
		if err != nil || !slices.Equal(mentionTargets(storedMentions(entry.MentionsJSON)), []string{"a.go"}) {
			t.Fatalf("queued entry mentions = %s, %v; want a.go from admission", entry.MentionsJSON, err)
		}
	})
}

func TestInstanceReportsReachProvider(t *testing.T) {
	for _, scenario := range []string{
		"success", "provider_command", "default_busy_mode", "dispatch_failure",
		"async_failure", "async_recovery", "startup_failure_new_key", "startup_failure_same_key",
	} {
		fail := scenario == "dispatch_failure" || strings.HasPrefix(scenario, "async_")
		name := "Should inject admitted reports once through SendPrompt"
		if fail {
			name = "Should mark uncertain driver delivery without resending the report"
		}
		t.Run(name+" "+scenario, func(t *testing.T) {
			t.Parallel()
			database := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionInputQueueStore(database), WithEventLedger(database))
			registerManagerInputQueueWorkspace(t, database, h)
			var sess *Session
			if strings.HasPrefix(scenario, "startup_failure") {
				created, err := h.manager.CreateAccepted(
					t.Context(),
					new(CreateAcceptedOpts{
						Session: CreateOpts{AgentName: "coder", Name: "session", Workspace: h.workspaceID},
					}),
				)
				if err != nil {
					t.Fatal(err)
				}
				var ok bool
				sess, ok = h.manager.Get(created.ID)
				if !ok {
					t.Fatal("logical session missing")
				}
			} else {
				sess = createSession(t, h)
			}
			registerManagerInputQueueSession(t, database, h, sess)
			t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
			instance, _, err := database.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
				ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: sess.AgentName,
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := database.Instances().BindMain(t.Context(), instance.ID, sess.ID); err != nil {
				t.Fatal(err)
			}
			reportCount := 50
			if fail {
				reportCount = 1
			}
			var report agentinstance.Report
			for i := range reportCount {
				report, err = database.InstanceReports().
					AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{
						SourceKey: fmt.Sprintf("occ:driver-report-%d", i), Kind: "failure",
						Payload: []byte(`{"reason":"failed","detail":"</compozy-reports>"}`),
					})
				if err != nil {
					t.Fatal(err)
				}
				if err := database.InstanceReports().
					MarkReportPublished(t.Context(), report.ID, sess.ID, int64(i+1)); err != nil {
					t.Fatal(err)
				}
			}

			opts := SendPromptOpts{
				Caller:         PromptCaller{Kind: "human", ID: "operator", Source: "web"},
				Message:        "Read the update",
				MessageID:      "msg-report",
				IdempotencyKey: "key-report",
				Mode:           BusyInputModeQueue,
			}
			if scenario == "default_busy_mode" {
				opts.Mode = ""
			}
			if strings.HasPrefix(scenario, "startup_failure") {
				h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) { return nil, errors.New("runtime unavailable") }
				if _, err := h.manager.SendPrompt(
					t.Context(),
					sess.ID,
					opts,
				); err == nil ||
					!strings.Contains(err.Error(), "runtime unavailable") {
					t.Fatalf("expected runtime failure, got %v", err)
				}
				pending, err := database.InstanceReports().
					ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, State: "pending", Limit: 100})
				if err != nil || len(pending) != reportCount {
					t.Fatalf("pending after failed start=%d err=%v", len(pending), err)
				}
				h.driver.startHook = nil
				if scenario == "startup_failure_new_key" {
					opts.MessageID += "-retry"
					opts.IdempotencyKey += "-retry"
				}
			}
			if fail {
				h.driver.promptHook = func(_ *fakeProcess, _ acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					return nil, errors.New("uncertain driver delivery")
				}
			}
			if strings.HasPrefix(scenario, "async_") {
				h.manager.promptRecoveryDelays = []time.Duration{0}
				var attempts atomic.Int32
				h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
					events := make(chan acp.AgentEvent, 1)
					event := acp.AgentEvent{Type: acp.EventTypeError, TurnID: req.TurnID, Error: "delivery lost"}
					if scenario == "async_recovery" {
						if attempts.Add(1) == 1 {
							event.Failure = &store.SessionFailure{
								Kind:    store.FailureTransport,
								Summary: "delivery lost",
							}
						} else {
							if strings.Contains(req.Message, "<compozy-reports>") {
								t.Error("recovery resent uncertain reports")
							}
							event = acp.AgentEvent{Type: acp.EventTypeDone, TurnID: req.TurnID}
						}
					}
					events <- event
					close(events)
					return events, nil
				}
			}
			if scenario == "provider_command" {
				sess.replaceAdvertisedCommands([]store.SessionAdvertisedCommand{{Name: "compact"}}, h.manager.now())
				commandOpts := opts
				commandOpts.Message = "/compact keep decisions"
				commandOpts.MessageID = "msg-command"
				commandOpts.IdempotencyKey = "key-command"
				commandOpts.AllowCommands = true
				commandResult, err := h.manager.SendPrompt(t.Context(), sess.ID, commandOpts)
				if err != nil {
					t.Fatal(err)
				}
				drainPromptEvents(t, commandResult.Events)
				h.driver.mu.Lock()
				commandCalls := append([]acp.PromptRequest(nil), h.driver.promptCalls...)
				h.driver.mu.Unlock()
				if len(commandCalls) != 1 || !commandCalls[0].AgentCommand ||
					commandCalls[0].Message != commandOpts.Message {
					t.Fatalf("provider command=%+v", commandCalls)
				}
				pending, err := database.InstanceReports().ListReports(t.Context(), agentinstance.ReportQuery{
					InstanceID: instance.ID, State: "pending", Limit: 100,
				})
				if err != nil || len(pending) != reportCount {
					t.Fatalf("pending after command=%d error=%v", len(pending), err)
				}
			}

			result, err := h.manager.SendPrompt(t.Context(), sess.ID, opts)
			if strings.HasPrefix(scenario, "async_") {
				if err != nil {
					t.Fatal(err)
				}
				events := collectEvents(t, result.Events)
				if scenario == "async_recovery" &&
					countAgentEvents(events, acp.EventTypeRuntimeRecoverySucceeded) != 1 {
					t.Fatalf("recovery events=%+v", events)
				}
			}
			if fail {
				if err == nil && !strings.HasPrefix(scenario, "async_") {
					t.Fatal("expected driver error")
				}
				rows, readErr := database.InstanceReports().
					ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, State: "indeterminate", Limit: 20})
				if readErr != nil || len(rows) != 1 {
					t.Fatalf("indeterminate: %#v %v", rows, readErr)
				}
				// Simulate a crash after the durable note but before catalog acknowledgement.
				if _, err := database.DB().
					ExecContext(t.Context(), "UPDATE agent_instance_reports SET recovery_noted=0 WHERE id=?", report.ID); err != nil {
					t.Fatal(err)
				}
				original := h.manager.promptAdmissionStore
				h.manager.promptAdmissionStore = recoveryReportReadFailure{
					SessionPromptAdmissionStore: original,
					reader:                      database,
				}
				if err := h.manager.publishIndeterminateReportNotes(t.Context()); err == nil {
					t.Fatal("missing session recovery error was lost")
				}
				found := false
				for _, event := range readStoredEvents(t, sess) {
					found = found || event.ID == "report-indeterminate:"+report.ID+"-recovery"
				}
				if !found {
					t.Fatal("missing session prevented the later recovery note")
				}

				h.manager.promptAdmissionStore = recoveryReportAckFailure{
					SessionPromptAdmissionStore: original,
					indeterminateReportReader:   database,
				}
				if err := h.manager.publishIndeterminateReportNotes(t.Context()); err == nil {
					t.Fatal("missing acknowledgement error")
				}
				unnoted, err := database.IndeterminatePromptReports(t.Context(), "")
				if err != nil || len(unnoted) != 1 {
					t.Fatalf("failed acknowledgement lost retry: %#v, %v", unnoted, err)
				}
				h.manager.promptAdmissionStore = original
				if err := h.manager.publishIndeterminateReportNotes(t.Context()); err != nil {
					t.Fatal(err)
				}
				count := 0
				for _, event := range readStoredEvents(t, sess) {
					if event.ID == "report-indeterminate:"+report.ID {
						count++
					}
				}
				if count != 1 {
					t.Fatalf("indeterminate note count: %d", count)
				}

				remaining, err := database.IndeterminatePromptReports(t.Context(), "")
				if err != nil || len(remaining) != 0 {
					t.Fatalf("already noted reports returned for recovery: %#v, %v", remaining, err)
				}
				if err := h.manager.publishIndeterminateReportNotes(t.Context()); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			drainPromptEvents(t, result.Events)
			h.driver.mu.Lock()
			calls := append([]acp.PromptRequest(nil), h.driver.promptCalls...)
			h.driver.mu.Unlock()
			if scenario == "provider_command" {
				calls = calls[1:]
			}
			if len(calls) != 1 || strings.Count(calls[0].Message, "<compozy-reports>") != 1 ||
				strings.Count(
					calls[0].Message,
					"</compozy-reports>",
				) != 1 || !strings.Contains(calls[0].Message, "Count: 20") || !strings.Contains(calls[0].Message, "GET /api/agent-instances/{instance_id}/reports") {
				t.Fatalf("provider requests: %#v", calls)
			}
			reports, err := database.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, State: "delivered", Limit: 20})
			if err != nil || len(reports) != 20 {
				t.Fatalf("delivered reports: %#v %v", reports, err)
			}
			pending, err := database.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, State: "pending", Limit: 100})
			if err != nil || len(pending) != 30 {
				t.Fatalf("pending reports: %d, %v", len(pending), err)
			}

			replay, err := h.manager.SendPrompt(t.Context(), sess.ID, opts)
			if err != nil || !replay.Replayed {
				t.Fatalf("replay: %#v %v", replay, err)
			}
			h.driver.mu.Lock()
			count := len(h.driver.promptCalls)
			h.driver.mu.Unlock()
			if scenario == "provider_command" {
				count--
			}
			if count != 1 {
				t.Fatalf("replayed report invoked driver %d times", count)
			}
		})
	}
}

type recoveryReportReadFailure struct {
	store.SessionPromptAdmissionStore
	reader indeterminateReportReader
}

func (r recoveryReportReadFailure) MarkIndeterminateReportNoted(ctx context.Context, id string) error {
	return r.reader.MarkIndeterminateReportNoted(ctx, id)
}

func (r recoveryReportReadFailure) IndeterminatePromptReports(
	ctx context.Context,
	after string,
) ([]store.IndeterminatePromptReport, error) {
	reports, err := r.reader.IndeterminatePromptReports(ctx, after)
	if err != nil {
		return nil, err
	}
	for i := range reports {
		reports[i].ID += "-recovery"
	}
	return append(
		[]store.IndeterminatePromptReport{{ID: "missing-report", SessionID: "missing-session"}},
		reports...), nil
}

func TestStoppedInstanceSupersededPrompt(t *testing.T) {
	for _, mode := range []BusyInputMode{"", BusyInputModeQueue} {
		t.Run(fmt.Sprintf("Should reject stopped predecessor before resume with mode %q", mode), func(t *testing.T) {
			t.Parallel()
			database := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionInputQueueStore(database), WithEventLedger(database))
			registerManagerInputQueueWorkspace(t, database, h)
			main := createSession(t, h)
			next := createSession(t, h)
			registerManagerInputQueueSession(t, database, h, main)
			registerManagerInputQueueSession(t, database, h, next)
			instance, err := database.Instances().
				Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName, PermissionCeiling: "{}", CreatedByKind: "human"}, main.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			// Invariant: persisted supersession fences monitor recovery as well as prompt admission.
			binding, err := h.manager.MonitorOwnerBinding(t.Context(), main.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := database.DB().
				ExecContext(t.Context(), "UPDATE agent_instances SET main_session_id=? WHERE id=?", next.ID, instance.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.Stop(t.Context(), main.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.MonitorOwnerBinding(
				t.Context(),
				main.ID,
			); !errors.Is(
				err,
				store.ErrSessionSuperseded,
			) {
				t.Fatalf("superseded monitor binding = %v", err)
			}
			if err := h.manager.ResumeMonitorOwner(
				t.Context(),
				main.ID,
				binding,
			); !errors.Is(
				err,
				store.ErrSessionSuperseded,
			) {
				t.Fatalf("superseded monitor recovery = %v", err)
			}
			_, err = h.manager.SendPrompt(
				t.Context(),
				main.ID,
				SendPromptOpts{
					Message:        "Continue",
					MessageID:      "superseded",
					IdempotencyKey: "superseded",
					Mode:           mode,
					Caller:         PromptCaller{Kind: "human", ID: "operator", Source: "web"},
				},
			)
			if !errors.Is(err, store.ErrSessionSuperseded) || !strings.Contains(err.Error(), next.ID) {
				t.Fatalf("superseded = %v", err)
			}
			if _, live := h.manager.Get(main.ID); live {
				t.Fatal("superseded predecessor resumed")
			}
		})
	}
}

func TestInstanceContextExhaustionReport(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		want          int
	}{
		{"Should report provider context exhaustion once per turn", "context_length_exceeded", 1},
		{"Should report a provider prompt length refusal", "prompt is too long", 1},
		{"Should ignore deadline failures", "context deadline exceeded", 0},
		{"Should ignore generic provider failures", "provider unavailable", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			database := openManagerInputQueueStore(t)
			h := newHarness(t, WithSessionInputQueueStore(database), WithEventLedger(database))
			registerManagerInputQueueWorkspace(t, database, h)
			main := createSession(t, h)
			registerManagerInputQueueSession(t, database, h, main)
			instance, err := database.Instances().
				Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: main.AgentName, PermissionCeiling: "{}", CreatedByKind: "human"}, main.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := h.manager.recordEvent(
					t.Context(),
					main,
					acp.AgentEvent{Type: acp.EventTypeError, TurnID: "exhausted-turn", Error: tc.message},
				); err != nil {
					t.Fatal(err)
				}
			}
			reports, err := database.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
			if err != nil || len(reports) != tc.want {
				t.Fatalf("reports=%#v err=%v", reports, err)
			}
			if tc.want == 1 &&
				(reports[0].SourceKey != "turn:exhausted-turn" || reports[0].Kind != "failure" || !strings.Contains(string(reports[0].Payload), "context_exhausted")) {
				t.Fatalf("report=%#v", reports[0])
			}
		})
	}
}

type recoveryReportAckFailure struct {
	store.SessionPromptAdmissionStore
	indeterminateReportReader
}

func (r recoveryReportAckFailure) MarkIndeterminateReportNoted(context.Context, string) error {
	return errors.New("acknowledgement unavailable")
}

// IT-002: an idle paused instance holds unattended input but allows operator prompts.
func TestPausedInstancePromptAdmission(t *testing.T) {
	t.Run("Should report a user stop that started during admission", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, _ := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		target := promptAdmissionTarget{session: child, meta: child.Meta()}
		db := h.manager.inputQueueStore.(*globaldb.GlobalDB)
		entry, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
			ID: "pending", SessionID: child.ID, Text: "follow up", QueueCap: 2, Now: h.manager.now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		committed := SendPromptResult{Status: store.SessionPromptResultStatusQueued, QueueEntryID: entry.ID}
		receipts := make(chan SendPromptResult, 1)
		h.notifier.finalizingHook = func(ctx context.Context, stopping *Session) {
			if stopping.ID != child.ID {
				return
			}
			receipts <- h.manager.instanceQueueReceipt(ctx, &target, committed)
		}
		if err := h.manager.StopWithCause(ctx, child.ID, CauseUserRequested, "stop during admission"); err != nil {
			t.Fatal(err)
		}
		receipt := <-receipts
		if outcome := receipt.Outcome(); !outcome.WaitingForOperator ||
			outcome.StopReason != string(store.StopUserCanceled) {
			t.Fatalf("receipt during stop = %+v", outcome)
		}
		// A canceled request can make all post-commit reads fail. Preserve the stop intent and original identity.
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		for _, replay := range []bool{false, true} {
			committed.Replayed = replay
			got := h.manager.instanceQueueReceipt(canceled, &target, committed)
			if got.OperatorWaitReason != string(store.StopUserCanceled) || got.Status != committed.Status ||
				got.QueueEntryID != entry.ID || got.Replayed != replay {
				t.Fatalf("receipt with unavailable storage = %+v", got)
			}
		}
	})

	t.Run("Should omit the operator wait when dispatch completed before the stop", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, _ := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		target := promptAdmissionTarget{session: child, meta: child.Meta()}
		result, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{
			Message: "delivered", MessageID: "delivered", IdempotencyKey: "delivered",
			Origin: acp.ExtensionPromptOrigin("swarm"),
		})
		if err != nil || result.Status != store.SessionPromptResultStatusQueued {
			t.Fatalf("admitted message = %+v, %v", result, err)
		}
		waitForCondition(t, "child dispatch", func() bool {
			entry, err := h.manager.inputQueueStore.GetSessionInputQueueEntry(ctx, child.ID, result.QueueEntryID)
			return err == nil && entry.Status == store.SessionInputQueueStatusSent && !h.manager.IsPrompting(child.ID)
		})
		if err := h.manager.StopWithCause(ctx, child.ID, CauseUserRequested, "stop after dispatch"); err != nil {
			t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		for _, lookup := range []context.Context{ctx, canceled} {
			for _, replay := range []bool{false, true} {
				result.Replayed = replay
				got := h.manager.instanceQueueReceipt(lookup, &target, result)
				if got.Outcome().WaitingForOperator || got.QueueEntryID != result.QueueEntryID {
					t.Fatalf("receipt after dispatch = %+v", got)
				}
			}
		}
	})

	t.Run("Should ignore a stale release after the last child message was canceled", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, parent, _ := newAlwaysOnWakeHarness(t)
		child := createAlwaysOnWakeChild(t, h, parent.ID)
		if err := h.manager.StopWithCause(ctx, child.ID, CauseShutdown, "daemon restart"); err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.SendPrompt(ctx, child.ID, SendPromptOpts{
			Message: "obsolete", MessageID: "obsolete", IdempotencyKey: "obsolete",
			Origin: acp.ExtensionPromptOrigin("swarm"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.inputQueue.Cancel(ctx, child.ID, result.QueueEntryID); err != nil {
			t.Fatal(err)
		}
		h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
			return nil, errors.New("canceled input must not start recovery")
		})
		h.manager.actRestartFilter.Store(NewCheckpointResumeFilter())
		if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
			t.Fatal(err)
		}
		if info, err := h.manager.Status(ctx, child.ID); err != nil || info.State != StateStopped {
			t.Fatalf("child after cancellation = %+v, %v", info, err)
		}
	})

	for _, tc := range []struct {
		name      string
		cause     StopCause
		reason    store.StopReason
		extension bool
		exhausted bool
	}{
		{name: "Should report an operator wait for a canceled child", cause: CauseUserRequested, reason: store.StopUserCanceled},
		{name: "Should report an operator wait for a failed child", cause: CauseFailed, reason: store.StopError},
		{
			name:  "Should hold an extension notice for a failed child",
			cause: CauseFailed, reason: store.StopError, extension: true,
		},
		{
			name:  "Should check the main budget before restarting a provenance child",
			cause: CauseShutdown, reason: store.StopShutdown, exhausted: true,
		},
		{name: "Should retain a shutdown message without restart authority", cause: CauseShutdown, reason: store.StopShutdown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, parent, _ := newAlwaysOnWakeHarness(t)
			child := createAlwaysOnWakeChild(t, h, parent.ID)
			if err := h.manager.StopWithCause(ctx, child.ID, tc.cause, "child stopped"); err != nil {
				t.Fatal(err)
			}
			h.manager.actRestartFilter.Store(NewCheckpointResumeFilter())
			db := h.manager.inputQueueStore.(*globaldb.GlobalDB)
			instanceID, err := db.SessionInstanceID(ctx, parent.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.exhausted {
				if err := db.Instances().SetDailyBudgetLimits(ctx, instanceID,
					agentinstance.DailyBudgetLimits{Tokens: new(int64(0))}); err != nil {
					t.Fatal(err)
				}
				h.manager.SetInstanceCeilingReader(func(context.Context, string, string) (*InstanceCeiling, error) {
					return &InstanceCeiling{ActiveMainID: parent.ID}, nil
				})
			}
			opts := SendPromptOpts{
				Message: "retained child input", MessageID: "child-message", IdempotencyKey: "child-key",
				Origin: &acp.PromptOriginMeta{
					Kind: acp.PromptOriginKindSession, SessionID: parent.ID, WorkspaceID: h.workspaceID, Hop: 1,
				},
			}
			if tc.extension {
				opts.Origin = acp.ExtensionPromptOrigin("swarm")
			}
			wait := tc.reason != store.StopShutdown
			var entryID string
			for attempt := range 2 {
				result, err := h.manager.SendPrompt(ctx, child.ID, opts)
				if err != nil {
					t.Fatal(err)
				}
				outcome := result.Outcome()
				if outcome.Disposition != DispositionQueued || outcome.WaitingForOperator != wait ||
					(wait && outcome.StopReason != string(tc.reason)) || (!wait && outcome.StopReason != "") ||
					result.Replayed != (attempt == 1) || (attempt == 1 && entryID != result.QueueEntryID) {
					t.Fatalf("unexpected receipt on attempt %d: %+v", attempt, outcome)
				}
				entryID = result.QueueEntryID
				if err := h.manager.ReleaseInstanceChildInputs(ctx, child.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.reason == store.StopShutdown {
				rows, err := h.manager.Events(ctx, child.ID, store.EventQuery{Type: restartSkippedEvent})
				if err != nil || len(rows) != 0 {
					t.Fatalf("temporary hold recorded a refusal = %+v, %v", rows, err)
				}
			}
			if tc.exhausted {
				current, err := db.Instances().Get(ctx, instanceID)
				if err != nil || current.PauseReason != "daily_budget" {
					t.Fatalf("main budget pause = %+v, %v", current, err)
				}
			}
			info, err := h.manager.Status(ctx, child.ID)
			if err != nil || info.State != StateStopped || info.StopReason != tc.reason {
				t.Fatalf("child after reconciliation = %+v, %v", info, err)
			}
			entries, err := h.manager.ListPendingInputs(ctx, child.ID)
			if err != nil || len(entries) != 1 || entries[0].ID != entryID ||
				entries[0].Status != store.SessionInputQueueStatusQueued {
				t.Fatalf("retained child input = %+v, %v", entries, err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		turn string
		want int
	}{
		{name: "Should queue idle instance messages without a busy notice"},
		{name: "Should record busy instance notices on the active turn", turn: "busy-turn", want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logs := &mentionLogSink{}
			h, _, sess, _ := newPausedAdmissionSession(t,
				WithLogger(slog.New(slog.NewJSONHandler(logs, nil))),
				WithSessionBusyInputConfig(compozyconfig.SessionBusyInputConfig{QueueCap: 1}),
			)
			if tc.turn != "" {
				sess.setCurrentTurnID(tc.turn)
				defer sess.setCurrentTurnID("")
			}
			send := func(id string) (SendPromptResult, error) {
				return h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
					Message: id, MessageID: id, IdempotencyKey: id, Mode: BusyInputModeQueue,
					Origin: &acp.PromptOriginMeta{
						Kind: acp.PromptOriginKindSession, SessionID: "peer", WorkspaceID: h.workspaceID, Hop: 1,
					},
				})
			}
			first, err := send("first")
			if err != nil || first.Status != store.SessionPromptResultStatusQueued || first.QueueEntryID == "" {
				t.Fatalf("first send = %+v, %v", first, err)
			}
			if _, err := send("second"); !errors.Is(err, store.ErrSessionInputQueueFull) {
				t.Fatalf("second send = %v, want queue full", err)
			}
			for _, kind := range []string{transcript.MarkerPromptQueued, transcript.MarkerPromptDropped} {
				if count := countTranscriptMarkers(t, h.manager, sess.ID, kind); count != tc.want {
					t.Fatalf("%s count = %d, want %d", kind, count, tc.want)
				}
			}
			if strings.Contains(logs.String(), "session: emit transcript marker failed") {
				t.Fatalf("queue marker warning = %s", logs.String())
			}
		})
	}
	for _, mode := range []BusyInputMode{BusyInputModeQueue, BusyInputModeSteer, BusyInputModeInterrupt} {
		t.Run("Should queue paused instance input requested as "+string(mode), func(t *testing.T) {
			t.Parallel()
			h, database, sess, _ := newPausedAdmissionSession(t)
			result, err := h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
				Message: "peer work", MessageID: "peer-message", IdempotencyKey: "peer-key", Mode: mode,
				Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: "peer", WorkspaceID: h.workspaceID, Hop: 1},
			})
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != store.SessionPromptResultStatusQueued || result.Events != nil {
				t.Fatalf("result = %+v; want durable queued input", result)
			}
			entry, err := database.GetSessionInputQueueEntry(t.Context(), sess.ID, result.QueueEntryID)
			if err != nil || entry.Status != store.SessionInputQueueStatusQueued ||
				entry.Mode != store.SessionInputQueueModeQueue {
				t.Fatalf("entry = %+v, %v", entry, err)
			}
			now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
			if _, found, err := database.ClaimNextSessionInput(t.Context(), sess.ID, now); err != nil || found {
				t.Fatalf("paused claim = %v, %v", found, err)
			}
		})
	}
	t.Run("Should hold a background extension notice and dispatch it once after resume", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, database, sess, instanceID := newPausedAdmissionSession(t)
		opts := SendPromptOpts{
			Message: "background work", MessageID: "notice-message", IdempotencyKey: "notice-key",
			Origin: acp.ExtensionPromptOrigin("swarm"),
		}
		result, err := h.manager.SendPrompt(ctx, sess.ID, opts)
		if err != nil || result.Status != store.SessionPromptResultStatusQueued || result.Events != nil {
			t.Fatalf("paused notice = %+v, %v", result, err)
		}
		replay, err := h.manager.SendPrompt(ctx, sess.ID, opts)
		if err != nil || !replay.Replayed || replay.QueueEntryID != result.QueueEntryID {
			t.Fatalf("notice retry = %+v, %v", replay, err)
		}
		entries, err := database.ListPendingSessionInputs(ctx, sess.ID)
		if err != nil || len(entries) != 1 || entries[0].ID != result.QueueEntryID ||
			!entries[0].Held || entries[0].HeldReason != "manual" ||
			entries[0].OriginClass != store.SessionInputOriginClassSynthetic {
			t.Fatalf("held notice = %+v, %v", entries, err)
		}
		if calls := managerPromptCalls(h); len(calls) != 0 {
			t.Fatalf("provider calls during pause = %d", len(calls))
		}
		if _, err := database.Instances().Resume(ctx, instanceID, 10, true); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.ReleaseInstanceInputs(ctx, sess.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		calls := managerPromptCalls(h)
		if len(calls) != 1 || !strings.HasSuffix(calls[0].Message, opts.Message) {
			t.Fatalf("provider calls after resume = %+v", calls)
		}
		entry, err := database.GetSessionInputQueueEntry(ctx, sess.ID, result.QueueEntryID)
		if err != nil || entry.Status != store.SessionInputQueueStatusSent {
			t.Fatalf("resumed notice = %+v, %v", entry, err)
		}
	})
	t.Run("Should dispatch an explicit operator prompt during a manual pause", func(t *testing.T) {
		t.Parallel()
		h, _, sess, _ := newPausedAdmissionSession(t)
		result, err := h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: "operator work", MessageID: "operator-message", IdempotencyKey: "operator-key",
			Origin: &acp.PromptOriginMeta{Kind: acp.PromptOriginKindOperator},
		})
		if err != nil || result.Events == nil {
			t.Fatalf("operator prompt = %+v, %v", result, err)
		}
		collectEvents(t, result.Events)
		calls := managerPromptCalls(h)
		if len(calls) != 1 || !strings.HasSuffix(calls[0].Message, "operator work") {
			t.Fatalf("operator calls during pause = %+v", calls)
		}
	})
}

func newPausedAdmissionSession(t *testing.T, opts ...Option) (*harness, *globaldb.GlobalDB, *Session, string) {
	t.Helper()
	database := openManagerInputQueueStore(t)
	h := newHarness(t, append([]Option{WithSessionInputQueueStore(database), WithEventLedger(database)}, opts...)...)
	registerManagerInputQueueWorkspace(t, database, h)
	sess := createSession(t, h)
	registerManagerInputQueueSession(t, database, h, sess)
	t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
	instance, err := database.Instances().Adopt(t.Context(), agentinstance.Instance{
		ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: sess.AgentName,
		PermissionCeiling: "{}", CreatedByKind: "human",
	}, sess.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Instances().Pause(t.Context(), instance.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	return h, database, sess, instance.ID
}

// IT-004: a queued trip invokes post-commit pause effects and still dispatches the selected turn.
func TestInstanceUnattendedPauseDispatch(t *testing.T) {
	t.Run("Should publish committed pause effects before dispatching the tripping turn", func(t *testing.T) {
		t.Parallel()
		database := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionInputQueueStore(database), WithEventLedger(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })
		instance, err := database.Instances().Adopt(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: sess.AgentName,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, sess.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SetUnattendedTurnLimit(1); err != nil {
			t.Fatal(err)
		}
		paused := make(chan agentinstance.Instance, 1)
		h.manager.SetInstancePauseHandler(func(ctx context.Context, trip store.InstancePauseTrip) error {
			persisted, err := database.Instances().Get(ctx, trip.InstanceID)
			if err != nil {
				return err
			}
			paused <- persisted
			return nil
		})
		result, err := h.manager.SendPrompt(t.Context(), sess.ID, SendPromptOpts{
			Message: "peer work", MessageID: "trip-message", IdempotencyKey: "trip-key", Mode: BusyInputModeQueue,
			Origin: &acp.PromptOriginMeta{Kind: "session", SessionID: "peer", WorkspaceID: h.workspaceID, Hop: 1},
		})
		if err != nil || result.Status != store.SessionPromptResultStatusQueued {
			t.Fatalf("send=%+v err=%v", result, err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		select {
		case current := <-paused:
			if current.ID != instance.ID || current.State != "paused" || current.PauseReason != "unattended" {
				t.Fatalf("pause=%+v", current)
			}
		case <-ctx.Done():
			t.Fatal("queued trip did not invoke pause effects")
		}
		waitForCondition(t, "the selected unattended turn to reach the provider", func() bool {
			h.driver.mu.Lock()
			defer h.driver.mu.Unlock()
			return len(h.driver.promptCalls) == 1
		})
	})
}

func TestBrowserAnnotationIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the v5 fingerprint when the annotation list is empty", func(t *testing.T) {
		t.Parallel()
		req := promptRequest{messageID: "message", authoredMessage: "feedback"}
		original, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, req)
		if err != nil {
			t.Fatal(err)
		}
		req.browserAnnotationsJSON = "[]"
		empty, err := promptAdmissionFingerprint(store.SessionPromptOperationPrompt, BusyInputModeQueue, req)
		if err != nil || empty != original {
			t.Fatalf("empty annotation fingerprint = %q, want %q, error = %v", empty, original, err)
		}
	})

	t.Run("Should preserve the last reference to a shared crop", func(t *testing.T) {
		t.Parallel()
		id := "att_" + strings.Repeat("a", 64)
		items := []PromptBrowserAnnotation{{ID: "one", AttachmentID: id}, {ID: "two", AttachmentID: id}}
		for _, count := range []int{2, 1, 0} {
			refs := LinkBrowserAttachments(items[:count], nil)
			if len(refs) != min(1, count) || len(refs) > 0 && refs[0].ID != id {
				t.Fatalf("%d annotations link to %+v", count, refs)
			}
		}
	})

	t.Run("Should bound the number of annotations per prompt", func(t *testing.T) {
		t.Parallel()
		items := make([]PromptBrowserAnnotation, maxBrowserAnnotations+1)
		for i := range items {
			items[i] = PromptBrowserAnnotation{ID: fmt.Sprint(i), TabID: "tab", Kind: "browser-annotation"}
		}
		if err := ValidateBrowserAnnotations(items[:maxBrowserAnnotations]); err != nil {
			t.Fatal(err)
		}
		if err := ValidateBrowserAnnotations(items); !errors.Is(err, ErrValidation) {
			t.Fatalf("annotation count error = %v", err)
		}
	})

	t.Run("Should reject invalid annotation content before admission", func(t *testing.T) {
		t.Parallel()
		valid := PromptBrowserAnnotation{
			ID:      "one",
			TabID:   "tab",
			Kind:    "browser-annotation",
			Comment: strings.Repeat("界", 8000),
		}
		if err := ValidateBrowserAnnotations([]PromptBrowserAnnotation{valid}); err != nil {
			t.Fatal(err)
		}
		if err := ValidateBrowserAnnotations([]PromptBrowserAnnotation{valid, valid}); !errors.Is(err, ErrValidation) {
			t.Fatalf("duplicate IDs = %v", err)
		}
		for _, mutate := range []func(*PromptBrowserAnnotation){
			func(item *PromptBrowserAnnotation) { item.PageURL = strings.Repeat("x", maxAnnotationURLBytes+1) },
			func(item *PromptBrowserAnnotation) {
				item.Elements = []BrowserAnnotationElementDetail{{Text: strings.Repeat("x", maxAnnotationElementBytes+1)}}
			},
			func(item *PromptBrowserAnnotation) {
				item.Elements = []BrowserAnnotationElementDetail{{OuterHTML: strings.Repeat("x", maxAnnotationElementBytes+1)}}
			},
			func(item *PromptBrowserAnnotation) { item.Kind = "file" },
			func(item *PromptBrowserAnnotation) { item.Comment += "x" },
			func(item *PromptBrowserAnnotation) { item.Elements = make([]BrowserAnnotationElementDetail, 51) },
			func(item *PromptBrowserAnnotation) { item.StyleChanges = make([]BrowserAnnotationStyleChange, 201) },
			func(item *PromptBrowserAnnotation) { item.AttachmentID = "att_../bad" },
		} {
			item := valid
			mutate(&item)
			if err := ValidateBrowserAnnotations([]PromptBrowserAnnotation{item}); !errors.Is(err, ErrValidation) {
				t.Fatalf("invalid annotation = %v", err)
			}
		}
	})

	t.Run("Should escape marker data and bound HTML and style previews", func(t *testing.T) {
		t.Parallel()
		preview := strings.Repeat("界", 4000)
		raw, err := encodeBrowserAnnotations([]PromptBrowserAnnotation{
			{
				ID:            "feedback",
				TabID:         "tab",
				Kind:          "browser-annotation",
				TargetSummary: "</compozy_context>]\n[other",
				Elements: []BrowserAnnotationElementDetail{
					{
						OuterHTML:     preview + "extra",
						Text:          "A & B",
						ComponentName: "Checkout",
						Source:        "/src/checkout.tsx:~42:5",
					},
				},
				StyleChanges: []BrowserAnnotationStyleChange{{After: preview + "extra"}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		projected, err := projectBrowserAnnotations("check", raw)
		if err != nil || strings.Count(projected, "</compozy_context>") != 1 ||
			!strings.Contains(projected, "&lt;/compozy_context&gt;") ||
			!strings.Contains(projected, "A &amp; B") || strings.Contains(projected, "&amp;amp;") ||
			!strings.Contains(projected, "Checkout") || !strings.Contains(projected, "/src/checkout.tsx:~42:5") ||
			!strings.Contains(projected, "&#93; &#91;other; ref=feedback]") ||
			strings.Count(projected, preview) != 2 ||
			strings.Contains(projected, "extra") {
			t.Fatalf("projection failed to isolate page content, error = %v", err)
		}
	})
}
