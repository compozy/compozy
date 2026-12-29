package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("Should fence open and paused swarms, stop working members and finish [UT-032]", testLifecycleTransitions)
	t.Run("Should withdraw only queued lead notices when finishing after a restart", testFinishQueuedNotices)
	t.Run("Should continue unfinished retirements and preserve the original summary [UT-032]", testFinishRetry)
	t.Run(
		"Should stop the whole roster before archiving and continue after a stop fails [UT-032]",
		testFinishStopFailure,
	)
	t.Run("Should stop all live members regardless of turn activity or pending requests", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "idle", "starting", "failed", "waiting", "stopped")
		catalog := map[string]contracts.AnnotatedSessionSummary{}
		var members []lifecycleMember
		for _, name := range []string{"idle", "starting", "failed", "waiting", "stopped"} {
			id := "sess-" + name
			members = append(members, lifecycleMember{name: name, sessionID: id})
			row := contracts.AnnotatedSessionSummary{Activity: name}
			row.State = "active"
			switch name {
			case "starting":
				row.State = "starting"
			case "waiting":
				row.Pending = contracts.SessionAnnotationPending{Questions: 1, Approvals: 1, Credentials: 1}
			case "stopped":
				row.State = "stopped"
				row.Activity = activityWorking
			}
			catalog[id] = row
		}
		got, err := stopCatalogMembers(
			t.Context(),
			c,
			actor{swarmID: id, role: roleLead},
			stopResult{},
			members,
			catalog,
		)
		if err != nil || !slices.Equal(got.Stopped, []string{"idle", "starting", "failed", "waiting"}) {
			t.Fatal(got, err)
		}
	})
	t.Run("Should discard only undispatched stops and prevent stale attribution without a catalog", func(t *testing.T) {
		t.Parallel()
		c, id, h := messageFixture(t, "api")
		member := lifecycleMember{name: "api", sessionID: "sess-api"}
		row := snapshot(id, member.sessionID, roleMember, member.name, activityWorking)
		lead := actor{swarmID: id, role: roleLead}
		operator := actor{swarmID: id, role: roleOperator}
		const pending = "SELECT COUNT(*) FROM members WHERE name='api' AND pending_stop_role IS NOT NULL"
		for _, step := range []struct {
			caller     actor
			dispatched bool
			wantLead   int
		}{
			{lead, false, 0},
			{lead, true, 1},
			{lead, false, 1},
			{operator, false, 1},
		} {
			ctx, cancel := context.WithCancel(t.Context())
			h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
				if method != sdk.HostAPIMethodSessionsStop {
					return false, nil
				}
				cancel()
				if step.dispatched {
					return true, ctx.Err()
				}
				return true, errors.Join(sdk.ErrCanceledBeforeDispatch, ctx.Err())
			}
			_, err := requestAttributedStop(ctx, c, step.caller, member, row, stopMemberResult{})
			cancel()
			if !errors.Is(err, context.Canceled) || number(t, c.db, pending) != step.wantLead ||
				number(t, c.db, pending+" AND pending_stop_role='lead' AND pending_stop_after=0") != step.wantLead {
				t.Fatalf("caller = %s, dispatched = %t, stop error = %v", step.caller.role, step.dispatched, err)
			}
		}
		h.onRequest = nil
		got, err := stopCatalogMembers(t.Context(), c, operator, stopResult{}, []lifecycleMember{member}, nil)
		if err != nil || !slices.Equal(got.Stopped, []string{"api"}) || number(t, c.db, pending) != 0 {
			t.Fatalf("emergency stop = %+v, %v", got, err)
		}
	})
	for _, tc := range []struct {
		name                   string
		firstState, retryState contracts.State
		retryRole, want        string
	}{
		{"leave the caller unknown for overlapping roles", "active", "active", roleOperator, ""},
		{"clear the caller when the operator joins a lead stop", "active", stateStopping, roleOperator, ""},
		{"keep the caller when the lead repeats its stop", "active", stateStopping, roleLead, roleLead},
		{"leave a stop without an initial request unattributed", stateStopping, stateStopping, roleLead, ""},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			c, id, h := messageFixture(t, "api")
			ctx := t.Context()
			member := lifecycleMember{name: "api", sessionID: "sess-api"}
			row := snapshot(id, member.sessionID, roleMember, member.name, activityWorking)
			row.State = tc.firstState
			h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
				if method == sdk.HostAPIMethodSessionsStop {
					return true, errInterrupted
				}
				return false, nil
			}
			for _, role := range []string{roleLead, tc.retryRole, tc.retryRole} {
				a := actor{swarmID: id, role: role}
				_, err := stopMemberSession(ctx, c, a, member, row, true)
				if !errors.Is(err, errInterrupted) {
					t.Fatalf("stop by %s = %v", role, err)
				}
				row.State = tc.retryState
			}
			row.State, row.Activity = activityStopped, activityStopped
			row.StopSeq, row.StoppedBy = 1, "extension:swarm"
			if err := saveMemberSnapshot(ctx, c.db, id, member.name, row); err != nil {
				t.Fatal(err)
			}
			const settled = `SELECT COUNT(*) FROM members WHERE name='api' AND last_stop_seq=1
				AND stopped_by IS NULLIF(?, '') AND pending_stop_after IS NULL AND pending_stop_role IS NULL`
			if number(t, c.db, settled, tc.want) != 1 {
				t.Fatalf("expected a settled stop with caller %q", tc.want)
			}
		})
	}
	t.Run("Should stop an adding member and report missing catalog entries [UT-032]", testStopAdding)
	t.Run("Should list kept checkouts in the final result and feed [UT-032]", testFinishKeptWorktrees)
	t.Run("Should journal retirement and retain the exact safe-removal refusal [UT-033]", testRetireWorktree)
	t.Run("Should archive with a warning and retain a checkout on an unsupported host", testRetireUnsupportedProcesses)
	t.Run("Should treat a checkout already gone before retirement as removed [UT-033]", testRetireMissingWorktree)
	t.Run("Should retire a failed addition without a session", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t)
		applySQL(t, c.db, `INSERT INTO members (swarm_id,name,kind,state) VALUES (?, 'api','member','add_failed')`, id)
		for range 2 {
			result, err := retire(t.Context(), c, retireInput{Name: "api"})
			if err != nil || result.State != stateRetired {
				t.Fatalf("retire failed addition: %+v, %v", result, err)
			}
		}
	})
	t.Run("Should retire a missing session and protect the lead [UT-033]", testRetireMissing)
	t.Run("Should retire a shared member without touching the inherited checkout [UT-033]", testRetireShared)
	t.Run("Should stop only a working live member under the caller's authority [UT-061]", testStopMember)
	t.Run("Should persist and report the durable member runtime [UT-034]", testChangeRuntime)
	t.Run("Should validate current limits and keep them separate from defaults [UT-035]", testChangeLimits)
	t.Run("Should pause at the spend limit, hold queued wakes, and resume after an increase [UT-038]", testSpendPause)
	t.Run("Should count known usage and pause when the limit is lowered [UT-038]", testPartialSpend)
	t.Run("Should count only usage after the lead and member join [UT-038]", testSpendBaselines)
}

func testSpendPause(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
		snapshot(id, "sess-api", roleMember, "api", "idle"))
	ctx := t.Context()
	var tokens int64 = 59
	host.onPrompt = func(_ contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "q-api"}, nil
	}
	host.onPromptStatus = func(_ contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: "queued", QueueEntryID: "q-api"}, nil
	}
	var cancellations int
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsUsageSummary:
			params := in.(contracts.SessionsUsageSummaryParams)
			if params.WorkspaceID != c.workspace || params.Annotation.Namespace != Name || params.Annotation.Key != id {
				t.Fatalf("usage query = %#v", params)
			}
			*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
				Sessions: []contracts.SessionUsageRow{
					{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(40))}},
					{SessionID: "sess-api", Usage: contracts.SessionUsage{TotalTokens: &tokens}},
				},
				Complete: true,
			}
			return true, nil
		case cancelInputMethod:
			cancellations++
			target := in.(contracts.SessionInputTargetParams)
			if target.SessionID != "sess-api" || target.QueueEntryID != "q-api" {
				t.Fatalf("canceled input = %#v", target)
			}
			return true, nil
		}
		return false, nil
	}
	setTestSpendLimit(t, c, "100")
	requirePost(t, c, postInput{Text: "@api Continue", RequestID: "queued-before-limit"})

	tokens++
	requireReconciliation(t, p, c, time.Now())
	got, err := status(ctx, c, statusInput{})
	if err != nil || got.State != statePaused || got.PauseCause != spendLimitCause ||
		got.Usage.TotalTokens != 100 || !got.Usage.Complete || got.Counts.NeedsOperator != 1 ||
		got.Wakes.Held != 1 || cancellations != 1 || len(host.prompts) != 1 {
		t.Fatalf("spend pause = %#v, cancellations = %d, err = %v", got, cancellations, err)
	}
	if count := number(
		t,
		c.db,
		"SELECT COUNT(*) FROM messages WHERE kind = 'system' AND text LIKE '%spend limit%'",
	); count != 1 {
		t.Fatalf("spend-limit messages = %d, want 1", count)
	}
	operator := c
	operator.caller, operator.subject = sdk.ToolCaller{Kind: "human"}, "sess-lead"
	_, err = resume(ctx, operator, controlInput{})
	wantCode(t, err, codeSwarmState)
	setTestSpendLimit(t, operator, "101")
	opened, err := resume(ctx, operator, controlInput{})
	if err != nil || opened.State != stateOpen || opened.HeldWakes != 0 || len(host.prompts) != 2 {
		t.Fatalf("resume = %#v, prompts = %v, err = %v", opened, host.prompts, err)
	}
}

func testPartialSpend(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api", "previous")
	ctx := t.Context()
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE name = 'previous'")
	host.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		out.(*contracts.SessionsUsageSummaryResult).Sessions = []contracts.SessionUsageRow{
			{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(70))}},
			{SessionID: "sess-previous", Usage: contracts.SessionUsage{TotalTokens: new(int64(30))}},
			{SessionID: "sess-api"},
		}
		return true, nil
	}
	setTestSpendLimit(t, c, "101")
	got, err := status(ctx, c, statusInput{})
	if err != nil || got.State != stateOpen || got.Usage.TotalTokens != 100 ||
		got.Usage.Complete || !slices.Equal(got.Usage.MissingMembers, []string{"api"}) {
		t.Fatalf("partial usage = %#v, status = %s, err = %v", got.Usage, got.State, err)
	}
	if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text = ?", incompleteSpendMessage) != 1 {
		t.Fatal("the partial spend report did not produce exactly one warning")
	}
	setTestSpendLimit(t, c, "99")
	if state, err := messageSwarmState(ctx, c.db, got.SwarmID); err != nil || state != statePaused {
		t.Fatalf("state after lowering limit = %q, %v", state, err)
	}
	setTestSpendLimit(t, c, "null")
	if opened, err := resume(ctx, c, controlInput{}); err != nil || opened.State != stateOpen {
		t.Fatalf("resume without spend limit = %#v, %v", opened, err)
	}
}

