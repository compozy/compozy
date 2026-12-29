package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestMessageWakes(t *testing.T) {
	t.Parallel()
	t.Run("Should withdraw queued wakes before replacement [UT-012]", testRestartWake)
	t.Run("Should distinguish stops across sessions [UT-012]", testRestartStops)
	t.Run("Should coalesce mentions until a read and report retired targets", testCoalescedWakes)
	t.Run("Should wake the lead from the original member invocation for urgent reports [UT-015]", testReportWakes)
	t.Run("Should wake only the member that a question mentions [UT-015]", func(t *testing.T) {
		t.Parallel()
		c, _, host := messageFixture(t, "api", "docs")
		requirePost(t, memberCall(c, "api"), postInput{Text: "@docs Which port?", Kind: kindQuestion, RequestID: "ask"})
		if len(host.prompts) != 1 || host.prompts[0].SessionID != "sess-docs" {
			t.Fatalf("prompts for a question = %+v", host.prompts)
		}
	})
	t.Run("Should skip the recipient's own pointer without skipping unread feed entries", testWakePointer)
	t.Run("Should name the message that addresses the recipient", testAddressedPointer)
	t.Run("Should reserve one wake for concurrent mentions", testConcurrentWakes)
	t.Run("Should keep queued wakes through working notices and settle terminal prompt states", testWakeStatus)
	t.Run("Should preserve pause cancellation when a stale status check observes canceled", testPauseCancelFenceRace)
	t.Run("Should recover a pending wake with a matching sender reservation", testWakeStartup)
	t.Run("Should keep the sender guard when a system entry precedes a mention", testUncoveredMention)
}

func testCoalescedWakes(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "old")
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE name = 'old'")
	for i := range 3 {
		post := requirePost(t, c, postInput{Text: "@api @old Check", RequestID: fmt.Sprint(i)})
		if !slices.Equal(post.Woken, []string{"api"}) ||
			!slices.Equal(post.NotWoken, []wakeOutcome{{"old", "retired"}}) {
			t.Fatalf("post %d = %#v", i, post)
		}
	}
	api := memberCall(c, "api")
	if len(host.prompts) != 1 || number(t, c.db, "SELECT COUNT(*) FROM outbox") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 1 {
		t.Fatalf("prompts = %d or reservation was not coalesced", len(host.prompts))
	}
	page, err := read(t.Context(), api, readInput{})
	if err != nil || len(page.Messages) != 4 ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed'") != 1 {
		t.Fatalf("read = %#v, %v", page, err)
	}
	requirePost(t, c, postInput{Text: "@api Another", RequestID: "new"})
	if len(host.prompts) != 2 || !strings.Contains(host.prompts[1].Message, "from #5 (from: lead)") {
		t.Fatalf("new wake = %#v", host.prompts)
	}
}

func testReportWakes(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{
		kindNote, kindQuestion, kindDecision, kindHandoff, kindBlocked, kindError, kindDone,
	} {
		t.Run("Should handle "+kind, func(t *testing.T) {
			t.Parallel()
			c, _, host := messageFixture(t, "api")
			api := memberCall(c, "api")
			var err error
			if kind == kindDone {
				_, err = done(t.Context(), api, doneInput{Summary: "Work summary", RequestID: "report"})
			} else {
				_, err = post(t.Context(), api, postInput{Text: "Work summary", Kind: kind, RequestID: "report"})
			}
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case kindNote, kindQuestion, kindDecision, kindHandoff:
				if len(host.prompts) != 0 {
					t.Fatalf("a %s without a mention woke a session", kind)
				}
				return
			}
			if len(host.prompts) != 1 || host.prompts[0].SessionID != "sess-lead" ||
				host.prompts[0].InvocationID != api.invocation || host.prompts[0].ExtensionNotice ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE reason = 'report'") != 1 {
				t.Fatalf("report prompts = %#v", host.prompts)
			}
		})
	}
}

func testConcurrentWakes(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			r, err := post(t.Context(), c, postInput{Text: "@api Work", RequestID: fmt.Sprint(i)})
			if err != nil || !slices.Equal(r.Woken, []string{"api"}) {
				t.Errorf("post %d = %#v, %v", i, r, err)
			}
		})
	}
	wg.Wait()
	if len(host.prompts) != 1 || number(t, c.db, "SELECT COUNT(*) FROM outbox") != 1 {
		t.Fatalf("concurrent prompts = %d", len(host.prompts))
	}
}

func testWakeStatus(t *testing.T) {
	t.Parallel()
	for _, terminal := range []contracts.PromptAdmissionState{"completed", "failed", "canceled"} {
		t.Run("Should consume a "+string(terminal)+" wake", func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api")
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "q1"}, nil
			}
			promptState := contracts.PromptAdmissionState("queued")
			host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
				return contracts.SessionPromptStatusResult{State: promptState, QueueEntryID: "q1"}, nil
			}
			requirePost(t, c, postInput{Text: "@api One", RequestID: "one"})
			// The notice for an older working turn is only a signal to read this prompt's state.
			if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
			requirePost(t, c, postInput{Text: "@api Two", RequestID: "two"})
			if len(host.prompts) != 1 {
				t.Fatalf("queued wake was replaced after a working notice: %v", host.prompts)
			}
			promptState = terminal
			if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
			want := 0
			if terminal != promptStateCompleted {
				want = 1
			}
			if got := number(
				t,
				c.db,
				"SELECT COUNT(*) FROM provider_notice_events WHERE event_key LIKE 'wake:%'",
			); got != want {
				t.Fatalf("lead received %d wake failures for %s, want %d", got, terminal, want)
			}
			requirePost(t, c, postInput{Text: "@api Three", RequestID: "three"})
			if len(host.prompts) != 2 || number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed'") != 1 {
				t.Fatalf("new wake did not follow terminal status: %v", host.prompts)
			}
		})
	}
}

func testUncoveredMention(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, id, host := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused' WHERE id = ?", id)
	requirePost(t, c, postInput{Text: "@api Work", RequestID: "mention"})
	// Older pointers can identify the first unread message without the triggering sequence.
	applySQL(t, c.db, "UPDATE outbox SET state = 'pending', covered_seq = 0 WHERE swarm_id = ?", id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'open' WHERE id = ?", id)
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
	}
	if err := recoverWakeReservations(ctx, c.db); err != nil {
		t.Fatal(err)
	}
	if err := recoverAbandonedWakes(ctx, c, id, nil); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 1 || !host.prompts[0].RequireSenderReservation || len(host.admitted) != 0 ||
		!strings.Contains(host.prompts[0].Message, "(from: system)") ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'lost'") != 1 {
		t.Fatalf("unreserved mention = %+v, admitted = %v", host.prompts, host.admitted)
	}
}

func testWakeStartup(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	p.stores = &stores{
		paths: config.HomePaths{ExtensionDataRoot: t.TempDir()}, profile: "00000000000000000000000000",
		opened: map[string]*swarmStore{},
	}
	db, err := p.stores.open(t.Context(), c.workspace)
	if err != nil {
		t.Fatal(err)
	}
	c.db = db
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, db, `INSERT INTO members (swarm_id,name,kind,state,session_id)
		VALUES (?,'api','member','live','sess-api')`, id)
	var wakeID int64
	err = db.write(t.Context(), func(tx *sql.Tx) error {
		var reserveErr error
		wakeID, reserveErr = reserveWake(
			t.Context(),
			tx,
			actor{swarmID: id, role: roleLead},
			stateOpen,
			"api",
			"mention",
			0,
		)
		return reserveErr
	})
	if err != nil {
		t.Fatal(err)
	}
	applySQL(t, db, "UPDATE outbox SET attempt = 1 WHERE id = ?", wakeID)
	w, err := loadWake(t.Context(), db, wakeID)
	if err != nil {
		t.Fatal(err)
	}
	host.reserveSender(t, contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: "sess-api", MessageID: w.key, IdempotencyKey: w.key,
		InvocationID: c.invocation, Wait: waitForAdmission, WhenBusy: whenBusyQueue,
		Message: fmt.Sprintf("[swarm %s] New messages from #%d (from: %s). Read them with ext__swarm__read.",
			id, w.firstUnread, w.author),
	})
	if err := p.stores.close(); err != nil {
		t.Fatal(err)
	}
	p.stores = &stores{paths: p.stores.paths, profile: p.stores.profile, opened: map[string]*swarmStore{}}
	t.Cleanup(func() {
		if err := p.stores.close(); err != nil {
			t.Error(err)
		}
	})
	host.annotations["sess-api"] = contracts.SessionAnnotationPayload{
		Namespace: Name,
		Key:       id,
		Kind:      roleMember,
		Name:      "api",
	}
	for range 2 {
		if err := p.reconcileWorkspace(t.Context(), c.workspace, host, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
	}
	c.db, err = p.stores.open(t.Context(), c.workspace)
	if err != nil {
		t.Fatal(err)
	}
	result, err := readStatus(t.Context(), c.db, id)
	if err != nil || result.Wakes.Lost != 0 || result.Wakes.Outstanding != 0 || len(host.prompts) != 1 ||
		host.prompts[0].SessionID != "sess-api" || host.prompts[0].InvocationID != "" ||
		!host.prompts[0].RequireSenderReservation ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed' AND origin = 'extension'") != 1 {
		t.Fatalf("recovered status = %#v, %v, prompts = %#v", result.Wakes, err, host.prompts)
	}
}

func TestWakeDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel an archived target once and clear the outstanding pointer", testArchivedWake)
	t.Run("Should withdraw a recovered admission when the member read first", testReadDuringWakeReplay)
	t.Run("Should retain newer unread mentions before and during queued wake withdrawal", testCoalescedWakeCoverage)
	t.Run("Should replace a failed wake when a new mention arrives during the status read", testFailedWakeCoverage)
	t.Run("Should resume while a durable wake is queued for an inactive session", testResumeWithInactiveQueuedWake)
	t.Run("Should record admission and ignore a failure from an older attempt", testWakeAdmission)
	t.Run("Should recover an uncertain send from the durable prompt receipt", testWakeReceipt)
	t.Run("Should report interrupted sends without a sender receipt", testMissingSenderReceipt)
	t.Run("Should recover a pre-upgrade operator wake by receipt without resending", testOperatorWakeRecovery)
	t.Run("Should distinguish saved work from unconfirmed and coalesced notifications", testUnconfirmedWake)
	t.Run("Should keep distinct recipients and stop sequences across notice batches", testStopNoticeEpisodes)
	t.Run("Should group lost attempts by recipient and keep feed evidence", testLostNoticeCoverage)
	t.Run("Should relate completion reports to the covered wakes after reassignment", testLostNoticeAcrossCompletion)
	t.Run("Should lose a wake after three sends with no admission", testWakeLost)
	t.Run("Should hold wakes while the daemon starts or drains and send them later", testDaemonUnavailableWake)
	t.Run("Should not wake a member that read the feed during a deferred send", testReadDuringDeferredWake)
	t.Run("Should repeat the earlier text of a wake reserved before an upgrade", testUpgradedWakeText)
	t.Run("Should stop reporting a queued wake after its turn starts", testRunningWakeStatus)
	t.Run("Should record each refusal once and report the reason to the lead", testWakeRefusal)
	t.Run("Should batch more failures until the notice interval expires", testWakeNoticeThrottle)
	t.Run(
		"Should report message_hop_limit once with actionable guidance and suppress repeated notices",
		testHopLimitNoticeDeduplication,
	)
	t.Run("Should return a lead's held pointer inline and recover an interrupted read", testLeadResumePointer)
	t.Run("Should hold a paused wake and deliver through the same path on resume", testHeldWake)
	t.Run("Should retain the resuming session's authority after interruption", testInterruptedHeldWake)
	t.Run("Should preserve a newer operator stop during privileged admission", testConcurrentOperatorStop)
	t.Run("Should guard member wakes against operator stops [UT-021]", testOperatorStopWake)
	t.Run("Should take back only queued swarm wakes and resume under a new key [UT-062]", testQueuedWakeFence)
	t.Run("Should settle the committed batch after a caller cancels", testCanceledPostWakes)
	t.Run("Should replay abandoned reservations and notify the lead when a delivery is lost", testAbandonedWakes)
	t.Run("Should retry Host API backpressure with the same wake identity", testHostBackpressure)
}

