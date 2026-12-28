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
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// The swarm store owns durable state and notices. Use real SQLite and the
// existing Host API fake to inject complete and incomplete session snapshots.
func TestReconcileSwarm(t *testing.T) {
	t.Parallel()
	t.Run("Should archive only unknown restart children and preserve their checkout", testRestartOrphans)
	t.Run("Should count password requests and respect a stop from a session", func(t *testing.T) {
		t.Parallel()
		p, c, id, host := reconciliationFixture(t)
		addLiveReconcileMember(t, c, id)
		lead := snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)
		member := snapshot(id, "sess-api", roleMember, "api", activityIdle)
		member.Pending.Credentials = 2
		read := func() statusResult {
			t.Helper()
			setReconcileCatalog(t, host, lead, member)
			requireReconciliation(t, p, c, time.Now())
			r, err := status(t.Context(), c, statusInput{SwarmID: id})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		if got := read().Counts.NeedsOperator; got != 2 {
			t.Fatalf("password requests = %d", got)
		}
		member.AttentionAcknowledged = true
		if got := read().Counts.NeedsOperator; got != 0 {
			t.Fatalf("seen password requests = %d", got)
		}
		member.Pending.Credentials = 0
		member.AttentionAcknowledged = false
		member.Activity, member.StoppedBy, member.StopSeq = activityStopped, callerSession, 1
		lead.Activity, lead.StoppedBy, lead.StopSeq = activityStopped, callerSession, 1
		r := read()
		if r.State != statePaused || r.PauseCause != pauseOperatorStopped || r.Counts.NeedsOperator != 0 {
			t.Fatalf("session stop = %+v", r)
		}
	})
	t.Run("Should release only the lead stop on resume and keep the host stop guard", testResumeLeadWake)
	t.Run("Should latch an operator stop and preserve the roster through lead archive and unarchive", testReconcileLead)
	t.Run(
		"Should preserve members until an operator confirms finish after the lead leaves the catalog",
		testMissingLead,
	)
	t.Run("Should let a post commit while reconciliation reads usage from the host", testReconcileHostDoesNotFencePost)
	t.Run("Should ignore an extension stop and retire externally archived members", testReconcileMember)
	t.Run("Should recover or expire journal entries and repair orphan annotations", testReconcileJournal)
	t.Run("Should remove only an orphan checkout with a distinct landing checkout", testReconcileOrphanCheckout)
	t.Run("Should adopt a matching child with a durable first prompt", testReconcileAdopt)
	t.Run("Should clean up a shared child after its create reply was lost", testReconcileSharedAdd)
	t.Run("Should retry a helper cascade after an external member retirement", testReconcileExternalCascade)
	t.Run("Should settle an expired owned checkout without forcing removal", testReconcileExpiredCheckout)
	t.Run("Should resume a partially completed finish without repeating the stop", testReconcileFinishSaga)
	t.Run("Should preserve the roster when the annotated catalog is incomplete", testReconcileIncomplete)
	t.Run("Should reject archived leads regardless of pause cause and discard superseded samples", testReconcileEpoch)
	t.Run("Should checkpoint backfilled usage and invalidate a stale complete sample", testFinishedUsageRecovery)
	t.Run("Should keep the live finish cost as an estimate before backfill", testFinishUsageEstimate)
	t.Run("Should refresh only the swarms that a notice or a participant changed", testScopedBackgroundRefresh)
}

func testFinishUsageEstimate(t *testing.T) {
	t.Parallel()
	_, c, _, host := reconciliationFixture(t)
	host.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
			Complete: true, Sessions: []contracts.SessionUsageRow{{
				SessionID: c.caller.SessionID,
				Usage: contracts.SessionUsage{
					TotalTokens: new(int64(30)), TotalCost: new(0.01), CostCurrency: "USD",
				},
			}},
		}
		return true, nil
	}
	if _, err := finish(t.Context(), c, finishInput{Summary: "Finished the work."}); err != nil {
		t.Fatal(err)
	}
	got, err := status(t.Context(), c, statusInput{})
	if err != nil || got.Usage.Complete || got.Usage.TotalTokens != 30 ||
		!estimatedCent(&got.Usage) {
		t.Fatalf("finished usage before backfill = %+v, %v", got.Usage, err)
	}
}

func estimatedCent(u *usage) bool {
	return u.cost == 0.01 && u.costCurrency == "USD" && u.costEstimate
}

func testReconcileEpoch(t *testing.T) {
	t.Parallel()
	_, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	if _, err := pause(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	lead.Archived = true
	setReconcileCatalog(t, host, lead)
	_, err := resume(t.Context(), c, controlInput{})
	wantCode(t, err, "swarm_state")
	checks, err := loadSwarmChecks(t.Context(), c.db, id)
	if err != nil || len(checks) != 1 {
		t.Fatalf("reconcile sample = %v, %v", checks, err)
	}
	current := lead
	current.Archived = false
	setReconcileCatalog(t, host, current)
	if _, err := resume(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	if err := reconcileSwarmState(t.Context(), c, &checks[0], lead, usageCheck{}, nil); err != nil ||
		!checks[0].stale || number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE state = 'open'") != 1 {
		t.Fatalf("stale archive sample paused a resumed swarm: %v", err)
	}
}

func testFinishedUsageRecovery(t *testing.T) {
	t.Parallel()
	_, c, id, h := reconciliationFixture(t)
	sample := usageCheck{totalTokens: 30, complete: true, cost: 0.01, costCurrency: "USD", costEstimate: true,
		reported: map[string]contracts.SessionUsage{"sess-lead": {}}}
	if err := storeUsageSample(t.Context(), c.db, id, sample, nil, false); err != nil {
		t.Fatal(err)
	}
	stale := sample
	stale.started = time.Now().Add(-time.Hour)
	stale.totalTokens = 10
	if err := storeUsageSample(t.Context(), c.db, id, stale, nil, false); err != nil {
		t.Fatal(err)
	}
	if got, err := status(t.Context(), c, statusInput{}); err != nil || got.Usage.TotalTokens != 30 {
		t.Fatalf("superseded host sample replaced saved usage: %+v, %v", got.Usage, err)
	}
	applySQL(t, c.db, "UPDATE swarms SET state = 'finished', finished_at = '2030-01-01T00:00:00.000Z' WHERE id = ?", id)
	at := time.Unix(500, 0)
	h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsUsageSummary {
			return true, errInterrupted
		}
		return false, nil
	}
	if err := backfillFinishedUsage(t.Context(), c, at); err != nil {
		t.Fatal(err)
	}
	got, err := status(t.Context(), c, statusInput{})
	if err != nil || got.Usage.Complete || got.Usage.TotalTokens != 30 ||
		number(t, c.db, "SELECT usage_finalized FROM swarms") != 0 {
		t.Fatalf("failed final sample = %+v, %v", got.Usage, err)
	}
	if !estimatedCent(&got.Usage) {
		t.Fatalf("partial sample hid its available cost: %+v", got.Usage)
	}
	h.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		params := in.(contracts.SessionsUsageSummaryParams)
		if len(params.Windows) != 1 || params.Windows[0].SessionID != "sess-lead" ||
			params.Windows[0].To != "2030-01-01T00:00:00Z" || params.Windows[0].From == "" {
			t.Fatalf("history requested unbounded lifetime usage: %+v", params)
		}
		return true, nil
	}
	if err := backfillFinishedUsage(t.Context(), c, at.Add(reconcileInterval)); err != nil {
		t.Fatal(err)
	}
	if number(t, c.db, "SELECT usage_finalized FROM swarms") != 0 {
		t.Fatal("missing historical receipt prevented a later retry")
	}
	samples := 0
	h.onRequest = func(_ sdk.HostAPIMethod, _, _ any) (bool, error) {
		samples++
		return true, nil
	}
	if err := backfillFinishedUsage(t.Context(), c, at.Add(3*reconcileInterval-time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if samples != 0 {
		t.Fatalf("incomplete history was sampled %d times before its retry was due", samples)
	}
	h.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
			Complete: true, Sessions: []contracts.SessionUsageRow{
				{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(40))}},
			},
		}
		return true, nil
	}
	if err := backfillFinishedUsage(t.Context(), c, at.Add(3*reconcileInterval)); err != nil {
		t.Fatal(err)
	}
	got, err = status(t.Context(), c, statusInput{})
	if err != nil || !got.Usage.Complete || got.Usage.TotalTokens != 40 ||
		number(t, c.db, "SELECT usage_finalized FROM swarms") != 1 {
		t.Fatalf("recovered final usage = %+v, %v", got.Usage, err)
	}
	if !estimatedCent(&got.Usage) {
		t.Fatalf("bounded usage erased its estimated cost: %+v", got.Usage)
	}
	source, err := newPanelRefresh().loadSource(t.Context(), c, id)
	if usage := source.usage["sess-lead"]; err != nil || source.status.Usage.TotalTokens != 40 ||
		usage.TotalTokens == nil || *usage.TotalTokens != 40 {
		t.Fatalf("finished panel usage = %+v, %v", source, err)
	}
}