func testSpendBaselines(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	const leadBaseline, childBaseline = int64(2_000_000), int64(3_000)
	var childID string
	leadUsage, childUsage := leadBaseline, childBaseline
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsUsage:
			baseline := childBaseline
			if in.(contracts.SessionTargetParams).SessionID == "sess-lead" {
				baseline = leadBaseline
			}
			*out.(*contracts.SessionUsage) = contracts.SessionUsage{TotalTokens: &baseline}
		case sdk.HostAPIMethodSessionsUsageSummary:
			*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
				Complete: true, Sessions: []contracts.SessionUsageRow{
					{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: &leadUsage}},
					{SessionID: childID, Usage: contracts.SessionUsage{TotalTokens: &childUsage}},
				},
			}
		default:
			return false, nil
		}
		return true, nil
	}
	started := startTestSwarm(t, p, c)
	member, err := p.add(t.Context(), c, addTestInput("api"))
	if err != nil {
		t.Fatal(err)
	}
	childID = member.SessionID
	setTestSpendLimit(t, c, "1000")
	leadUsage += 60
	childUsage += 70
	p.stores = &stores{opened: map[string]*swarmStore{c.workspace: c.db}}
	requireReconciliation(t, p, c, time.Now())
	got, err := status(t.Context(), c, statusInput{})
	if err != nil || got.State != stateOpen || got.Usage.TotalTokens != 130 || !got.Usage.Complete {
		t.Fatalf("initial Swarm spend = %+v, state = %s, error = %v", got.Usage, got.State, err)
	}
	leadUsage += 900
	requireReconciliation(t, p, c, time.Now())
	got, err = status(t.Context(), c, statusInput{SwarmID: started.SwarmID})
	if err != nil || got.State != statePaused || got.PauseCause != spendLimitCause || got.Usage.TotalTokens != 1030 {
		t.Fatalf("Swarm spend at limit = %+v, state = %s, error = %v", got.Usage, got.State, err)
	}
}

func setTestSpendLimit(t *testing.T, c call, limit string) {
	t.Helper()
	if _, err := changeLimits(t.Context(), c, limitsInput{SpendTokens: []byte(limit)}); err != nil {
		t.Fatal(err)
	}
}

func testFinishKeptWorktrees(t *testing.T) {
	t.Parallel()
	c, _, h := messageFixture(t, "api", "docs")
	applySQL(t, c.db, `UPDATE members SET workspace_mode = 'own', worktree_id = 'wt-' || name,
		worktree_path = '/' || name WHERE kind = 'member'`)
	h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method == sdk.HostAPIMethodWorktreesRemove {
			return true, hostFailure("worktree_unmerged", "")
		}
		return false, nil
	}
	retirement, err := retire(t.Context(), c, retireInput{Name: "api"})
	if err != nil || retirement.Worktree.KeptReason != "worktree_unmerged" {
		t.Fatalf("retire before finish = %#v, %v", retirement, err)
	}
	got, err := finish(t.Context(), c, finishInput{Summary: "Review pending."})
	want := []keptWorktree{
		{Name: "api", Path: "/api", Reason: "worktree_unmerged"},
		{Name: "docs", Path: "/docs", Reason: "worktree_unmerged"},
	}
	if err != nil || got.State != stateFinished || !slices.Equal(got.Retired, []string{"docs"}) ||
		!slices.Equal(got.KeptWorktrees, want) {
		t.Fatalf("finish with a kept checkout = %#v, %v", got, err)
	}
	if number(t, c.db, `SELECT COUNT(*) FROM messages WHERE kind = 'system'
		AND text LIKE '%Review pending.%Kept working copy for api at /api (worktree_unmerged).%'
		AND text LIKE '%Kept working copy for docs at /docs (worktree_unmerged).%'`) != 1 {
		t.Fatal("finish did not record the kept checkout in the feed")
	}
}

func testRetireShared(t *testing.T) {
	t.Parallel()
	c, id, h := messageFixture(t, "api")
	applySQL(t, c.db, `UPDATE members SET workspace_mode = 'shared', worktree_id = 'wt-lead',
		worktree_path = '/lead' WHERE name = 'api'`)
	for range 2 {
		result, err := retire(t.Context(), c, retireInput{Name: "api"})
		if err != nil || result.State != stateRetired || result.Worktree != (retirementWorktree{}) ||
			result.Next != "" {
			t.Fatalf("shared retirement = %#v, %v", result, err)
		}
	}
	want := []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive}
	r, err := readStatus(t.Context(), c.db, id)
	if err != nil || !slices.Equal(h.retired, want) || len(r.KeptWorktrees) != 0 {
		t.Fatalf("shared retirement host calls = %v, retained = %#v, err = %v", h.retired, r.KeptWorktrees, err)
	}
}

func setTestActivities(h *testHost, id string, activities map[string]string) {
	h.sessionActivities = make(map[string]string, len(activities))
	for name, activity := range activities {
		h.annotations["sess-"+name] = contracts.SessionAnnotationPayload{Namespace: Name, Key: id, Name: name}
		h.sessionActivities["sess-"+name] = activity
	}
}

func testLifecycleTransitions(t *testing.T) {
	t.Parallel()
	c, id, h := messageFixture(t, "api", "ui", "other")
	setTestActivities(h, id, map[string]string{"api": "working", "ui": "idle", "other": "working"})
	ctx := t.Context()
	in := controlInput{}
	if r, err := resume(ctx, c, in); err != nil || r.State != stateOpen {
		t.Fatalf("open resume = %#v, %v", r, err)
	}
	for range 2 {
		if r, err := pause(ctx, c, in); err != nil || r.State != statePaused {
			t.Fatalf("pause = %#v, %v", r, err)
		}
	}
	if number(t, c.db, "SELECT epoch FROM swarms") != 1 || len(h.retired) != 0 {
		t.Fatal("pause changed the epoch twice or stopped a member")
	}
	member := memberCall(c, "api")
	_, err := pause(ctx, member, in)
	wantCode(t, err, "forbidden")
	_, err = stop(ctx, member, in)
	wantCode(t, err, "forbidden")
	input := finishInput{Summary: "Work is complete."}
	_, err = finish(ctx, member, input)
	wantCode(t, err, "forbidden")
	stopped, err := stop(ctx, c, in)
	if err != nil || stopped.State != statePaused || !slices.Equal(stopped.Stopped, []string{"api", "other"}) ||
		!slices.Equal(h.retired, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsStop}) {
		t.Fatalf("stop = %#v, %v, methods = %v", stopped, err, h.retired)
	}
	finished, err := finish(ctx, c, input)
	if err != nil || finished.State != stateFinished ||
		!slices.Equal(finished.Retired, []string{"api", "ui", "other"}) {
		t.Fatalf("finish = %#v, %v", finished, err)
	}
	_, err = pause(ctx, c, in)
	wantCode(t, err, codeSwarmState)
	_, err = resume(ctx, c, in)
	wantCode(t, err, codeSwarmState)
	_, err = stop(ctx, c, in)
	wantCode(t, err, codeSwarmState)
	_, err = finish(ctx, c, input)
	wantCode(t, err, codeSwarmState)
	_, err = post(ctx, c, postInput{Text: "Late", RequestID: "late"})
	wantCode(t, err, codeSwarmState)
	_, err = changeLimits(ctx, c, limitsInput{})
	wantCode(t, err, codeSwarmState)
	_, err = retire(ctx, c, retireInput{Name: "api"})
	wantCode(t, err, codeSwarmState)
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'lead' AND state = 'live'") != 1 {
		t.Fatal("finish changed the lead session")
	}
}

func testFinishRetry(t *testing.T) {
	t.Parallel()
	c, _, h := messageFixture(t, "one", "two", "three", "four")
	stops := make(map[string]int)
	archives := make(map[string]int)
	h.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsArchive && method != sdk.HostAPIMethodSessionsStop {
			return false, nil
		}
		sessionID := lifecycleTargetID(t, in)
		if method == sdk.HostAPIMethodSessionsStop {
			stops[sessionID]++
			return true, nil
		}
		archives[sessionID]++
		if sessionID == "sess-three" && archives[sessionID] == 1 {
			return true, errInterrupted
		}
		return true, nil
	}
	_, err := finish(t.Context(), c, finishInput{Summary: "First summary"})
	if !errors.Is(err, errInterrupted) ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'retired'") != 3 {
		t.Fatalf("interrupted finish = %v", err)
	}
	_, err = resume(t.Context(), c, controlInput{})
	wantCode(t, err, codeSwarmState)
	r, err := finish(t.Context(), c, finishInput{Summary: "Changed on retry"})
	if err != nil || len(r.Retired) != 4 {
		t.Fatalf("retried finish = %#v, %v", r, err)
	}
	for _, name := range []string{"one", "two", "three", "four"} {
		id := "sess-" + name
		wantArchives := 1
		if name == "three" {
			wantArchives++
		}
		if stops[id] != 1 || archives[id] != wantArchives {
			t.Fatalf("%s stops = %d archives = %d", name, stops[id], archives[id])
		}
	}
	if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE '%First summary%'") != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE '%Changed on retry%'") != 0 {
		t.Fatal("finish duplicated or replaced its summary")
	}
}

func testFinishStopFailure(t *testing.T) {
	t.Parallel()
	c, _, h := messageFixture(t, "api", "docs")
	var stops []string
	var archived []string
	h.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsArchive && method != sdk.HostAPIMethodSessionsStop {
			return false, nil
		}
		id := lifecycleTargetID(t, in)
		if method == sdk.HostAPIMethodSessionsArchive {
			if len(stops) < 2 {
				t.Error("archive started before the roster was stopped")
			}
			archived = append(archived, id)
			return true, nil
		}
		stops = append(stops, id)
		if id == "sess-api" && !slices.Contains(stops[:len(stops)-1], id) {
			return true, errInterrupted
		}
		return true, nil
	}
	input := finishInput{Summary: "Ready."}
	_, err := finish(t.Context(), c, input)
	if !errors.Is(err, errInterrupted) || !slices.Equal(archived, []string{"sess-docs"}) ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE name = 'api' AND state = 'retiring'") != 1 {
		t.Fatalf("finish fault = %v, archives = %v", err, archived)
	}
	got, err := finish(t.Context(), c, input)
	slices.Sort(stops)
	if err != nil || got.State != stateFinished || !slices.Equal(stops, []string{"sess-api", "sess-api", "sess-docs"}) {
		t.Fatalf("finish retry = %#v, stops = %v, error = %v", got, stops, err)
	}
}

func testStopAdding(t *testing.T) {
	t.Parallel()
	c, id, h := messageFixture(t, "starting", "missing")
	applySQL(t, c.db, "UPDATE members SET state = 'adding' WHERE name = 'starting'")
	setTestActivities(h, id, map[string]string{"starting": activityWorking})
	got, err := stop(t.Context(), c, controlInput{})
	if err != nil || !slices.Equal(got.Stopped, []string{"starting"}) || len(got.Warnings) != 1 ||
		!strings.Contains(got.Warnings[0], "missing") {
		t.Fatalf("stop during add = %#v, %v", got, err)
	}
}

func testRetireWorktree(t *testing.T) {
	t.Parallel()
	unmergedHint := retireNextHint(retirementWorktree{Path: "/current", KeptReason: "worktree_unmerged"}, "wt-api")
	unpushedHint := retireNextHint(
		retirementWorktree{Path: "/current", KeptReason: "worktree_unpushed_requires_force"}, "wt-api",
	)
	if unmergedHint == "" || unpushedHint == "" || unmergedHint == unpushedHint {
		t.Fatalf("distinct unmerged/unpushed hints required: unmerged=%q unpushed=%q", unmergedHint, unpushedHint)
	}
	for _, code := range []string{"", "worktree_dirty_requires_force", "worktree_unpushed_requires_force",
		"worktree_unmerged", "worktree_session_active", "worktree_status_unreadable"} {
		t.Run("Should settle removal outcome "+firstNonempty(code, "removed"), func(t *testing.T) {
			t.Parallel()
			c, _, h := messageFixture(t, "api")
			applySQL(t, c.db, `UPDATE members SET workspace_mode = 'own', worktree_id = 'wt-api',
				worktree_path = '/original' WHERE name = 'api'`)
			var calls []sdk.HostAPIMethod
			h.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
				calls = append(calls, method)
				if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND state='retiring'") != 1 {
					t.Fatal("retirement was not journaled before a host effect")
				}
				switch method {
				case sdk.HostAPIMethodWorktreesGet:
					out.(*contracts.WorktreesGetResult).Path = "/current"
				case sdk.HostAPIMethodWorktreesRemove:
					p := in.(contracts.WorktreesRemoveParams)
					if p.WorkspaceID != c.workspace || p.WorktreeID != "wt-api" ||
						p.LandedIn == nil || p.LandedIn.SessionID != "sess-lead" {
						t.Fatalf("remove params = %#v", p)
					}
					if code != "" {
						return true, hostFailure(code, "")
					}
					out.(*contracts.WorktreesRemoveResult).Removed = true
				}
				return true, nil
			}
			r, err := retire(t.Context(), c, retireInput{Name: "api"})
			want := retirementWorktree{Removed: code == "", KeptReason: code}
			if code != "" {
				want.Path = "/current"
			}
			if err != nil || r.State != stateRetired || r.Worktree != want {
				t.Fatalf("retire = %#v, %v, want worktree %#v", r, err, want)
			}
			if code == "" {
				if r.Next != "" {
					t.Fatalf("removed worktree returned next hint %q", r.Next)
				}
			} else {
				for _, wantToken := range []string{"/current", "wt-api", "ext__swarm__retire", "compozy__worktree_remove"} {
					if !strings.Contains(r.Next, wantToken) {
						t.Fatalf("kept worktree hint for %q missing %q: %q", code, wantToken, r.Next)
					}
				}
				if (code == "worktree_session_active" || code == "worktree_status_unreadable") &&
					!strings.Contains(r.Next, code) {
					t.Fatalf("kept worktree hint for %q missing reason code: %q", code, r.Next)
				}
			}
			again, err := retire(t.Context(), c, retireInput{Name: "api"})
			methods := []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive,
				sdk.HostAPIMethodWorktreesGet, sdk.HostAPIMethodWorktreesRemove}
			if err != nil || !reflect.DeepEqual(again, r) || !slices.Equal(calls, methods) {
				t.Fatalf("retire replay = %#v, %v, methods = %v", again, err, calls)
			}
		})
	}
}