func testHostBackpressure(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	c.host = pacedHost{sessionHost: host, budget: &c.db.hostBudget}
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if len(host.prompts) == 1 {
			return contracts.SessionPromptResult{}, sdk.NewRPCError(extensioncontract.HostAPIRateLimitedCode,
				"Rate limited", details{"retry_after_ms": 1})
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	got := requirePost(t, c, postInput{Text: "@api Work", RequestID: "paced"})
	if !slices.Equal(got.Woken, []string{"api"}) || len(host.prompts) != 2 ||
		host.prompts[0].IdempotencyKey != host.prompts[1].IdempotencyKey ||
		host.prompts[0].InvocationID != host.prompts[1].InvocationID ||
		number(t, c.db, "SELECT attempt FROM outbox WHERE state = 'admitted'") != 1 {
		t.Fatalf("paced post = %+v, prompts = %+v", got, host.prompts)
	}
}

func testCanceledPostWakes(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" {
			cancel()
		}
		if p.SessionID == "sess-docs" && p.InvocationID != "" {
			return contracts.SessionPromptResult{}, hostFailure("invocation_not_found", "")
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	_, err := post(ctx, c, postInput{Text: "@api @docs Continue", RequestID: "cancel-batch"})
	if !errors.Is(err, context.Canceled) || len(host.prompts) != 2 ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'pending'") != 1 {
		t.Fatalf("dispatch after cancellation = %v, prompts = %v", err, host.prompts)
	}
	// The receipt from the original attempt becomes visible after the caller exits.
	host.reserveSender(t, host.prompts[1])
	c.invocation = ""
	if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 3 || host.prompts[2].InvocationID != "" ||
		!host.prompts[2].RequireSenderReservation ||
		host.prompts[2].IdempotencyKey != host.prompts[1].IdempotencyKey ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'admitted'") != 2 {
		t.Fatalf("recovered dispatch prompts = %#v", host.prompts)
	}
}

func testArchivedWake(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{}, hostFailure("session_archived", "")
	}
	got := requirePost(t, c, postInput{Text: "@api Archived", RequestID: "archived-target"})
	if len(host.prompts) != 1 || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", stateRetired}}) ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'canceled'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 0 {
		t.Fatalf("archived target = %+v, attempts = %d", got, len(host.prompts))
	}
}

func testReadDuringWakeReplay(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
		snapshot(id, "sess-api", roleMember, "api", "idle"))
	if _, err := pause(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requirePost(t, c, postInput{Text: "@api Message", RequestID: "raced-replay"})
	operator := c
	operator.caller = sdk.ToolCaller{Kind: callerHuman}
	operator.subject, operator.invocation = "sess-lead", "operator-resume"
	if err := reopenSwarm(t.Context(), operator, id); err != nil {
		t.Fatal(err)
	}
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if got, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil || len(got.Messages) == 0 {
			t.Fatalf("concurrent read = %+v, %v", got, err)
		}
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "unneeded"}, nil
	}
	var canceled string
	host.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != cancelInputMethod {
			return false, nil
		}
		canceled = in.(contracts.SessionInputTargetParams).QueueEntryID
		return true, nil
	}
	c.invocation = ""
	if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil || canceled != "unneeded" ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed' AND queue_entry_id = 'unneeded'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 0 {
		t.Fatalf("unused wake delivery was retained: cancel %q, error %v", canceled, err)
	}
}

func testCoalescedWakeCoverage(t *testing.T) {
	t.Helper()
	for _, when := range []string{"before withdrawal", "during withdrawal"} {
		t.Run("Should retain the mention "+when, func(t *testing.T) {
			c, _, host := messageFixture(t, "api")
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "old-input"}, nil
			}
			requirePost(t, c, postInput{Text: "@api First message", RequestID: "first"})
			id := number(t, c.db, "SELECT outstanding_wake_id FROM members WHERE name = 'api'")
			w, err := loadWake(t.Context(), c.db, int64(id))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil || len(got.Messages) == 0 {
				t.Fatalf("read before coalescing = %+v, %v", got, err)
			}
			var secondSeq int
			postAgain := func() {
				secondSeq = requirePost(t, c, postInput{Text: "@api Second message", RequestID: "second"}).Seq
			}
			canceled := 0
			host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
				if method == cancelInputMethod {
					canceled++
					if when == "during withdrawal" {
						postAgain()
					}
					return true, nil
				}
				return false, nil
			}
			if when == "before withdrawal" {
				postAgain()
			}
			withdrawn, err := withdrawReadWake(t.Context(), c, w, "old-input")
			if err != nil {
				t.Fatal(err)
			}
			next := number(t, c.db, `SELECT COALESCE(outstanding_wake_id, 0) FROM members WHERE name = 'api'`)
			if when == "before withdrawal" {
				if withdrawn || canceled != 0 || next != id {
					t.Fatalf("usable queued wake was withdrawn: %v, %d, %d", withdrawn, canceled, next)
				}
			} else if !withdrawn || canceled != 1 || next == id || next == 0 ||
				secondSeq == 0 || number(t, c.db, `SELECT COUNT(*) FROM outbox WHERE id = ? AND state = 'pending'
					AND origin = 'extension' AND covered_seq = ?`, next, secondSeq) != 1 {
				t.Fatalf("withdrawal did not reserve the newer wake: %v, %d, %d", withdrawn, canceled, next)
			}
		})
	}
}

func testFailedWakeCoverage(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "old-input"}, nil
	}
	requirePost(t, c, postInput{Text: "@api First message", RequestID: "first"})
	old := number(t, c.db, "SELECT outstanding_wake_id FROM members WHERE name = 'api'")
	var second int
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		second = requirePost(t, c, postInput{Text: "@api While checking status", RequestID: "second"}).Seq
		return contracts.SessionPromptStatusResult{State: "failed"}, nil
	}
	if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
		t.Fatal(err)
	}
	if second == 0 || number(t, c.db, `SELECT COUNT(*) FROM outbox
		WHERE id = (SELECT outstanding_wake_id FROM members WHERE name = 'api')
		AND id <> ? AND state = 'pending' AND first_unread_seq = ? AND covered_seq = ?`, old, second, second) != 1 {
		t.Fatalf("failed wake %d did not preserve the unread mention at sequence %d", old, second)
	}
}

func testAbandonedWakes(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	p := &provider{stores: &stores{opened: map[string]*swarmStore{c.workspace: c.db}}}
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
		snapshot(id, "sess-api", roleMember, "api", "idle"), snapshot(id, "sess-docs", roleMember, "docs", "idle"))
	if _, err := pause(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requirePost(t, c, postInput{Text: "@api @docs Continue", RequestID: "held-batch"})
	operator := c
	operator.caller = sdk.ToolCaller{Kind: callerHuman}
	operator.subject, operator.invocation = "sess-lead", "operator-resume"
	if err := reopenSwarm(t.Context(), operator, id); err != nil {
		t.Fatal(err)
	}
	applySQL(t, c.db, "UPDATE outbox SET state = 'pending' WHERE target_name = 'api'")
	applySQL(t, c.db, "UPDATE outbox SET attempt = ? WHERE target_name = 'docs'", maxWakeAttempts-1)
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-docs" {
			return contracts.SessionPromptResult{}, errInterrupted
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	now := time.Now()
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(wakeNoticeInterval+time.Second))
	if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE target_name = 'docs' AND state = 'lost'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'docs' AND outstanding_wake_id IS NOT NULL") != 0 ||
		len(host.prompts) != 3 || host.prompts[0].SessionID != "sess-api" || host.prompts[2].SessionID != "sess-lead" ||
		!strings.Contains(host.prompts[2].Message, "Wake to docs: lost") {
		t.Fatalf("abandoned reservations were not released and reported: %v", host.prompts)
	}
}

func testOperatorStopWake(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "peer")
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if slices.Contains(p.RefuseIfStoppedBy, "human") {
			return contracts.SessionPromptResult{}, hostFailure("session_stopped", "")
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	blocked := requirePost(t, memberCall(c, "peer"), postInput{Text: "@api Review", RequestID: "peer"})
	if !slices.Equal(blocked.NotWoken, []wakeOutcome{{Name: "api", Reason: "stopped"}}) ||
		!slices.Equal(host.prompts[0].RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'refused' AND last_error = 'stopped'") != 1 {
		t.Fatalf("member wake = %#v, prompts = %#v", blocked, host.prompts)
	}
	assertStarted := func(t *testing.T, sender call, request string, wantNotice bool) {
		t.Helper()
		got := requirePost(t, sender, postInput{Text: "@api Review", RequestID: request})
		last := host.prompts[len(host.prompts)-1]
		if !slices.Equal(got.Woken, []string{"api"}) || last.SessionID != "sess-api" ||
			last.InvocationID != sender.invocation || last.ExtensionNotice != wantNotice || len(last.RefuseIfStoppedBy) != 0 {
			t.Fatalf("%s wake = %#v, prompt = %#v", request, got, last)
		}
		if wantNotice {
			post, err := read(t.Context(), memberCall(c, "api"), readInput{Seq: new(got.Seq)})
			if err != nil || len(post.Messages) != 1 || post.Messages[0].Author.Kind != roleOperator ||
				post.Messages[0].Text != "@api Review" {
				t.Fatalf("operator feed post = %+v, %v", post, err)
			}
		}
		if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
			t.Fatal(err)
		}
	}
	assertStarted(t, c, "lead", false)
	operator := c
	operator.caller, operator.subject, operator.invocation = sdk.ToolCaller{Kind: "human"}, "sess-lead", "operator"
	assertStarted(t, operator, "operator", true)
	if _, err := pause(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requirePost(t, memberCall(c, "peer"), postInput{Text: "@api Held", RequestID: "held-peer"})
	if _, err := resume(t.Context(), operator, controlInput{}); err != nil {
		t.Fatal(err)
	}
	last := host.prompts[len(host.prompts)-1]
	if last.InvocationID != operator.invocation || !last.ExtensionNotice ||
		!slices.Equal(last.RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) {
		t.Fatalf("resume lost the member-authored wake guard: %#v", last)
	}
}