func reconciliationFixture(t *testing.T) (*provider, call, string, *testHost) {
	t.Helper()
	p, c, host := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	p.stores = &stores{opened: map[string]*swarmStore{c.workspace: c.db}}
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		return method == sdk.HostAPIMethodSessionsEvents, nil
	}
	return p, c, id, host
}

func snapshot(id, session, kind, name, activity string) contracts.AnnotatedSessionSummary {
	return contracts.AnnotatedSessionSummary{
		ID: session, Activity: activity,
		Annotation: contracts.SessionAnnotationPayload{Namespace: Name, Key: id, Name: name, Kind: kind},
	}
}

func setReconcileCatalog(t *testing.T, host *testHost, rows ...contracts.AnnotatedSessionSummary) {
	t.Helper()
	host.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		if q.Archive != "include" || q.Annotation == nil || q.Annotation.Namespace != Name {
			t.Errorf("list scope = %#v", q)
		}
		return contracts.SessionsAnnotatedListResult{Sessions: rows, Complete: true}, nil
	}
}

func requireReconciliation(t *testing.T, p *provider, c call, now time.Time) {
	t.Helper()
	if err := p.reconcileWorkspace(t.Context(), c.workspace, c.host, now, nil); err != nil {
		t.Fatal(err)
	}
}

func testReconcileLead(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "working")
	lead.StoppedBy, lead.StopSeq = "daemon", 2
	member := snapshot(id, "sess-api", roleMember, "api", "idle")
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, lead, member)
	frame := sdk.SessionChangedNotification{
		WorkspaceID: c.workspace, SessionID: lead.ID, Annotation: lead.Annotation, StoppedBy: "human", StopSeq: 1,
	}
	if err := p.reconcileWorkspace(t.Context(), c.workspace, host, time.Now(), &frame); err != nil {
		t.Fatal(err)
	}
	got, err := readStatus(t.Context(), c.db, id)
	if err != nil || got.State != statePaused || got.PauseCause != "operator_stopped" || len(host.prompts) != 0 {
		t.Fatalf("reconciled state = %+v, %v; prompts = %+v", got, err, host.prompts)
	}
	if _, err := resume(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requireReconciliation(t, p, c, time.Now())
	assertReconcileState(t, c.db, id, stateOpen)
	lead.Archived = true
	setReconcileCatalog(t, host, lead, member)
	requireReconciliation(t, p, c, time.Now())
	got, err = readStatus(t.Context(), c.db, id)
	if err != nil || got.State != statePaused || got.PauseCause != leadArchivedCause || len(host.retired) != 0 {
		t.Fatalf("lead archive = %+v, %v, host calls = %v", got, err, host.retired)
	}
	_, err = resume(t.Context(), c, controlInput{})
	wantCode(t, err, codeSwarmState)
	lead.Archived = false
	setReconcileCatalog(t, host, lead, member)
	if _, err := resume(t.Context(), c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	assertReconcileState(t, c.db, id, stateOpen)
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'live'") != 2 || len(host.retired) != 0 {
		t.Fatalf("unarchive changed roster: host calls %v", host.retired)
	}
}

func testMissingLead(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host)
	now := time.Now()
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(time.Minute))
	got, err := readStatus(t.Context(), c.db, id)
	if err != nil || got.State != statePaused || got.PauseCause != "lead_unavailable" || len(host.retired) != 0 {
		t.Fatalf("missing lead reconciliation = %+v, %v; lifecycle calls = %v", got, err, host.retired)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'live'") < 1 {
		t.Fatal("the missing lead retired the roster")
	}
	frame := sdk.SessionChangedNotification{
		WorkspaceID: c.workspace, SessionID: "sess-lead", Deleted: true,
		Annotation: snapshot(id, "sess-lead", roleLead, roleLead, "idle").Annotation,
	}
	if err := p.reconcileWorkspace(t.Context(), c.workspace, host, now, &frame); err != nil {
		t.Fatal(err)
	}
	assertReconcileState(t, c.db, id, statePaused)
	if len(host.retired) != 0 {
		t.Fatalf("lead deletion retired members: %v", host.retired)
	}
	operator := c
	operator.caller = sdk.ToolCaller{Kind: callerHuman}
	control := controlInput{SwarmID: id}
	if _, err := finish(
		t.Context(),
		operator,
		finishInput{controlInput: control, Summary: "Lead deleted."},
	); err != nil {
		t.Fatal(err)
	}
	assertReconcileState(t, c.db, id, stateFinished)
}

func testReconcileHostDoesNotFencePost(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"))
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		close(started)
		<-release
		return true, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.reconcileWorkspace(ctx, c.workspace, host, time.Now(), nil) }()
	defer func() {
		unblock()
		if err := <-done; err != nil {
			t.Errorf("reconciliation did not finish: %v", err)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	got, err := post(ctx, c, postInput{Text: "Posted during reconciliation", RequestID: "during-reconcile"})
	if err != nil || got.Seq == 0 {
		t.Fatalf("post blocked behind background host I/O: %+v, %v", got, err)
	}
}

func testReconcileMember(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "stopped")
	lead.StoppedBy, lead.StopSeq = "extension:swarm", 1
	member := snapshot(id, "sess-api", roleMember, "api", "failed")
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, lead, member)
	now := time.Now()
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(time.Minute))
	if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE kind = 'error'") != 1 || len(host.prompts) != 1 {
		t.Fatalf("member failure should produce one message and notice: %+v", host.prompts)
	}
	assertReconcileState(t, c.db, id, stateOpen)

	member.Activity, member.StoppedBy, member.StopSeq = "idle", "human", 1
	setReconcileCatalog(t, host, lead, member)
	requireReconciliation(t, p, c, now.Add(2*time.Minute))
	if number(t, c.db, "SELECT operator_stopped FROM members WHERE name = 'api'") != 1 {
		t.Fatal("operator stop did not latch after the member returned to idle")
	}
	member.Archived = true
	setReconcileCatalog(t, host, lead, member)
	requireReconciliation(t, p, c, now.Add(3*time.Minute))
	member.Archived = false
	setReconcileCatalog(t, host, lead, member)
	requireReconciliation(t, p, c, now.Add(4*time.Minute))
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'api' AND state = 'retired'") != 1 {
		t.Fatal("unarchiving a retired member returned it to the roster")
	}
}