func testRetireUnsupportedProcesses(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	applySQL(t, c.db, `UPDATE members SET worktree_id = 'wt-api', worktree_path = '/api',
		workspace_mode = 'own' WHERE name = 'api'`)
	var fallback int
	host.onRequest = func(method sdk.HostAPIMethod, input, _ any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsArchive:
			if _, terminate := input.(contracts.SessionArchiveParams); terminate {
				return true, hostFailure(cleanupUnsupported, "")
			}
			fallback++
			return true, nil
		case sdk.HostAPIMethodWorktreesRemove:
			t.Fatal("retirement removed a checkout before verifying its processes")
		}
		return false, nil
	}
	member := memberInput{Name: "api"}
	in := retireInput{memberInput: member}
	for range 2 {
		got, err := retire(t.Context(), c, in)
		if err != nil || got.State != stateRetired || got.Worktree.Removed ||
			got.Worktree.KeptReason != cleanupUnsupported || len(got.Warnings) != 1 {
			t.Fatalf("unsupported retirement = %+v, %v", got, err)
		}
	}
	if fallback != 1 {
		t.Fatalf("plain archive calls = %d, want 1", fallback)
	}
}

func testRetireMissingWorktree(t *testing.T) {
	t.Parallel()
	c, _, h := messageFixture(t, "api")
	applySQL(t, c.db, `UPDATE members SET workspace_mode = 'own', worktree_id = 'wt-api',
		worktree_path = '/removed' WHERE name = 'api'`)
	h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodWorktreesGet:
			return true, hostFailure(codeWorktreeNotFound, "")
		case sdk.HostAPIMethodWorktreesRemove:
			t.Fatal("the provider attempted to remove a missing checkout")
		}
		return false, nil
	}
	got, err := retire(t.Context(), c, retireInput{Name: "api"})
	if err != nil || !got.Worktree.Removed || got.Worktree.KeptReason != "" || got.Next != "" {
		t.Fatalf("missing checkout retirement = %#v, %v", got, err)
	}
}

func testRetireMissing(t *testing.T) {
	t.Parallel()
	c, _, h := messageFixture(t, "api")
	h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsStop {
			t.Fatalf("unexpected method for missing session: %s", method)
		}
		return true, sdk.NewRPCError(sdk.HostAPINotFoundCode, "not found", details{"resource": "session"})
	}
	_, err := retire(t.Context(), c, retireInput{Name: roleLead})
	wantCode(t, err, "forbidden")
	if !strings.Contains(err.Error(), "ext__swarm__finish") {
		t.Fatalf("missing finish pointer: %v", err)
	}
	got, err := retire(t.Context(), c, retireInput{Name: "api"})
	if err != nil || got.State != stateRetired {
		t.Fatalf("missing member retire = %#v, %v", got, err)
	}
}

func testStopMember(t *testing.T) {
	t.Parallel()
	c, id, h := messageFixture(t, "api", "ui")
	setTestActivities(h, id, map[string]string{"api": "working", "ui": "idle"})
	var stopped []string
	h.onRequest = func(method sdk.HostAPIMethod, in, _ any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsStop {
			t.Fatalf("unexpected stop method %s", method)
		}
		stopped = append(stopped, in.(contracts.SessionTargetParams).SessionID)
		return true, nil
	}
	ctx := t.Context()
	api := memberInput{Name: "api"}
	got, err := stopMember(ctx, c, api)
	if err != nil || !got.Stopped || !slices.Equal(stopped, []string{"sess-api"}) ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND state='live'") != 1 {
		t.Fatalf("stop working = %#v, %v, stopped = %v", got, err, stopped)
	}
	ui := memberInput{Name: "ui"}
	got, err = stopMember(ctx, c, ui)
	if err != nil || got.Stopped || got.Activity != "standing_by" || len(stopped) != 1 {
		t.Fatalf("stop idle = %#v, %v, stopped = %v", got, err, stopped)
	}
	_, err = stopMember(ctx, memberCall(c, "api"), ui)
	wantCode(t, err, "forbidden")
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE name = 'api'")
	_, err = stopMember(ctx, c, api)
	wantCode(t, err, codeSwarmState)
}

func testChangeRuntime(t *testing.T) {
	t.Parallel()
	c, id, h := messageFixture(t, "api")
	applySQL(t, c.db, `INSERT INTO groups (swarm_id, name, title, position)
		VALUES (?, 'audit', 'Audit (Fable 5.2 XHigh)', 0)`, id)
	applySQL(t, c.db, `UPDATE members SET group_name = 'audit',
		request_json = '{"runtime":{"provider":"claude","model":"claude-fable-5-2","reasoning_effort":"xhigh"}}'
		WHERE name = 'api'`)
	in := runtimeInput{
		Name:    "api",
		Runtime: contracts.SessionRuntimeSelectionPayload{Provider: "codex", Model: "replacement"},
	}
	h.onRequest = func(method sdk.HostAPIMethod, params, reply any) (bool, error) {
		if method != sdk.HostAPIMethod(contracts.HostAPIMethodSessionsRuntimeSet) {
			return false, nil
		}
		p := params.(contracts.SessionRuntimeSetParams)
		if p.SessionID != "sess-api" || p.ExpectedRevision == nil || *p.ExpectedRevision != 0 {
			t.Fatalf("runtime params = %#v", p)
		}
		if p.Runtime.Model == "missing" {
			return true, hostFailure(codeRuntimeUnavailable, "")
		}
		selected := contracts.PromptRuntimeSelectionPayload(p.Runtime)
		reply.(*contracts.SessionStatus).Runtime.Selected = &selected
		return true, nil
	}
	r, err := setRuntime(t.Context(), c, in)
	if err != nil || r.Effective != "next_turn" || r.Runtime.Model != "replacement" {
		t.Fatalf("runtime change = %#v, %v", r, err)
	}
	in.Runtime.Model = "missing"
	_, err = setRuntime(t.Context(), c, in)
	wantCode(t, err, codeRuntimeUnavailable)
	s, err := readStatus(t.Context(), c.db, id)
	if err != nil || s.Members[1].Runtime == nil || s.Members[1].Runtime.Model != "replacement" ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE text LIKE '%codex/test%codex/replacement%'") != 1 {
		t.Fatalf("runtime after rejection = %#v, %v", s.Members, err)
	}
	if len(s.Groups) != 1 || s.Groups[0].Title != "Audit" {
		t.Fatalf("group retained the obsolete runtime: %+v", s.Groups)
	}
	applySQL(t, c.db, "UPDATE members SET state = 'retired', activity = 'working' WHERE name = 'api'")
	s, err = readStatus(t.Context(), c.db, id)
	if err != nil || s.Members[1].Activity != "" || s.Counts.Retired != 1 {
		t.Fatalf("retired member activity = %+v, %v", s.Members, err)
	}
	_, err = setRuntime(t.Context(), c, in)
	wantCode(t, err, codeSwarmState)
}

func testChangeLimits(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	startTestSwarm(t, p, c)
	ctx := t.Context()
	for _, value := range []int{1, 64} {
		if r, err := changeLimits(
			ctx,
			c,
			limitsInput{LiveMembers: &value},
		); err != nil ||
			r.Limits.LiveMembers != value {
			t.Fatalf("limit %d = %#v, %v", value, r, err)
		}
	}
	for _, value := range []int{0, 65} {
		_, err := changeLimits(ctx, c, limitsInput{LiveMembers: &value})
		wantLimitError(t, err, "live_members", "Live members: use a whole number from 1 to 64.")
	}
	for _, value := range []int{0, -1} {
		_, err := changeLimits(ctx, c, limitsInput{SpendTokens: fmt.Appendf(nil, "%d", value)})
		wantLimitError(t, err, "spend_tokens", "Spend limit: use a whole number of 1 or more, or clear the limit.")
	}
	positive, err := changeLimits(ctx, c, limitsInput{SpendTokens: []byte("100")})
	if err != nil || positive.Limits.SpendTokens == nil || *positive.Limits.SpendTokens != 100 {
		t.Fatalf("set spend = %#v, %v", positive, err)
	}
	cleared, err := changeLimits(ctx, c, limitsInput{SpendTokens: []byte("null")})
	if err != nil || cleared.Limits.SpendTokens != nil {
		t.Fatalf("clear spend = %#v, %v", cleared, err)
	}
	for _, name := range []string{"api", "review"} {
		in := addTestInput(name)
		in.Workspace = checkoutShared
		if _, err := p.add(ctx, c, in); err != nil {
			t.Fatal(err)
		}
	}
	_, err = changeLimits(ctx, c, limitsInput{LiveMembers: new(1)})
	wantLimitError(t, err, "live_members", "Live members: use at least 2 for the current roster and pending adds.")
	operator := c
	operator.caller = sdk.ToolCaller{Kind: "human"}
	if _, err := configure(ctx, operator, settingsInput{Set: &settingsUpdate{LiveMembers: new(3)}}); err != nil {
		t.Fatal(err)
	}
	current, err := changeLimits(ctx, c, limitsInput{})
	if err != nil || current.Limits.LiveMembers != 64 {
		t.Fatalf("current limits after changing defaults = %#v, %v", current, err)
	}
	next, err := p.start(ctx, memberCall(c, "another"), startInput{Objective: "Next", RequestID: "next"})
	if err != nil || next.Limits.LiveMembers != 3 {
		t.Fatalf("next swarm limits = %#v, %v", next, err)
	}
}

// wantLimitError checks the sentence that a person reads and the field ID that an agent reads.
func wantLimitError(t *testing.T, err error, field, message string) {
	t.Helper()
	wantCode(t, err, "invalid_input")
	rpc, ok := errors.AsType[*sdk.RPCError](err)
	var payload struct {
		Message string `json:"message"`
		Details struct {
			Field string `json:"field"`
		} `json:"details"`
	}
	if !ok || json.Unmarshal(rpc.Data, &payload) != nil || rpc.Message != message ||
		payload.Message != message || payload.Details.Field != field {
		t.Fatalf("limit error = %v, want %q for %q", err, message, field)
	}
}

