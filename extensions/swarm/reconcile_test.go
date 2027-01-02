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
	t.Run("Should cancel interrupted restarts before the stop decision [UT-014]", testRestartCancellation)
	t.Run("Should complete interrupted restarts after the stop decision [UT-015]", testRestartCompletion)
	t.Run("Should settle restarts before member controls [UT-016]", testRestartSettlement)
	t.Run("Should skip the control lock without restart work", testReconcileWithoutRestart)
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
	t.Run("Should preserve the caller across late work and notify once per crash", func(t *testing.T) {
		t.Parallel()
		_, c, id, host := reconciliationFixture(t)
		addLiveReconcileMember(t, c, id)
		ctx := t.Context()
		member := snapshot(id, "sess-api", roleMember, "api", activityWorking)
		save := func() {
			t.Helper()
			if err := saveMemberSnapshot(ctx, c.db, id, "api", member); err != nil {
				t.Fatal(err)
			}
		}
		save()
		member.State, member.Activity = stateStopping, activityStopped
		save()
		member.State, member.Activity = "active", activityWorking
		completed := member
		completed.State, completed.Activity = activityStopped, activityStopped
		completed.StoppedBy, completed.StopSeq = "extension:swarm", 2
		setReconcileCatalog(t, host, member)
		host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
			if method == sdk.HostAPIMethodSessionsStop {
				host.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					return contracts.SessionsAnnotatedListResult{}, errInterrupted
				}
				return true, nil
			}
			return false, nil
		}
		operator := c
		operator.caller, operator.subject = sdk.ToolCaller{Kind: callerHuman}, "sess-lead"
		result, err := stopMember(ctx, operator, memberInput{Name: "api"})
		if !result.Stopped || !errors.Is(err, errInterrupted) {
			t.Fatalf("stop with interrupted catalog = %+v, %v", result, err)
		}
		save()
		// An idle release can advance the sequence before the requested stop completes.
		member.Activity, member.StoppedBy, member.StopSeq = activityIdle, "daemon", 1
		save()
		if err := saveMemberSnapshot(ctx, c.db, id, "api", completed); err != nil {
			t.Fatal(err)
		}
		save()
		member = completed
		save()
		if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND stopped_by='operator'") != 1 {
			t.Fatal("late work cleared the stop caller")
		}
		member.State, member.Activity = "active", activityWorking
		save()
		member.State = activityStopped
		member.Activity, member.StoppedBy, member.StopSeq = activityStopped, "", 3
		save()
		member.Activity = activityIdle
		save()
		member.Activity = activityStopped
		save()
		if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE 'api is stopped.%'") != 1 {
			t.Fatal("duplicate stop notice")
		}
		member.StopSeq++
		save()
		if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE 'api is stopped.%'") != 2 {
			t.Fatal("missed a new stop")
		}
		member.State, member.Activity = "active", activityWorking
		setReconcileCatalog(t, host, member)
		member.State, member.Activity = activityStopped, activityStopped
		member.StoppedBy = stopActorHuman
		member.StopSeq++
		host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
			if method == sdk.HostAPIMethodSessionsStop {
				setReconcileCatalog(t, host, member)
				return true, nil
			}
			return false, nil
		}
		if _, err := stopMember(ctx, c, memberInput{Name: "api"}); err != nil {
			t.Fatal(err)
		}
		save()
		if number(
			t,
			c.db,
			"SELECT COUNT(*) FROM members WHERE name='api' AND operator_stopped=1 AND stopped_by IS NULL",
		) != 1 ||
			number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text='api was stopped by the operator.'") != 1 {
			t.Fatal("a concurrent operator stop must latch and notify once")
		}
		member.State = stateStopping
		save()
		member.StopSeq++
		save()
		save()
		if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text='api was stopped by the operator.'") != 2 {
			t.Fatal("expected one notice for the unseen operator stop during the next termination")
		}
	})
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
	t.Run("Should warn the lead once when the daemon refuses a member restart", func(t *testing.T) {
		t.Parallel()
		p, c, id, host := reconciliationFixture(t)
		addLiveReconcileMember(t, c, id)
		lead := snapshot(id, "sess-lead", roleLead, roleLead, activityIdle)
		member := snapshot(id, "sess-api", roleMember, "api", activityFailed)
		member.State, member.StoppedBy, member.StopSeq = activityStopped, callerDaemon, 1
		member.Restart = &contracts.RestartStatus{State: "interrupted", Reason: "binding_changed"}
		member.LastProviderError = member.Restart.Reason
		setReconcileCatalog(t, host, lead, member)
		now := time.Now()
		requireReconciliation(t, p, c, now)
		requireReconciliation(t, p, c, now.Add(time.Minute))
		if len(host.prompts) != 1 || !strings.Contains(host.prompts[0].Message, "binding_changed") {
			t.Fatalf("restart notices = %+v", host.prompts)
		}
		member.Activity, member.StoppedBy, member.StopSeq, member.LastProviderError = activityStopped, callerHuman, 2, ""
		setReconcileCatalog(t, host, lead, member)
		requireReconciliation(t, p, c, now.Add(2*time.Minute))
		if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND activity='standing_by'") != 0 {
			t.Fatal("operator stop counted as standing by")
		}
	})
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
	lead.State, lead.StoppedBy, lead.StopSeq = activityStopped, callerDaemon, 1
	member.State, member.StoppedBy, member.StopSeq = activityStopped, callerDaemon, 1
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
	member.State, member.Activity = "active", "working"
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
	member := snapshot(id, "sess-api", roleMember, "api", activityIdle)
	member.State, member.StoppedBy, member.StopSeq = activityStopped, callerDaemon, 1
	member.Turn = &contracts.ExtensionSessionTurn{ID: "first", State: "completed"}
	if err := saveMemberSnapshot(t.Context(), c.db, id, "api", member); err != nil {
		t.Fatal(err)
	}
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
	if err := repairPreviousTurns(t.Context(), c, id); !errors.Is(err, failure) ||
		number(t, c.db, "SELECT events_read FROM member_restarts") != 0 {
		t.Fatal("an archive response ended the repair before the host confirmed deletion")
	}
	failure = sdk.NewRPCError(sdk.HostAPINotFoundCode, "not found", details{"resource": "session"})
	applySQL(t, c.db, "UPDATE member_restarts SET step = 4")
	if err := repairPreviousTurns(t.Context(), c, id); err != nil ||
		number(t, c.db, "SELECT events_read FROM member_restarts") != 0 {
		t.Fatalf("a read before the archive completed the history: %v", err)
	}
	applySQL(t, c.db, "UPDATE member_restarts SET step = 5")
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