func testReconcileJournal(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	now := time.Now()
	applySQL(t, c.db, "DELETE FROM members WHERE swarm_id = ?", id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'starting' WHERE id = ?", id)
	delete(host.annotations, "sess-lead")
	orphan := snapshot("sw_orphan", "sess-orphan", roleLead, roleLead, "working")
	host.annotations[orphan.ID] = orphan.Annotation
	setReconcileCatalog(t, host, orphan)
	requireReconciliation(t, p, c, now)
	assertReconcileState(t, c.db, id, stateOpen)
	if host.annotations["sess-lead"].Key != id || host.annotations[orphan.ID].Key != "" ||
		slices.Contains(host.retired, sdk.HostAPIMethodSessionsStop) {
		t.Fatalf("lead repair wrote unexpected annotations or lifecycle calls: %v %v", host.annotations, host.retired)
	}
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	orphanMember := snapshot(id, "sess-orphan-member", roleMember, "orphan", "idle")
	orphanMember.CreatedByExtension = true
	setReconcileCatalog(t, host, lead, orphanMember)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, added_by, request_id, request_json)
		VALUES (?, 'missing', 'member', 'adding', 'lead', 'missing', '{}')`, id)
	requireReconciliation(t, p, c, now)
	setReconcileCatalog(t, host, lead)
	requireReconciliation(t, p, c, now.Add(time.Minute))
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'add_failed'") != 1 ||
		len(host.prompts) != 1 || !slices.Contains(host.retired, sdk.HostAPIMethodSessionsArchive) {
		t.Fatalf("could not recover missing add or retire orphan: %v %v", host.prompts, host.retired)
	}
}

func testReconcileOrphanCheckout(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	lead.WorktreeID = "wt-lead"
	owned := snapshot(id, "sess-orphan", roleMember, "orphan", "idle")
	owned.CreatedByExtension, owned.ParentSessionID, owned.WorktreeID = true, lead.ID, "wt-owned"
	shared := snapshot(id, "sess-shared", roleMember, "shared", "idle")
	shared.CreatedByExtension, shared.ParentSessionID, shared.WorktreeID = true, lead.ID, lead.WorktreeID
	setReconcileCatalog(t, host, lead, owned, shared)
	var removals []contracts.WorktreesRemoveParams
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method != sdk.HostAPIMethodWorktreesRemove {
			return false, nil
		}
		removals = append(removals, in.(contracts.WorktreesRemoveParams))
		if len(removals) == 1 {
			return true, errInterrupted
		}
		out.(*contracts.WorktreesRemoveResult).Removed = true
		return true, nil
	}
	if err := p.reconcileWorkspace(t.Context(), c.workspace, host, time.Now()); !errors.Is(err, errInterrupted) {
		t.Fatalf("orphan checkout failure = %v", err)
	}
	owned.Archived = true
	setReconcileCatalog(t, host, lead, owned, shared)
	requireReconciliation(t, p, c, time.Now())
	if len(removals) != 2 ||
		number(t, c.db, "SELECT COUNT(*) FROM orphan_checkout_cleanup WHERE disposition = 'removed'") != 1 ||
		removals[0].WorkspaceID != c.workspace ||
		removals[0].WorktreeID != owned.WorktreeID ||
		removals[0].LandedIn == nil ||
		removals[0].LandedIn.SessionID != lead.ID {
		t.Fatalf("orphan checkout removals = %+v", removals)
	}
	applySQL(t, c.db, `INSERT INTO orphan_checkout_cleanup (session_id, workspace_id, worktree_id, landing_session_id)
		VALUES ('sess-no-longer-visible', ?, 'wt-keep', ?)`, c.workspace, lead.ID)
	requireReconciliation(t, p, c, time.Now())
	if len(removals) != 2 || number(t, c.db, `SELECT COUNT(*) FROM orphan_checkout_cleanup
		WHERE session_id = 'sess-no-longer-visible' AND disposition = 'ownership_unverified'`) != 1 {
		t.Fatal("an absent catalog member did not receive a safe checkout disposition")
	}
}

func testReconcileIncomplete(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	host.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		return contracts.SessionsAnnotatedListResult{Complete: false}, nil
	}
	err := p.reconcileWorkspace(t.Context(), c.workspace, host, time.Now(), nil)
	if err == nil || len(host.retired) != 0 ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'live'") != 2 {
		t.Fatalf("incomplete catalog applied changes: %v, requests: %v", err, host.retired)
	}
	assertReconcileState(t, c.db, id, stateOpen)
}

func addLiveReconcileMember(t *testing.T, c call, id string) {
	t.Helper()
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 'api', 'member', 'live', 'sess-api')`, id)
}

func assertReconcileState(t *testing.T, db *swarmStore, id, want string) {
	t.Helper()
	r, err := readStatus(t.Context(), db, id)
	if err != nil || r.State != want {
		t.Fatalf("swarm state = %q, %v, want %q", r.State, err, want)
	}
}

func TestReconcileStall(t *testing.T) {
	t.Parallel()
	t.Run("Should notify once and flag a second quiet interval across restarts", testReconcileStall)
	t.Run("Should not repeat the reminder until a member makes progress", testStallNoticeProgress)
	t.Run("Should report a silent member once for each instruction", testSilentMember)
	t.Run("Should recover an interrupted Antigravity plan once before the first member", testAgyPlanRecovery)
	t.Run("Should retry the warning lookup before the normal reminder", testAgyPlanLookupRetry)
	t.Run("Should discard delayed setup reminders after progress", testAgyPlanReminderScope)
}

const agyWarningText = "\n⚠ Request contains an invalid argument.\n"

type agyWarningHost struct {
	sessionHost
	text       string
	queries    []contracts.SessionEventsParams
	firstError error
	deadline   time.Time
}

func (h *agyWarningHost) Request(ctx context.Context, method sdk.HostAPIMethod, args, out any) error {
	if q, ok := args.(contracts.SessionEventsParams); ok && method == sdk.HostAPIMethodSessionsEvents &&
		q.Type == "agent_message" {
		h.queries = append(h.queries, q)
		if len(h.queries) == 1 {
			h.deadline, _ = ctx.Deadline()
			if h.firstError != nil {
				return h.firstError
			}
		}
		*out.(*[]contracts.SessionEvent) = []contracts.SessionEvent{{
			Type: q.Type, TurnID: q.TurnID, Data: map[string]any{"text": h.text},
		}}
		return nil
	}
	return h.sessionHost.Request(ctx, method, args, out)
}

func testAgyPlanReminderScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		member, failed bool
	}{
		{"Should detect a newer lead turn", false, false},
		{"Should detect a new member", true, false},
		{"Should not retry a failed batch after a new lead turn", false, true},
		{"Should not retry a failed batch after a member joins", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, id, host := reconciliationFixture(t)
			lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
			lead.Runtime.Effective = &contracts.RuntimeSelectionPayload{Provider: "agy"}
			lead.Turn = &contracts.ExtensionSessionTurn{ID: "interrupted", State: "completed"}
			setReconcileCatalog(t, host, lead)
			c.host = &agyWarningHost{sessionHost: host, text: agyWarningText}
			now := time.Now()
			if tc.failed {
				host.failPrompt = true
				if err := p.reconcileWorkspace(t.Context(), c.workspace, c.host, now); !errors.Is(err, errInterrupted) {
					t.Fatalf("admission error = %v", err)
				}
			} else {
				applySQL(
					t,
					c.db,
					"UPDATE swarms SET wake_notice_due_ms = ? WHERE id = ?",
					now.Add(time.Minute).UnixMilli(),
					id,
				)
				requireReconciliation(t, p, c, now)
			}
			if len(host.prompts) != 0 || number(
				t,
				c.db,
				"SELECT COUNT(*) FROM messages WHERE swarm_id = ? AND kind = 'system' AND text LIKE 'Antigravity%'",
				id,
			) != 1 {
				t.Fatal("expected one feed entry before notice admission")
			}
			if tc.member {
				addLiveReconcileMember(t, c, id)
				setReconcileCatalog(t, host, lead, snapshot(id, "sess-api", roleMember, "api", "idle"))
			} else {
				lead.Turn.ID = "superseded"
			}
			requireReconciliation(t, p, c, now.Add(2*time.Minute))
			if len(host.prompts) != 0 {
				t.Fatalf("stale setup reminder: %+v", host.prompts)
			}
			requireReconciliation(t, p, c, now.Add(6*time.Minute))
			if len(host.prompts) != 1 || !strings.Contains(host.prompts[0].Message, stallNotice) {
				t.Fatalf("missing ordinary reminder after discard: %+v", host.prompts)
			}
		})
	}
}

func testAgyPlanLookupRetry(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	lead.Runtime.Effective = &contracts.RuntimeSelectionPayload{Provider: "agy"}
	lead.Turn = &contracts.ExtensionSessionTurn{ID: "interrupted", State: "completed"}
	setReconcileCatalog(t, host, lead)
	warnings := &agyWarningHost{sessionHost: host, text: agyWarningText, firstError: context.DeadlineExceeded}
	c.host = warnings
	now := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if err := p.reconcileWorkspace(ctx, c.workspace, c.host, now); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first lookup = %v", err)
	}
	end, _ := ctx.Deadline()
	if warnings.deadline.IsZero() || !warnings.deadline.Before(end) ||
		number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE id = ? AND quiet_since_ms IS NOT NULL", id) != 1 {
		t.Fatal("warning lookup did not reserve time for the stall timer")
	}
	requireReconciliation(t, p, c, now.Add(time.Minute))
	if len(warnings.queries) != 1 || len(host.prompts) != 0 {
		t.Fatalf("unexpected repeated lookup or wake: %v, %v", warnings.queries, host.prompts)
	}
	requireReconciliation(t, p, c, now.Add(5*time.Minute))
	if len(warnings.queries) != 2 || len(host.prompts) != 1 ||
		!strings.Contains(host.prompts[0].Message, "ext__swarm__status") {
		t.Fatalf("lookup retry: %v, prompts %v", warnings.queries, host.prompts)
	}
}