func testFinishQueuedNotices(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t)
	ctx, at := t.Context(), time.Unix(500, 0)
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		// The daemon accepts the last batch, but its reply never reaches the extension.
		if p.IdempotencyKey == noticeKey(id, 6) {
			return contracts.SessionPromptResult{}, errInterrupted
		}
		return contracts.SessionPromptResult{Disposition: "queued", QueueEntryID: "entry-" + p.MessageID}, nil
	}
	for i := range 6 {
		applySQL(t, c.db, "INSERT INTO provider_notice_events (swarm_id, event_key, message) VALUES (?, ?, 'Update')",
			id, fmt.Sprint(i))
		now := at.Add(time.Duration(i) * 2 * time.Minute)
		if err := sendWakeNotice(ctx, c, id, now); err != nil {
			t.Fatal(err)
		}
		err := sendWakeNotice(ctx, c, id, now.Add(wakeNoticeInterval))
		if i == 5 {
			if !errors.Is(err, errInterrupted) {
				t.Fatalf("interrupted notice = %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if len(host.prompts) != 6 {
		t.Fatalf("notice batches = %+v", host.prompts)
	}
	dir := c.db.dir
	closeStore(t, c.db)
	db, err := openStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeStore(t, db) })
	c.db = db
	host.onPromptStatus = func(p contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		result := contracts.SessionPromptStatusResult{
			State:        promptStateQueued,
			QueueEntryID: "entry-" + p.IdempotencyKey,
		}
		switch p.IdempotencyKey {
		case host.prompts[0].MessageID:
			result.State, result.TurnID = turnStateRunning, "active"
		case host.prompts[1].MessageID:
			result.State = promptStateCompleted
		case host.prompts[3].MessageID:
			result.QueueEntryID = "unrelated-input"
		case host.prompts[4].MessageID:
			result.State = promptStateUnknown
		case host.prompts[5].MessageID:
			if p.SessionID != "sess-lead" || p.WorkspaceID != c.workspace {
				t.Fatalf("notice lookup = %+v", p)
			}
			result.QueueEntryID = "recovered-entry"
		}
		return result, nil
	}
	var canceled []contracts.SessionInputTargetParams
	host.onRequest = func(method sdk.HostAPIMethod, input, _ any) (bool, error) {
		if method != cancelInputMethod {
			return false, nil
		}
		canceled = append(canceled, input.(contracts.SessionInputTargetParams))
		if len(canceled) == 1 {
			return true, errInterrupted
		}
		return true, nil
	}
	if _, err := finish(ctx, c, finishInput{Summary: "Complete"}); !errors.Is(err, errInterrupted) {
		t.Fatalf("interrupted finish = %v", err)
	}
	assertReconcileState(t, db, id, statePaused)
	if _, err := finishSwarm(ctx, c, id, finishInput{Summary: "Complete"}); err != nil {
		t.Fatal(err)
	}
	want := contracts.SessionInputTargetParams{
		WorkspaceID: c.workspace, SessionID: "sess-lead", QueueEntryID: "entry-" + host.prompts[2].MessageID,
	}
	recovered := want
	recovered.QueueEntryID = "recovered-entry"
	if !slices.Equal(canceled, []contracts.SessionInputTargetParams{want, recovered, want}) ||
		number(t, db, "SELECT COUNT(*) FROM provider_notice_batches WHERE sent = 1 AND queue_entry_id IS NULL") != 4 ||
		len(host.prompts) != 6 {
		t.Fatalf("notice cleanup = %+v", canceled)
	}
	assertReconcileState(t, db, id, stateFinished)
}

func TestStopCause(t *testing.T) {
	t.Parallel()
	const reset = "2026-12-11T13:36:36Z"
	for _, tc := range []struct {
		name, code, until, details string
		facts                      stopFacts
	}{
		{
			name: "name a provider limit and its reset time", code: causeRateLimited, until: reset,
			details: "Provider rate limit (retry after 6m36s)",
			facts: stopFacts{activity: "idle", turnError: providerRateLimited, turnEndedAt: "2026-12-11T13:30:00Z",
				rateLimit: "Provider rate limit (retry after 6m36s)"},
		},
		{
			name: "name a sign-in error", code: causeSignIn, details: providerAuthRequired,
			facts: stopFacts{activity: "idle", turnError: providerAuthRequired},
		},
		{
			name: "name a process exit", code: causeCrashed, details: providerProcessExit,
			facts: stopFacts{activity: activityFailed, providerError: providerProcessExit},
		},
		{
			name: "name a stop from the panel", code: causeStoppedByYou,
			facts: stopFacts{activity: activityStopped, stoppedBy: roleOperator},
		},
		{
			name: "name a stop from the lead", code: causeStoppedByLead,
			facts: stopFacts{activity: activityStopped, stoppedBy: roleLead},
		},
		{
			name: "keep other text in the details", code: causeUnknown, details: "socket closed",
			facts: stopFacts{activity: activityFailed, providerError: "socket closed"},
		},
		{name: "give no cause to a member that works", facts: stopFacts{activity: activityWorking, turnError: providerAuthRequired}},
	} {
		t.Run("Should "+tc.name+" [UT-012]", func(t *testing.T) {
			t.Parallel()
			cause, details := memberStopCause(tc.facts)
			if tc.facts.stoppedBy != "" &&
				needsRecovery(
					&memberSummary{Activity: activityStopped, Cause: cause, Assignment: &assignment{State: taskOpen}},
				) {
				t.Fatal("intentional stop raised a recovery need")
			}
			var code, until string
			if cause != nil {
				code = cause.Code
				if cause.Until != nil {
					until = cause.Until.Format(time.RFC3339)
				}
			}
			if code != tc.code || until != tc.until || details != tc.details {
				t.Fatalf("cause = %q until %q, details %q", code, until, details)
			}
		})
	}
	t.Run("Should record a stop from the panel until the member works again [UT-012]", testPanelStopCause)
}

func testPanelStopCause(t *testing.T) {
	t.Parallel()
	_, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	lead, api := snapshot(
		id,
		"sess-lead",
		roleLead,
		roleLead,
		"idle",
	), snapshot(
		id,
		"sess-api",
		roleMember,
		"api",
		activityWorking,
	)
	setReconcileCatalog(t, host, lead, api)
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsStop {
			api.StopSeq++
			api.State, api.Activity, api.StoppedBy = activityStopped, activityStopped, "extension:swarm"
			setReconcileCatalog(t, host, lead, api)
		}
		return false, nil
	}
	operator := c
	operator.caller, operator.subject, operator.invocation = sdk.ToolCaller{Kind: callerHuman}, "sess-lead", "stop"
	var member contracts.PanelRow
	cause := func(activity string) string {
		t.Helper()
		row := snapshot(id, "sess-api", roleMember, "api", activity)
		row.StopSeq = api.StopSeq
		if activity == activityWorking {
			api.Activity, api.State = activityWorking, "active"
			setReconcileCatalog(t, host, lead, api)
		}
		if err := saveMemberSnapshot(t.Context(), c.db, id, "api", row); err != nil {
			t.Fatal(err)
		}
		r, err := readStatus(t.Context(), c.db, id)
		if err != nil {
			t.Fatal(err)
		}
		catalog := map[string]contracts.AnnotatedSessionSummary{"sess-api": row}
		r.applySessionActivity(catalog)
		roster := panelRoster{statusResult: r, catalog: catalog}
		member = roster.teamRow(r.Members[1])
		if r.Members[1].Cause == nil {
			return ""
		}
		return r.Members[1].Cause.Code
	}
	for _, stop := range []struct {
		caller call
		code   string
	}{{operator, causeStoppedByYou}, {c, causeStoppedByLead}} {
		if _, err := stopMember(t.Context(), stop.caller, memberInput{Name: "api"}); err != nil {
			t.Fatal(err)
		}
		if got := cause(activityStopped); got != stop.code {
			t.Fatalf("cause after a stop = %q, want %q", got, stop.code)
		}
		if member.Status != memberFailed || member.Cause == nil || member.Cause.Code != stop.code {
			t.Fatalf("team row after a stop = %+v, want the cause %q", member, stop.code)
		}
		if got := cause(activityWorking); got != "" || member.Status != memberWorking || member.Cause != nil {
			t.Fatalf("cause of a member that works = %q, row %+v", got, member)
		}
	}
	if got := cause(activityStopped); got != causeUnknown {
		t.Fatalf("cause of a later stop = %q", got)
	}
	for _, tc := range []struct {
		state, cause, tone string
		actions            int
	}{
		{stateOpen, causeUnknown, "primary", 1},
		{stateOpen, causeSignIn, "", 1},
		{statePaused, causeUnknown, "", 0},
	} {
		r := statusResult{SwarmID: id, State: tc.state, Members: []memberSummary{{
			Name: "api", Kind: roleMember, State: stateLive, SessionID: "sess-api",
			Assignment: &assignment{State: taskOpen}, Cause: &stopCause{Code: tc.cause},
		}}}
		rows := needRows(&r)
		if len(rows) == 0 || rows[0].Code != needStopped || len(rows[0].Actions) != tc.actions+1 ||
			rows[0].Actions[tc.actions].Tool != "ext__swarm__dismiss_need" {
			t.Fatalf("rows of a stopped member in state %s = %+v", tc.state, rows)
		}
		for _, action := range rows[0].Actions[:tc.actions] {
			var text string
			if err := json.Unmarshal(action.Input[fieldText], &text); err != nil {
				t.Fatal(err)
			}
			if action.Tool != "ext__swarm__post" || action.Tone != tc.tone || !strings.HasPrefix(text, "@api ") {
				t.Fatalf("retry after %s = %+v", tc.cause, action)
			}
		}
	}
}

func TestPauseRecovery(t *testing.T) {
	t.Parallel()
	const archived, missing = "archived", "missing"
	for _, tc := range []struct {
		name, cause, summary string
		lead                 string // Empty for a normal lead.
		tokens               int64
		code, word, sentence string
		action               string // The first action of the row.
	}{
		{name: "resume a manual pause", cause: "manual", code: pauseReady, word: "Paused",
			sentence: "The swarm is paused."},
		{name: "resume after a stop", cause: "stop", code: pauseReady, word: "Paused",
			sentence: "The swarm is paused, and its members stopped."},
		{name: "resume after the lead stopped", cause: pauseOperatorStopped, code: pauseReady,
			word: "Paused · Lead stopped", sentence: "The lead session stopped, so the swarm is paused."},
		{name: "resume when the use is below the limit", cause: spendLimitCause, tokens: 40, code: pauseReady, word: "Paused",
			sentence: "The swarm is paused."},
		{name: "resume when the archived lead is back", cause: leadArchivedCause, code: pauseReady,
			word: "Paused", sentence: "The swarm is paused."},
		{name: "resume when the missing lead is back", cause: leadUnavailableCause, code: pauseReady,
			word: "Paused", sentence: "The swarm is paused."},
		{name: "show the archived lead before the used limit", cause: spendLimitCause, lead: archived, tokens: 100,
			code: pauseLeadArchived, word: "Paused · Lead archived", sentence: "The lead session is archived.",
			action: "Close the swarm"},
		{name: "show the used limit after a manual pause", cause: "manual", tokens: 100,
			code: pauseLimit, word: "Paused · Spend limit reached", sentence: "The swarm used its token limit."},
		{name: "close a swarm without a lead", cause: "manual", lead: missing,
			code: pauseLeadUnavailable, word: "Paused · Lead unavailable", sentence: "The lead session is not available.",
			action: "Close the swarm"},
		{name: "continue a close that did not end", cause: "finish", summary: "Ready", code: pauseClosing,
			word: "Finishing", sentence: "The swarm is closing. Some members did not stop yet.", action: "Try to close again"},
	} {
		t.Run("Should "+tc.name+" [UT-017]", func(t *testing.T) {
			t.Parallel()
			c, id, host := messageFixture(t)
			applySQL(t, c.db, `UPDATE swarms SET state = 'paused', pause_cause = ?, final_summary = NULLIF(?, ''),
				limit_spend_tokens = 100`, tc.cause, tc.summary)
			var rows []contracts.AnnotatedSessionSummary
			if tc.lead != missing {
				lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
				lead.Archived = tc.lead == archived
				rows = append(rows, lead)
			}
			setReconcileCatalog(t, host, rows...)
			host.onRequest = leadUsage(&tc.tokens)

			header, row := pausedPanel(t, c)
			if header.Text != tc.sentence || offersResume(header) != (tc.code == pauseReady) {
				t.Fatalf("header text = %q, actions = %+v", header.Text, header.Actions)
			}
			if header.State.Code != tc.code || header.State.Word != tc.word {
				t.Fatalf("header state = %+v, want %q with %q", header.State, tc.code, tc.word)
			}
			var code, action string
			if row != nil {
				code = row.Code
				if len(row.Actions) > 0 && row.Actions[0].Tool != "ext__swarm__dismiss_need" {
					action = row.Actions[0].Label
				}
			}
			if tc.code != pauseReady && code != tc.code || tc.code == pauseReady && row != nil || action != tc.action {
				t.Fatalf("recovery row = %+v", row)
			}
			_, err := resume(t.Context(), operatorCall(c, "sess-lead"), controlInput{})
			if (err == nil) != offersResume(header) {
				t.Fatalf("header actions are %+v, and resume gives %v", header.Actions, err)
			}
		})
	}
	t.Run("Should recover an archived lead and then a used limit [IT-023]", testArchivedLeadRecovery)
	t.Run("Should keep the known use and hold resume while the usage read fails", testUnknownUsageRecovery)
}