func testQueuedWakeFence(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "ui")
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		// The host reports the running turn that a queued prompt waits behind.
		return contracts.SessionPromptResult{
			Disposition: "queued", TurnID: "older-turn", QueueEntryID: "q-" + p.SessionID,
		}, nil
	}
	host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		result := contracts.SessionPromptStatusResult{State: "queued", QueueEntryID: "q-" + p.SessionID}
		if p.SessionID == "sess-ui" {
			result.State, result.TurnID = "running", "newer-turn"
		}
		return result, nil
	}
	var canceled []contracts.SessionInputTargetParams
	host.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method == cancelInputMethod {
			canceled = append(canceled, in.(contracts.SessionInputTargetParams))
			return true, nil
		}
		return false, nil
	}
	requirePost(t, c, postInput{Text: "@api @ui Continue", RequestID: "queued"})
	oldKey := host.prompts[0].IdempotencyKey
	insertUnrelatedWakeInput(t, c)
	for range 2 {
		got, err := pause(t.Context(), c, controlInput{})
		if err != nil || got.State != statePaused || got.HeldWakes != 1 {
			t.Fatalf("pause = %#v, %v", got, err)
		}
	}
	if !slices.Equal(canceled, []contracts.SessionInputTargetParams{
		{WorkspaceID: c.workspace, SessionID: "sess-api", QueueEntryID: "q-sess-api"},
	}) || number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'held' AND send_epoch = 1") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE target_name = 'ui' AND state = 'admitted'") != 1 {
		t.Fatalf("pause canceled = %#v", canceled)
	}
	c.invocation = "resume"
	opened, err := resume(t.Context(), c, controlInput{})
	if err != nil || opened.State != stateOpen || opened.HeldWakes != 0 || len(host.prompts) != 3 {
		t.Fatalf("resume = %#v, %v, prompts = %#v", opened, err, host.prompts)
	}
	got := host.prompts[2]
	if got.SessionID != "sess-api" || got.InvocationID != c.invocation ||
		got.IdempotencyKey != strings.TrimSuffix(oldKey, ":0")+":1" {
		t.Fatalf("resumed prompt = %#v, original key = %s", got, oldKey)
	}
}

func testResumeWithInactiveQueuedWake(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "q-" + p.SessionID}, nil
	}
	host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: "queued", QueueEntryID: "q-" + p.SessionID}, nil
	}
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method == cancelInputMethod {
			return true, hostFailure("session_not_active", "")
		}
		return false, nil
	}
	requirePost(t, c, postInput{Text: "@api Keep this queued request", RequestID: "inactive-queued"})
	if _, err := pause(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	resumed, err := resume(t.Context(), c, controlInput{})
	if err != nil || resumed.State != stateOpen || len(host.prompts) != 1 ||
		number(
			t,
			c.db,
			"SELECT COUNT(*) FROM outbox WHERE state = 'admitted' AND last_error = 'session_not_active'",
		) != 1 {
		t.Fatalf("resume discarded or duplicated an inactive queue entry: %+v, %v", resumed, err)
	}
}

func insertUnrelatedWakeInput(t *testing.T, c call) {
	t.Helper()
	// First assignment prompts are tracked separately from message wakes.
	applySQL(t, c.db, `INSERT INTO outbox(swarm_id, target_name, first_unread_seq, reason, origin,
		state, queue_entry_id, idempotency_key)
		SELECT id, 'api', 1, 'first_prompt', 'invocation', 'admitted', 'q-brief', 'unrelated' FROM swarms`)
}

func testWakeAdmission(t *testing.T) {
	t.Parallel()
	c, swarmID, host := messageFixture(t, "api")
	requirePost(t, c, postInput{Text: "@api Private body", RequestID: "msg"})
	id := number(t, c.db, "SELECT id FROM outbox")
	wantKey := fmt.Sprintf("swarm:%s:wake:%d:0", swarmID, id)
	got := host.prompts[0]
	if got.IdempotencyKey != wantKey || got.InvocationID != c.invocation ||
		got.Wait != "admission" || got.WhenBusy != "queue" || strings.Contains(got.Message, "Private body") {
		t.Fatalf("prompt = %#v", got)
	}
	current, err := loadWake(t.Context(), c.db, int64(id))
	if err != nil {
		t.Fatal(err)
	}
	aheadOfAttempt := current
	aheadOfAttempt.attempt--
	aheadOfAttempt.state = promptSending
	changed, err := settleWake(t.Context(), c.db, aheadOfAttempt, wakeSettlement{state: wakeLost, reason: wakeLost})
	if err != nil || changed ||
		number(
			t,
			c.db,
			"SELECT COUNT(*) FROM outbox WHERE state='admitted' AND disposition='started' AND turn_id='turn-1'",
		) != 1 {
		t.Fatalf("late result changed an admission: updated=%t, err=%v", changed, err)
	}
}

func testOperatorWakeRecovery(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, id, host := messageFixture(t, "api")
	operator := c
	operator.caller, operator.subject, operator.invocation = sdk.ToolCaller{Kind: "human"}, "sess-lead", "operator"
	requirePost(t, operator, postInput{Text: "@api Review", RequestID: "before-upgrade"})
	if len(host.prompts) != 1 {
		t.Fatalf("original prompts = %+v", host.prompts)
	}
	key := host.prompts[0].IdempotencyKey
	// The old process sent via the operator invocation and stopped before recording the receipt.
	applySQL(t, c.db, `UPDATE outbox SET state = 'sending', origin = 'invocation', disposition = NULL,
		turn_id = NULL, queue_entry_id = NULL, settled_at = NULL WHERE idempotency_key = ?`, key)
	if err := recoverWakeReservations(ctx, c.db); err != nil {
		t.Fatal(err)
	}
	host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if p.WorkspaceID != c.workspace || p.SessionID != "sess-api" || p.IdempotencyKey != key {
			t.Fatalf("receipt lookup = %+v", p)
		}
		return contracts.SessionPromptStatusResult{State: "queued", QueueEntryID: "original-entry"}, nil
	}
	c.invocation = ""
	if err := recoverAbandonedWakes(ctx, c, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 1 || number(t, c.db, `SELECT COUNT(*) FROM outbox
		WHERE idempotency_key = ? AND state = 'admitted' AND origin = 'invocation'
		AND queue_entry_id = 'original-entry'`, key) != 1 {
		t.Fatalf("operator wake was resubmitted or its original receipt was lost: %+v", host.prompts)
	}
}

func testMissingSenderReceipt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sender, target string
		post                 postInput
	}{
		{"member mention", "peer", "api", postInput{Text: "@api Work", RequestID: "mention"}},
		{"member report", "api", roleLead, postInput{Text: "Blocked", Kind: kindBlocked, RequestID: "report"}},
		{"lead mention", roleLead, "api", postInput{Text: "@api Work", RequestID: "lead"}},
	} {
		t.Run("Should retain the feed and report a lost "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			c, id, host := messageFixture(t, "api", "peer")
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, context.DeadlineExceeded
			}
			sender := memberCall(c, tc.sender)
			post := requirePost(t, sender, tc.post)
			if !slices.Equal(post.NotWoken, []wakeOutcome{{tc.target, wakeUncertain}}) || len(host.prompts) != 1 {
				t.Fatalf("initial delivery = %+v, prompts = %+v", post, host.prompts)
			}
			if err := recoverWakeReservations(ctx, c.db); err != nil {
				t.Fatal(err)
			}
			c.invocation = ""
			host.onPrompt = nil
			host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
				if p.IdempotencyKey != host.prompts[0].IdempotencyKey {
					t.Fatalf("unexpected receipt key %s", p.IdempotencyKey)
				}
				return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
			}
			if err := refreshWakeStatuses(ctx, c, id, ""); err != nil {
				t.Fatal(err)
			}
			if err := recoverAbandonedWakes(ctx, c, id, nil); err != nil {
				t.Fatal(err)
			}
			replay := requirePost(t, sender, tc.post)
			outstanding := number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL")
			if replay.Seq != post.Seq || !slices.Equal(replay.NotWoken, []wakeOutcome{{tc.target, wakeLost}}) ||
				len(host.prompts) != 1 || outstanding != 0 {
				t.Fatalf("replay = %+v, prompts = %+v, outstanding = %d", replay, host.prompts, outstanding)
			}
			if err := sendWakeNotice(ctx, c, id, time.Now().Add(2*wakeNoticeInterval)); err != nil {
				t.Fatal(err)
			}
			if len(host.prompts) != 2 || host.prompts[1].SessionID != "sess-lead" ||
				!strings.Contains(host.prompts[1].Message, "Wake to "+tc.target+": lost") {
				t.Fatalf("lost wake notice = %+v", host.prompts)
			}
			page, err := read(ctx, memberCall(c, tc.target), readInput{Seq: &post.Seq})
			if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != tc.post.Text {
				t.Fatalf("feed after lost wake = %+v, %v", page, err)
			}
			next := requirePost(t, sender, postInput{Text: "@" + tc.target + " Retry", RequestID: "next"})
			if !slices.Equal(next.Woken, []string{tc.target}) || len(host.prompts) != 3 ||
				host.prompts[2].InvocationID != sender.invocation ||
				host.prompts[2].IdempotencyKey == host.prompts[0].IdempotencyKey {
				t.Fatalf("new mention = %+v, prompts = %+v", next, host.prompts)
			}
		})
	}
}