func testAgyPlanRecovery(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, provider, text string
		member, recoverPlan  bool
	}{
		{"Should replace the first stall reminder with a scoped recovery", "agy", agyWarningText, false, true},
		{"Should ignore quoted warnings", "agy", "Example: " + agyWarningText, false, false},
		{"Should ignore other providers", "codex", agyWarningText, false, false},
		{"Should preserve an existing roster", "agy", agyWarningText, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, id, host := reconciliationFixture(t)
			lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
			lead.Runtime.Effective = &contracts.RuntimeSelectionPayload{Provider: tc.provider}
			lead.Turn = &contracts.ExtensionSessionTurn{ID: "plan-turn", State: "completed"}
			rows := []contracts.AnnotatedSessionSummary{lead}
			if tc.member {
				addLiveReconcileMember(t, c, id)
				rows = append(rows, snapshot(id, "sess-api", roleMember, "api", "idle"))
			}
			setReconcileCatalog(t, host, rows...)
			warnings := &agyWarningHost{sessionHost: host, text: tc.text}
			c.host = warnings
			at := time.Now()
			requireReconciliation(t, p, c, at)
			restarted := &provider{stores: p.stores}
			requireReconciliation(t, restarted, c, at.Add(time.Second))
			reads := len(warnings.queries)
			if !tc.recoverPlan {
				if len(host.prompts) != 0 || reads > 1 {
					t.Fatalf("unexpected recovery: %v, reads %d", host.prompts, reads)
				}
				return
			}
			if len(host.prompts) != 1 || reads != 1 {
				t.Fatalf("recovery: %v, reads %d", host.prompts, reads)
			}
			q := warnings.queries[0]
			if q.WorkspaceID != c.workspace || q.SessionID != lead.ID || q.TurnID != "plan-turn" ||
				!q.TopLevelOnly || q.Limit != 1 || q.Forward {
				t.Errorf("unscoped warning lookup: %+v", q)
			}
			prompt := host.prompts[0]
			if prompt.SessionID != lead.ID || !strings.Contains(prompt.Message, "ext__swarm__status") ||
				strings.Contains(prompt.Message, "ext__swarm__add") || strings.Contains(prompt.Message, "⚠") {
				t.Fatalf("unsafe recovery prompt: %+v", prompt)
			}
			lead.Turn.ID = "recovery-turn"
			requireReconciliation(t, restarted, c, at.Add(6*time.Minute))
			got, err := readStatus(t.Context(), c.db, id)
			if err != nil || !got.Stalled || len(host.prompts) != 1 || len(host.creates) != 0 {
				t.Fatalf("repeated recovery: %+v, %v, prompts %v", got, err, host.prompts)
			}
		})
	}
}

func testReconcileStall(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	member := snapshot(id, "sess-api", roleMember, "api", "idle")
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, lead, member)
	badges := capturePanelBadges(host)
	now := time.Now()
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(5*time.Minute))
	// A replacement provider consults the same journal rather than restarting the quiet period.
	restarted := &provider{stores: p.stores}
	requireReconciliation(t, restarted, c, now.Add(10*time.Minute))
	requireReconciliation(t, restarted, c, now.Add(11*time.Minute))
	r, err := readStatus(t.Context(), c.db, id)
	if err != nil || !r.Stalled || len(host.prompts) != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text = ?", stallNotice) != 1 {
		t.Fatalf("stall = %+v, %v; prompts = %v", r, err, host.prompts)
	}
	restarted.refreshPanels(t.Context(), c.workspace, host)
	if badge := badges[lead.ID]; badge.Count != 1 || badge.Tone != "attention" {
		t.Fatalf("stall badge = %+v", badge)
	}
	member.Activity = "working"
	setReconcileCatalog(t, host, lead, member)
	requireReconciliation(t, restarted, c, now.Add(12*time.Minute))
	r, err = readStatus(t.Context(), c.db, id)
	restarted.refreshPanels(t.Context(), c.workspace, host)
	if badge := badges[lead.ID]; err != nil || r.Stalled || badge.Count != 0 || badge.Tone != "neutral" {
		t.Fatalf("stall did not clear: %+v, %v, badge = %+v", r, err, badge)
	}
}

func TestReconcileProviderNotices(t *testing.T) {
	t.Parallel()
	t.Run("Should recheck the lead's unread reports before sending reminders", testUnreadReportNotice)
	t.Run("Should batch failures, deduplicate events and prompt only an open swarm lead", testReconcileProviderNotices)
}

func testReconcileProviderNotices(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, lead, snapshot(id, "sess-api", roleMember, "api", "idle"))
	ctx := t.Context()
	writeNotice := func(key, message string) error {
		return c.db.write(ctx, func(tx *sql.Tx) error {
			return queueProviderNotice(ctx, tx, id, key, message)
		})
	}
	if err := writeNotice("add:missing", "Could not add missing"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	requireReconciliation(t, p, c, now)
	if len(host.prompts) != 0 {
		t.Fatalf("notices escaped the batching interval: %+v", host.prompts)
	}
	for i, state := range []string{wakeLost, wakeRefused} {
		applySQL(t, c.db, `INSERT INTO outbox (swarm_id, target_name, first_unread_seq, reason, origin, state,
			idempotency_key) VALUES (?, 'api', 1, 'mention', 'invocation', ?, ?)`, id, state, state)
		requireReconciliation(t, p, c, now.Add(time.Duration(i+1)*20*time.Second))
	}
	if len(host.prompts) != 0 {
		t.Fatalf("notices escaped the batching interval: %+v", host.prompts)
	}
	if err := writeNotice("add:missing", "Could not add missing"); err != nil {
		t.Fatal(err)
	}
	requireReconciliation(t, p, c, now.Add(time.Minute))
	if len(host.prompts) != 1 || host.prompts[0].SessionID != lead.ID || host.prompts[0].InvocationID != "" {
		t.Fatalf("provider prompts = %+v", host.prompts)
	}
	for _, want := range []string{"Could not add missing", wakeLost, wakeRefused} {
		if !strings.Contains(host.prompts[0].Message, want) {
			t.Fatalf("batch missing %q: %+v", want, host.prompts[0])
		}
	}
	for _, state := range []string{statePaused, stateFinished} {
		applySQL(t, c.db, "UPDATE swarms SET state = ? WHERE id = ?", state, id)
		if err := writeNotice(state, "Should be held"); err != nil {
			t.Fatal(err)
		}
		if err := sendWakeNotice(ctx, c, id, now.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if len(host.prompts) != 1 {
		t.Fatalf("notice escaped a paused or finished swarm: %+v", host.prompts)
	}
}

func testReconcileAdopt(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	host.failPrompt = true
	_, err := p.add(t.Context(), c, addInput{Name: "api", Assignment: "API", Brief: "Original brief",
		Workspace: checkoutShared, RequestID: "api"})
	if err == nil {
		t.Fatal("expected interrupted first admission")
	}
	api := snapshot(id, "sess-api", roleMember, "api", "idle")
	api.CreatedByExtension, api.ParentSessionID = true, "sess-lead"
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"), api)
	applySQL(t, c.db, "UPDATE members SET session_id = NULL WHERE name = 'api'")
	host.admitted["swarm:"+id+":first:api"] = true
	requireReconciliation(t, p, c, time.Now())
	if number(
		t,
		c.db,
		"SELECT COUNT(*) FROM members WHERE name = 'api' AND state = 'live' AND session_id = 'sess-api'",
	) != 1 {
		t.Fatal("matching child with an admitted first prompt was not adopted")
	}
	if len(host.prompts) != 0 || number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text = 'Original brief'") != 1 {
		t.Fatalf("recovery duplicated a first prompt or rewrote its brief: %v", host.prompts)
	}
}

func testReconcileSharedAdd(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	host.failCreate = true
	_, err := p.add(t.Context(), c, addInput{
		Name: "api", Assignment: "API", Brief: "Start the API", Workspace: checkoutShared, RequestID: "api",
	})
	if !errors.Is(err, errInterrupted) {
		t.Fatalf("add = %v, want lost reply", err)
	}
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	lead.WorktreeID = "wt-lead"
	api := snapshot(id, "sess-api", roleMember, "api", "idle")
	api.CreatedByExtension, api.ParentSessionID, api.WorktreeID = true, lead.ID, lead.WorktreeID
	setReconcileCatalog(t, host, lead, api)
	requireReconciliation(t, p, c, time.Now())
	if number(t, c.db, `SELECT COUNT(*) FROM members WHERE name = 'api' AND session_id = 'sess-api'
		AND state = 'add_failed' AND retire_step >= ?`, retireArchived) != 1 {
		t.Fatal("the inherited checkout prevented immediate interrupted-child cleanup")
	}
	want := []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive}
	if !slices.Equal(host.retired, want) {
		t.Fatalf("shared recovery host calls = %v, want %v", host.retired, want)
	}
}