func testUnknownUsageRecovery(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t)
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused', pause_cause = 'manual', limit_spend_tokens = 100")
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"))
	used := int64(100)
	sample := usageCheck{totalTokens: used, complete: true, reported: map[string]contracts.SessionUsage{
		"sess-lead": {TotalTokens: &used},
	}}
	if err := storeUsageSample(t.Context(), c.db, id, sample, nil, false); err != nil {
		t.Fatal(err)
	}
	failed := true
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if failed && method == sdk.HostAPIMethodSessionsUsageSummary {
			return true, errInterrupted
		}
		return leadUsage(&used)(method, in, out)
	}

	header, row := pausedPanel(t, c)
	if label := headerBlock(
		t,
		&contracts.Panel{Header: header},
		roleUsage,
	).Label; row == nil || row.Code != pauseLimit ||
		offersResume(header) ||
		label != "100 of 100 tokens · Partial" {
		t.Fatalf("known use at the limit: usage %q, header actions %+v, row %+v", label, header.Actions, row)
	}

	applySQL(t, c.db, "UPDATE swarms SET limit_spend_tokens = 200")
	header, row = pausedPanel(t, c)
	if row != nil || offersResume(header) ||
		header.Text != "The swarm is paused. It can resume when its token use is available again." {
		t.Fatalf("unknown use below the limit: text %q, header actions %+v, row %+v", header.Text, header.Actions, row)
	}

	failed = false
	if header, row = pausedPanel(t, c); row != nil || !offersResume(header) {
		t.Fatalf("use after a good read: header actions %+v, row %+v", header.Actions, row)
	}
}

func testArchivedLeadRecovery(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	used := int64(40)
	host.onRequest = leadUsage(&used)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)
	setReconcileCatalog(t, host, lead)
	setTestSpendLimit(t, c, "100")

	used, lead.Archived = 100, true
	setReconcileCatalog(t, host, lead)
	requireReconciliation(t, p, c, time.Now())
	header, row := pausedPanel(t, c)
	if row == nil || row.Code != pauseLeadArchived || header.State.Code != row.Code ||
		row.SessionID != "sess-lead" || offersResume(header) ||
		!strings.Contains(row.Subtitle, "compozy session unarchive sess-lead") {
		t.Fatalf("archived lead: header actions %+v, row %+v", header.Actions, row)
	}

	lead.Archived = false
	setReconcileCatalog(t, host, lead)
	requireReconciliation(t, p, c, time.Now())
	header, row = pausedPanel(t, c)
	if row == nil || row.Code != pauseLimit || header.State.Code != row.Code || offersResume(header) {
		t.Fatalf("used limit: header state %+v, actions %+v, row %+v", header.State, header.Actions, row)
	}

	operator := operatorCall(c, "sess-lead")
	setTestSpendLimit(t, operator, "200")
	if header, row = pausedPanel(t, c); row != nil || header.State.Code != pauseReady || !offersResume(header) {
		t.Fatalf("raised limit: header state %+v, actions %+v, row %+v", header.State, header.Actions, row)
	}
	if opened, err := resume(t.Context(), operator, controlInput{}); err != nil || opened.State != stateOpen {
		t.Fatalf("resume = %+v, %v", opened, err)
	}
}

func leadUsage(tokens *int64) func(sdk.HostAPIMethod, any, any) (bool, error) {
	return func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return method == sdk.HostAPIMethodSessionsEvents, nil
		}
		*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
			Complete: true, Sessions: []contracts.SessionUsageRow{
				{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(*tokens)}},
			},
		}
		return true, nil
	}
}

// pausedPanel returns the header and the row of the pause cause, or nil when no row needs the operator.
func pausedPanel(t *testing.T, c call) (*contracts.PanelBlock, *contracts.PanelRow) {
	t.Helper()
	source, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead",
	})
	if err != nil {
		t.Fatal(err)
	}
	needs := findSwarmPanelBlock(source.Tree.Tabs, needsList)
	if needs == nil {
		return source.Tree.Header, nil
	}
	if len(needs.Groups[0].Rows) != 1 {
		t.Fatalf("rows that need the operator = %+v", needs.Groups[0].Rows)
	}
	return source.Tree.Header, &needs.Groups[0].Rows[0]
}

func offersResume(header *contracts.PanelBlock) bool {
	return slices.ContainsFunc(header.Actions, func(action contracts.PanelAction) bool {
		return action.Tool == "ext__swarm__resume"
	})
}

// The host retains the same checkout when a new child binds its ID.
type restartHost struct {
	*testHost
	branch string
}

func (h *restartHost) CreateChildSession(
	ctx context.Context,
	params contracts.SessionsChildCreateParams,
) (contracts.SessionsChildCreateResult, error) {
	child, err := h.testHost.CreateChildSession(ctx, params)
	if err == nil && params.WorktreeID != "" {
		h.mu.Lock()
		wt := h.lastResult
		wt.Branch = h.branch
		child.Worktree = &wt
		h.children[params.Annotation.Key+"/"+params.Annotation.Name] = child
		h.mu.Unlock()
	}
	return child, err
}

func restartFixture(t *testing.T, mode string) (*provider, call, *restartHost, restartInput) {
	t.Helper()
	p, c, id, host := reconciliationFixture(t)
	h := &restartHost{testHost: host, branch: "topic"}
	c.host = h
	applySQL(t, c.db, "UPDATE swarms SET helpers_enabled=1")
	applySQL(t, c.db, "INSERT INTO groups (swarm_id,name,title,position) VALUES (?,'pages','Pages',0)", id)
	input := addTestInput("stream")
	input.Group, input.Workspace, input.Agent = "pages", mode, "tester"
	if _, err := p.add(t.Context(), c, input); err != nil {
		t.Fatal(err)
	}
	h.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		rows := []contracts.AnnotatedSessionSummary{snapshot(id, "sess-lead", roleLead, roleLead, activityIdle)}
		for key, child := range h.children {
			_, name, _ := strings.Cut(key, "/")
			row := snapshot(
				id,
				child.SessionID,
				roleMember,
				name,
				firstNonempty(h.sessionActivities[child.SessionID], activityIdle),
			)
			row.CreatedByExtension = true
			row.ParentSessionID = "sess-lead"
			if row.Activity == activityFailed {
				row.LastProviderError = "quota"
			}
			if child.Worktree != nil {
				row.WorktreeID = child.Worktree.ID
			}
			rows = append(rows, row)
		}
		return contracts.SessionsAnnotatedListResult{Sessions: rows, Complete: true}, nil
	}
	h.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodWorktreesGet:
			*out.(*contracts.WorktreesGetResult) = contracts.WorktreesGetResult{
				ID:           h.lastResult.ID,
				Path:         h.lastResult.Path,
				ChangedFiles: 2,
			}
		case sdk.HostAPIMethodSessionsEvents:
		case sdk.HostAPIMethod(contracts.HostAPIMethodSessionsRuntimeSet):
			selected := contracts.PromptRuntimeSelectionPayload(in.(contracts.SessionRuntimeSetParams).Runtime)
			out.(*contracts.SessionStatus).Runtime.Selected = &selected
		default:
			return false, nil
		}
		return true, nil
	}
	return p, c, h, restartInput{Name: "stream", Brief: "Inspect the checkout.", RequestID: "retry"}
}

func requireRestart(t *testing.T, p *provider, c call, in restartInput) restartResult {
	t.Helper()
	result, err := p.restart(t.Context(), c, in)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMemberRestart(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the roster and checkout and replace only the session [UT-005]", testRestartRoster)
	t.Run("Should restart a shared helper only for its parent [UT-005]", testRestartHelper)
	t.Run("Should match a recovered shared checkout by ID", testRecoveredSharedRestart)
	t.Run("Should check both sessions before a resumed switch", testResumedRestartCheckout)
	t.Run("Should stop before switching and archive before prompting [UT-006]", testRestartOrder)
	t.Run("Should replay the original receipt after a later switch and retirement [UT-008]", testRestartReplay)
	t.Run("Should retain selected runtime and title unless overridden [UT-009]", testRestartRuntime)
	t.Run("Should reject conflicting writes and stale participants [UT-008 UT-009 UT-018]", testRestartConcurrent)
	t.Run("Should detect a switch during the checkout read [UT-008 UT-009]", testRestartDuringCheckout)
	t.Run("Should preserve unread mentions across two switches [UT-011]", testRestartMentions)
	t.Run("Should scope post, done and helper IDs to the current session [UT-019]", testRestartRequests)
	t.Run("Should expose only the caller ID during helper recovery [UT-019]", testRestartHelperConflict)
	t.Run("Should recover the helper admission of the new session [UT-019]", testRestartHelperRecovery)
	t.Run("Should keep admitted work after provider failure [UT-020]", testRestartProviderError)
	t.Run("Should include usage from the interrupted turn in the limit and final total [UT-021]", testRestartUsage)
}

func testRecoveredSharedRestart(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	lead := snapshot(id, "sess-lead", roleLead, roleLead, activityIdle)
	member := snapshot(id, "sess-stream", roleMember, in.Name, activityIdle)
	lead.WorktreeID, member.WorktreeID = "wt-shared", "wt-shared"
	lead.Workspace, member.Workspace = "/project", "/project"
	setReconcileCatalog(t, h.testHost, lead, member)
	applySQL(t, c.db, "UPDATE members SET worktree_id=?, worktree_path=? WHERE name=?",
		member.WorktreeID, member.Workspace, in.Name)
	h.children[id+"/stream#1"] = contracts.SessionsChildCreateResult{
		SessionID: "sess-stream#1",
		Worktree:  &contracts.SessionChildWorktreeInfo{ID: member.WorktreeID, Path: "/worktrees/topic"},
	}
	reply := requireRestart(t, p, c, in)
	if !reply.MessageSent || reply.Worktree != nil || h.creates[1].WorktreeID != "" || h.creates[1].Worktree != nil {
		t.Fatalf("shared restart = %+v, create = %+v", reply, h.creates[1])
	}
}

func testResumedRestartCheckout(t *testing.T) {
	t.Parallel()
	t.Run("Should reuse the checked child and saved checkout when both sessions match", func(t *testing.T) {
		t.Parallel()
		p, c, h, in, _ := interruptedRestart(t, restartCreated, true)
		reply := requireRestart(t, p, c, in)
		if !reply.MessageSent || len(h.creates) != 1 || reply.Worktree == nil || reply.Worktree.Branch != "topic" {
			t.Fatalf("resumed switch = %+v, creates = %+v", reply, h.creates)
		}
	})
	for _, step := range []int{restartReserved, restartCreated} {
		for _, change := range []string{"moved child", "moved member", "archived child", "missing child"} {
			name := fmt.Sprintf("Should preserve the old session at step %d with a %s", step, change)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				p, c, h, in, _ := interruptedRestart(t, step, true)
				list := h.onList
				h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					page, err := list(q)
					for i := range page.Sessions {
						row := &page.Sessions[i]
						if row.ID == "sess-stream" && change == "moved member" {
							row.WorktreeID = "other"
						}
						if row.ID == "sess-stream#1" {
							switch change {
							case "moved child":
								row.WorktreeID = "other"
							case "archived child":
								row.Archived = true
							case "missing child":
								page.Sessions = slices.Delete(page.Sessions, i, i+1)
								return page, err
							}
						}
					}
					return page, err
				}
				_, err := p.restart(t.Context(), c, in)
				wantCode(t, err, "checkout_unavailable")
				if len(h.prompts) != 1 ||
					!slices.Equal(h.retired, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsArchive}) ||
					number(
						t,
						c.db,
						"SELECT COUNT(*) FROM members WHERE state='live' AND session_id='sess-stream'",
					) != 1 ||
					number(
						t,
						c.db,
						"SELECT COUNT(*) FROM member_restarts WHERE state='failed' AND child_archived=1",
					) != 1 {
					t.Fatalf("old session changed or child cleanup failed: %v", h.retired)
				}
			})
		}
	}
}

