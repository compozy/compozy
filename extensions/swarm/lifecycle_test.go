package swarm

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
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
		c, _, _ := messageFixture(t, "idle", "starting", "failed", "waiting", "stopped")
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
		got, err := stopCatalogMembers(t.Context(), c, stopResult{}, members, catalog)
		if err != nil || !slices.Equal(got.Stopped, []string{"idle", "starting", "failed", "waiting"}) {
			t.Fatal(got, err)
		}
	})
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
			result, err := retire(t.Context(), c, retireInput{memberInput: memberInput{Name: "api"}})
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
	operator := c
	operator.caller, operator.subject, operator.invocation = sdk.ToolCaller{Kind: callerHuman}, "sess-lead", "stop"
	var member contracts.PanelRow
	cause := func(activity string) string {
		t.Helper()
		row := snapshot(id, "sess-api", roleMember, "api", activity)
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