func testReconcileExternalCascade(t *testing.T) {
	t.Parallel()
	for _, archived := range []bool{true, false} {
		label := "deleted"
		if archived {
			label = "archived"
		}
		t.Run("Should retire helpers of a "+label+" member", func(t *testing.T) {
			t.Parallel()
			p, c, id, host := reconciliationFixture(t)
			addLiveReconcileMember(t, c, id)
			applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id, added_by)
				VALUES (?, 'helper', 'helper', 'live', 'sess-helper', 'api')`, id)
			rows := []contracts.AnnotatedSessionSummary{
				snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
				snapshot(id, "sess-helper", roleMember, "helper", "working"),
			}
			if archived {
				member := snapshot(id, "sess-api", roleMember, "api", "stopped")
				member.Archived = true
				rows = append(rows, member)
			}
			setReconcileCatalog(t, host, rows...)
			stops, archives := 0, 0
			host.onRequest = func(method sdk.HostAPIMethod, args, _ any) (bool, error) {
				switch method {
				case sdk.HostAPIMethodSessionsStop:
					stops++
				case sdk.HostAPIMethodSessionsArchive:
					archives++
				default:
					return false, nil
				}
				if lifecycleTargetID(t, args) != "sess-helper" {
					t.Fatalf("unexpected lifecycle call %s: %#v", method, args)
				}
				if method == sdk.HostAPIMethodSessionsArchive && archives == 1 {
					return true, errInterrupted
				}
				return true, nil
			}
			now := time.Now()
			err := p.reconcileWorkspace(t.Context(), c.workspace, host, now, nil)
			if !errors.Is(err, errInterrupted) ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'retiring'") != 2 {
				t.Fatalf("first cascade did not retain progress: %v", err)
			}
			requireReconciliation(t, p, c, now.Add(time.Minute))
			if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'retired'") != 2 ||
				stops != 1 || archives != 2 {
				t.Fatalf("retried cascade stopped %d times and archived %d times", stops, archives)
			}
		})
	}
}

func testReconcileExpiredCheckout(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"", "worktree_not_found", "worktree_dirty_requires_force"} {
		t.Run("Should settle "+firstNonempty(code, "removed"), func(t *testing.T) {
			t.Parallel()
			p, c, id, host := reconciliationFixture(t)
			host.childErr = errInterrupted
			_, err := p.add(t.Context(), c, addInput{
				Name: "api", Assignment: "API", Brief: "Start the API", Workspace: checkoutOwn, RequestID: "api",
			})
			if !errors.Is(err, errInterrupted) || len(host.creates) != 1 || host.creates[0].Worktree == nil {
				t.Fatalf("missing interrupted checkout intent: %v", err)
			}
			checkout := host.creates[0].Worktree.ID
			setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"))
			removals := 0
			host.onRequest = func(method sdk.HostAPIMethod, args, result any) (bool, error) {
				switch method {
				case sdk.HostAPIMethodWorktreesRemove:
					removals++
					params := args.(contracts.WorktreesRemoveParams)
					if params.WorkspaceID != c.workspace || params.WorktreeID != checkout ||
						params.LandedIn == nil || params.LandedIn.SessionID != "sess-lead" {
						t.Fatalf("expired checkout removal = %#v", params)
					}
					if code != "" {
						return true, hostFailure(code, "")
					}
					result.(*contracts.WorktreesRemoveResult).Removed = true
				case sdk.HostAPIMethodWorktreesGet:
					result.(*contracts.WorktreesGetResult).Path = "/retained"
				default:
					return false, nil
				}
				return true, nil
			}
			now := time.Now().Add(addTimeout)
			requireReconciliation(t, p, c, now)
			requireReconciliation(t, p, c, now.Add(time.Minute))
			if removals != 1 || number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'add_failed'") != 1 {
				t.Fatalf("expired reservation did not settle once, removals = %d", removals)
			}
			want := 0
			if code == "worktree_dirty_requires_force" {
				want = 1
			}
			if number(
				t,
				c.db,
				"SELECT COUNT(*) FROM members WHERE worktree_path = '/retained' AND worktree_kept_reason = ?",
				code,
			) != want {
				t.Fatalf("retained checkout was recorded incorrectly for %q", code)
			}
		})
	}
}

func TestReconcileTurnSpans(t *testing.T) {
	t.Parallel()
	t.Run("Should resume previous session pages after finish on one lane [UT-003]", testRestartTurnPages)
	t.Run("Should finish the repair of a deleted session [UT-003]", testMissingPreviousSession)
	t.Run("Should report a current provider rate limit once without forwarding raw errors", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		applySQL(t, c.db, "UPDATE members SET latest_turn_id = 'current' WHERE name = 'api'")
		data := map[string]any{
			"provider_error": map[string]any{"code": "provider_rate_limited"},
			"error":          "private details (429) (retry after 6m36s)",
		}
		events := []contracts.SessionEvent{
			{Sequence: 1, Type: sdk.SessionEventError, TurnID: "previous", Data: map[string]any{
				"provider_error": data["provider_error"],
				"error":          "historical details (429) (retry after 22m)",
			}},
			{Sequence: 2, Type: sdk.SessionEventError, TurnID: "current", Data: data},
		}
		for range 2 {
			if err := storeTurnEventPage(
				t.Context(),
				c.db,
				id,
				memberCheck{name: "api", sessionID: "sess-api"},
				0,
				events,
			); err != nil {
				t.Fatal(err)
			}
		}
		status, err := readStatus(t.Context(), c.db, id)
		if err != nil || !strings.Contains(status.Members[1].RateLimit, "6m36s") {
			t.Fatalf("missing rate limit in status: %+v, %v", status.Members, err)
		}
		var count int
		var message string
		err = c.db.QueryRowContext(t.Context(),
			"SELECT COUNT(*), COALESCE(MAX(message), '') FROM provider_notice_events").Scan(&count, &message)
		if err != nil || count != 1 || !strings.Contains(message, "api") || !strings.Contains(message, "6m36s") ||
			strings.Contains(message, "private") {
			t.Fatalf("provider notices = %d, %q, %v", count, message, err)
		}
	})
	t.Run("Should prefer the reset time of the host over the provider text", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		applySQL(t, c.db, "UPDATE members SET latest_turn_id = 'current' WHERE name = 'api'")
		at := time.Date(2026, time.November, 10, 18, 30, 0, 0, time.UTC)
		events := []contracts.SessionEvent{
			{Sequence: 1, Type: sdk.SessionEventError, TurnID: "current", Timestamp: at, Data: map[string]any{
				"provider_error": map[string]any{
					"code":     "provider_rate_limited",
					"retry_at": at.Add(3*time.Hour + 20*time.Minute).Format(time.RFC3339),
				},
				"error": "session limit, resets 9:50pm (retry after 1s)",
			}},
		}
		if err := storeTurnEventPage(
			t.Context(),
			c.db,
			id,
			memberCheck{name: "api", sessionID: "sess-api"},
			0,
			events,
		); err != nil {
			t.Fatal(err)
		}
		status, err := readStatus(t.Context(), c.db, id)
		if err != nil || !strings.Contains(status.Members[1].RateLimit, "3h20m0s") {
			t.Fatalf("missing reset time in status: %+v, %v", status.Members, err)
		}
	})
	t.Run("Should reconcile a rate limit that arrived before its catalog snapshot", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		ctx := t.Context()
		row := contracts.AnnotatedSessionSummary{
			ID: "sess-api", Activity: "idle", Turn: &contracts.ExtensionSessionTurn{ID: "older", State: "completed"},
		}
		if err := saveMemberSnapshot(ctx, c.db, id, "api", row); err != nil {
			t.Fatal(err)
		}
		events := []contracts.SessionEvent{
			{Sequence: 1, Type: sdk.SessionEventUserMessage, TurnID: "next"},
			{Sequence: 2, Type: sdk.SessionEventError, TurnID: "next", Data: map[string]any{
				"provider_error": map[string]any{"code": "provider_rate_limited"},
				"error":          "private details (retry after 7m)",
			}},
		}
		if err := storeTurnEventPage(
			ctx,
			c.db,
			id,
			memberCheck{name: "api", sessionID: "sess-api"},
			0,
			events,
		); err != nil {
			t.Fatal(err)
		}
		if number(t, c.db, "SELECT events_cursor FROM members WHERE name = 'api'") != 2 ||
			number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events") != 0 {
			t.Fatal("advanced events must wait for the matching snapshot")
		}
		row.Turn.ID = "next"
		for range 2 {
			if err := saveMemberSnapshot(ctx, c.db, id, "api", row); err != nil {
				t.Fatal(err)
			}
		}
		status, err := readStatus(ctx, c.db, id)
		if err != nil || !strings.Contains(status.Members[1].RateLimit, "7m") ||
			strings.Contains(status.Members[1].RateLimit, "private") ||
			number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events") != 1 {
			t.Fatalf("expected one safe notice for the current turn: %+v, %v", status.Members, err)
		}
	})
	t.Run("Should persist a completed turn and its cursor between snapshots", func(t *testing.T) {
		t.Parallel()
		_, c, id, _ := reconciliationFixture(t)
		now := time.Now()
		events := []contracts.SessionEvent{
			{Sequence: 2, TurnID: "turn-1", Type: "user_message", Timestamp: now},
			{Sequence: 5, TurnID: "turn-1", Type: "done", Timestamp: now.Add(time.Second),
				Data: map[string]any{"prompt_stop_reason": "end_turn"}},
		}
		if err := storeTurnEventPage(
			t.Context(),
			c.db,
			id,
			memberCheck{name: roleLead, sessionID: "sess-lead"},
			0,
			events,
		); err != nil {
			t.Fatal(err)
		}
		if number(t, c.db, "SELECT events_cursor FROM members WHERE kind = 'lead'") != 5 ||
			number(t, c.db, `SELECT COUNT(*) FROM turn_spans WHERE turn_id = 'turn-1'
				AND started_at IS NOT NULL AND ended_at IS NOT NULL AND end_reason = 'end_turn'`) != 1 {
			t.Fatal("turn span and cursor did not commit together")
		}
	})
}

func testReconcileFinishSaga(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
		snapshot(id, "sess-api", roleMember, "api", "stopped"))
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		return method == sdk.HostAPIMethodSessionsArchive, errInterrupted
	}
	if _, err := finish(t.Context(), c, finishInput{Summary: "Original final summary"}); err == nil {
		t.Fatal("archive fault did not interrupt finish")
	}
	host.onRequest = nil
	requireReconciliation(t, p, c, time.Now())
	requireReconciliation(t, p, c, time.Now())
	assertReconcileState(t, c.db, id, stateFinished)
	want := []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive}
	if !slices.Equal(host.retired, want) ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE '%Original final summary%'") != 1 {
		t.Fatalf("finish replay repeated or skipped a lifecycle step: %v", host.retired)
	}
}

func TestReconcileStoredWorkspacesSharesCatalogAndSkipsQuiescent(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	root := t.TempDir()
	const (
		workspace = "ws-quiescent"
		profile   = "01J00000000000000000000000"
	)
	now := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	opts := runtimeOptions{}.resolved()
	p := &provider{
		stores: &stores{
			options: &opts,
			paths:   config.HomePaths{ExtensionDataRoot: root},
			profile: profile,
			opened:  make(map[string]*swarmStore),
		},
		nowFunc: func() time.Time { return now },
	}
	t.Cleanup(func() {
		if err := p.stores.close(); err != nil {
			t.Error(err)
		}
	})

	// Create a finished, usage-finalized swarm in the workspace store directory.
	db, err := p.stores.open(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO swarms
		(id, workspace_id, lead_session_id, objective, title, state, request_id,
		limit_live_members, helpers_enabled, stall_minutes, created_at, finished_at, usage_finalized)
		VALUES ('sw_done', ?, 'sess-lead', 'Done', 'Done', 'finished', 'req-done', 8, 1, 5, ?, ?, 1)`,
		workspace,
		now.Add(-time.Hour).Format(time.RFC3339Nano),
		now.Add(-time.Minute).Format(time.RFC3339Nano),
	); err != nil {
		t.Fatal(err)
	}

	host := &testHost{}
	listCalls := 0
	var sessions []contracts.AnnotatedSessionSummary
	host.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		listCalls++
		if q.Workspace != workspace || q.Archive != "include" {
			t.Errorf("unexpected list params = %#v", q)
		}
		return contracts.SessionsAnnotatedListResult{Sessions: sessions, Complete: true}, nil
	}

	// First tick: reconciles AND refreshes panels using ONE shared catalog call (no queued second refresh).
	p.reconcileStoredWorkspaces(ctx, host)
	if listCalls != 1 {
		t.Fatalf("first tick ListAnnotatedSessions calls = %d, want 1", listCalls)
	}
	_, queuedPanels := p.background.drain()
	if len(queuedPanels) != 0 {
		t.Fatalf("first tick queued redundant panel refreshes = %v, want empty", queuedPanels)
	}

	// Second tick 30s later: workspace is quiescent, so zero HostAPI list calls happen.
	now = now.Add(reconcileInterval)
	p.reconcileStoredWorkspaces(ctx, host)
	if listCalls != 1 {
		t.Fatalf("quiescent tick ListAnnotatedSessions calls = %d, want still 1", listCalls)
	}

	// Session change notification clears quiescence immediately.
	p.queueSessionChange(&sdk.SessionChangedNotification{
		WorkspaceID: workspace,
		SessionID:   "sess-lead",
		Annotation:  contracts.SessionAnnotationPayload{Namespace: Name, Key: "sw_done"},
	})
	p.reconcileStoredWorkspaces(ctx, host)
	if listCalls != 2 {
		t.Fatalf("post-notification tick ListAnnotatedSessions calls = %d, want 2", listCalls)
	}

	// Advancing past quiescentReconcileTTL forces a periodic safety-net reconciliation.
	now = now.Add(quiescentReconcileTTL + time.Second)
	p.reconcileStoredWorkspaces(ctx, host)
	if listCalls != 3 {
		t.Fatalf("post-TTL tick ListAnnotatedSessions calls = %d, want 3", listCalls)
	}

	// Lead facts without an owner in the catalog keep the normal retry delay.
	applySQL(
		t,
		db,
		`INSERT INTO lead_facts (lead_session_id, swarm_id, outcome, open_left, revision, published_revision)
		VALUES ('sess-lead', 'sw_done', 'finished', 0, 2, 1)`,
	)
	now = now.Add(quiescentReconcileTTL + time.Second)
	for want := 4; want <= 6; want++ {
		p.reconcileStoredWorkspaces(ctx, host)
		if listCalls != want {
			t.Fatalf("tick with pending lead facts: ListAnnotatedSessions calls = %d, want %d", listCalls, want)
		}
		now = now.Add(reconcileInterval)
	}

	// An archived lead keeps its facts until a session change, so the workspace becomes quiescent.
	lead := snapshot("sw_done", "sess-lead", roleLead, roleLead, activityStopped)
	lead.Archived = true
	sessions = []contracts.AnnotatedSessionSummary{lead}
	for range 2 {
		p.reconcileStoredWorkspaces(ctx, host)
		now = now.Add(reconcileInterval)
	}
	if listCalls != 7 {
		t.Fatalf("ticks with an archived lead: ListAnnotatedSessions calls = %d, want 7", listCalls)
	}
}