func testRestartRoster(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	h.onAnnotate = func(contracts.SessionsAnnotateParams) { t.Error("restart changed an annotation") }
	before, err := status(t.Context(), c, statusInput{})
	if err != nil || before.Members[1].Restarts != 0 || before.Members[1].PreviousSessionIDs != nil {
		t.Fatalf("before = %+v, %v", before, err)
	}
	applySQL(t, c.db, "UPDATE swarms SET limit_live_members=1")
	result := requireRestart(t, p, c, in)
	child := h.creates[1]
	if child.Annotation.Name != "stream#1" || child.Name != "stream" || child.Agent != "tester" ||
		child.Worktree != nil ||
		child.WorktreeID != h.lastResult.ID ||
		!result.MessageSent ||
		result.Worktree == nil ||
		result.Worktree.Branch != "topic" ||
		result.PreviousSessionID != "sess-stream" ||
		result.SessionID != "sess-stream#1" ||
		result.Restarts != 1 ||
		result.BriefSeq != 3 {
		t.Fatalf("restart = %+v, child = %+v", result, child)
	}
	if number(
		t,
		c.db,
		"SELECT COUNT(*) FROM messages WHERE kind='brief' AND author_name='lead' AND text=?",
		in.Brief,
	) != 1 ||
		number(
			t,
			c.db,
			"SELECT COUNT(*) FROM members WHERE worktree_id=? AND read_seq=brief_seq",
			h.lastResult.ID,
		) != 1 ||
		strings.Contains(h.prompts[1].Message, "Unread messages") {
		t.Fatalf("feed or prompt = %+v", h.prompts)
	}
	for _, compact := range []bool{true, false} {
		after, err := status(t.Context(), c, statusInput{Compact: compact})
		if err != nil || len(after.Members) != 2 || after.Counts.Live != before.Counts.Live {
			t.Fatalf("after = %+v, %v", after, err)
		}
		m := &after.Members[1]
		if m.Group != "pages" || m.Name != in.Name || m.SessionID != result.SessionID || m.Restarts != 1 ||
			m.Restarting ||
			compact && m.PreviousSessionIDs != nil ||
			!compact && !slices.Equal(m.PreviousSessionIDs, []string{result.PreviousSessionID}) {
			t.Fatalf("member = %+v", m)
		}
	}
}

func testRestartHelper(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	parent := memberCall(c, "stream")
	helper := addTestInput("tests")
	helper.Workspace = checkoutShared
	if _, err := p.add(t.Context(), parent, helper); err != nil {
		t.Fatal(err)
	}
	in.Name = helper.Name
	_, err := p.restart(t.Context(), c, in)
	wantCode(t, err, "forbidden")
	result := requireRestart(t, p, parent, in)
	if result.Worktree != nil || h.creates[2].Worktree != nil || h.creates[2].WorktreeID != "" ||
		!strings.Contains(
			h.prompts[2].Message,
			"You share the working copy of @stream. Uncommitted files can belong to other members.",
		) {
		t.Fatalf("helper = %+v, prompt = %+v", result, h.prompts)
	}
}

func testRestartOrder(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	h.sessionActivities = map[string]string{"sess-stream": activityWorking}
	var order []string
	h.onCreate = func() { order = append(order, "create") }
	h.onRequest = func(method sdk.HostAPIMethod, args, _ any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsStop:
			order = append(order, "stop")
			if lifecycleTargetID(t, args) != "sess-stream" ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE session_id='sess-stream'") != 1 ||
				number(t, c.db, "SELECT step FROM member_restarts") != 3 {
				t.Error("stop must precede the switch")
			}
		case sdk.HostAPIMethodSessionsArchive:
			order = append(order, "archive")
			if lifecycleTargetID(t, args) != "sess-stream" ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE session_id='sess-stream#1'") != 1 {
				t.Error("archive must follow the switch")
			}
		}
		return true, nil
	}
	h.onPrompt = func(params contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		order = append(order, "prompt")
		if params.InvocationID != c.invocation || params.SessionID != "sess-stream#1" ||
			!slices.Equal(params.RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) ||
			number(t, c.db, "SELECT step FROM member_restarts") != 5 {
			t.Errorf("prompt = %+v", params)
		}
		return contracts.SessionPromptResult{Disposition: "started"}, nil
	}
	requireRestart(t, p, c, in)
	if !slices.Equal(order, []string{"create", "stop", "archive", "prompt"}) {
		t.Fatalf("order = %v", order)
	}
}

func testRestartReplay(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	first := requireRestart(t, p, c, in)
	other := in
	other.RequestID = "second"
	h.branch = "new-topic"
	second := requireRestart(t, p, c, other)
	if second.Restarts != 2 || second.Worktree.Branch != "new-topic" {
		t.Fatalf("second = %+v", second)
	}
	if _, err := retire(t.Context(), c, retireInput{Name: in.Name}); err != nil {
		t.Fatal(err)
	}
	c.host = nil
	replay := requireRestart(t, p, c, in)
	if !reflect.DeepEqual(first, replay) || number(t, c.db, "SELECT COUNT(*) FROM member_restarts") != 2 {
		t.Fatalf("replayed %+v, want %+v", replay, first)
	}
}

func testRestartRuntime(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	if _, err := done(
		t.Context(),
		memberCall(c, in.Name),
		doneInput{Summary: "Complete", RequestID: "done"},
	); err != nil {
		t.Fatal(err)
	}
	in.Assignment = strings.Repeat("a", 121)
	in.Runtime = &contracts.PromptRuntimeSelectionPayload{Provider: "codex", Model: "first"}
	requireRestart(t, p, c, in)
	if h.creates[1].Runtime.Model != "first" {
		t.Fatalf("runtime = %+v", h.creates[1].Runtime)
	}
	if _, err := setRuntime(
		t.Context(),
		c,
		runtimeInput{
			Name:    in.Name,
			Runtime: contracts.SessionRuntimeSelectionPayload{Provider: "codex", Model: "second"},
		},
	); err != nil {
		t.Fatal(err)
	}
	in.Assignment, in.RequestID, in.Runtime = "", "second", nil
	requireRestart(t, p, c, in)
	got, err := status(t.Context(), c, statusInput{})
	if err != nil || got.Members[1].Runtime.Model != "second" || h.creates[2].Runtime.Model != "second" ||
		got.Members[1].Assignment.Title != strings.Repeat("a", 120) || got.Members[1].Assignment.State != taskOpen ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE done_summary_seq IS NOT NULL") != 0 {
		t.Fatalf("roster = %+v, %v", got.Members, err)
	}
	list := h.onList
	present := contracts.SessionRuntimePayload{
		Requested: &contracts.PromptRuntimeSelectionPayload{Provider: "codex", Model: "present"},
	}
	h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		page, err := list(q)
		for i := range page.Sessions {
			page.Sessions[i].Runtime = present
		}
		return page, err
	}
	in.RequestID = "present"
	requireRestart(t, p, c, in)
	present.Selected = &contracts.PromptRuntimeSelectionPayload{Provider: "codex", Model: "session control"}
	in.RequestID = "selected"
	requireRestart(t, p, c, in)
	if h.creates[3].Runtime.Model != "present" || h.creates[4].Runtime.Model != "session control" {
		t.Fatalf(
			"runtimes = %+v, %+v, want the present choice of the session",
			h.creates[3].Runtime,
			h.creates[4].Runtime,
		)
	}
}

func TestRestartRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, code, sql string }{
		{
			"empty",
			"invalid_input",
			"",
		},
		{"large", "too_large", ""},
		{"lead", "invalid_input", ""},
		{"unknown", "invalid_input", ""},
		{"retired", codeSwarmState, "UPDATE members SET state='retired' WHERE name='stream'"},
		{"failed", codeSwarmState, "UPDATE members SET state='add_failed' WHERE name='stream'"},
		{"paused", codeSwarmState, "UPDATE swarms SET state='paused'"},
		{"finished", codeSwarmState, "UPDATE swarms SET state='finished'"},
		{"limit", "limit_restarts", "UPDATE members SET restarts=20 WHERE name='stream'"},
		{
			"operator",
			"forbidden",
			"",
		},
		{"peer", "forbidden", ""},
		{"outside", "forbidden", ""},
		{"moved", "checkout_unavailable", ""},
		{
			"adding",
			"member_has_helpers",
			"",
		},
		{"live", "member_has_helpers", ""},
		{"retiring", "member_has_helpers", ""},
	}
	for _, tc := range cases {
		t.Run("Should reject "+tc.name+" without host writes [UT-007]", func(t *testing.T) {
			t.Parallel()
			p, c, h, in := restartFixture(t, checkoutShared)
			if tc.sql != "" {
				applySQL(t, c.db, tc.sql)
			}
			switch tc.name {
			case "empty":
				in.Brief = ""
			case "large":
				in.Brief = strings.Repeat("x", maxBrief+1)
			case "lead", "unknown":
				in.Name = tc.name
			case "operator":
				c.caller = sdk.ToolCaller{Kind: callerHuman}
			case "peer", "outside":
				if tc.name == "peer" {
					applySQL(
						t,
						c.db,
						"INSERT INTO members(swarm_id,name,kind,state,session_id) SELECT id,'peer','member','live','sess-peer' FROM swarms",
					)
				}
				c = memberCall(c, tc.name)
			case "moved":
				id := h.creates[0].Annotation.Key
				lead := snapshot(id, "sess-lead", roleLead, roleLead, activityIdle)
				lead.WorktreeID = "other"
				setReconcileCatalog(
					t,
					h.testHost,
					lead,
					snapshot(id, "sess-stream", roleMember, "stream", activityIdle),
				)
			case stateAdding, stateLive, stateRetiring:
				applySQL(
					t,
					c.db,
					"INSERT INTO members(swarm_id,name,kind,state,added_by) SELECT id,'tests','helper',?,'stream' FROM swarms",
					tc.name,
				)
			}
			_, err := p.restart(t.Context(), c, in)
			wantCode(t, err, tc.code)
			if len(h.creates) != 1 || len(h.prompts) != 1 || len(h.retired) != 0 ||
				number(t, c.db, "SELECT COUNT(*) FROM member_restarts") != 0 {
				t.Fatal("refusal changed state")
			}
		})
	}
	t.Run("Should ignore retired and failed helpers [UT-007]", func(t *testing.T) {
		t.Parallel()
		p, c, _, in := restartFixture(t, checkoutShared)
		for _, state := range []string{stateRetired, stateAddFailed} {
			applySQL(
				t,
				c.db,
				"INSERT INTO members(swarm_id,name,kind,state,added_by) SELECT id,?,'helper',?,'stream' FROM swarms",
				state,
				state,
			)
		}
		requireRestart(t, p, c, in)
	})
}