// Stage the host and journal independently. A lost create reply has a child but no saved session ID.
func interruptedRestart(t *testing.T, step int, created bool) (*provider, call, *restartHost, restartInput, time.Time) {
	t.Helper()
	p, c, h, in := restartFixture(t, checkoutOwn)
	now := time.Now().UTC().Truncate(time.Millisecond)
	id := h.creates[0].Annotation.Key
	if created {
		h.children[id+"/stream#1"] = contracts.SessionsChildCreateResult{
			SessionID: "sess-stream#1",
			Worktree:  &h.lastResult,
		}
	}
	applySQL(t, c.db, `INSERT INTO member_restarts
		(swarm_id,member_name,requested_by,request_id,request_json,runtime_json,state,step,epoch,started_ms,child_name,
		previous_session_id,session_id,checkout_json)
		SELECT id,'stream','lead',?,json_object('name','stream','brief',?,'assignment','Review','request_id',?),
		'{"provider":"codex"}','running',?,epoch,?,'stream#1','sess-stream',CASE WHEN ?>=2 THEN 'sess-stream#1' END,
		json_object('path',?,'branch','topic','changed_files',2) FROM swarms`,
		in.RequestID, in.Brief, in.RequestID, step, now.UnixMilli(), step, h.lastResult.Path)
	h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if h.admitted[q.IdempotencyKey] {
			return contracts.SessionPromptStatusResult{State: promptStateCompleted, TurnID: "accepted"}, nil
		}
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
	}
	return p, c, h, in, now
}

func testRestartCancellation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		step    int
		created bool
	}{
		{"reservation", 1, false}, {"lost creation reply", 1, true}, {"saved child", 2, true},
	} {
		t.Run("Should cancel a stale "+tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, h, in, now := interruptedRestart(t, tc.step, tc.created)
			requireReconciliation(t, p, c, now.Add(2*time.Minute-time.Millisecond))
			if number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE state='running'") != 1 {
				t.Fatal("early cancellation")
			}
			requireReconciliation(t, p, c, now.Add(2*time.Minute))
			if !tc.created {
				if len(h.retired) != 0 {
					t.Fatalf("unexpected cleanup: %v", h.retired)
				}
				h.children[h.creates[0].Annotation.Key+"/stream#1"] = contracts.SessionsChildCreateResult{
					SessionID: "sess-stream#1",
					Worktree:  &h.lastResult,
				}
			}
			requireReconciliation(t, p, c, now.Add(4*time.Minute))
			requireReconciliation(t, p, c, now.Add(6*time.Minute))
			_, err := p.restart(t.Context(), c, in)
			wantCode(t, err, "restart_interrupted")
			if !slices.Equal(h.retired, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsArchive}) ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE state='live' AND session_id='sess-stream'") != 1 ||
				number(
					t,
					c.db,
					`SELECT COUNT(*) FROM member_restarts WHERE child_archived=1
					AND session_id='sess-stream#1' AND failure_code='restart_interrupted'`,
				) != 1 ||
				number(t, c.db, "SELECT COUNT(*) FROM orphan_checkout_cleanup") != 0 {
				t.Fatalf("cancellation changed the member or checkout: %v", h.retired)
			}
			assertRestartNotice(
				t,
				c,
				h,
				"Swarm canceled the restart of stream, because it was interrupted. stream keeps its present session.",
			)
		})
	}
	t.Run("Should recheck the journal after a concurrent restart", testRestartDuringRecovery)
	t.Run("Should cancel immediately after the epoch changes", func(t *testing.T) {
		t.Parallel()
		p, c, h, _, now := interruptedRestart(t, 2, true)
		if _, err := pause(t.Context(), c, controlInput{}); err != nil {
			t.Fatal(err)
		}
		requireReconciliation(t, p, c, now)
		if number(t, c.db, "SELECT child_archived FROM member_restarts") != 1 || len(h.prompts) != 1 {
			t.Fatal("pause did not cancel the child")
		}
	})
	t.Run("Should retry a failed archive", testRestartArchiveRetry)
	t.Run("Should find late children with one catalog read at finish", testRestartCatalogAtFinish)
	t.Run("Should retain the parent checkout after incomplete helper cleanup", testHelperRestartCleanup)
	t.Run("Should repair a late child after finish even if it needs a stop", testLateRestartChild)
}