func testScopedBackgroundRefresh(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "working")
	member := snapshot(id, "sess-api", roleMember, "api", "idle")
	member.Pending.Approvals = 1
	var scopes []string
	host.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		scopes = append(scopes, q.Annotation.Key)
		return contracts.SessionsAnnotatedListResult{
			Sessions: []contracts.AnnotatedSessionSummary{lead, member}, Complete: true,
		}, nil
	}
	badges := capturePanelBadges(host)

	// A session notice reads only its swarm, once for both the reconciliation and the badges.
	p.queueSessionChange(&sdk.SessionChangedNotification{
		WorkspaceID: c.workspace, SessionID: member.ID, Annotation: member.Annotation,
	})
	p.runBackgroundBatch(t.Context(), host)
	if !slices.Equal(scopes, []string{id}) || badges[lead.ID].Count != 1 || badges[member.ID].Count != 1 {
		t.Fatalf("notice read catalogs %q and published %+v", scopes, badges)
	}

	// A participant's tool call refreshes its own swarm.
	scopes = nil
	p.queueCallerPanelRefresh(c.workspace, sdk.ToolCaller{Kind: callerSession, SessionID: member.ID})
	p.runBackgroundBatch(t.Context(), host)
	if !slices.Equal(scopes, []string{id}) {
		t.Fatalf("participant refresh read catalogs %q", scopes)
	}

	// An operator can change any swarm, so the refresh covers the workspace.
	scopes = nil
	p.queueCallerPanelRefresh(c.workspace, sdk.ToolCaller{Kind: callerHuman})
	p.runBackgroundBatch(t.Context(), host)
	if !slices.Equal(scopes, []string{everySwarm}) {
		t.Fatalf("operator refresh read catalogs %q", scopes)
	}
}