func waitForSwarmLock(t *testing.T, locks *swarmLocks, id string, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		locks.mu.Lock()
		entry := locks.entries[id]
		ready := entry != nil && entry.users >= want
		locks.mu.Unlock()
		if ready {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("expected %d lock users", want)
}

func testRestartConcurrent(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	started, release := make(chan struct{}), make(chan struct{})
	h.onCreate = func() { close(started); <-release }
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	completed := make(chan error, 1)
	go func() { _, err := p.restart(ctx, c, in); completed <- err }()
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	current, err := status(ctx, c, statusInput{Compact: true})
	if err != nil || !current.Members[1].Restarting {
		t.Fatalf("status = %+v, %v", current, err)
	}
	other := in
	other.RequestID = "other"
	_, err = p.restart(ctx, c, other)
	wantCode(t, err, "restart_in_progress")
	if !strings.Contains(err.Error(), in.RequestID) {
		t.Fatal(err)
	}
	_, err = setRuntime(
		ctx,
		c,
		runtimeInput{Name: in.Name, Runtime: contracts.SessionRuntimeSelectionPayload{Provider: "new"}},
	)
	wantCode(t, err, "restart_in_progress")
	old := memberCall(c, "stream")
	_, err = p.add(ctx, old, addTestInput("helper"))
	wantCode(t, err, "restart_in_progress")
	replies := make(chan error, 3)
	go func() { _, err := post(ctx, old, postInput{Text: "Late", RequestID: "post"}); replies <- err }()
	go func() { _, err := done(ctx, old, doneInput{Summary: "Late", RequestID: "done"}); replies <- err }()
	go func() { _, err := read(ctx, old, readInput{}); replies <- err }()
	waitForSwarmLock(t, &c.db.gates, id, 4)
	close(release)
	released = true
	if err := <-completed; err != nil {
		t.Fatal(err)
	}
	for range 3 {
		wantCode(t, <-replies, "not_a_participant")
	}
	if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE author_name='stream'") != 0 ||
		number(t, c.db, "SELECT read_seq FROM members WHERE name='stream'") != 3 {
		t.Fatal("a stale call modified the new assignment")
	}
}

func TestRestartFailures(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"read", codeRuntimeUnavailable, "checkout_unavailable"} {
		t.Run("Should leave the old session live after "+code+" fails [UT-010]", func(t *testing.T) {
			t.Parallel()
			p, c, h, in := restartFixture(t, checkoutOwn)
			h.sessionActivities = map[string]string{"sess-stream": activityWorking}
			systemMessages := number(t, c.db, "SELECT COUNT(*) FROM messages WHERE kind='system'")
			want := code
			if code == "read" {
				want = "checkout_unavailable"
				h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
					return method == sdk.HostAPIMethodWorktreesGet, errInterrupted
				}
			} else {
				h.childErr = hostFailure(code, "")
			}
			_, err := p.restart(t.Context(), c, in)
			wantCode(t, err, want)
			if number(t, c.db, "SELECT COUNT(*) FROM messages WHERE kind='system'") != systemMessages ||
				number(t, c.db, "SELECT COUNT(*) FROM provider_notice_events") != 0 {
				t.Fatal("a live caller received an interruption notice")
			}
			if code != "read" {
				_, err = p.restart(t.Context(), c, in)
				wantCode(t, err, "restart_interrupted")
				if number(t, c.db, "SELECT child_archived FROM member_restarts") != 1 {
					t.Error("a rejected create cannot leave a child")
				}
			}
			requirePost(t, c, postInput{Text: "@stream continue", RequestID: "continue"})
			if len(h.retired) != 0 || len(h.prompts) != 2 || h.prompts[1].SessionID != "sess-stream" {
				t.Fatalf("effects = %v, %+v", h.retired, h.prompts)
			}
		})
	}
	t.Run("Should notify the lead when the caller disconnects before the stop decision", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		h.onCreate = cancel
		if _, err := p.restart(ctx, c, in); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		now := time.Now()
		requireReconciliation(t, p, c, now)
		requireReconciliation(t, p, c, now.Add(2*time.Minute))
		assertRestartNotice(
			t,
			c,
			h,
			"Swarm canceled the restart of stream, because it was interrupted. stream keeps its present session.",
		)
	})
	t.Run("Should return an expired step deadline to the live caller without a notice", func(t *testing.T) {
		t.Parallel()
		p, c, _, in, _ := interruptedRestart(t, 2, true)
		applySQL(t, c.db, "UPDATE member_restarts SET started_ms=0")
		_, err := p.restart(t.Context(), c, in)
		wantCode(t, err, "restart_timeout")
		assertNoRestartCancellation(t, c)
	})
	runRestartCleanupFailures(t)
	runRestartDeliveryFailures(t)
}

func runRestartCleanupFailures(t *testing.T) {
	t.Helper()
	t.Run("Should recover a lost create reply by name and never reuse that name", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		h.failCreate = true
		if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		if !slices.Equal(h.retired, []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsArchive}) ||
			number(
				t,
				c.db,
				"SELECT COUNT(*) FROM member_restarts WHERE state='failed' AND child_archived=1 AND session_id='sess-stream#1'",
			) != 1 {
			t.Fatal("child was not archived")
		}
		in.RequestID = "again"
		result := requireRestart(t, p, c, in)
		if result.Restarts != 1 || result.SessionID != "sess-stream#2" {
			t.Fatalf("replacement = %+v", result)
		}
	})
	t.Run("Should retain a failed child archive for repair", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		h.failCreate = true
		h.onRequest = func(method sdk.HostAPIMethod, args, _ any) (bool, error) {
			if method != sdk.HostAPIMethodSessionsArchive {
				return false, nil
			}
			if lifecycleTargetID(t, args) != "sess-stream#1" {
				t.Error("cancellation archived the old session")
			}
			return true, errInterrupted
		}
		if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
			t.Fatal(err)
		}
		const pending = `SELECT COUNT(*) FROM member_restarts WHERE state='failed'
			AND child_name='stream#1' AND child_archived=0`
		if number(t, c.db, pending) != 1 || len(h.retired) != 0 || len(h.prompts) != 1 {
			t.Fatal("lost the child or changed the old session")
		}
	})
}

func runRestartDeliveryFailures(t *testing.T) {
	t.Helper()
	t.Run("Should resume after archive failure and use the missing receipt policy", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		h.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
			if method == sdk.HostAPIMethodSessionsArchive {
				return true, errInterrupted
			}
			return true, nil
		}
		_, err := p.restart(t.Context(), c, in)
		wantCode(t, err, "restart_incomplete")
		if len(h.prompts) != 1 {
			t.Fatal("early prompt")
		}
		h.onRequest = nil
		h.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
		}
		result := requireRestart(t, p, c, in)
		if !result.MessageSent || len(h.creates) != 2 || len(h.prompts) != 2 || h.prompts[1].InvocationID != "" ||
			h.prompts[1].RequireSenderReservation {
			t.Fatalf("delivery = %+v", h.prompts)
		}
	})
	t.Run("Should retain a definitive first message refusal on retry", func(t *testing.T) {
		t.Parallel()
		p, c, h, in := restartFixture(t, checkoutShared)
		h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			return contracts.SessionPromptResult{}, hostFailure(wakeRefusalHopLimit, "")
		}
		result := requireRestart(t, p, c, in)
		c.host = nil
		if result.MessageSent || !reflect.DeepEqual(result, requireRestart(t, p, c, in)) ||
			number(
				t,
				c.db,
				"SELECT COUNT(*) FROM member_restarts WHERE delivery='refused' AND prompt_text IS NULL",
			) != 1 ||
			number(t, c.db, "SELECT read_seq FROM members WHERE name='stream'") != result.BriefSeq-1 {
			t.Fatalf("refused result = %+v", result)
		}
	})
}