func testWakeReceipt(t *testing.T) {
	t.Parallel()
	t.Run("Should wait for the durable receipt after an admission timeout", func(t *testing.T) {
		t.Parallel()
		c, id, host := messageFixture(t, "api")
		host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			return contracts.SessionPromptResult{}, context.DeadlineExceeded
		}
		post := requirePost(t, c, postInput{Text: "@api Work", RequestID: "timeout"})
		if !slices.Equal(post.NotWoken, []wakeOutcome{{"api", wakeUncertain}}) {
			t.Fatalf("timeout = %+v", post)
		}
		for range 2 {
			if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
		}
		if number(t, c.db, `SELECT COUNT(*) FROM outbox WHERE state = 'sending' AND last_error = 'uncertain'
            AND id = (SELECT outstanding_wake_id FROM members WHERE name = 'api')`) != 1 ||
			number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE message LIKE '%session_prompt%'") != 1 {
			t.Fatal("unknown receipts must keep one reservation and one actionable notice")
		}
		w, err := loadWake(
			t.Context(),
			c.db,
			int64(number(t, c.db, "SELECT outstanding_wake_id FROM members WHERE name = 'api'")),
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := recordUnqueuedWake(
			t.Context(),
			c.db,
			w,
			contracts.SessionPromptStatusResult{State: promptStateUnknown},
		); err != nil {
			t.Fatal(err)
		}
		host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			if p.IdempotencyKey != host.prompts[0].IdempotencyKey {
				t.Fatalf("changed key: %s", p.IdempotencyKey)
			}
			return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "late"}, nil
		}
		if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
			t.Fatal(err)
		}
		if len(host.prompts) != 1 || number(t, c.db,
			"SELECT COUNT(*) FROM outbox WHERE state = 'admitted' AND queue_entry_id = 'late'") != 1 ||
			number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE batched = 0") != 0 {
			t.Fatalf("late admission was lost or repeated: %+v", host.prompts)
		}
	})
	t.Run("Should finalize retired wakes even when notice cleanup fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		c, id, host := messageFixture(t, "api")
		host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			return contracts.SessionPromptResult{}, context.DeadlineExceeded
		}
		requirePost(t, c, postInput{Text: "@api Work", RequestID: "retire-timeout"})
		if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
			t.Fatal(err)
		}
		applySQL(t, c.db, `CREATE TRIGGER fail_notice_delete BEFORE DELETE ON provider_notice_events
			WHEN OLD.event_key GLOB 'unconfirmed:*' BEGIN SELECT RAISE(ABORT, 'notice delete failed'); END`)
		if err := c.db.write(ctx, func(tx *sql.Tx) error {
			return cancelMemberWakes(ctx, tx, id, "api")
		}); err != nil {
			t.Fatal(err)
		}
		if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'canceled'") != 1 ||
			number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'api' AND outstanding_wake_id IS NULL") != 1 {
			t.Fatal("failed notice cleanup prevented wake cancellation")
		}
		batch := func(tx *sql.Tx) error {
			events, err := batchNoticeEvents(ctx, tx, id)
			if len(events) != 0 {
				return fmt.Errorf("stale retirement notices: %+v", events)
			}
			return err
		}
		if err := c.db.write(ctx, batch); err == nil || !strings.Contains(err.Error(), "notice delete failed") {
			t.Fatalf("notice cleanup failure = %v", err)
		}
		applySQL(t, c.db, "DROP TRIGGER fail_notice_delete")
		if err := c.db.write(ctx, batch); err != nil {
			t.Fatal(err)
		}
		if number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE batched = 0") != 0 {
			t.Fatal("canceled wake still has an unconfirmed notice")
		}
	})
	t.Run("Should bound retries when every timeout has a confirmed missing receipt", func(t *testing.T) {
		t.Parallel()
		c, _, host := messageFixture(t, "api")
		host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			return contracts.SessionPromptResult{}, context.DeadlineExceeded
		}
		host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
		}
		post := requirePost(t, c, postInput{Text: "@api Work", RequestID: "absent"})
		if len(host.prompts) != maxWakeAttempts || !slices.Equal(post.NotWoken, []wakeOutcome{{"api", wakeLost}}) ||
			number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 0 {
			t.Fatalf("missing receipt stayed reserved after %d sends: %+v", len(host.prompts), post)
		}
	})
	abandoned := contracts.SessionPromptStatusResult{State: promptStateUnknown, ReservationRetryable: true}
	for _, tc := range []struct {
		name   string
		status contracts.SessionPromptStatusResult
		member string
		post   postInput
	}{
		{"an absent operator receipt", contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true},
			"", postInput{Text: "@api Work", RequestID: "missing"}},
		{"an abandoned operator notice", abandoned, "", postInput{Text: "@api Work", RequestID: "operator"}},
		{"an abandoned member mention", abandoned, "peer", postInput{Text: "@api Work", RequestID: "mention"}},
		{"an abandoned member report", abandoned, "api", postInput{Text: "Blocked", Kind: kindBlocked, RequestID: "report"}},
	} {
		t.Run("Should retry "+tc.name+" with the same key after host recovery", func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api", "peer")
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, context.DeadlineExceeded
			}
			sender := c
			if tc.member != "" {
				sender = memberCall(c, tc.member)
			} else {
				sender.caller, sender.subject, sender.invocation = sdk.ToolCaller{
					Kind: "human",
				}, "sess-lead", "operator"
			}
			requirePost(t, sender, tc.post)
			if len(host.prompts) != 1 || host.prompts[0].InvocationID != sender.invocation {
				t.Fatalf("initial delivery = %+v", host.prompts)
			}
			initial := host.prompts[0]
			if initial.RequireSenderReservation || initial.ExtensionNotice != (tc.member == "") {
				t.Fatalf("unexpected initial sender policy: %+v", initial)
			}
			if tc.member != "" && (initial.ExtensionNotice || len(initial.RefuseIfStoppedBy) == 0) {
				t.Fatalf("missing member delivery policy: %+v", initial)
			}
			if tc.member != "" {
				host.reserveSender(t, initial)
			}
			if err := recoverWakeReservations(t.Context(), c.db); err != nil {
				t.Fatal(err)
			}
			host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
				return tc.status, nil
			}
			if err := refreshWakeStatuses(t.Context(), c, id, initial.SessionID); err != nil {
				t.Fatal(err)
			}
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "recovered"}, nil
			}
			c.invocation = ""
			if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
				t.Fatal(err)
			}
			if len(host.prompts) != 2 || initial.IdempotencyKey != host.prompts[1].IdempotencyKey ||
				initial.SessionID != host.prompts[1].SessionID || host.prompts[1].InvocationID != "" ||
				host.prompts[1].RequireSenderReservation != (tc.member != "") ||
				!slices.Equal(initial.RefuseIfStoppedBy, host.prompts[1].RefuseIfStoppedBy) ||
				host.prompts[0].MessageID != host.prompts[1].MessageID || host.prompts[0].Message != host.prompts[1].Message ||
				number(
					t,
					c.db,
					"SELECT COUNT(*) FROM outbox WHERE state='admitted' AND queue_entry_id='recovered'",
				) != 1 {
				t.Fatalf("wake was not recovered once: %+v", host.prompts)
			}
		})
	}
	for _, action := range []string{"read", "pause"} {
		t.Run("Should withdraw a late queued receipt after "+action, func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api")
			ctx := t.Context()
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, context.DeadlineExceeded
			}
			requirePost(t, c, postInput{Text: "@api Work", RequestID: "late"})
			if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
			if number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE batched = 0") != 1 {
				t.Fatal("missing unresolved delivery notice")
			}
			if action == "read" {
				if _, err := read(ctx, memberCall(c, "api"), readInput{}); err != nil {
					t.Fatal(err)
				}
				if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
					t.Fatal(err)
				}
			}
			host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
				return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "late"}, nil
			}
			var canceled []string
			host.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
				if method != cancelInputMethod {
					return false, nil
				}
				canceled = append(canceled, in.(contracts.SessionInputTargetParams).QueueEntryID)
				return true, nil
			}
			if action == "pause" {
				if _, err := pause(ctx, c, controlInput{}); err != nil {
					t.Fatal(err)
				}
				if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state='held' AND send_epoch=1") != 1 {
					t.Fatal("pause did not rotate the canceled receipt")
				}
			} else if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(canceled, []string{"late"}) || len(host.prompts) != 1 ||
				number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE batched = 0") != 0 {
				t.Fatalf("stale notice or incorrect cancellation after %s: %v", action, canceled)
			}
		})
	}
	t.Run("Should reconcile the first attempt when a retry conflicts", func(t *testing.T) {
		t.Parallel()
		c, _, host := messageFixture(t, "api")
		attempt := 0
		host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			attempt++
			if attempt == 1 {
				return contracts.SessionPromptResult{}, errInterrupted
			}
			return contracts.SessionPromptResult{}, hostFailure("session_prompt_idempotency_conflict", "")
		}
		host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			if attempt == 1 {
				return contracts.SessionPromptStatusResult{State: promptStateUnknown}, nil
			}
			return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "original"}, nil
		}
		post := requirePost(t, c, postInput{Text: "@api Work", RequestID: "retry"})
		if attempt != 2 || !slices.Equal(post.Woken, []string{"api"}) ||
			number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state='admitted' AND queue_entry_id='original'") != 1 {
			t.Fatalf("retry lost the original admission: %+v", post)
		}
	})
	c, _, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{}, errInterrupted
	}
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: "queued", QueueEntryID: "q1"}, nil
	}
	got := requirePost(t, c, postInput{Text: "@api Work", RequestID: "receipt"})
	if len(host.prompts) != 1 || !slices.Equal(got.Woken, []string{"api"}) ||
		number(
			t,
			c.db,
			"SELECT COUNT(*) FROM outbox WHERE state='admitted' AND disposition='queued' AND queue_entry_id='q1'",
		) != 1 {
		t.Fatalf("receipt result = %#v, prompts = %#v", got, host.prompts)
	}
}

func testWakeLost(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" {
			return contracts.SessionPromptResult{}, errInterrupted
		}
		return contracts.SessionPromptResult{Disposition: "started"}, nil
	}
	got := requirePost(t, c, postInput{Text: "@api Work", RequestID: "lost"})
	if len(host.prompts) != 3 || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", wakeLost}}) ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state='lost' AND attempt=3") != 1 {
		t.Fatalf("lost result = %#v, prompts = %#v", got, host.prompts)
	}
	for i := range 3 {
		if host.prompts[i].IdempotencyKey != host.prompts[0].IdempotencyKey ||
			host.prompts[i].InvocationID != c.invocation {
			t.Fatalf("changed identity on attempt %d: %#v", i, host.prompts[i])
		}
	}
	if err := sendWakeNotice(t.Context(), c, id, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 4 || host.prompts[3].SessionID != "sess-lead" ||
		!strings.Contains(host.prompts[3].Message, wakeLost) {
		t.Fatalf("lost wake did not produce a lead notice: %+v", host.prompts)
	}
}

func testWakeRefusal(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"message_hop_limit", "message_rate_limited", "session_not_active", "session_prompt_idempotency_conflict"} {
		t.Run("Should settle "+code+" without retry", func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api")
			host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				if p.SessionID == "sess-api" {
					return contracts.SessionPromptResult{}, hostFailure(code, "")
				}
				return contracts.SessionPromptResult{Disposition: "started"}, nil
			}
			in := postInput{Text: "@api Work", RequestID: "refused"}
			for range 2 {
				got := requirePost(t, c, in)
				if !slices.Equal(got.NotWoken, []wakeOutcome{{"api", code}}) {
					t.Fatalf("refusal = %#v", got)
				}
			}
			if len(host.prompts) != 1 {
				t.Fatalf("refusal produced an extra prompt before the batch was due: %+v", host.prompts)
			}
			if err := sendWakeNotice(t.Context(), c, id, time.Now().Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			result, err := status(t.Context(), c, statusInput{})
			if err != nil || result.Wakes.Refused != 1 || result.Wakes.LastRefusal != code ||
				len(host.prompts) != 2 || host.prompts[1].SessionID != "sess-lead" ||
				host.prompts[1].InvocationID != "" || !strings.Contains(host.prompts[1].Message, code) {
				t.Fatalf("refused status = %#v, %v, prompts = %#v", result.Wakes, err, host.prompts)
			}
		})
	}
}

func testHeldWake(t *testing.T) {
	t.Parallel()
	c, swarmID, host := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused' WHERE id = ?", swarmID)
	got := requirePost(t, c, postInput{Text: "@api Work", RequestID: "held"})
	if len(host.prompts) != 0 || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", statePaused}}) {
		t.Fatalf("held result = %#v, prompts = %#v", got, host.prompts)
	}
	id := number(t, c.db, "SELECT id FROM outbox WHERE state = 'held'")
	// The lifecycle owner opens the swarm and uses this same delivery entry point for held rows.
	applySQL(t, c.db, "UPDATE swarms SET state = 'open' WHERE id = ?", swarmID)
	c.invocation = "resume-invocation"
	for range 2 {
		if err := deliverWake(t.Context(), c, int64(id), wakeHeld); err != nil {
			t.Fatal(err)
		}
	}
	if len(host.prompts) != 1 || host.prompts[0].InvocationID != "resume-invocation" ||
		!host.prompts[0].ExtensionNotice {
		t.Fatalf("resume prompts = %#v", host.prompts)
	}
}