func testResumeLeadWake(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, activityStopped)
	lead.StoppedBy, lead.StopSeq = stopActorHuman, 3
	api := snapshot(id, "sess-api", roleMember, "api", "idle")
	setReconcileCatalog(t, host, lead, api)
	at := time.Unix(500, 0)
	requireReconciliation(t, p, c, at)
	assertReconcileState(t, c.db, id, statePaused)
	got := requirePost(t, memberCall(c, "api"), postInput{Text: "@lead ready", RequestID: "ready"})
	if !slices.Equal(got.NotWoken, []wakeOutcome{{roleLead, statePaused}}) {
		t.Fatalf("paused report = %+v", got)
	}
	lead.Activity = activityWorking
	setReconcileCatalog(t, host, lead, api)
	applySQL(t, c.db, "UPDATE members SET operator_stopped = 1 WHERE name = 'api'")
	operator := c
	operator.caller, operator.subject, operator.invocation = sdk.ToolCaller{Kind: callerHuman}, lead.ID, "operator"
	if _, err := resume(t.Context(), operator, controlInput{}); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 1 || host.prompts[0].SessionID != lead.ID ||
		!slices.Equal(host.prompts[0].RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) ||
		number(t, c.db, "SELECT operator_stopped FROM members WHERE name = 'api'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE state = 'refused'") != 0 {
		t.Fatalf("resumed lead notice = %+v", host.prompts)
	}
	requireReconciliation(t, p, c, at.Add(time.Second))
	assertReconcileState(t, c.db, id, stateOpen)
	lead.Activity, lead.StopSeq = activityStopped, 4
	setReconcileCatalog(t, host, lead, api)
	requireReconciliation(t, p, c, at.Add(2*time.Second))
	assertReconcileState(t, c.db, id, statePaused)
}