func testRestartCatalogAtFinish(t *testing.T) {
	t.Parallel()
	_, c, h, in, _ := interruptedRestart(t, restartReserved, true)
	applySQL(t, c.db, "UPDATE member_restarts SET state='failed', child_archived=1")
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES(2) UNION ALL SELECT i+1 FROM n WHERE i<251)
		INSERT INTO member_restarts (swarm_id, member_name, requested_by, request_id, request_json, runtime_json,
			state, step, epoch, started_ms, child_name, previous_session_id, child_archived)
		SELECT swarm_id, member_name, requested_by, 'refused-' || i, request_json, runtime_json, 'failed', 1,
			epoch, started_ms, 'stream#' || i, previous_session_id, 1 FROM member_restarts CROSS JOIN n
		WHERE request_id=?`, in.RequestID)
	list, reads := h.onList, 0
	h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		reads++
		return list(q)
	}
	request, archives := h.onRequest, 0
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsArchive && lifecycleTargetID(t, args) == "sess-stream#1" {
			archives++
		}
		return request(method, args, out)
	}
	reply, err := finish(t.Context(), c, finishInput{Summary: "Complete"})
	if err != nil || reply.State != stateFinished || reads != 1 || archives != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE child_archived=1") != 251 {
		t.Fatalf("finish = %+v, reads = %d, archives = %d, error = %v", reply, reads, archives, err)
	}
}

// Stop the fixture after the host reply and the step 2 commit, before the stop decision.
func interruptAfterCreate(t *testing.T, c call, in restartInput) {
	t.Helper()
	ctx := t.Context()
	a, err := c.actor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := lockMemberControl(ctx, c, a)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	r, err := reserveRestart(ctx, c, a, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := createRestartChild(ctx, c, &r); err != nil {
		t.Fatal(err)
	}
}

func testHelperRestartCleanup(t *testing.T) {
	t.Parallel()
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should keep the warning with an external archive = %t", external), func(t *testing.T) {
			t.Parallel()
			testRetainedHelperCheckout(t, external)
		})
	}
}

func testRetainedHelperCheckout(t *testing.T, external bool) {
	t.Helper()
	p, c, h, in := restartFixture(t, checkoutOwn)
	parent := memberCall(c, in.Name)
	helper := addTestInput("tests")
	helper.Workspace = checkoutShared
	id := h.creates[0].Annotation.Key
	for _, name := range []string{"tests", "tests#1"} {
		h.children[id+"/"+name] = contracts.SessionsChildCreateResult{
			SessionID: "sess-" + name,
			Worktree:  &h.lastResult,
		}
	}
	if _, err := p.add(t.Context(), parent, helper); err != nil {
		t.Fatal(err)
	}
	in.Name = helper.Name
	interruptAfterCreate(t, parent, in)
	request := h.onRequest
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsArchive {
			if a, ok := args.(contracts.SessionArchiveParams); ok && a.SessionID == "sess-tests#1" {
				return true, hostFailure(cleanupIncomplete, "")
			}
		}
		if method == sdk.HostAPIMethodWorktreesRemove {
			t.Error("removed the shared checkout despite incomplete helper cleanup")
		}
		return request(method, args, out)
	}
	if external {
		now := time.Now().Add(2 * restartTimeout)
		requireReconciliation(t, p, c, now)
		list := h.onList
		h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
			page, err := list(q)
			for i := range page.Sessions {
				page.Sessions[i].Archived = strings.HasPrefix(page.Sessions[i].ID, "sess-tests")
			}
			return page, err
		}
		requireReconciliation(t, p, c, now.Add(time.Minute))
		if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='tests' AND state='retired'") != 1 {
			t.Fatal("expected the reconciliation to retire the archived helper")
		}
	}
	result, err := retire(t.Context(), c, retireInput{Name: "stream"})
	if err != nil || result.Worktree.Removed || result.Worktree.KeptReason != cleanupIncomplete ||
		len(result.Warnings) != 1 || number(t, c.db, "SELECT COUNT(*) FROM members WHERE state='retired'") != 2 {
		t.Fatalf("parent retirement = %+v, %v", result, err)
	}
}

func testCanceledChildWarning(t *testing.T) {
	t.Parallel()
	for _, arrival := range []string{"saved", "late"} {
		t.Run("Should retain the checkout after incomplete cleanup of a "+arrival+" child", func(t *testing.T) {
			t.Parallel()
			step := restartReserved
			if arrival == "saved" {
				step = restartCreated
			}
			p, c, h, in, now := interruptedRestart(t, step, arrival == "saved")
			request := h.onRequest
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsArchive {
					if a, ok := args.(contracts.SessionArchiveParams); ok && a.SessionID == "sess-stream#1" {
						return true, hostFailure(cleanupUnsupported, "")
					}
				}
				if method == sdk.HostAPIMethodWorktreesRemove {
					t.Error("removed a checkout with unverified processes")
				}
				return request(method, args, out)
			}
			requireReconciliation(t, p, c, now.Add(restartTimeout))
			if arrival == "late" {
				h.children[h.creates[0].Annotation.Key+"/stream#1"] = contracts.SessionsChildCreateResult{
					SessionID: "sess-stream#1", Worktree: &h.lastResult,
				}
				requireReconciliation(t, p, c, now.Add(2*restartTimeout))
			}
			result, err := retire(t.Context(), c, retireInput{Name: in.Name})
			if err != nil || result.Worktree.Removed || result.Worktree.KeptReason != cleanupUnsupported ||
				!slices.Equal(result.Warnings, cleanupWarnings(cleanupUnsupported)) {
				t.Fatalf("retirement after cancellation = %+v, %v", result, err)
			}
		})
	}
}

func testCanceledChildStopCause(t *testing.T) {
	t.Parallel()
	for _, readable := range []bool{true, false} {
		t.Run(fmt.Sprintf("Should keep the cause with a readable catalog %t", readable), func(t *testing.T) {
			t.Parallel()
			_, c, h, in, _ := interruptedRestart(t, restartCreated, true)
			applySQL(t, c.db, "UPDATE members SET activity='working', stopped_by='lead' WHERE name='stream'")
			h.sessionActivities = map[string]string{
				"sess-stream": activityStopped, "sess-stream#1": activityWorking,
			}
			if !readable {
				h.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					return contracts.SessionsAnnotatedListResult{}, errInterrupted
				}
			}
			request := h.onRequest
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsArchive {
					return true, errInterrupted
				}
				return request(method, args, out)
			}
			c.caller, c.subject, c.invocation = sdk.ToolCaller{Kind: callerHuman}, "sess-lead", "stop"
			result, err := stop(t.Context(), c, controlInput{SwarmID: h.creates[0].Annotation.Key})
			if !errors.Is(err, errInterrupted) || !slices.Equal(result.Stopped, []string{in.Name}) {
				t.Fatalf("stop = %+v, %v", result, err)
			}
			if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='stream' AND stopped_by='lead'") != 1 {
				t.Fatal("the stop of the canceled child replaced who stopped the member")
			}
		})
	}
}

func testRestartArchiveRetry(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a canceled child cleanup warning", testCanceledChildWarning)
	t.Run("Should keep who stopped a member when only its canceled child stops", testCanceledChildStopCause)
	const blindStop, blindMember = "stop without a catalog", "stop_member without its second catalog read"
	for _, op := range []string{"finish", "retire", "stop", blindStop, "stop_member", blindMember, "sweep"} {
		t.Run("Should retry the lost child archive after a failed "+op, func(t *testing.T) {
			t.Parallel()
			p, c, h, _, now := interruptedRestart(t, 1, true)
			h.sessionActivities = map[string]string{"sess-stream#1": activityWorking}
			stopsSwarm := op == "stop" || op == blindStop
			stopsMember := op == "stop_member" || op == blindMember
			if stopsSwarm || stopsMember {
				h.sessionActivities["sess-stream"] = activityWorking
			}
			request := h.onRequest
			var stopped []string
			attempts := 0
			errCatalog := errors.New("session catalog unavailable")
			failedRead := map[string]int{blindStop: 1, blindMember: 2}[op]
			if failedRead != 0 {
				list, reads := h.onList, 0
				h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					if attempts == 1 {
						reads++
						if reads == failedRead {
							return contracts.SessionsAnnotatedListResult{}, errCatalog
						}
					}
					return list(q)
				}
			}
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsStop {
					stopped = append(stopped, lifecycleTargetID(t, args))
				}
				if method == sdk.HostAPIMethodWorktreesRemove {
					if op == "sweep" {
						t.Error("removed dirty checkout")
					}
					return true, hostFailure(worktreeDirty, "")
				}
				if method == sdk.HostAPIMethodSessionsArchive && lifecycleTargetID(t, args) == "sess-stream#1" {
					attempts++
					if attempts == 1 {
						return true, errInterrupted
					}
				}
				return request(method, args, out)
			}
			run := func() error {
				switch op {
				case "stop", blindStop:
					_, err := stop(t.Context(), c, controlInput{})
					return err
				case "stop_member", blindMember:
					_, err := stopMember(t.Context(), c, memberInput{Name: "stream"})
					return err
				case "finish":
					_, err := finish(t.Context(), c, finishInput{Summary: "Complete"})
					return err
				case "retire":
					_, err := retire(t.Context(), c, retireInput{Name: "stream"})
					return err
				default:
					return p.reconcileWorkspace(t.Context(), c.workspace, h, now.Add(2*time.Minute))
				}
			}
			if err := run(); !errors.Is(err, errInterrupted) || errors.Is(err, errCatalog) != (failedRead != 0) ||
				number(t, c.db, "SELECT child_archived FROM member_restarts") != 0 {
				t.Fatalf("archive error = %v", err)
			}
			if stopsSwarm {
				assertReconcileState(t, c.db, h.creates[0].Annotation.Key, statePaused)
			}
			if (stopsSwarm || stopsMember || op == "finish") &&
				(!slices.Contains(stopped, "sess-stream") || !slices.Contains(stopped, "sess-stream#1")) {
				t.Fatalf("stopped = %v, want the member and its canceled replacement", stopped)
			}
			if op == "finish" {
				if number(
					t,
					c.db,
					"SELECT COUNT(*) FROM swarms WHERE state='paused' AND final_summary='Complete'",
				) != 1 {
					t.Fatal("finish lost its intent after an archive error")
				}
				requireReconciliation(t, p, c, now)
				assertReconcileState(t, c.db, h.creates[0].Annotation.Key, stateFinished)
			} else if err := run(); err != nil {
				t.Fatal(err)
			}
			if number(t, c.db, "SELECT child_archived FROM member_restarts") != 1 {
				t.Fatal("the retry did not archive the child")
			}
			requireReconciliation(t, p, c, now.Add(3*time.Minute))
			requireReconciliation(t, p, c, now.Add(5*time.Minute))
			if attempts != 2 || number(t, c.db, "SELECT COUNT(*) FROM orphan_checkout_cleanup") != 0 {
				t.Fatalf("archive attempts = %d", attempts)
			}
		})
	}
}

func testLateRestartChild(t *testing.T) {
	t.Parallel()
	p, c, h, _, now := interruptedRestart(t, 1, false)
	if _, err := finish(t.Context(), c, finishInput{Summary: "Complete"}); err != nil {
		t.Fatal(err)
	}
	h.children[h.creates[0].Annotation.Key+"/stream#1"] = contracts.SessionsChildCreateResult{
		SessionID: "sess-stream#1",
		Worktree:  &h.lastResult,
	}
	var calls []sdk.HostAPIMethod
	request := h.onRequest
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodWorktreesRemove:
			t.Error("removed the late checkout")
		case sdk.HostAPIMethodSessionsArchive, sdk.HostAPIMethodSessionsStop:
			if lifecycleTargetID(t, args) != "sess-stream#1" {
				t.Error("wrong child")
			}
			calls = append(calls, method)
			if len(calls) == 1 {
				return true, errInterrupted
			}
			if len(calls) == 2 {
				return true, hostFailure("session_archive_requires_stopped", "")
			}
		}
		return request(method, args, out)
	}
	if err := p.reconcileWorkspace(t.Context(), c.workspace, h, now); !errors.Is(err, errInterrupted) ||
		number(t, c.db, "SELECT child_archived FROM member_restarts") != 0 {
		t.Fatalf("late archive = %v", err)
	}
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now)
	if !slices.Equal(calls, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsArchive, sdk.HostAPIMethodSessionsArchive,
		sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive}) ||
		number(
			t,
			c.db,
			"SELECT child_archived FROM member_restarts",
		) != 1 || number(t, c.db, "SELECT COUNT(*) FROM orphan_checkout_cleanup") != 0 {
		t.Fatalf("late child operations = %v", calls)
	}
}

func assertRestartNotice(t *testing.T, c call, h *restartHost, body string) {
	t.Helper()
	count := 0
	for i := range h.prompts {
		if h.prompts[i].SessionID == "sess-lead" && strings.Contains(h.prompts[i].Message, body) {
			count++
		}
	}
	if count != 1 || number(t, c.db, "SELECT COUNT(*) FROM messages WHERE kind='system' AND text=?", body) != 1 {
		t.Fatalf("expected one notice %q on the feed and in lead prompts: %+v", body, h.prompts)
	}
}

func testRestartCompletion(t *testing.T) {
	t.Parallel()
	phases := []string{"before stop", "lost stop reply", "archive failure", "pause", "missing lead", "cleanup warning"}
	for _, phase := range phases {
		t.Run("Should recover after "+phase, func(t *testing.T) {
			t.Parallel()
			p, c, h, in, now := interruptedRestart(t, 3, true)
			ctx := t.Context()
			request := h.onRequest
			failed := false
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				switch {
				case method == sdk.HostAPIMethodSessionsStop && phase == "lost stop reply" && !failed:
					failed = true
					return true, errInterrupted
				case method == sdk.HostAPIMethodSessionsArchive && phase == "archive failure" && !failed:
					failed = true
					return true, errInterrupted
				case method == sdk.HostAPIMethodSessionsArchive && phase == "cleanup warning":
					if target, ok := args.(contracts.SessionArchiveParams); ok && target.SessionID == "sess-stream" {
						return true, hostFailure(cleanupUnsupported, "")
					}
				case method == sdk.HostAPIMethodWorktreesRemove:
					t.Error("removed a checkout with incomplete process cleanup")
				}
				return request(method, args, out)
			}
			list := h.onList
			switch phase {
			case "lost stop reply", "archive failure":
				_, err := p.restart(ctx, c, in)
				if phase == "archive failure" {
					wantCode(t, err, "restart_incomplete")
				} else if !errors.Is(err, errInterrupted) {
					t.Fatal(err)
				}
				if len(h.prompts) != 1 {
					t.Fatal("prompt before archive")
				}
			case "missing lead":
				h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					rows, err := list(q)
					rows.Sessions = rows.Sessions[1:]
					return rows, err
				}
			case "pause", "cleanup warning":
				if _, err := pause(ctx, c, controlInput{}); err != nil {
					t.Fatal(err)
				}
			}
			requireReconciliation(t, p, c, now)
			if phase == "pause" || phase == "missing lead" || phase == "cleanup warning" {
				if len(h.prompts) != 1 ||
					number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE step=5 AND delivery='pending'") != 1 {
					t.Fatal("paused restart did not close the old session and hold the prompt")
				}
				h.onList = list
				if _, err := resume(ctx, c, controlInput{}); err != nil {
					t.Fatal(err)
				}
				requireReconciliation(t, p, c, now)
			}
			assertRecoveredRestart(t, p, c, h, in, now)
			if phase == "cleanup warning" {
				reply := requireRestart(t, p, c, in)
				retired, err := retire(ctx, c, retireInput{Name: in.Name})
				if err != nil || len(reply.Warnings) != 1 || retired.Worktree.KeptReason != cleanupUnsupported {
					t.Fatalf("warning = %+v, %+v, %v", reply, retired, err)
				}
			}
		})
	}
	t.Run("Should resolve prompt receipts before delivery", testRestartReceiptRecovery)
	t.Run("Should refuse the first message for a deleted replacement", testMissingRestartChild)
	t.Run("Should deliver the first message before a mention held through resume", testResumeRestartMention)
	t.Run("Should report a stopped session and preserve a refusal", testRestartRefused)
}

func assertRecoveredRestart(t *testing.T, p *provider, c call, h *restartHost, in restartInput, now time.Time) {
	t.Helper()
	requireReconciliation(t, p, c, now.Add(2*time.Minute))
	requireReconciliation(t, p, c, now.Add(4*time.Minute))
	if number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='sent'") != 1 ||
		number(
			t,
			c.db,
			"SELECT COUNT(*) FROM members WHERE session_id='sess-stream#1' AND state='live' AND restarts=1",
		) != 1 {
		t.Fatal("background recovery did not complete the switch")
	}
	result := requireRestart(t, p, c, in)
	if !result.MessageSent || result.SessionID != "sess-stream#1" ||
		!h.admitted["swarm:"+h.creates[0].Annotation.Key+":first:stream#1"] {
		t.Fatalf("replay = %+v, prompts = %+v", result, h.prompts)
	}
	assertRestartNotice(
		t,
		c,
		h,
		fmt.Sprintf(
			"Swarm finished the restart of stream after an interruption. Its new session has brief #%d.",
			result.BriefSeq,
		),
	)
}

func testMissingRestartChild(t *testing.T) {
	t.Parallel()
	p, c, h, in, now := interruptedRestart(t, restartStopping, true)
	missing := sdk.NewRPCError(sdk.HostAPINotFoundCode, "not found", details{"resource": hostResourceSession})
	request := h.onRequest
	failure := errInterrupted
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsUsage && lifecycleTargetID(t, args) == "sess-stream#1" {
			return true, failure
		}
		return request(method, args, out)
	}
	if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
		t.Fatalf("temporary usage error = %v", err)
	}
	failure = missing
	delete(h.children, h.creates[0].Annotation.Key+"/stream#1")
	status := h.onPromptStatus
	h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if q.SessionID == "sess-stream#1" {
			return contracts.SessionPromptStatusResult{}, missing
		}
		return status(q)
	}
	requireReconciliation(t, p, c, now)
	reply := requireRestart(t, p, c, in)
	if reply.MessageSent || reply.SessionID != "sess-stream#1" ||
		number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='refused'") != 1 ||
		number(t, c.db, "SELECT usage_baseline_tokens FROM members WHERE name='stream'") != 0 {
		t.Fatalf("missing child = %+v", reply)
	}
	want := fmt.Sprintf("Swarm did not send the first message. The new session of stream was deleted. "+
		"Brief #%d is in the feed. Assign the work to another member or add a member.", reply.BriefSeq)
	requireReconciliation(t, p, c, now.Add(2*time.Minute))
	again := requireRestart(t, p, c, in)
	if reply.Next != want || again.Next != want || again.MessageSent {
		t.Fatalf("deleted session guidance = %q, replay = %+v", reply.Next, again)
	}
	assertRestartNotice(t, c, h, want)
	retired, err := retire(t.Context(), c, retireInput{Name: in.Name})
	if err != nil || retired.State != stateRetired {
		t.Fatalf("retirement = %+v, %v", retired, err)
	}
}

func testResumeRestartMention(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver a queued mention after a person resumes and step 2 is canceled", testResumePriorMention)
	p, c, h, in, now := interruptedRestart(t, restartStopping, true)
	ctx := t.Context()
	if _, err := pause(ctx, c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requireReconciliation(t, p, c, now)
	requirePost(t, c, postInput{Text: "@stream Check the invoice.", RequestID: "held-mention"})
	if _, err := resume(ctx, c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	if len(h.prompts) != 1 {
		t.Fatalf("premature wake = %+v", h.prompts)
	}
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(time.Minute))
	reply := requireRestart(t, p, c, in)
	var keys []string
	for i := range h.prompts {
		q := &h.prompts[i]
		if q.SessionID == reply.SessionID {
			if q.RequireSenderReservation || !h.admitted[q.IdempotencyKey] {
				t.Fatalf("unexpected sender or failed admission: %+v", q)
			}
			keys = append(keys, q.IdempotencyKey)
		}
	}
	if !reply.MessageSent || len(keys) != 2 || !strings.HasSuffix(keys[0], ":first:stream#1") ||
		!strings.Contains(keys[1], ":wake:") {
		t.Fatalf("delivery order = %v", keys)
	}
}

func testResumePriorMention(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	ctx := t.Context()
	h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "prior"}, nil
	}
	requirePost(t, c, postInput{Text: "@stream Check the invoice.", RequestID: "prior"})
	if len(h.prompts) != 2 || h.prompts[1].InvocationID == "" || h.prompts[1].ExtensionNotice {
		t.Fatalf("expected the original sender for the queued mention: %+v", h.prompts)
	}
	h.onPrompt = nil
	interruptAfterCreate(t, c, in)
	h.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "prior"}, nil
	}
	if held, err := pause(ctx, c, controlInput{}); err != nil || held.HeldWakes != 1 {
		t.Fatalf("pause = %+v, %v", held, err)
	}
	h.onPromptStatus = nil
	if _, err := resume(ctx, operatorCall(c, "sess-lead"), controlInput{}); err != nil {
		t.Fatal(err)
	}
	if len(h.prompts) != 2 {
		t.Fatalf("wake before cancellation = %+v", h.prompts)
	}
	now := time.Now()
	requireReconciliation(t, p, c, now)
	requireReconciliation(t, p, c, now.Add(time.Minute))
	deliveries := 0
	for i := 2; i < len(h.prompts); i++ {
		q := &h.prompts[i]
		if q.SessionID == "sess-stream" {
			if q.RequireSenderReservation || !h.admitted[q.IdempotencyKey] ||
				!strings.Contains(q.IdempotencyKey, ":wake:") {
				t.Fatalf("failed background delivery = %+v", q)
			}
			deliveries++
		}
	}
	if deliveries != 1 || number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE state='failed'") != 1 {
		t.Fatalf("deliveries after cancellation = %d, prompts = %+v", deliveries, h.prompts)
	}
}

func testExtensionReservation(t *testing.T) {
	t.Parallel()
	p, c, h, in, now := interruptedRestart(t, restartStopping, true)
	h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{}, errInterrupted
	}
	err := p.reconcileWorkspace(t.Context(), c.workspace, h, now)
	if !errors.Is(err, errInterrupted) || len(h.prompts) != 2 {
		t.Fatalf("interruption = %v, prompts = %+v", err, h.prompts)
	}
	first := h.prompts[1]
	if first.InvocationID != "" || first.RequireSenderReservation {
		t.Fatalf("expected an extension prompt, got %+v", first)
	}
	// This reservation has no sender. The fake rejects guarded retries without a matching sender.
	h.onPrompt = nil
	status := h.onPromptStatus
	h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if q.IdempotencyKey == first.IdempotencyKey && !h.admitted[q.IdempotencyKey] {
			return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReservationRetryable: true}, nil
		}
		return status(q)
	}
	requireReconciliation(t, p, c, now)
	assertRecoveredRestart(t, p, c, h, in, now)
	attempts := 0
	for i := range h.prompts {
		q := &h.prompts[i]
		if q.IdempotencyKey == first.IdempotencyKey {
			attempts++
			if q.Message != first.Message || q.InvocationID != "" || q.RequireSenderReservation {
				t.Fatalf("changed extension request: %+v", q)
			}
		}
	}
	if attempts != 2 || !h.admitted[first.IdempotencyKey] {
		t.Fatalf("attempts = %d, admissions = %v", attempts, h.admitted)
	}
}

func testRestartReceiptRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should retry an interrupted extension reservation once", testExtensionReservation)
	for _, outcome := range []string{"missing", "reserved", "busy", "accepted"} {
		t.Run("Should recover a "+outcome+" receipt", func(t *testing.T) {
			t.Parallel()
			p, c, h, in := restartFixture(t, checkoutShared)
			ctx, now := t.Context(), time.Now()
			h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, errInterrupted
			}
			if _, err := p.restart(ctx, c, in); !errors.Is(err, errInterrupted) {
				t.Fatal(err)
			}
			original := h.prompts[1]
			h.onPrompt = nil
			requirePost(t, c, postInput{Text: "@stream Review the invoice.", RequestID: "later"})
			if len(h.prompts) != 2 {
				t.Fatal("wake during restart")
			}
			switch outcome {
			case "accepted":
				h.admitted[original.IdempotencyKey] = true
			case "reserved":
				h.reserveSender(t, original)
			case "busy":
				err := p.reconcileWorkspace(ctx, c.workspace, h, now)
				if err == nil || !strings.Contains(err.Error(), "first message admission is still in progress") ||
					len(h.prompts) != 2 ||
					number(t, c.db, "SELECT step FROM member_restarts") != 5 {
					t.Fatalf("overlapping admission = %v, %+v", err, h.prompts)
				}
				h.admitted[original.IdempotencyKey] = true
			case "missing":
				h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
					if h.admitted[q.IdempotencyKey] {
						return contracts.SessionPromptStatusResult{State: promptStateCompleted}, nil
					}
					return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
				}
			}
			requireReconciliation(t, p, c, now)
			assertRecoveredRestart(t, p, c, h, in, now)
			attempts, wakes := 0, 0
			for i := range h.prompts {
				q := &h.prompts[i]
				if q.SessionID != original.SessionID {
					continue
				}
				if q.IdempotencyKey != original.IdempotencyKey {
					if q.RequireSenderReservation || !h.admitted[q.IdempotencyKey] {
						t.Fatalf("the delayed mention had no sender reservation: %+v", q)
					}
					wakes++
					continue
				}
				attempts++
				if q.Message != original.Message ||
					attempts > 1 && (q.InvocationID != "" || q.RequireSenderReservation != (outcome == "reserved")) {
					t.Fatalf("changed first prompt = %+v", q)
				}
			}
			want := 1
			if outcome == "missing" || outcome == "reserved" {
				want++
			}
			if attempts != want || wakes != 1 {
				t.Fatalf("attempts = %d, wakes = %d, prompts = %+v", attempts, wakes, h.prompts)
			}
		})
	}
}

func testRestartRefused(t *testing.T) {
	t.Parallel()
	t.Run("Should tell the lead why recovery could not send the first message", func(t *testing.T) {
		t.Parallel()
		p, c, h, in, now := interruptedRestart(t, restartStopping, true)
		h.onPrompt = func(q contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			if q.SessionID == "sess-stream#1" {
				return contracts.SessionPromptResult{}, hostFailure("session_not_active", "")
			}
			h.admitted[q.IdempotencyKey] = true
			return contracts.SessionPromptResult{Disposition: "started", TurnID: "notice"}, nil
		}
		requireReconciliation(t, p, c, now)
		requireReconciliation(t, p, c, now.Add(2*time.Minute))
		reply := requireRestart(t, p, c, in)
		want := fmt.Sprintf("Swarm restarted stream, but did not send its first message: session_not_active. "+
			"Mention it to start. Its brief #%d is unread.", reply.BriefSeq)
		if reply.MessageSent || reply.Next != want {
			t.Fatalf("recovered refusal = %+v", reply)
		}
		assertRestartNotice(t, c, h, want)
	})
	for _, code := range []string{"session_stopped", wakeRefusalHopLimit} {
		t.Run("Should preserve "+code, func(t *testing.T) {
			t.Parallel()
			p, c, h, in := restartFixture(t, checkoutShared)
			h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, hostFailure(code, "")
			}
			reply := requireRestart(t, p, c, in)
			h.onPrompt = nil
			now := time.Now()
			requireReconciliation(t, p, c, now)
			requireReconciliation(t, p, c, now.Add(2*time.Minute))
			if reply.MessageSent || requireRestart(t, p, c, in).MessageSent ||
				number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE delivery='refused'") != 1 {
				t.Fatal("lost refusal")
			}
			notices := 0
			for i := 2; i < len(h.prompts); i++ {
				q := &h.prompts[i]
				if q.SessionID == reply.SessionID {
					t.Fatal("resent a refused prompt")
				}
				if q.SessionID == "sess-lead" && strings.Contains(q.Message, "Wake to stream: stopped") {
					notices++
				}
			}
			if code == "session_stopped" && notices != 1 {
				t.Fatalf("stopped notices = %d", notices)
			}
		})
	}
}

func testRestartSettlement(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"stop", "stop_member", "retire", "finish"} {
		for _, step := range []int{2, 3, 5} {
			t.Run(fmt.Sprintf("Should settle step %d before %s", step, op), func(t *testing.T) {
				t.Parallel()
				testSettleRestartAt(t, op, step)
			})
		}
	}
	t.Run("Should recover a finish after the old session failed to stop", testFinishDuringRestart)
	t.Run("Should preserve suppression after a failed stop", testFailedRestartStop)
	t.Run("Should reserve time to stop the roster", testRestartSettleDeadline)
	t.Run("Should stop the roster after a blocked wake withdrawal", testWithdrawalDeadline)
	t.Run("Should stop both known sessions after a blocked catalog read", testStopCatalogDeadline)
	t.Run("Should exclude the previous report from a committed restart", func(t *testing.T) {
		t.Parallel()
		_, c, _, _, _ := interruptedRestart(t, restartStopping, true)
		applySQL(t, c.db, "UPDATE members SET assignment_state='finished', done_summary_seq=2 WHERE name='stream'")
		result, err := finish(t.Context(), operatorCall(c, "sess-lead"), finishInput{DeriveOutcome: true})
		if err != nil || result.Outcome != outcomeCancelled {
			t.Fatalf("derived finish = %+v, %v", result, err)
		}
	})
	t.Run("Should stop other members and withdraw their queued wakes before a finish retry", testPartialRestartFinish)
	t.Run("Should settle a helper before the parent retires", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		parent := memberCall(c, in.Name)
		helper := addTestInput("tests")
		helper.Workspace = checkoutShared
		if _, err := p.add(t.Context(), parent, helper); err != nil {
			t.Fatal(err)
		}
		in.Name = helper.Name
		h.failPrompt = true
		if _, err := p.restart(t.Context(), parent, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		h.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
		}
		if _, err := retire(t.Context(), c, retireInput{Name: "stream"}); err != nil {
			t.Fatal(err)
		}
		requireReconciliation(t, p, c, time.Now())
		if len(h.prompts) != 2 || number(t, c.db, "SELECT COUNT(*) FROM members WHERE state='retired'") != 2 ||
			number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE delivery='canceled'") != 1 {
			t.Fatal("helper restart escaped retirement")
		}
	})
}

func testSettleRestartAt(t *testing.T, op string, step int) {
	t.Helper()
	ctx := t.Context()
	p, c, h, in, now := interruptedRestart(t, min(step, 3), true)
	if step == 5 {
		h.failPrompt = true
		if _, err := p.restart(ctx, c, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		h.admitted["swarm:"+h.creates[0].Annotation.Key+":first:stream#1"] = true
	}
	h.sessionActivities = map[string]string{"sess-stream": activityWorking, "sess-stream#1": activityWorking}
	if step == 5 {
		list := h.onList
		h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
			rows, err := list(q)
			for i := range rows.Sessions {
				if rows.Sessions[i].ID == "sess-stream#1" {
					rows.Sessions[i].Activity = activityIdle
					rows.Sessions[i].State = "active"
				}
			}
			return rows, err
		}
	}
	var stopped, archived []string
	request := h.onRequest
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsArchive:
			archived = append(archived, lifecycleTargetID(t, args))
		case sdk.HostAPIMethodSessionsStop:
			stopped = append(stopped, lifecycleTargetID(t, args))
		}
		return request(method, args, out)
	}
	var err error
	switch op {
	case "stop":
		_, err = stop(ctx, c, controlInput{})
	case "stop_member":
		_, err = stopMember(ctx, c, memberInput{Name: in.Name})
	case "retire":
		_, err = retire(ctx, c, retireInput{Name: in.Name})
	case "finish":
		_, err = finish(ctx, c, finishInput{Summary: "Complete"})
	}
	if err != nil {
		t.Fatal(err)
	}
	current, other := "sess-stream", "sess-stream#1"
	if step >= 3 {
		current, other = other, current
	}
	closing := op == "finish" || op == "retire"
	if !slices.Contains(stopped, current) || step < 5 && !slices.Contains(archived, other) ||
		step == 3 && !slices.Contains(stopped, other) || closing && !slices.Contains(archived, current) {
		t.Fatalf("stopped = %v, archived = %v", stopped, archived)
	}
	requireReconciliation(t, p, c, now.Add(3*time.Minute))
	reply, err := p.restart(ctx, c, in)
	if step == 2 {
		wantCode(t, err, "restart_interrupted")
		assertNoRestartCancellation(t, c)
	} else if err != nil || reply.MessageSent != (step == 5) {
		t.Fatalf("replay = %+v, %v", reply, err)
	}
	if step == 3 &&
		(number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='stream' AND read_seq < brief_seq") != 1 ||
			number(t, c.db, `SELECT COUNT(*) FROM member_restarts WHERE state='done'
			AND delivery='canceled' AND prompt_text IS NULL`) != 1) {
		t.Fatal("suppression did not preserve the unread brief")
	}
	if len(h.prompts) != 1 {
		t.Fatalf("unexpected delivery = %+v", h.prompts)
	}
}

func testRestartDuringRecovery(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	h.onCreate = func() { close(started); <-release }
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result := make(chan error, 2)
	go func() { _, err := p.restart(ctx, c, in); result <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// The background host has a snapshot from before the switch.
	background := &testHost{admitted: make(map[string]bool)}
	setReconcileCatalog(t, background, snapshot(id, "sess-lead", roleLead, roleLead, activityIdle),
		snapshot(id, "sess-stream", roleMember, in.Name, activityFailed))
	go func() { result <- p.reconcileWorkspace(ctx, c.workspace, background, time.Now().Add(3*time.Minute)) }()
	waitForSwarmLock(t, &c.db.gates, id, 2)
	unblock()
	for range 2 {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	if len(h.prompts) != 2 || len(background.prompts) != 0 || len(background.retired) != 0 ||
		number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='sent'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE 'Swarm % the restart of %'") != 0 {
		t.Fatal("the stale pass interfered with the active restart")
	}
}

func assertNoRestartCancellation(t *testing.T, c call) {
	t.Helper()
	if number(
		t,
		c.db,
		`SELECT COUNT(*) FROM messages WHERE kind='system' AND text LIKE 'Swarm canceled the restart%'`,
	) != 0 ||
		number(t, c.db, `SELECT COUNT(*) FROM provider_notice_events WHERE event_key GLOB 'restart:*'`) != 0 {
		t.Fatal("unexpected restart cancellation notice")
	}
}

func testFailedRestartStop(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"stop", "stop_member", "retire"} {
		t.Run("Should keep the brief unread after an interrupted "+op, func(t *testing.T) {
			t.Parallel()
			p, c, h, in, now := interruptedRestart(t, restartStopping, true)
			h.sessionActivities = map[string]string{"sess-stream": activityWorking, "sess-stream#1": activityWorking}
			ctx := t.Context()
			request := h.onRequest
			failed := false
			var stopped []string
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsStop {
					if !failed {
						failed = true
						return true, errInterrupted
					}
					session := lifecycleTargetID(t, args)
					stopped = append(stopped, session)
					h.sessionActivities[session] = activityIdle
				}
				return request(method, args, out)
			}
			var err error
			switch op {
			case "stop":
				var result stopResult
				result, err = stop(ctx, c, controlInput{})
				slices.Sort(stopped)
				if !slices.Equal(stopped, []string{"sess-stream", "sess-stream#1"}) ||
					!slices.Equal(result.Stopped, []string{in.Name}) {
					t.Fatalf("stopped sessions = %v, roster = %+v", stopped, result)
				}
			case "stop_member":
				_, err = stopMember(ctx, c, memberInput{Name: in.Name})
			case "retire":
				_, err = retire(ctx, c, retireInput{Name: in.Name})
			}
			if !errors.Is(err, errInterrupted) ||
				number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE step=3 AND delivery='canceled'") != 1 {
				t.Fatalf("suppression was not durable after %s: %v", op, err)
			}
			if op == "stop" {
				requireReconciliation(t, p, c, now)
				if _, err := resume(ctx, c, controlInput{}); err != nil {
					t.Fatal(err)
				}
			} else if requireRestart(t, p, c, in).MessageSent {
				t.Fatal("a repeated request sent the suppressed brief")
			}
			requireReconciliation(t, p, c, now.Add(time.Minute))
			reply := requireRestart(t, p, c, in)
			if op == "stop" && (h.sessionActivities["sess-stream"] != activityIdle ||
				h.sessionActivities[reply.SessionID] != activityIdle) {
				t.Errorf("sessions after recovery = %v", h.sessionActivities)
			}
			if reply.MessageSent || len(h.prompts) != 1 ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='stream' AND read_seq < brief_seq") != 1 ||
				number(
					t,
					c.db,
					"SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='canceled'",
				) != 1 {
				t.Fatalf("replay = %+v, prompts = %+v", reply, h.prompts)
			}
		})
	}
}

func acceptSecondRestart(t *testing.T, p *provider, c call, h *restartHost) {
	t.Helper()
	input := addTestInput("api")
	input.Workspace = checkoutShared
	if _, err := p.add(t.Context(), c, input); err != nil {
		t.Fatal(err)
	}
	h.failPrompt = true
	in := restartInput{Name: input.Name, Brief: "Check invoices", RequestID: "api-restart"}
	if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
		t.Fatalf("expected an interrupted first prompt, got %v", err)
	}
	h.admitted["swarm:"+h.creates[0].Annotation.Key+":first:api#1"] = true
}

type blockedWithdrawal struct{ sessionHost }

func (h blockedWithdrawal) SessionPromptStatus(
	ctx context.Context, q contracts.SessionPromptStatusParams,
) (contracts.SessionPromptStatusResult, error) {
	if q.SessionID == "sess-api" && strings.Contains(q.IdempotencyKey, ":wake:") {
		<-ctx.Done()
		return contracts.SessionPromptStatusResult{}, ctx.Err()
	}
	return h.sessionHost.SessionPromptStatus(ctx, q)
}

func testWithdrawalDeadline(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"stop", "finish"} {
		t.Run("Should preserve "+op+" when a queued mention blocks", func(t *testing.T) {
			t.Parallel()
			p, c, h, _, _ := interruptedRestart(t, restartStopping, true)
			input := addTestInput("api")
			input.Workspace = checkoutShared
			if _, err := p.add(t.Context(), c, input); err != nil {
				t.Fatal(err)
			}
			h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "blocked-mention"}, nil
			}
			requirePost(t, c, postInput{Text: "@api Check invoices.", RequestID: "queued-mention"})
			c.host = blockedWithdrawal{sessionHost: h}
			h.sessionActivities = map[string]string{"sess-stream#1": activityWorking}
			request := h.onRequest
			stopped := false
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsStop && lifecycleTargetID(t, args) == "sess-stream#1" {
					stopped = true
				}
				return request(method, args, out)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			var err error
			if op == "finish" {
				_, err = finish(ctx, c, finishInput{Summary: "Complete"})
				if number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE final_summary='Complete'") != 1 {
					t.Error("missing finish summary")
				}
			} else {
				_, err = stop(ctx, c, controlInput{})
			}
			if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || !stopped {
				t.Fatalf("withdrawal = %v, caller = %v, replacement stopped = %t", err, ctx.Err(), stopped)
			}
			assertReconcileState(t, c.db, h.creates[0].Annotation.Key, statePaused)
		})
	}
}

type blockedCatalog struct {
	sessionHost
	stopFailed bool
}

func (h *blockedCatalog) Request(ctx context.Context, method sdk.HostAPIMethod, args, out any) error {
	if method == sdk.HostAPIMethodSessionsStop && !h.stopFailed {
		h.stopFailed = true
		return errInterrupted
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.sessionHost.Request(ctx, method, args, out)
}

func (h *blockedCatalog) ListAnnotatedSessions(
	ctx context.Context, q contracts.SessionsListParams,
) (contracts.SessionsAnnotatedListResult, error) {
	if h.stopFailed {
		<-ctx.Done()
		return contracts.SessionsAnnotatedListResult{}, ctx.Err()
	}
	return h.sessionHost.ListAnnotatedSessions(ctx, q)
}

func testStopCatalogDeadline(t *testing.T) {
	t.Parallel()
	_, c, h, in, _ := interruptedRestart(t, restartStopping, true)
	request := h.onRequest
	var stopped []string
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsStop {
			stopped = append(stopped, lifecycleTargetID(t, args))
		}
		return request(method, args, out)
	}
	c.host = &blockedCatalog{sessionHost: h}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result, err := stop(ctx, c, controlInput{})
	slices.Sort(stopped)
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errInterrupted) || ctx.Err() != nil ||
		!slices.Equal(stopped, []string{"sess-stream", "sess-stream#1"}) ||
		!slices.Equal(result.Stopped, []string{in.Name}) {
		t.Fatalf("stop = %+v, %v, stopped = %v", result, err, stopped)
	}
}

type blockedRestartStop struct {
	sessionHost
	blocked bool
}

func (h *blockedRestartStop) Request(ctx context.Context, method sdk.HostAPIMethod, args, out any) error {
	if method == sdk.HostAPIMethodSessionsStop && !h.blocked {
		h.blocked = true
		<-ctx.Done()
		return ctx.Err()
	}
	return h.sessionHost.Request(ctx, method, args, out)
}

func testRestartSettleDeadline(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"stop", "finish"} {
		t.Run("Should preserve "+op+" when settlement times out", func(t *testing.T) {
			t.Parallel()
			p, c, h, _, _ := interruptedRestart(t, restartStopping, true)
			if op == "finish" {
				acceptSecondRestart(t, p, c, h)
			}
			request := h.onRequest
			var stopped []string
			h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsStop {
					stopped = append(stopped, lifecycleTargetID(t, args))
				}
				return request(method, args, out)
			}
			c.host = &blockedRestartStop{sessionHost: h}
			h.sessionActivities = map[string]string{"sess-stream": activityWorking, "sess-api#1": activityWorking}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			var err error
			if op == "stop" {
				var result stopResult
				result, err = stop(ctx, c, controlInput{})
				if !slices.Equal(result.Stopped, []string{"stream"}) {
					t.Errorf("stopped = %v", result.Stopped)
				}
			} else {
				_, err = finish(ctx, c, finishInput{Summary: "Complete"})
				if number(t, c.db, "SELECT COUNT(*) FROM swarms WHERE final_summary='Complete'") != 1 {
					t.Error("missing finish decision")
				}
				slices.Sort(stopped)
				if !slices.Equal(stopped, []string{"sess-api#1", "sess-stream", "sess-stream#1"}) ||
					number(
						t,
						c.db,
						"SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='sent'",
					) != 1 ||
					number(t, c.db, "SELECT retire_step FROM members WHERE name='stream'") != 0 {
					t.Fatalf("finish did not settle and stop the second restart: %v", stopped)
				}
			}
			if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil ||
				number(t, c.db, "SELECT COUNT(*) FROM member_restarts WHERE delivery='canceled'") != 1 {
				t.Fatalf("settlement = %v, caller = %v", err, ctx.Err())
			}
			assertReconcileState(t, c.db, h.creates[0].Annotation.Key, statePaused)
		})
	}
}

func testPartialRestartFinish(t *testing.T) {
	t.Parallel()
	p, c, h, _, now := interruptedRestart(t, restartStopping, true)
	id := h.creates[0].Annotation.Key
	addLiveReconcileMember(t, c, id)
	h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "q-api"}, nil
	}
	requirePost(t, c, postInput{Text: "@api Review", RequestID: "pending-api"})
	h.onPrompt = nil
	status := h.onPromptStatus
	h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if q.SessionID == "sess-api" {
			return contracts.SessionPromptStatusResult{State: promptStateQueued, QueueEntryID: "q-api"}, nil
		}
		return status(q)
	}
	request := h.onRequest
	var stopped []string
	var withdrawn bool
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsStop:
			target := lifecycleTargetID(t, args)
			stopped = append(stopped, target)
			if target == "sess-stream" && len(stopped) == 1 {
				return true, errInterrupted
			}
		case cancelInputMethod:
			withdrawn = args.(contracts.SessionInputTargetParams).QueueEntryID == "q-api"
			return true, nil
		}
		return request(method, args, out)
	}
	_, err := finish(t.Context(), c, finishInput{Summary: "Complete"})
	// The failed settle comes first. The remaining stops run in parallel.
	if len(stopped) != 4 || stopped[0] != "sess-stream" {
		t.Fatalf("stop attempts = %v", stopped)
	}
	slices.Sort(stopped[1:])
	want := []string{"sess-stream", "sess-api", "sess-stream", "sess-stream#1"}
	if !errors.Is(err, errInterrupted) || !withdrawn || !slices.Equal(stopped, want) ||
		number(t, c.db, "SELECT retire_step FROM members WHERE name='stream'") != 0 ||
		number(t, c.db, "SELECT retire_step FROM members WHERE name='api'") != retireStopped {
		t.Fatalf("finish = %v, stopped = %v, withdrawn = %t", err, stopped, withdrawn)
	}
	requireReconciliation(t, p, c, now)
	assertReconcileState(t, c.db, id, stateFinished)
	if !slices.Equal(stopped, append(want, "sess-stream", "sess-stream#1")) {
		t.Fatalf("stops after recovery = %v", stopped)
	}
}

func testFinishDuringRestart(t *testing.T) {
	t.Parallel()
	p, c, h, _, now := interruptedRestart(t, 3, true)
	request := h.onRequest
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsStop {
			return true, errInterrupted
		}
		return request(method, args, out)
	}
	if _, err := finish(t.Context(), c, finishInput{Summary: "Complete"}); !errors.Is(err, errInterrupted) {
		t.Fatalf("finish error = %v", err)
	}
	h.onRequest = request
	requireReconciliation(t, p, c, now)
	assertReconcileState(t, c.db, h.creates[0].Annotation.Key, stateFinished)
	if number(t, c.db, `SELECT COUNT(*) FROM member_restarts WHERE state='done' AND delivery='canceled'`) != 1 ||
		number(t, c.db, `SELECT COUNT(*) FROM members WHERE state='retired' AND session_id='sess-stream#1'`) != 1 ||
		len(h.prompts) != 1 {
		t.Fatal("finish did not retire the replacement with its first message suppressed")
	}
}

func testReconcileWithoutRestart(t *testing.T) {
	t.Parallel()
	p, c, id, h := reconciliationFixture(t)
	setReconcileCatalog(t, h, snapshot(id, "sess-lead", roleLead, roleLead, activityIdle))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	release, err := c.db.controls.lock(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := p.reconcileWorkspace(ctx, c.workspace, h, time.Now()); err != nil {
		t.Fatal(err)
	}
}