func testInterruptedHeldWake(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                  string
		beforeClaim, reserved bool
	}{
		{name: "reject an unreserved background claim", beforeClaim: true},
		{name: "release the slot after a missing receipt"},
		{name: "recover the original sender", reserved: true},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			c, id, host := messageFixture(t, "api")
			setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
				snapshot(id, "sess-api", roleMember, "api", "idle"))
			if _, err := pause(ctx, c, controlInput{}); err != nil {
				t.Fatal(err)
			}
			operator := c
			operator.caller = sdk.ToolCaller{Kind: callerHuman}
			operator.subject, operator.invocation = "sess-lead", "operator"
			requirePost(t, operator, postInput{Text: "@api Work", RequestID: "held"})
			c.invocation = "resume-lead"
			if tc.beforeClaim {
				if err := reopenSwarm(ctx, c, id); err != nil {
					t.Fatal(err)
				}
			} else {
				host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
					return contracts.SessionPromptResult{}, context.DeadlineExceeded
				}
				if _, err := resume(ctx, c, controlInput{}); err != nil {
					t.Fatal(err)
				}
				if len(host.prompts) != 1 || !host.prompts[0].ExtensionNotice ||
					host.prompts[0].InvocationID != c.invocation || host.prompts[0].RequireSenderReservation {
					t.Fatalf("resumed prompts = %+v", host.prompts)
				}
				host.onPrompt = nil
			}
			if err := recoverWakeReservations(ctx, c.db); err != nil {
				t.Fatal(err)
			}
			if tc.reserved {
				host.reserveSender(t, host.prompts[0])
			} else {
				host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
					return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
				}
			}
			c.invocation = ""
			if err := refreshWakeStatuses(ctx, c, id, "sess-api"); err != nil {
				t.Fatal(err)
			}
			if err := recoverAbandonedWakes(ctx, c, id, nil); err != nil {
				t.Fatal(err)
			}
			if !tc.reserved {
				if len(host.prompts) != 1 || len(host.admitted) != 0 ||
					(tc.beforeClaim && !host.prompts[0].RequireSenderReservation) ||
					number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'lost'") != 1 ||
					number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 0 {
					t.Fatalf("unreserved recovery = %+v, admitted = %v", host.prompts, host.admitted)
				}
				return
			}
			if len(host.prompts) != 2 || host.prompts[1].InvocationID != "" ||
				!host.prompts[1].RequireSenderReservation || !host.admitted[host.prompts[0].IdempotencyKey] ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'admitted'") != 1 {
				t.Fatalf("reserved recovery = %+v, admitted = %v", host.prompts, host.admitted)
			}
		})
	}
}

func testWakeNoticeThrottle(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" {
			return contracts.SessionPromptResult{}, hostFailure("message_rate_limited", "")
		}
		return contracts.SessionPromptResult{Disposition: "started"}, nil
	}
	at := time.Unix(500, 0)
	for _, requestID := range []string{"one", "two"} {
		_, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api hello", requestID: requestID,
		}, at)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(host.prompts) != 2 {
		t.Fatalf("sent %d prompts before the batch was due, want two member attempts", len(host.prompts))
	}
	for range 2 {
		if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if len(host.prompts) != 3 || host.prompts[2].SessionID != "sess-lead" ||
		host.prompts[2].InvocationID != "" || host.prompts[2].MessageID != "swarm:"+id+":wake-notice:1" ||
		host.prompts[2].IdempotencyKey != host.prompts[2].MessageID ||
		strings.Count(host.prompts[2].Message, "message_rate_limited") != 2 {
		t.Fatalf("lead notice was lost or duplicated: %#v", host.prompts)
	}
}

func countHopNotices(prompts []contracts.SessionsPromptParams) int {
	count := 0
	for _, p := range prompts {
		if p.SessionID == "sess-lead" && strings.Contains(p.Message, wakeRefusalHopLimit) {
			count++
		}
	}
	return count
}

func testHopLimitNoticeDeduplication(t *testing.T) {
	t.Parallel()
	t.Run("Should suppress repeated notices and re-arm across intervening refusals", func(t *testing.T) {
		t.Parallel()
		c, id, host := messageFixture(t, "api", "docs", "other")
		apiError, refuseDocs := wakeRefusalHopLimit, true
		host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			if p.SessionID == "sess-api" && apiError != "" {
				return contracts.SessionPromptResult{}, hostFailure(apiError, "")
			}
			if p.SessionID == "sess-docs" && refuseDocs {
				return contracts.SessionPromptResult{}, hostFailure(wakeRefusalHopLimit, "")
			}
			return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
		}
		at := time.Unix(500, 0)
		for _, item := range []struct{ req, body string }{
			{"hop-1", "@api first"},
			{"hop-2", "@docs second"},
		} {
			if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
				kind: kindNote, body: item.body, requestID: item.req,
			}, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		var firstNotice contracts.SessionsPromptParams
		for _, p := range host.prompts {
			if p.SessionID == "sess-lead" {
				firstNotice = p
			}
		}
		if countHopNotices(host.prompts) != 1 || strings.Count(firstNotice.Message, wakeRefusalHopLimit) != 1 ||
			!strings.Contains(firstNotice.Message, "operator") {
			t.Fatalf("first hop-limit notice = %#v, want one actionable notice", host.prompts)
		}
		// Further hop-limit refusals across later minutes and unrelated successes must not spam the lead.
		for i, item := range []struct {
			req, body string
			offset    time.Duration
		}{
			{"hop-3", "@api third", 2 * time.Minute},
			{"other-ok", "@other unaffected", 2*time.Minute + 10*time.Second},
			{"hop-4", "@docs fourth", 3 * time.Minute},
		} {
			if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
				kind: kindNote, body: item.body, requestID: item.req,
			}, at.Add(item.offset)); err != nil {
				t.Fatal(err)
			}
			if err := sendWakeNotice(t.Context(), c, id, at.Add(item.offset+time.Minute)); err != nil {
				t.Fatal(err)
			}
			if got := countHopNotices(host.prompts); got != 1 {
				t.Fatalf("step %d created repeated hop-limit notices: %d", i, got)
			}
		}
		// An intervening non-hop refusal on a refused target must not prevent recovery from re-arming.
		apiError = "message_rate_limited"
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api rate-limited", requestID: "api-rate",
		}, at.Add(5*time.Minute)); err != nil {
			t.Fatal(err)
		}
		apiError = ""
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api recovered", requestID: "api-ok",
		}, at.Add(6*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
			t.Fatal(err)
		}
		apiError = wakeRefusalHopLimit
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api new-episode", requestID: "hop-5",
		}, at.Add(7*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err := sendWakeNotice(t.Context(), c, id, at.Add(8*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if got := countHopNotices(host.prompts); got != 2 {
			t.Fatalf("post-recovery hop notices = %d, want 2 total", got)
		}
	})
	t.Run("Should preserve recovery before batching and during a failed notice send", func(t *testing.T) {
		t.Parallel()
		for _, failFirstNotice := range []bool{false, true} {
			name := "before batching"
			if failFirstNotice {
				name = "during failed notice send"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				c, id, host := messageFixture(t, "api")
				refuseAPI, failLead := true, false
				host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
					if p.SessionID == "sess-api" && refuseAPI {
						return contracts.SessionPromptResult{}, hostFailure(wakeRefusalHopLimit, "")
					}
					if p.SessionID == "sess-lead" && failLead {
						return contracts.SessionPromptResult{}, errInterrupted
					}
					return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
				}
				at := time.Unix(500, 0)
				if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
					kind: kindNote, body: "@api ep1", requestID: "ep1",
				}, at); err != nil {
					t.Fatal(err)
				}
				recoverAt := at.Add(30 * time.Second)
				deliverAt := at.Add(time.Minute)
				if failFirstNotice {
					failLead = true
					if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); !errors.Is(err, errInterrupted) {
						t.Fatalf("failed notice error = %v, want errInterrupted", err)
					}
					failLead = false
					recoverAt = at.Add(90 * time.Second)
					deliverAt = at.Add(2 * time.Minute)
				}
				refuseAPI = false
				if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
					kind: kindNote, body: "@api recovered", requestID: "recover",
				}, recoverAt); err != nil {
					t.Fatal(err)
				}
				if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
					t.Fatal(err)
				}
				if !failFirstNotice && countHopNotices(host.prompts) != 0 {
					t.Fatalf("notice batched before recovery: %#v", host.prompts)
				}
				if failFirstNotice && number(t, c.db,
					"SELECT COUNT(*) FROM provider_notice_batches WHERE swarm_id = ? AND sent = 0", id) != 1 {
					t.Fatal("failed notice batch did not remain unsent across recovery")
				}
				if err := sendWakeNotice(t.Context(), c, id, deliverAt); err != nil {
					t.Fatal(err)
				}
				refuseAPI = true
				if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
					kind: kindNote, body: "@api ep2", requestID: "ep2",
				}, deliverAt.Add(time.Minute)); err != nil {
					t.Fatal(err)
				}
				if err := sendWakeNotice(t.Context(), c, id, deliverAt.Add(2*time.Minute)); err != nil {
					t.Fatal(err)
				}
				wantSent := 2
				if failFirstNotice {
					// One failed send attempt + one successful retry for episode 1 + one send for episode 2.
					wantSent = 3
				}
				if got := countHopNotices(host.prompts); got != wantSent {
					t.Fatalf("hop notice sends = %d, want %d (prompts=%#v)", got, wantSent, host.prompts)
				}
				if batches := number(t, c.db,
					"SELECT COUNT(*) FROM provider_notice_batches WHERE swarm_id = ? AND sent = 1", id); batches != 2 {
					t.Fatalf("sent notice batches = %d, want 2", batches)
				}
			})
		}
	})
	t.Run("Should queue distinct episode notices when a different target refuses before batching", func(t *testing.T) {
		t.Parallel()
		c, id, host := messageFixture(t, "api", "docs")
		refuseAPI, refuseDocs := true, true
		host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			if (p.SessionID == "sess-api" && refuseAPI) || (p.SessionID == "sess-docs" && refuseDocs) {
				return contracts.SessionPromptResult{}, hostFailure(wakeRefusalHopLimit, "")
			}
			return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
		}
		at := time.Unix(500, 0)
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api ep1", requestID: "ep1",
		}, at); err != nil {
			t.Fatal(err)
		}
		refuseAPI = false
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@api recovered", requestID: "recover",
		}, at.Add(20*time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "@docs ep2", requestID: "ep2",
		}, at.Add(40*time.Second)); err != nil {
			t.Fatal(err)
		}
		if countHopNotices(host.prompts) != 0 {
			t.Fatalf("notices sent before due interval: %#v", host.prompts)
		}
		if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		var body string
		for _, p := range host.prompts {
			if p.SessionID == "sess-lead" {
				body += p.Message + "\n"
			}
		}
		if !strings.Contains(body, "Wake to api: "+wakeRefusalHopLimit) ||
			!strings.Contains(body, "Wake to docs: "+wakeRefusalHopLimit) {
			t.Fatalf("batched notices missing an episode target: %q", body)
		}
	})
	t.Run(
		"Should fold legacy unbatched hop-limit notices in swarm order without duplicating staged wakes",
		testLegacyHopLimitEpisodeFolding,
	)
	t.Run(
		"Should re-arm hop-limit notices on reconciled completion but not canceled wakes",
		testReconciledHopLimitRecovery,
	)
	t.Run(
		"Should ignore older wake completion when clearing a newer hop-limit episode",
		testOlderWakeDoesNotClearNewerHopEpisode,
	)
}