func testUnreadReportNotice(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	ctx, at := t.Context(), time.Unix(500, 0)
	applySQL(t, c.db, "UPDATE members SET activity = 'standing_by' WHERE name = 'lead'")
	report := func(sender call, request string, offset time.Duration) int {
		t.Helper()
		now := at.Add(offset)
		got, _, err := sendMessage(
			ctx,
			sender,
			"",
			messageDraft{kind: kindBlocked, body: "blocked", requestID: request},
			now,
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := refreshWakeStatuses(ctx, c, id, "sess-lead"); err != nil {
			t.Fatal(err)
		}
		if err := reconcileNotices(ctx, c, id, now, true); err != nil {
			t.Fatal(err)
		}
		return got.Seq
	}
	report(c, "own", 0)
	if err := sendWakeNotice(ctx, c, id, at.Add(time.Minute)); err != nil || len(host.prompts) != 0 {
		t.Fatalf("lead was reminded about its own report: %+v, %v", host.prompts, err)
	}
	api := memberCall(c, "api")
	first := report(api, "first", 2*time.Minute)
	if _, err := read(ctx, c, readInput{}); err != nil {
		t.Fatal(err)
	}
	if err := sendWakeNotice(ctx, c, id, at.Add(3*time.Minute)); err != nil || len(host.prompts) != 1 {
		t.Fatalf("stale reminder after reading #%d: %+v, %v", first, host.prompts, err)
	}
	report(api, "second", 4*time.Minute)
	last := report(api, "third", 4*time.Minute+time.Second)
	report(c, "own-again", 4*time.Minute+2*time.Second)
	if err := sendWakeNotice(ctx, c, id, at.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(host.prompts) != 4 || strings.Count(host.prompts[3].Message, "Unread reports") != 1 ||
		!strings.Contains(host.prompts[3].Message, fmt.Sprintf("through #%d", last)) ||
		number(t, c.db, "SELECT read_seq FROM members WHERE name = 'lead'") != first {
		t.Fatalf("mixed reports = %+v", host.prompts)
	}
}

func testStallNoticeProgress(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE members SET activity = 'standing_by'")
	applySQL(t, c.db, "UPDATE swarms SET stall_minutes = 1")
	at := time.Now()
	// The passes start the quiet timer, reach the reminder and then the stalled state.
	stay := func(passes int) int {
		t.Helper()
		for range passes {
			at = at.Add(time.Minute)
			if err := reconcileNotices(t.Context(), c, id, at, false); err != nil {
				t.Fatal(err)
			}
		}
		return number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text = ?", stallNotice)
	}
	stalled := func() int {
		t.Helper()
		return number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE stalled_since IS NOT NULL")
	}
	if got := stay(3); got != 1 || stalled() != 1 || number(t, c.db,
		"SELECT COUNT(*) FROM provider_notice_events WHERE message LIKE '%Open assignments: api (no post).%'") != 1 {
		t.Fatalf("first reminder count = %d, stalled = %d, or it does not name the open assignment", got, stalled())
	}
	requirePost(t, c, postInput{Text: "Still waiting for CI", RequestID: "waiting"})
	applySQL(t, c.db, "UPDATE members SET activity = 'working' WHERE name = 'lead'")
	stay(1)
	applySQL(t, c.db, "UPDATE members SET activity = 'standing_by' WHERE name = 'lead'")
	if got := stay(3); got != 1 || stalled() != 1 {
		t.Fatalf("reminders after a lead turn = %d, stalled = %d, want 1 and 1", got, stalled())
	}
	operator := c
	operator.caller = sdk.ToolCaller{Kind: callerHuman}
	requirePost(t, memberCall(c, "api"), postInput{Text: "Checkpoint", RequestID: "progress"})
	if stalled() != 0 {
		t.Fatal("a member post left the swarm stalled")
	}
	if number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE batched = 0") != 0 {
		t.Fatal("the reminder stayed pending after a member post")
	}
	if got := stay(3); got != 2 {
		t.Fatalf("reminders after a member post = %d, want 2", got)
	}
	requirePost(t, operator, postInput{Text: "The CI outage ended", RequestID: "outage", SwarmID: id})
	if stalled() != 0 {
		t.Fatal("an operator post left the swarm stalled")
	}
	if got := stay(3); got != 3 {
		t.Fatalf("reminders after an operator post = %d, want 3", got)
	}
}

func testSilentMember(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	api := memberCall(c, "api")
	now := time.Now()
	endTurn := func(turn string) {
		t.Helper()
		applySQL(t, c.db, `UPDATE outbox SET state = 'consumed', turn_id = ?
			WHERE id = (SELECT outstanding_wake_id FROM members WHERE name = 'api')`, turn)
		applySQL(t, c.db, `UPDATE members SET activity = 'standing_by', outstanding_wake_id = NULL,
			latest_turn_id = ? WHERE name = 'api'`, turn)
		applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
			VALUES (?, 'api', ?, ?, ?)`, id, turn, now.UTC().Format(time.RFC3339Nano),
			now.Add(time.Minute).UTC().Format(time.RFC3339Nano))
	}
	instruct := func(request string) {
		t.Helper()
		requirePost(t, c, postInput{Text: "@api Continue", RequestID: request})
		if _, err := read(t.Context(), api, readInput{}); err != nil {
			t.Fatal(err)
		}
		endTurn(request)
	}
	reported := func(at time.Time) int {
		t.Helper()
		if err := reportSilentMembers(t.Context(), c.db, id, at); err != nil {
			t.Fatal(err)
		}
		return number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events WHERE event_key LIKE 'silent:api:%'")
	}
	delivered := func(at time.Time) (sent int) {
		t.Helper()
		if err := sendWakeNotice(t.Context(), c, id, at); err != nil {
			t.Fatal(err)
		}
		for _, prompt := range host.prompts {
			sent += strings.Count(prompt.Message, "ended its turn without a post")
		}
		return sent
	}
	instruct("first")
	if got := reported(now.Add(time.Minute)); got != 0 {
		t.Fatal("the member had no time to post its report")
	}
	for range 2 {
		if got := reported(now.Add(5 * time.Minute)); got != 1 {
			t.Fatalf("silent notices = %d, want 1", got)
		}
	}
	if got := delivered(now.Add(5 * time.Minute)); got != 1 {
		t.Fatalf("the lead received %d notices, want 1 without a second delay", got)
	}
	instruct("second")
	requirePost(t, api, postInput{Text: "Waiting for CI", RequestID: "wait"})
	if got := reported(now.Add(5 * time.Minute)); got != 1 {
		t.Fatal("a member that posted after the instruction was reported")
	}
	instruct("third")
	if got := reported(now.Add(5 * time.Minute)); got != 2 {
		t.Fatalf("notices after a new instruction = %d, want 2", got)
	}
	requirePost(t, api, postInput{Text: "Late checkpoint", RequestID: "late"})
	if got := delivered(now.Add(10 * time.Minute)); got != 1 {
		t.Fatalf("the lead received %d notices after the member reported, want 1", got)
	}
	// A member can end the turn of its wake and never read the feed.
	requirePost(t, c, postInput{Text: "@api Continue", RequestID: "unread"})
	endTurn("fourth")
	if got := reported(now.Add(15 * time.Minute)); got != 2 || delivered(now.Add(15*time.Minute)) != 2 {
		t.Fatalf("notices for an unread instruction = %d, want 2", got)
	}
	// Another instruction can join the wake after its turn ended and before Swarm settles it.
	requirePost(t, c, postInput{Text: "@api Continue", RequestID: "covered"})
	last := requirePost(t, c, postInput{Text: "@api Use v2", RequestID: "joined"})
	endTurn("fifth")
	applySQL(t, c.db, "UPDATE messages SET time = ? WHERE seq = ?",
		now.Add(2*time.Minute).UTC().Format(time.RFC3339Nano), last.Seq)
	if got := reported(now.Add(20 * time.Minute)); got != 3 {
		t.Fatalf("notices for an instruction after the turn = %d, want 3", got)
	}
	requirePost(t, api, postInput{Text: "Checkpoint", RequestID: "checkpoint"})
	requirePost(t, memberCall(c, "docs"), postInput{Text: "@api The schema is ready", RequestID: "handoff"})
	if _, err := read(t.Context(), api, readInput{}); err != nil {
		t.Fatal(err)
	}
	endTurn("sixth")
	if got := reported(now.Add(20 * time.Minute)); got != 4 {
		t.Fatalf("notices for a peer handoff = %d, want 4", got)
	}
}

func testRestartTurnPages(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, "UPDATE members SET events_cursor = 7 WHERE name = 'api'")
	at := time.Date(2026, time.December, 1, 10, 10, 0, 0, time.UTC)
	old := memberCheck{name: "api", sessionID: "sess-api"}
	current := memberCheck{name: "api", sessionID: "sess-new"}
	var offsets []int64
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsEvents {
			return false, nil
		}
		q := in.(contracts.SessionEventsParams)
		page := out.(*[]contracts.SessionEvent)
		if q.SessionID == current.sessionID {
			if q.Offset != 0 {
				t.Errorf("new session offset = %d", q.Offset)
			}
			*page = []contracts.SessionEvent{
				{Sequence: 1, Type: sdk.SessionEventUserMessage, TurnID: "new", Timestamp: at.Add(time.Hour)},
				{Sequence: 2, Type: sdk.SessionEventDone, TurnID: "new", Timestamp: at.Add(time.Hour + time.Minute)},
			}
			return true, nil
		}
		if q.SessionID != old.sessionID {
			t.Errorf("unexpected session %q", q.SessionID)
			return true, errInterrupted
		}
		offsets = append(offsets, q.Offset)
		if q.Offset == 7 {
			// Commit the switch after the request starts and before the page reaches the store.
			switchTestSession(t, c.db, id)
			*page = []contracts.SessionEvent{
				{Sequence: 8, Type: sdk.SessionEventUserMessage, TurnID: "old", Timestamp: at},
			}
			return true, nil
		}
		for seq := q.Offset + 1; seq <= 8+5*turnEventPageSize && len(*page) < q.Limit; seq++ {
			*page = append(*page, contracts.SessionEvent{Sequence: seq, Type: sdk.SessionEventDone,
				TurnID: fmt.Sprintf("prior-%d", seq), Timestamp: at.Add(time.Minute)})
		}
		if len(*page) == 0 {
			*page = []contracts.SessionEvent{
				{Sequence: q.Offset + 1, Type: sdk.SessionEventDone, TurnID: "old", Timestamp: at.Add(2 * time.Minute)},
			}
		}
		return true, nil
	}
	if err := readTurnPages(ctx, c, id, old); err != nil {
		t.Fatal(err)
	}
	if number(t, c.db, "SELECT events_cursor FROM member_restarts") != 8 ||
		number(t, c.db, "SELECT events_cursor FROM members WHERE name = 'api'") != 0 {
		t.Fatal("the old page advanced the wrong cursor")
	}
	if err := readTurnPages(ctx, c, id, current); err != nil {
		t.Fatal(err)
	}
	if err := repairPreviousTurns(ctx, c, id); err != nil {
		t.Fatal(err)
	}
	now := expireTestSwarm(t, c.db, id)
	c.db.usageRetries.postpone(id, now)
	if active, err := workspaceHasActiveWork(ctx, c.db, now); err != nil || !active {
		t.Fatalf("pending turn repair did not keep the workspace active: %v", err)
	}
	if err := sweepFinishedSwarms(
		ctx,
		c.db,
		now,
	); err != nil ||
		number(t, c.db, "SELECT events_read FROM member_restarts") != 0 {
		t.Fatalf("retention did not wait for the next page: %v", err)
	}
	setReconcileCatalog(t, host)
	frame := &sdk.SessionChangedNotification{WorkspaceID: c.workspace, SessionID: old.sessionID,
		Annotation: snapshot(id, old.sessionID, roleMember, old.name, activityIdle).Annotation}
	if err := p.reconcileWorkspace(ctx, c.workspace, host, now, frame); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(offsets, []int64{7, 8, 24, 40, 56, 72, 88}) ||
		number(t, c.db, "SELECT events_cursor FROM members WHERE name = 'api'") != 2 ||
		number(t, c.db, "SELECT events_cursor FROM member_restarts WHERE events_read = 1") != 89 {
		t.Fatalf("unexpected cursors after finish, old offsets = %v", offsets)
	}
	if active, err := workspaceHasActiveWork(ctx, c.db, now); err != nil || active {
		t.Fatalf("completed turn repair kept the workspace active: %v", err)
	}
	part := readActivityPart(t, c, panelPartRef(partKindActivity, id), "")
	spans := part.Blocks[0].Spans
	if len(spans) != 2 || spans[0].Lane != "api" || spans[1].Lane != "api" || spans[0].ID == spans[1].ID {
		t.Fatalf("expected both turns on the api lane, got %+v", spans)
	}
	if err := sweepFinishedSwarms(ctx, c.db, now); err != nil || number(t, c.db, "SELECT COUNT(*) FROM swarms") != 0 {
		t.Fatalf("retention kept the completed repair: %v", err)
	}
}

func testMissingPreviousSession(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	switchTestSession(t, c.db, id)
	failure := hostFailure("session_archived", Name)
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		return method == sdk.HostAPIMethodSessionsEvents, failure
	}
	if err := repairPreviousTurns(t.Context(), c, id); err == nil ||
		number(t, c.db, "SELECT events_read FROM member_restarts") != 0 {
		t.Fatal("an archive response ended the repair before the host confirmed deletion")
	}
	failure = sdk.NewRPCError(sdk.HostAPINotFoundCode, "not found", details{"resource": "session"})
	if err := repairPreviousTurns(
		t.Context(),
		c,
		id,
	); err != nil ||
		number(t, c.db, "SELECT events_read FROM member_restarts") != 1 {
		t.Fatalf("repair did not finish for a deleted session: %v", err)
	}
}

func testRestartOrphans(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	id := h.creates[0].Annotation.Key
	replacement := requireRestart(t, p, c, in)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)
	old := snapshot(id, replacement.PreviousSessionID, roleMember, "stream", activityFailed)
	current := snapshot(id, replacement.SessionID, roleMember, "stream#1", activityIdle)
	orphan := snapshot(id, "sess-stray", roleMember, "stream#9", activityIdle)
	for _, row := range []*contracts.AnnotatedSessionSummary{&old, &current, &orphan} {
		row.CreatedByExtension, row.ParentSessionID, row.WorktreeID = true, lead.ID, h.lastResult.ID
	}
	setReconcileCatalog(t, h.testHost, lead, old, current, orphan)
	var archived []string
	h.onRequest = func(method sdk.HostAPIMethod, args, _ any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsArchive:
			archived = append(archived, lifecycleTargetID(t, args))
		case sdk.HostAPIMethodWorktreesRemove:
			t.Error("orphan cleanup attempted to remove the checkout")
		}
		return true, nil
	}
	requireReconciliation(t, p, c, time.Now())
	if !slices.Equal(archived, []string{orphan.ID}) ||
		number(t, c.db, "SELECT COUNT(*) FROM orphan_checkout_cleanup") != 0 {
		t.Fatalf("archives = %v", archived)
	}
}