func testRestartMentions(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	requirePost(t, c, postInput{Text: "@stream first", RequestID: "one"})
	requirePost(t, c, postInput{Text: "@stream second", RequestID: "two"})
	result := requireRestart(t, p, c, in)
	want := fmt.Sprintf(`[swarm %s] You continue as stream: Update billing
You start with a new context. An earlier session of stream worked on this. Its work is in your working copy.
Your own working copy: %s (branch topic, 2 uncommitted files).
Inspect the commits and the uncommitted files before you change anything.
Unread messages that mention you: #3, #4. Read them with ext__swarm__read.
Brief #5:

Inspect the checkout.`, h.creates[0].Annotation.Key, h.lastResult.Path)
	if got := h.prompts[len(h.prompts)-1].Message; got != want || result.BriefSeq != 5 {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
	roster, err := status(t.Context(), c, statusInput{})
	if err != nil || !slices.Equal(roster.Members[1].UnreadMentions, []int{3, 4}) {
		t.Fatalf("mentions include a delivered brief: %+v, %v", roster.Members, err)
	}
	for i := range 19 {
		applySQL(t, c.db, `INSERT INTO messages(swarm_id,seq,author_name,author_kind,kind,text,mentions_json)
 SELECT id,?,'lead','lead','note','@stream more','["stream"]' FROM swarms`, 6+i)
	}
	in.RequestID = "again"
	result = requireRestart(t, p, c, in)
	prompt := h.prompts[len(h.prompts)-1].Message
	if !strings.Contains(
		prompt,
		"#3, #4, #6, #7, #8, #9, #10, #11, #12, #13, #14, #15, #16, #17, #18, #19 and 5 more.",
	) ||
		number(t, c.db, "SELECT read_seq FROM members WHERE session_id=?", result.SessionID) != 2 {
		t.Fatalf("unread = %s", prompt)
	}
}

func testRestartRequests(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	ctx := t.Context()
	submit := func(caller call, name, key string, interrupt bool) int {
		t.Helper()
		input := addTestInput(name)
		input.RequestID, input.Workspace = key, checkoutShared
		if interrupt {
			h.failPrompt = true
			if _, err := p.add(ctx, caller, input); !errors.Is(err, errInterrupted) {
				t.Fatalf("interrupted helper = %v", err)
			}
		}
		child, err := p.add(ctx, caller, input)
		if err != nil || child.Name != name {
			t.Fatalf("helper = %+v, %v", child, err)
		}
		restart := restartInput{Name: name, Brief: "Review the helper work.", RequestID: key}
		replacement := requireRestart(t, p, caller, restart)
		if replacement.Name != name || replacement.PreviousSessionID != child.SessionID ||
			requireRestart(t, p, caller, restart).SessionID != replacement.SessionID {
			t.Fatalf("helper restart reused another session's receipt: %+v", replacement)
		}
		if _, err := retire(ctx, caller, retireInput{Name: name}); err != nil {
			t.Fatal(err)
		}
		note := postInput{Text: name, RequestID: key}
		first := requirePost(t, caller, note)
		if requirePost(t, caller, note).Seq != first.Seq {
			t.Fatal("post did not replay")
		}
		report := doneInput{Summary: name, RequestID: key}
		receipt, err := done(ctx, caller, report)
		if err != nil || receipt.Seq <= first.Seq {
			t.Fatalf("receipt = %+v, %v", receipt, err)
		}
		again, err := done(ctx, caller, report)
		if err != nil || receipt.Seq != again.Seq {
			t.Fatalf("repeat = %+v, %v", again, err)
		}
		return receipt.Seq
	}
	keys := []string{"r1", "r1:r1", strings.Repeat("a", 256)}
	for i, key := range keys {
		submit(memberCall(c, "stream"), fmt.Sprintf("old%d", i), key, false)
	}
	result := requireRestart(t, p, c, in)
	for i, key := range keys {
		if submit(memberCall(c, "stream#1"), fmt.Sprintf("new%d", i), key, i == 0) <= result.BriefSeq {
			t.Fatal("old receipt")
		}
	}
	if number(
		t,
		c.db,
		"SELECT COUNT(*) FROM members WHERE kind='helper' AND length(CAST(request_id AS BLOB))>256",
	) != 3 {
		t.Fatal("helper IDs overlap")
	}
	in.RequestID = "fresh"
	requireRestart(t, p, c, in)
	if _, err := finish(ctx, c, finishInput{Summary: "Stop"}); err != nil {
		t.Fatal(err)
	}
	s, err := status(ctx, c, statusInput{})
	if err != nil || s.Assignments.Finished != 0 {
		t.Fatalf("old report counted = %+v, %v", s.Assignments, err)
	}
}

func testRestartProviderError(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	result := requireRestart(t, p, c, in)
	h.sessionActivities = map[string]string{result.SessionID: activityFailed}
	requireReconciliation(t, p, c, time.Now())
	s, err := status(t.Context(), c, statusInput{})
	if err != nil || s.Members[1].Activity != activityFailed || s.Members[1].ProviderError != "quota" ||
		!reflect.DeepEqual(result, requireRestart(t, p, c, in)) {
		t.Fatalf("failed turn = %+v, %v", s.Members, err)
	}
	in.RequestID = "new"
	requireRestart(t, p, c, in)
}

func testRestartUsage(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	id := h.creates[0].Annotation.Key
	var tokens int64
	var archivedAt time.Time
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		switch method {
		case sdk.HostAPIMethodSessionsStop:
			if lifecycleTargetID(t, args) == "sess-stream" {
				tokens = 100
			}
		case sdk.HostAPIMethodSessionsArchive:
			if lifecycleTargetID(t, args) != "sess-stream" {
				break
			}
			// The earlier session ended one more turn after the switch. A repeated archive gives its first time.
			now := time.Now().UTC()
			archivedAt = now.Add(-3 * time.Second)
			out.(*contracts.SessionStatus).ArchivedAt = &archivedAt
			applySQL(t, c.db, "UPDATE member_restarts SET joined_at = ?, left_at = ? WHERE step = 4",
				now.Add(-time.Minute).Format(time.RFC3339Nano), now.Add(-10*time.Second).Format(time.RFC3339Nano))
			applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, ended_at)
				VALUES (?, 'stream', 'late', ?)`, id, now.Add(-5*time.Second).Format(time.RFC3339Nano))
		case sdk.HostAPIMethodSessionsUsageSummary:
			*out.(*contracts.SessionsUsageSummaryResult) = contracts.SessionsUsageSummaryResult{
				Complete: true,
				Sessions: []contracts.SessionUsageRow{
					{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(0))}},
					{SessionID: "sess-stream", Usage: contracts.SessionUsage{TotalTokens: &tokens}},
					{SessionID: "sess-stream#1", Usage: contracts.SessionUsage{TotalTokens: new(int64(0))}},
				},
			}
		}
		return true, nil
	}
	setTestSpendLimit(t, c, "100")
	requireRestart(t, p, c, in)
	turns, err := unreportedTurns(t.Context(), c.db, id)
	if err != nil || !slices.ContainsFunc(turns, func(turn unreportedTurn) bool {
		return turn.turn == "late" && turn.session == "sess-stream"
	}) {
		t.Fatalf("turns without a token report = %+v, %v, want the last turn of the earlier session", turns, err)
	}
	requireReconciliation(t, p, c, time.Now())
	s, err := status(t.Context(), c, statusInput{})
	if err != nil || s.State != statePaused || s.PauseCause != spendLimitCause || s.Usage.TotalTokens != 100 {
		t.Fatalf("live usage = %+v, %v", s, err)
	}
	if _, err := finish(t.Context(), c, finishInput{Summary: "Complete"}); err != nil {
		t.Fatal(err)
	}
	s, err = status(t.Context(), c, statusInput{})
	if err != nil || s.State != stateFinished || s.Usage.TotalTokens != 100 {
		t.Fatalf("final usage = %+v, %v", s, err)
	}
	windows, _, err := finishedUsageWindows(t.Context(), c.db, id)
	if err != nil || !slices.ContainsFunc(windows, func(window contracts.SessionUsageWindow) bool {
		return window.SessionID == "sess-stream" && window.To == archivedAt.Format(time.RFC3339Nano)
	}) {
		t.Fatalf("final windows = %+v, %v, want the earlier session until %v", windows, err, archivedAt)
	}
	earlier, err := readEarlierSessions(t.Context(), c.db, id, "stream")
	if err != nil || len(earlier) != 1 || !earlier[0].endedAt.Equal(archivedAt) {
		t.Fatalf("earlier sessions = %+v, %v, want the end %v", earlier, err, archivedAt)
	}
}

func TestRestartAdmission(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the process warning through retry and retirement", testRestartCleanupWarning)
	for _, outcome := range []string{"accepted", "reserved", "busy"} {
		t.Run("Should resolve the "+outcome+" prompt key before another send", func(t *testing.T) {
			t.Parallel()
			p, c, h, in := restartFixture(t, checkoutShared)
			h.onPrompt = func(contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
				return contracts.SessionPromptResult{}, errInterrupted
			}
			if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
				t.Fatal(err)
			}
			original := h.prompts[1]
			h.onPrompt = nil
			switch outcome {
			case "accepted":
				h.admitted[original.IdempotencyKey] = true
			case "busy":
				if _, err := p.restart(t.Context(), c, in); err == nil || len(h.prompts) != 2 {
					t.Fatalf("overlapping attempt = %v, %v", h.prompts, err)
				}
				h.admitted[original.IdempotencyKey] = true
			case "reserved":
				h.reserveSender(t, original)
			}
			in.Brief = "Changed on retry"
			result := requireRestart(t, p, c, in)
			expected := 2
			if outcome == "reserved" {
				expected++
			}
			if !result.MessageSent || len(h.prompts) != expected || h.prompts[expected-1].Message != original.Message {
				t.Fatalf("recovered admission = %+v", h.prompts)
			}
		})
	}
}

func testRestartHelperRecovery(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutShared)
	replacement := requireRestart(t, p, c, in)
	id := h.creates[0].Annotation.Key
	caller := memberCall(c, "stream#1")
	helper := addTestInput("tests")
	helper.Workspace, helper.RequestID = checkoutShared, "r1"
	applySQL(t, c.db, `CREATE TRIGGER interrupt BEFORE UPDATE ON outbox WHEN NEW.state='admitted'
		BEGIN SELECT RAISE(ABORT,'interrupt settle'); END`)
	if _, err := p.add(t.Context(), caller, helper); err == nil {
		t.Fatal("expected an interrupted helper admission")
	}
	applySQL(t, c.db, "DROP TRIGGER interrupt")
	parent := snapshot(id, replacement.SessionID, roleMember, "stream#1", activityIdle)
	parent.CreatedByExtension, parent.ParentSessionID = true, "sess-lead"
	child := snapshot(id, "sess-tests", roleMember, helper.Name, activityIdle)
	child.CreatedByExtension, child.ParentSessionID = true, parent.ID
	setReconcileCatalog(t, h.testHost, snapshot(id, "sess-lead", roleLead, roleLead, activityWorking), parent, child)
	requireReconciliation(t, p, c, time.Now())
	if number(t, c.db, "SELECT COUNT(*) FROM members WHERE session_id=? AND state='live'", child.ID) != 1 {
		t.Fatal("reconciliation lost the helper of the new session")
	}
	replay, err := p.add(t.Context(), caller, helper)
	if err != nil || replay.SessionID != child.ID || len(h.creates) != 3 || len(h.prompts) != 3 {
		t.Fatalf("helper replay = %+v, %v, prompts = %+v", replay, err, h.prompts)
	}
}

func testRestartDuringCheckout(t *testing.T) {
	t.Parallel()
	for _, laterFailure := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should refuse a waiting change with a later failed restart %t", laterFailure),
			func(t *testing.T) {
				t.Parallel()
				p, c, h, in := restartFixture(t, checkoutShared)
				if laterFailure {
					applySQL(
						t,
						c.db,
						`CREATE TRIGGER later_failure AFTER UPDATE OF state ON member_restarts WHEN NEW.state='done'
			BEGIN INSERT INTO member_restarts (swarm_id,member_name,requested_by,request_id,request_json,runtime_json,
				state,step,epoch,started_ms,child_name,child_archived,previous_session_id)
			VALUES (NEW.swarm_id,NEW.member_name,NEW.requested_by,'later',NEW.request_json,NEW.runtime_json,
				'failed',1,NEW.epoch,NEW.started_ms,'stream#later',1,NEW.session_id); END`,
					)
				}
				id := h.creates[0].Annotation.Key
				started, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				list := h.onList
				h.onList = func(q contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					close(started)
					<-release
					return list(q)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				first, writes := make(chan error, 1), make(chan error, 2)
				go func() { _, err := p.restart(ctx, c, in); first <- err }()
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				go func() {
					other := in
					other.RequestID = "other"
					_, err := p.restart(ctx, c, other)
					writes <- err
				}()
				go func() {
					_, err := setRuntime(
						ctx,
						c,
						runtimeInput{Name: in.Name, Runtime: contracts.SessionRuntimeSelectionPayload{Provider: "new"}},
					)
					writes <- err
				}()
				waitForSwarmLock(t, &c.db.controls, id, 3)
				unblock()
				if err := <-first; err != nil {
					t.Fatal(err)
				}
				for range 2 {
					wantCode(t, <-writes, "restart_in_progress")
				}
			},
		)
	}
}

func testRestartCleanupWarning(t *testing.T) {
	t.Parallel()
	p, c, h, in := restartFixture(t, checkoutOwn)
	request := h.onRequest
	h.onRequest = func(method sdk.HostAPIMethod, args, out any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsArchive {
			if target, ok := args.(contracts.SessionArchiveParams); ok && target.SessionID == "sess-stream" {
				return true, hostFailure(cleanupUnsupported, "")
			}
		}
		if method == sdk.HostAPIMethodWorktreesRemove {
			t.Error("removed a checkout despite incomplete process cleanup")
		}
		return request(method, args, out)
	}
	h.failPrompt = true
	if _, err := p.restart(t.Context(), c, in); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
	h.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
	}
	result := requireRestart(t, p, c, in)
	retired, err := retire(t.Context(), c, retireInput{Name: in.Name})
	if err != nil || len(result.Warnings) != 1 || retired.Worktree.KeptReason != cleanupUnsupported ||
		!slices.Equal(result.Warnings, retired.Warnings) {
		t.Fatalf("warning = %+v, retirement = %+v, %v", result.Warnings, retired, err)
	}
}

func testRestartHelperConflict(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	p, c, h, in := restartFixture(t, checkoutShared)
	requireRestart(t, p, c, in)
	parent := memberCall(c, "stream#1")
	helper := addTestInput("tests")
	helper.Workspace = checkoutShared
	if _, err := p.add(ctx, parent, helper); err != nil {
		t.Fatal(err)
	}
	in.Name, in.RequestID = helper.Name, "original"
	h.failPrompt = true
	if _, err := p.restart(ctx, parent, in); !errors.Is(err, errInterrupted) {
		t.Fatal(err)
	}
	other := in
	other.RequestID = "other"
	_, err := p.restart(ctx, parent, other)
	wantCode(t, err, "restart_in_progress")
	rpc, ok := errors.AsType[*sdk.RPCError](err)
	if !ok || !strings.Contains(err.Error(), `request_id "original"`) ||
		strings.Contains(string(rpc.Data), "r1:original:") {
		t.Fatalf("restart conflict exposed the journal key: %v", err)
	}
	h.onPromptStatus = func(q contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
		if h.admitted[q.IdempotencyKey] {
			return contracts.SessionPromptStatusResult{State: promptStateCompleted}, nil
		}
		return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReceiptMissing: true}, nil
	}
	requireReconciliation(t, p, c, time.Now())
	if number(t, c.db, `SELECT COUNT(*) FROM member_restarts r JOIN messages f
		ON f.swarm_id=r.swarm_id AND f.seq=r.brief_seq WHERE r.member_name='tests' AND r.state='done'
		AND f.request_id='restart:' || r.request_id AND length(r.request_id)>256`) != 1 {
		t.Fatal("recovery did not preserve the helper request key")
	}
	if reply := requireRestart(t, p, parent, in); !reply.MessageSent || reply.SessionID != "sess-tests#1" {
		t.Fatalf("reply = %+v", reply)
	}
}