func testLegacyHopLimitEpisodeFolding(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs", "ui")
	refuseAPI, interruptAPI := true, false
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" && interruptAPI {
			return contracts.SessionPromptResult{}, errInterrupted
		}
		if p.SessionID == "sess-lead" || (p.SessionID == "sess-api" && !refuseAPI) {
			return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
		}
		return contracts.SessionPromptResult{}, hostFailure(wakeRefusalHopLimit, "")
	}
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateCanceled, TurnID: "turn-canceled"}, nil
	}
	at := time.Unix(500, 0)
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api legacy-ep1", requestID: "legacy-ep1",
	}, at); err != nil {
		t.Fatal(err)
	}
	// Neither a consumed queued row without a turn_id nor a canceled turn with a turn_id confirms recovery.
	applySQL(t, c.db, `INSERT INTO outbox (
		swarm_id, target_name, first_unread_seq, reason, origin, state, disposition, idempotency_key
	) VALUES (?, 'api', 1, 'mention', 'invocation', 'consumed', 'queued', 'legacy-canceled-queued')`, id)
	interruptAPI = true
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api canceled-with-turn", requestID: "legacy-canceled-turn",
	}, at.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	interruptAPI = false
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@docs legacy-ep1-suppressed", requestID: "legacy-ep1-suppressed",
	}, at.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	refuseAPI = false
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api legacy-recover", requestID: "legacy-recover",
	}, at.Add(20*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@ui legacy-ep2", requestID: "legacy-ep2",
	}, at.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	// Simulate pre-upgrade unbatched refusals with pre-staged pending wake:<id> notice rows.
	applySQL(t, c.db, "DELETE FROM provider_notice_events WHERE swarm_id = ?", id)
	applySQL(t, c.db, "UPDATE outbox SET notice_batched = 0 WHERE swarm_id = ? AND state = 'refused'", id)
	applySQL(t, c.db, `INSERT INTO provider_notice_events (swarm_id, event_key, message, batched)
		SELECT swarm_id, 'wake:' || id, 'Wake to ' || target_name || ': ' || last_error, 0
		FROM outbox WHERE swarm_id = ? AND state = 'refused'`, id)
	if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Episode 2 (@ui) remains open after folding, so another refusal stays suppressed.
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@docs after-fold", requestID: "legacy-after-fold",
	}, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var body string
	for _, p := range host.prompts {
		if p.SessionID == "sess-lead" {
			body += p.Message + "\n"
		}
	}
	if countHopNotices(host.prompts) != 1 ||
		strings.Count(body, "Wake to api: "+wakeRefusalHopLimit) != 1 ||
		strings.Count(body, "Wake to ui: "+wakeRefusalHopLimit) != 1 ||
		strings.Contains(body, "Wake to docs:") ||
		strings.Count(body, "message chain limit reached") != 2 {
		t.Fatalf("folded legacy notices = %q (batches=%d), want single upgraded api+ui notices",
			body, countHopNotices(host.prompts))
	}
}

func testReconciledHopLimitRecovery(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	apiErr := hostFailure(wakeRefusalHopLimit, "")
	var statusResult contracts.SessionPromptStatusResult
	var statusErr error
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" && apiErr != nil {
			return contracts.SessionPromptResult{}, apiErr
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return statusResult, statusErr
	}
	at := time.Unix(500, 0)
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api ep1", requestID: "reconcile-ep1",
	}, at); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if countHopNotices(host.prompts) != 1 {
		t.Fatalf("initial hop notice count = %d, want 1", countHopNotices(host.prompts))
	}
	// First-lookup canceled status in recoverWakeAttempt must settle as consumed without re-arming.
	apiErr, statusErr = errInterrupted, nil
	statusResult = contracts.SessionPromptStatusResult{State: promptStateCanceled}
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api first-cancel", requestID: "reconcile-first-cancel",
	}, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE swarm_id = ? AND state = 'admitted'", id); got != 0 {
		t.Fatalf("first-lookup canceled wake settled as admitted: %d", got)
	}
	// Deferred canceled reconciliation via refreshWakeStatuses must also leave the episode active.
	apiErr, statusErr = errInterrupted, errInterrupted
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api uncertain-cancel", requestID: "reconcile-cancel",
	}, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	statusErr, statusResult = nil, contracts.SessionPromptStatusResult{State: promptStateCanceled}
	if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
		t.Fatal(err)
	}
	apiErr = hostFailure(wakeRefusalHopLimit, "")
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api still-blocked", requestID: "reconcile-still",
	}, at.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if countHopNotices(host.prompts) != 1 {
		t.Fatalf("canceled reconciliation unexpectedly re-armed notice: %d", countHopNotices(host.prompts))
	}
	// Reconciled completion of a newer wake must re-arm the hop-limit notice.
	apiErr, statusErr = errInterrupted, errInterrupted
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api uncertain-complete", requestID: "reconcile-complete",
	}, at.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	statusErr, statusResult = nil, contracts.SessionPromptStatusResult{
		State: promptStateCompleted, TurnID: "turn-done",
	}
	if err := refreshWakeStatuses(t.Context(), c, id, "sess-api"); err != nil {
		t.Fatal(err)
	}
	if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
		t.Fatal(err)
	}
	apiErr = hostFailure(wakeRefusalHopLimit, "")
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api ep2", requestID: "reconcile-ep2",
	}, at.Add(7*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(8*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if countHopNotices(host.prompts) != 2 {
		t.Fatalf("completed reconciliation did not re-arm notice: got %d, want 2", countHopNotices(host.prompts))
	}
}

func testOlderWakeDoesNotClearNewerHopEpisode(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	var apiErr error
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-api" {
			if apiErr != nil {
				return contracts.SessionPromptResult{}, apiErr
			}
			return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "old-q"}, nil
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	at := time.Unix(500, 0)
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api pre-refusal", requestID: "older-wake",
	}, at); err != nil {
		t.Fatal(err)
	}
	oldWakeID := number(t, c.db, "SELECT id FROM outbox WHERE swarm_id = ? AND target_name = 'api'", id)
	applySQL(t, c.db, "UPDATE members SET outstanding_wake_id = NULL WHERE swarm_id = ? AND name = 'api'", id)
	applySQL(t, c.db, "UPDATE outbox SET state = 'consumed' WHERE id = ?", oldWakeID)
	apiErr = hostFailure(wakeRefusalHopLimit, "")
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api ep1", requestID: "newer-ep1",
	}, at.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	applySQL(t, c.db, "UPDATE members SET operator_stopped = 1 WHERE swarm_id = ? AND name = 'api'", id)
	olderWake, err := loadWake(t.Context(), c.db, int64(oldWakeID))
	if err != nil {
		t.Fatal(err)
	}
	if err := recordUnqueuedWake(t.Context(), c.db, olderWake, contracts.SessionPromptStatusResult{
		State: promptStateCompleted, TurnID: "old-turn",
	}); err != nil {
		t.Fatal(err)
	}
	if active := number(t, c.db,
		"SELECT COUNT(*) FROM provider_notice_events WHERE swarm_id = ? AND event_key = ?",
		id, hopLimitActiveKey); active != 1 {
		t.Fatalf("older wake completion cleared newer hop-limit episode: active=%d", active)
	}
	if stopped := number(t, c.db,
		"SELECT operator_stopped FROM members WHERE swarm_id = ? AND name = 'api'", id); stopped != 1 {
		t.Fatalf("older wake completion cleared newer human-stop latch: operator_stopped=%d", stopped)
	}
	if _, _, err := sendMessage(t.Context(), c, "", messageDraft{
		kind: kindNote, body: "@api still-blocked", requestID: "newer-ep1-suppressed",
	}, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(t.Context(), c, id, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if countHopNotices(host.prompts) != 1 {
		t.Fatalf("older wake completion re-armed hop-limit notice: got %d, want 1", countHopNotices(host.prompts))
	}
}

func testWakePointer(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "docs")
	ctx := t.Context()
	for _, recipient := range []call{c, memberCall(c, "docs")} {
		if _, err := read(ctx, recipient, readInput{}); err != nil {
			t.Fatal(err)
		}
	}
	own := requirePost(t, c, postInput{Text: "@lead own note", RequestID: "own"})
	api := memberCall(c, "api")
	peer := requirePost(t, api, postInput{Text: "earlier context", RequestID: "context"})
	if len(host.prompts) != 0 {
		t.Fatalf("self mention or plain note generated a wake: %+v", host.prompts)
	}
	first := requirePost(t, api, postInput{Text: "@lead @docs @api check", RequestID: "check"})
	if len(host.prompts) != 2 || host.prompts[0].SessionID != "sess-lead" || host.prompts[1].SessionID != "sess-docs" ||
		!strings.Contains(host.prompts[0].Message, fmt.Sprintf("from #%d (from: api)", peer.Seq)) ||
		!strings.Contains(host.prompts[1].Message, fmt.Sprintf("from #%d (from: lead)", own.Seq)) {
		t.Fatalf("recipient pointers = %+v", host.prompts)
	}
	for _, in := range []readInput{{Seq: &first.Seq}, {MentionsMe: true}, {Advance: new(false)}} {
		page, err := read(ctx, c, in)
		if err != nil || *page.ReadSeq != own.Seq-1 ||
			number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 2 {
			t.Fatalf("lookup %+v acknowledged a wake: %+v, %v", in, page, err)
		}
	}
	page, err := read(ctx, c, readInput{Limit: new(1)})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Seq != own.Seq || !page.More {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	last := requirePost(t, api, postInput{Text: "@lead update", RequestID: "update"})
	page, err = read(ctx, c, readInput{})
	if err != nil || len(host.prompts) != 2 || len(page.Messages) != 3 || page.Messages[0].Seq != peer.Seq ||
		page.Messages[1].Seq != first.Seq || *page.ReadSeq != last.Seq ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'docs' AND outstanding_wake_id IS NOT NULL") != 1 {
		t.Fatalf("remaining feed = %+v, %v, prompts = %+v", page, err, host.prompts)
	}
}

func testUnconfirmedWake(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{promptPending, wakeUncertain} {
		t.Run("Should reconcile a "+reason+" lead wake on retry", func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api", "docs")
			ctx := t.Context()
			api := memberCall(c, "api")
			host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				if p.SessionID == "sess-lead" && p.InvocationID != "" {
					if reason == promptPending {
						return contracts.SessionPromptResult{}, hostFailure("invocation_not_found", "")
					}
					return contracts.SessionPromptResult{}, errInterrupted
				}
				return contracts.SessionPromptResult{Disposition: "started", TurnID: "active"}, nil
			}
			if reason == wakeUncertain {
				host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
					return contracts.SessionPromptStatusResult{}, errInterrupted
				}
			}
			report := doneInput{Summary: "Implemented. @docs review", RequestID: "done"}
			got, err := done(ctx, api, report)
			want := []wakeOutcome{{roleLead, reason}}
			if err != nil || got.Assignment != stateFinished || !slices.Equal(got.Woken, []string{"docs"}) ||
				!slices.Equal(got.NotWoken, want) || number(
				t,
				c.db,
				"SELECT done_summary_seq FROM members WHERE name = 'api' AND assignment_state = 'finished'",
			) != got.Seq {
				t.Fatalf("done result = %+v, %v", got, err)
			}
			follow := postInput{Text: "@lead follow-up", RequestID: "follow"}
			next := requirePost(t, memberCall(c, "docs"), follow)
			if len(host.prompts) != 2 || len(next.Woken) != 0 || !slices.Equal(next.NotWoken, want) {
				t.Fatalf("coalesced result = %+v, prompts = %+v", next, host.prompts)
			}
			host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
				return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "recovered"}, nil
			}
			background := c
			background.invocation = ""
			if err := recoverAbandonedWakes(ctx, background, id, nil); err != nil {
				t.Fatal(err)
			}
			if err := refreshWakeStatuses(ctx, background, id, "sess-lead"); err != nil {
				t.Fatal(err)
			}
			replay, err := done(ctx, api, report)
			repeated := requirePost(t, memberCall(c, "docs"), follow)
			if err != nil || replay.Seq != got.Seq || repeated.Seq != next.Seq || len(replay.NotWoken) != 0 ||
				!slices.Equal(replay.Woken, []string{roleLead, "docs"}) ||
				!slices.Equal(repeated.Woken, []string{roleLead}) ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox") != 2 {
				t.Fatalf("replayed report = %+v, %v, follow-up = %+v", replay, err, repeated)
			}
		})
	}
}

func testStopNoticeEpisodes(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs", "peer")
	ctx, at := t.Context(), time.Unix(500, 0)
	applySQL(t, c.db, "UPDATE members SET operator_stopped = 1, last_stop_seq = 7 WHERE name IN ('api','docs')")
	postAt := func(request string, offset time.Duration) {
		t.Helper()
		got, _, err := sendMessage(ctx, memberCall(c, "peer"), "", messageDraft{
			kind: kindNote, body: "@api @docs review", requestID: request,
		}, at.Add(offset))
		if err != nil || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", "stopped"}, {"docs", "stopped"}}) {
			t.Fatalf("stopped targets = %+v, %v", got, err)
		}
		if err := sendWakeNotice(ctx, c, id, at.Add(offset+wakeNoticeInterval)); err != nil {
			t.Fatal(err)
		}
	}
	postAt("first", 0)
	if err := recoverWakeReservations(ctx, c.db); err != nil {
		t.Fatal(err)
	}
	postAt("same-stop", 2*time.Minute)
	if len(host.prompts) != 1 || !strings.Contains(host.prompts[0].Message, "Wake to api: stopped") ||
		!strings.Contains(host.prompts[0].Message, "Wake to docs: stopped") {
		t.Fatalf("same stop sequence or independent targets = %+v", host.prompts)
	}
	applySQL(t, c.db, "UPDATE members SET last_stop_seq = 8 WHERE name = 'docs'")
	postAt("new-stop", 4*time.Minute)
	if len(host.prompts) != 2 || strings.Contains(host.prompts[1].Message, "Wake to api:") ||
		!strings.Contains(host.prompts[1].Message, "Wake to docs: stopped") ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'refused'") != 6 {
		t.Fatalf("new stop = %+v", host.prompts)
	}
	applySQL(t, c.db, "UPDATE members SET operator_stopped = 1, last_stop_seq = 7 WHERE name = 'lead'")
	if _, _, err := sendMessage(ctx, memberCall(c, "peer"), "", messageDraft{
		kind: kindNote, body: "@lead review", requestID: "lead",
	}, at.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(ctx, c, id, at.Add(7*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 3 || !strings.Contains(host.prompts[2].Message, "ext__swarm__read") ||
		strings.Contains(host.prompts[2].Message, "new mention") {
		t.Fatalf("lead needs to read its own missed notification: %+v", host.prompts)
	}
}

func testLostNoticeCoverage(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	ctx, at := t.Context(), time.Unix(500, 0)
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if p.SessionID == "sess-lead" {
			return contracts.SessionPromptResult{Disposition: "started"}, nil
		}
		return contracts.SessionPromptResult{}, errInterrupted
	}
	for i, text := range []string{"@api private", "@api review", "@docs review"} {
		if _, _, err := sendMessage(ctx, c, "", messageDraft{
			kind: kindNote, body: text, requestID: fmt.Sprint(i),
		}, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := read(ctx, memberCall(c, "api"), readInput{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sendMessage(ctx, memberCall(c, "api"), "", messageDraft{
		kind: kindDone, body: "private summary", requestID: "completed",
	}, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(ctx, c, id, at.Add(wakeNoticeInterval)); err != nil {
		t.Fatal(err)
	}
	notice := host.prompts[len(host.prompts)-1]
	if notice.SessionID != "sess-lead" || strings.Count(notice.Message, "Wake to api: lost") != 1 ||
		!strings.Contains(notice.Message, "feed #2, #3, recipient cursor at #4, api reported done at #5") ||
		!strings.Contains(
			notice.Message,
			"Wake to docs: lost (feed #4)",
		) || strings.Contains(notice.Message, "private") ||
		!strings.Contains(notice.Message, "unknown") ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'lost' AND notice_batched = 1") != 3 {
		t.Fatalf("lost notice = %+v", notice)
	}
}

func testLostNoticeAcrossCompletion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, first, followUpBy, want string
	}{
		{"peer follow-up", "@api review", "docs", "feed #2, #4, api reported done at #3"},
		{"lead reassignment", "@api review", roleLead, "feed #2, #4, api reported done at #3, assignment reopened"},
		{"completion before the only lost wake", "Note", roleLead, "feed #4"},
	} {
		t.Run("Should handle "+tc.name, func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api", "docs")
			ctx, at := t.Context(), time.Unix(500, 0)
			host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				if p.SessionID == "sess-api" {
					return contracts.SessionPromptResult{}, errInterrupted
				}
				return contracts.SessionPromptResult{Disposition: "started"}, nil
			}
			for i, step := range []struct {
				caller     call
				kind, body string
			}{
				{c, kindNote, tc.first},
				{memberCall(c, "api"), kindDone, "Reviewed"},
				{memberCall(c, tc.followUpBy), kindNote, "@api follow-up"},
			} {
				if _, _, err := sendMessage(ctx, step.caller, "", messageDraft{
					kind: step.kind, body: step.body, requestID: fmt.Sprint(i),
				}, at); err != nil {
					t.Fatal(err)
				}
			}
			if err := sendWakeNotice(ctx, c, id, at.Add(wakeNoticeInterval)); err != nil {
				t.Fatal(err)
			}
			notice := host.prompts[len(host.prompts)-1]
			if notice.SessionID != "sess-lead" ||
				!strings.Contains(notice.Message, "Wake to api: lost ("+tc.want+")") {
				t.Fatalf("lost notice = %+v", notice)
			}
		})
	}
}

func testLeadResumePointer(t *testing.T) {
	t.Parallel()
	for _, advance := range []bool{true, false} {
		t.Run(fmt.Sprintf("Should reconcile after advance=%t", advance), func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api")
			ctx := t.Context()
			if _, err := pause(ctx, c, controlInput{}); err != nil {
				t.Fatal(err)
			}
			got := requirePost(t, memberCall(c, "api"), postInput{Text: "@lead ready", RequestID: "paused"})
			resumed, err := resume(ctx, c, controlInput{})
			if err != nil || resumed.HeldWakes != 0 || len(host.prompts) != 0 ||
				!strings.Contains(resumed.Next, fmt.Sprintf("#%d", got.Seq)) ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'pending' AND attempt = 0") != 1 {
				t.Fatalf("lead resumed with %+v, %v, prompts = %+v", resumed, err, host.prompts)
			}
			if _, err := read(ctx, c, readInput{Advance: &advance}); err != nil {
				t.Fatal(err)
			}
			c.invocation = ""
			if err := recoverAbandonedWakes(ctx, c, id, nil); err != nil {
				t.Fatal(err)
			}
			if advance {
				if len(host.prompts) != 0 ||
					number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed'") != 1 {
					t.Fatalf("read lead wake replayed: %+v", host.prompts)
				}
			} else if len(host.prompts) != 1 || host.prompts[0].SessionID != "sess-lead" ||
				!slices.Equal(host.prompts[0].RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) {
				t.Fatalf("unread lead wake was not recovered: %+v", host.prompts)
			}
		})
	}
}

func testConcurrentOperatorStop(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "peer")
	applySQL(t, c.db, "UPDATE members SET operator_stopped = 1, last_stop_seq = 3 WHERE name = 'api'")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		applySQL(t, c.db, "UPDATE members SET last_stop_seq = 4 WHERE name = 'api'")
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "older"}, nil
	}
	requirePost(t, c, postInput{Text: "@api resume", RequestID: "lead"})
	if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
		t.Fatal(err)
	}
	got := requirePost(t, memberCall(c, "peer"), postInput{Text: "@api review", RequestID: "peer"})
	if len(host.prompts) != 1 || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", wakeRefusalStopped}}) {
		t.Fatalf("older admission released a newer stop: %+v, prompts = %+v", got, host.prompts)
	}
}

func testPauseCancelFenceRace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, id, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: contracts.DispositionQueued, QueueEntryID: "q-pause"}, nil
	}
	requirePost(t, c, postInput{Text: "@api Check while busy", RequestID: "queued-before-pause"})

	// Snapshot the admitted wake before pause marks pause_cancel, mirroring a concurrent
	// reconcileOpenRoster -> refreshWakeStatuses pass that has no controls lock.
	staleRows, err := wakesToCheck(ctx, c.db, id, "sess-api")
	if err != nil || len(staleRows) != 1 || staleRows[0].lastError != "" {
		t.Fatalf("stale wakes = %+v, %v", staleRows, err)
	}
	staleWake := staleRows[0]

	// Run a real pause whose cancelInput hook triggers the stale refreshWakeStatus right
	// after the daemon cancels the queued entry, before holdCanceledWake runs.
	var staleErr error
	staleHost := &testHost{
		onPromptStatus: func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			return contracts.SessionPromptStatusResult{State: promptStateCanceled, QueueEntryID: "q-pause"}, nil
		},
	}
	staleCall := c
	staleCall.host = staleHost
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "q-pause"}, nil
	}
	host.onRequest = func(method sdk.HostAPIMethod, _ any, _ any) (bool, error) {
		if method != cancelInputMethod {
			return false, nil
		}
		staleErr = refreshWakeStatus(ctx, staleCall, staleWake)
		return true, nil
	}

	paused, err := pause(ctx, c, controlInput{})
	if err != nil || staleErr != nil || paused.State != statePaused || paused.HeldWakes != 1 {
		t.Fatalf("pause = %+v, err = %v, staleErr = %v, want paused with 1 held wake", paused, err, staleErr)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'held' AND send_epoch = 1") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'api' AND outstanding_wake_id IS NOT NULL") != 1 {
		t.Fatal("stale refreshWakeStatus clobbered the paused wake before holdCanceledWake ran")
	}

	// Also verify a stale sending -> admitted (queued) settlement cannot wipe pause_cancel.
	sendingWake := staleWake
	sendingWake.state = promptSending
	applySQL(
		t,
		c.db,
		"UPDATE outbox SET state = 'sending', last_error = ?, idempotency_key = ?, attempt = ? WHERE id = ?",
		pauseCancelPending,
		sendingWake.key,
		sendingWake.attempt,
		sendingWake.id,
	)
	updated, err := settleWake(ctx, c.db, sendingWake, wakeSettlement{
		state: promptAdmitted, disposition: promptStateQueued, queueID: "q-pause",
	})
	if err != nil || !updated {
		t.Fatalf("settleWake(sending->admitted) = (%v, %v)", updated, err)
	}
	var lastError string
	if err := c.db.QueryRowContext(ctx, "SELECT COALESCE(last_error, '') FROM outbox WHERE id = ?", sendingWake.id).
		Scan(&lastError); err != nil || lastError != pauseCancelPending {
		t.Fatalf("outbox last_error = %q, %v, want %q preserved", lastError, err, pauseCancelPending)
	}
}

func testAddressedPointer(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	api := memberCall(c, "api")
	if _, err := read(t.Context(), api, readInput{}); err != nil {
		t.Fatal(err)
	}
	progress := requirePost(t, memberCall(c, "docs"), postInput{Text: "Progress only", RequestID: "context"})
	addressed := requirePost(t, c, postInput{Text: "@api Check the parser", RequestID: "check"})
	want := fmt.Sprintf("New messages from #%d (from: docs). #%d (from: lead) addresses you. Read them",
		progress.Seq, addressed.Seq)
	if len(host.prompts) != 1 || !strings.Contains(host.prompts[0].Message, want) {
		t.Fatalf("pointer = %+v, want %q", host.prompts, want)
	}

	// A report without a mention addresses the lead. A later mention must not change the retry text.
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{}, hostFailure(daemonDraining, "")
	}
	if _, err := done(t.Context(), api, doneInput{Summary: "Parser checked", RequestID: "report"}); err != nil {
		t.Fatal(err)
	}
	requirePost(t, memberCall(c, "docs"), postInput{Text: "@lead Which format?", RequestID: "question"})
	host.onPrompt = nil
	if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
		t.Fatal(err)
	}
	report, retry := host.prompts[1], host.prompts[len(host.prompts)-1]
	if len(host.prompts) < 3 || retry.IdempotencyKey != report.IdempotencyKey || retry.Message != report.Message {
		t.Fatalf("report retry = %+v, want the text of %+v", retry, report)
	}
}

func testDaemonUnavailableWake(t *testing.T) {
	t.Parallel()
	for _, code := range []string{daemonStarting, daemonDraining} {
		t.Run("Should defer on "+code, func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t, "api")
			host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, hostFailure(code, "")
			}
			got := requirePost(t, c, postInput{Text: "@api Work", RequestID: "deferred"})
			if len(host.prompts) != 1 || !slices.Equal(got.NotWoken, []wakeOutcome{{"api", code}}) {
				t.Fatalf("post while unavailable = %+v, prompts = %+v", got, host.prompts)
			}
			for range maxWakeAttempts {
				if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
					t.Fatal(err)
				}
			}
			if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'pending' AND attempt = 0") != 1 {
				t.Fatal("refusals before admission used up the wake attempts")
			}
			host.onPrompt = nil
			if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
				t.Fatal(err)
			}
			last := host.prompts[len(host.prompts)-1]
			if !host.admitted[last.IdempotencyKey] || last.RequireSenderReservation || last.InvocationID != "" ||
				last.IdempotencyKey != host.prompts[0].IdempotencyKey || last.Message != host.prompts[0].Message ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'admitted'") != 1 {
				t.Fatalf("wake after the daemon opened = %+v, admitted = %v", last, host.admitted)
			}
		})
	}
}

func testReadDuringDeferredWake(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{}, hostFailure(daemonStarting, "")
	}
	requirePost(t, c, postInput{Text: "@api Work", RequestID: "deferred"})
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
			t.Error(err)
		}
		return contracts.SessionPromptResult{}, hostFailure(daemonStarting, "")
	}
	if err := recoverAbandonedWakes(t.Context(), c, id, nil); err != nil {
		t.Fatal(err)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'consumed'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL") != 0 {
		t.Fatal("the deferred wake stayed pending after the member read the feed")
	}
}

func testUpgradedWakeText(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	if _, err := read(t.Context(), memberCall(c, "api"), readInput{}); err != nil {
		t.Fatal(err)
	}
	progress := requirePost(t, memberCall(c, "docs"), postInput{Text: "Progress only", RequestID: "context"})
	reserved := fmt.Sprintf("[swarm %s] New messages from #%d (from: docs). Read them with ext__swarm__read.",
		id, progress.Seq)
	host.onPrompt = func(in contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if in.Message != reserved {
			return contracts.SessionPromptResult{}, hostFailure(wakeIdentityConflict, "")
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReservationRetryable: true}, nil
	}
	got := requirePost(t, c, postInput{Text: "@api Check the parser", RequestID: "check"})
	if !slices.Equal(got.Woken, []string{"api"}) || len(host.prompts) != 2 ||
		host.prompts[0].IdempotencyKey != host.prompts[1].IdempotencyKey {
		t.Fatalf("upgraded wake = %+v, prompts = %+v", got, host.prompts)
	}
}

func testRunningWakeStatus(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	host.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{
			Disposition: contracts.DispositionQueued, TurnID: "busy", QueueEntryID: "entry",
		}, nil
	}
	requirePost(t, c, postInput{Text: "@api Work", RequestID: "queued"})
	wakeState := func() string {
		t.Helper()
		if err := refreshWakeStatuses(t.Context(), c, id, ""); err != nil {
			t.Fatal(err)
		}
		roster, err := readStatus(t.Context(), c.db, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range roster.Members {
			if member.Name == "api" {
				return member.Wake
			}
		}
		return ""
	}
	current := contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "entry"}
	host.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return current, nil
	}
	if got := wakeState(); got != promptStateQueued {
		t.Fatalf("waiting wake = %q, want queued", got)
	}
	current = contracts.SessionPromptStatusResult{State: turnStateRunning, QueueEntryID: "entry", TurnID: "next"}
	if got := wakeState(); got != promptAdmitted {
		t.Fatalf("running wake = %q, want admitted", got)
	}
}

func testRestartWake(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	requirePost(t, c, postInput{Text: "@stream old", RequestID: "old"})
	key := h.prompts[1].IdempotencyKey
	applySQL(t, c.db, "UPDATE outbox SET state='pending',origin='extension',turn_id=NULL WHERE idempotency_key=?", key)
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	switched, resume := make(chan struct{}), make(chan struct{})
	proceed := sync.OnceFunc(func() { close(resume) })
	defer proceed()
	h.onPrompt = func(params contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if params.IdempotencyKey == key {
			close(started)
			<-release
			return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "old-entry"}, nil
		}
		return contracts.SessionPromptResult{Disposition: "started"}, nil
	}
	h.onPromptStatus = func(params contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if params.IdempotencyKey == key {
			if params.SessionID != "sess-stream" {
				t.Errorf("old key used on %s", params.SessionID)
			}
			return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "old-entry"}, nil
		}
		return contracts.SessionPromptStatusResult{State: promptStateCompleted}, nil
	}
	var withdrew bool
	h.onRequest = func(method sdk.HostAPIMethod, args, _ any) (bool, error) {
		if method == cancelInputMethod {
			target := args.(contracts.SessionInputTargetParams)
			withdrew = target.SessionID == "sess-stream" && target.QueueEntryID == "old-entry"
		}
		if method == sdk.HostAPIMethodSessionsArchive {
			close(switched)
			<-resume
		}
		return true, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	wakes, restarts, posts := make(chan error, 1), make(chan error, 1), make(chan error, 1)
	go func() { wakes <- recoverAbandonedWakes(ctx, c, id, nil) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { _, err := p.restart(ctx, c, in); restarts <- err }()
	waitForSwarmLock(t, &c.db.controls, id, 2)
	unblock()
	if err := <-wakes; err != nil {
		t.Fatal(err)
	}
	select {
	case <-switched:
	case err := <-restarts:
		t.Fatalf("restart ended before archive: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { _, err := post(ctx, c, postInput{Text: "@stream new", RequestID: "new"}); posts <- err }()
	waitForSwarmLock(t, &c.db.gates, id, 2)
	proceed()
	if err := errors.Join(<-restarts, <-posts); err != nil {
		t.Fatal(err)
	}
	if !withdrew || len(h.prompts) != 5 || !strings.Contains(h.prompts[3].Message, "You continue as stream") ||
		h.prompts[4].SessionID != "sess-stream#1" || number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE idempotency_key=? AND state='canceled'", key) != 1 {
		t.Fatalf("delivery = %+v", h.prompts)
	}
}

func testRestartStops(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	applySQL(
		t,
		c.db,
		"INSERT INTO members(swarm_id,name,kind,state,session_id) SELECT id,'peer','member','live','sess-peer' FROM swarms",
	)
	for i, session := range []string{"sess-stream", "sess-stream#1"} {
		lead := snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)
		api := snapshot(id, session, roleMember, strings.TrimPrefix(session, "sess-"), activityFailed)
		api.StopSeq = 1
		setReconcileCatalog(t, h.testHost, lead, api)
		applySQL(t, c.db, "UPDATE members SET activity='failed', last_stop_seq=1 WHERE name='stream'")
		s, err := status(t.Context(), c, statusInput{})
		if err != nil {
			t.Fatal(err)
		}
		rows := needRows(&s)
		if len(rows) != 1 || rows[0].Code != needStopped {
			t.Fatalf("alerts = %+v", rows)
		}
		if i == 0 {
			if _, err := dismissNeed(
				t.Context(),
				operatorCall(c, lead.ID),
				dismissNeedInput{needOccurrence: s.occurrence(&rows[0])},
			); err != nil {
				t.Fatal(err)
			}
		}
		applySQL(t, c.db, "UPDATE members SET operator_stopped=1,activity='stopped' WHERE name='stream'")
		requirePost(t, memberCall(c, "peer"), postInput{Text: "@stream resume", RequestID: session})
		if i == 0 {
			requireRestart(t, p, c, in)
		}
	}
	if number(
		t,
		c.db,
		"SELECT COUNT(*) FROM provider_notice_events WHERE event_key IN ('stop:stream:1','stop:stream:r1:1')",
	) != 2 {
		t.Fatal("the previous session hid a new stop")
	}
}

func TestRestartControlOrder(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"stop", "retire"} {
		t.Run("Should serialize "+operation+" behind wake delivery [UT-012]", func(t *testing.T) {
			t.Parallel()
			_, c, h, in := restartFixture(t, checkoutShared)
			id := h.creates[0].Annotation.Key
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			release, err := c.db.controls.lock(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			unlock := sync.OnceFunc(release)
			defer unlock()
			result := make(chan error, 1)
			go func() {
				target := memberInput{Name: in.Name}
				if operation == "stop" {
					_, err := stopMember(ctx, c, target)
					result <- err
					return
				}
				_, err := retire(ctx, c, retireInput{memberInput: target})
				result <- err
			}()
			waitForSwarmLock(t, &c.db.controls, id, 2)
			gate, ok := c.db.gates.tryLock(id)
			if !ok {
				t.Fatal("control acquired lifecycle first")
			}
			gate()
			unlock()
			if err := <-result; err != nil {
				t.Fatal(err)
			}
		})
	}
}
