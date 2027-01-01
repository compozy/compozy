package swarm

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestAddSaga(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		setUp     func(*testing.T, call, *testHost)
		repairSQL string
	}{
		{
			name:  "Should replay after reserving capacity",
			setUp: func(_ *testing.T, _ call, h *testHost) { h.failStatus = true },
		},
		{
			name:  "Should adopt the child after losing the create receipt",
			setUp: func(_ *testing.T, _ call, h *testHost) { h.failCreate = true },
		},
		{name: "Should restore the brief after recording the session", setUp: func(t *testing.T, c call, _ *testHost) {
			applySQL(t, c.db, `CREATE TRIGGER interrupt BEFORE INSERT ON messages WHEN NEW.kind='brief'
				BEGIN SELECT RAISE(ABORT,'interrupt brief'); END`)
		}, repairSQL: "DROP TRIGGER interrupt"},
		{
			name:  "Should resume delivery after journaling the brief",
			setUp: func(_ *testing.T, _ call, h *testHost) { h.failPrompt = true },
		},
		{name: "Should recover admission without another prompt", setUp: func(t *testing.T, c call, _ *testHost) {
			applySQL(t, c.db, `CREATE TRIGGER interrupt BEFORE UPDATE ON outbox WHEN NEW.state='admitted'
				BEGIN SELECT RAISE(ABORT,'interrupt settle'); END`)
		}, repairSQL: "DROP TRIGGER interrupt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, h := newTestSwarm(t)
			startTestSwarm(t, p, c)
			tc.setUp(t, c, h)
			input := addTestInput("api")
			if _, err := p.add(t.Context(), c, input); err == nil {
				t.Fatal("expected interrupted add")
			}
			if tc.repairSQL != "" {
				applySQL(t, c.db, tc.repairSQL)
			}
			input.Brief = "Changed on retry."
			result, err := freshProvider().add(t.Context(), c, input)
			if err != nil || result.SessionID != "sess-api" || result.BriefSeq != 2 ||
				!strings.Contains(result.Next, "#2") || !strings.Contains(result.Next, "api") {
				t.Fatalf("add = %#v, %v", result, err)
			}
			if len(h.children) != 1 || len(h.prompts) != 1 ||
				h.prompts[0].InvocationID != c.invocation || h.prompts[0].ExtensionNotice ||
				number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND state='live'") != 1 ||
				number(t, c.db, "SELECT COUNT(*) FROM outbox WHERE reason='first_prompt' AND state='admitted'") != 1 ||
				number(
					t,
					c.db,
					"SELECT COUNT(*) FROM messages WHERE kind='brief' AND text='Use v2 for invoices.'",
				) != 1 {
				t.Fatal("add duplicated an effect or lost the first brief")
			}
			for _, params := range h.creates {
				if *params.Worktree != *h.creates[0].Worktree {
					t.Fatal("retry changed checkout intent")
				}
			}
		})
	}
}

func TestAddInputs(t *testing.T) {
	t.Parallel()
	t.Run("Should shorten a long assignment and start the member at its brief", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		requirePost(t, c, postInput{Text: "History before the member", RequestID: "history"})
		input := addTestInput("api")
		input.Assignment = strings.Repeat("é", 130)
		added, err := p.add(t.Context(), c, input)
		if err != nil || len(added.Warnings) != 1 {
			t.Fatalf("add = %+v, %v", added, err)
		}
		if number(t, c.db, "SELECT length(assignment_title) FROM members WHERE name = 'api'") != maxAssignment ||
			number(t, c.db, "SELECT read_seq FROM members WHERE name = 'api'") != added.BriefSeq {
			t.Fatal("the assignment or the first read position is wrong")
		}
		if !strings.Contains(h.prompts[0].Message, added.Worktree.Path) ||
			!strings.Contains(h.prompts[0].Message, added.Worktree.BaseCommit) {
			t.Fatalf("first prompt does not state the working copy: %q", h.prompts[0].Message)
		}
	})
	t.Run("Should keep an instruction that arrives before the brief unread", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		h.onCreate = func() {
			applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
				SELECT swarm_id, MAX(seq) + 1, 'lead', 'lead', 'note', '@api Use v2', '["api"]' FROM messages`)
		}
		added, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil {
			t.Fatal(err)
		}
		if got := number(t, c.db, "SELECT read_seq FROM members WHERE name = 'api'"); got != added.BriefSeq-2 {
			t.Fatalf("read position = %d, want it before the instruction #%d", got, added.BriefSeq-1)
		}
	})
	t.Run("Should repeat the earlier text of a first prompt reserved before an upgrade", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		h.onPrompt = func(in contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
			if strings.Contains(in.Message, "Your own working copy") {
				return contracts.SessionPromptResult{}, hostFailure(wakeIdentityConflict, "")
			}
			return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
		}
		h.onPromptStatus = func(contracts.SessionPromptStatusParams) (contracts.SessionPromptStatusResult, error) {
			return contracts.SessionPromptStatusResult{State: promptStateUnknown, ReservationRetryable: true}, nil
		}
		_, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil || len(h.prompts) != 2 || h.prompts[0].IdempotencyKey != h.prompts[1].IdempotencyKey {
			t.Fatalf("upgraded first prompt = %+v, %v", h.prompts, err)
		}
	})
	t.Run("Should let the caller repeat an add that the daemon refused while it starts", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		h.childErr = sdk.NewRPCError(-32603, "Internal error", details{"code": daemonStarting})
		_, err := p.add(t.Context(), c, addTestInput("api"))
		wantCode(t, err, daemonStarting)
		h.childErr = nil
		added, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil || added.SessionID != "sess-api" {
			t.Fatalf("repeated add = %+v, %v", added, err)
		}
	})
	t.Run("Should enforce member name rules and reserve previous names", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		startTestSwarm(t, p, c)
		for _, name := range []string{"", strings.Repeat("a", 33), "Api", "2api", "api_x", "all", "system"} {
			input := addTestInput(name)
			input.RequestID = "bad-name"
			_, err := p.add(t.Context(), c, input)
			wantCode(t, err, "name_invalid")
		}
		for _, name := range []string{"a", "api-2", strings.Repeat("a", 32)} {
			if _, err := p.add(t.Context(), c, addTestInput(name)); err != nil {
				t.Fatalf("valid %q: %v", name, err)
			}
		}
		for _, state := range []string{stateLive, stateRetired, stateAddFailed} {
			applySQL(t, c.db, "UPDATE members SET state=? WHERE name='a'", state)
			in := addTestInput("a")
			in.RequestID = "new-" + state
			_, err := p.add(t.Context(), c, in)
			wantCode(t, err, "name_taken")
		}
	})
	t.Run("Should pass caller or explicit runtime and preserve worktree facts", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		swarm := startTestSwarm(t, p, c)
		result, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil || result.Worktree == nil || result.Worktree.BaseCommit != "abc" || result.Grant != "applied" ||
			result.Uncommitted != 2 || result.Next == "" ||
			!strings.Contains(result.Next, "#2") || !strings.Contains(result.Next, "api") {
			t.Fatalf("own result = %#v, %v", result, err)
		}
		replay, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil || replay.Next == "" || replay.Next == result.Next ||
			!strings.Contains(replay.Next, "#2") || !strings.Contains(replay.Next, "api") ||
			!strings.Contains(replay.Next, "ext__swarm__read") {
			t.Fatalf("own replay = %#v, %v", replay, err)
		}
		secondReplay, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil || secondReplay.Next != replay.Next {
			t.Fatalf("own second replay = %#v, %v", secondReplay, err)
		}
		params := h.creates[0]
		short := swarm.SwarmID[3:]
		if params.Runtime.Model != "test" || params.Runtime.ReasoningEffort != "high" || !params.GrantOwnTools ||
			params.Worktree.Base != "caller_head" || params.Worktree.Branch != "swarm/"+short+"/api" ||
			params.Worktree.Name != "swarm-"+short+"-api" {
			t.Fatalf("own params = %#v", params)
		}
		in := addTestInput("review")
		in.Agent, in.Workspace, in.Runtime = "reviewer", "shared", &contracts.PromptRuntimeSelectionPayload{
			Provider: "other",
		}
		if _, err := p.add(t.Context(), c, in); err != nil {
			t.Fatal(err)
		}
		if shared := h.creates[1]; shared.Agent != "reviewer" || shared.Worktree != nil ||
			shared.Runtime.Provider != "other" ||
			!shared.GrantOwnTools {
			t.Fatalf("shared params = %#v", shared)
		}
	})
	t.Run("Should retain failed names when child creation is refused", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		for i, code := range []string{"runtime_unavailable", "workspace_not_git_backed"} {
			h.childErr = hostFailure(code, "")
			input := addTestInput(fmt.Sprintf("api-%d", i))
			_, err := p.add(t.Context(), c, input)
			wantCode(t, err, code)
			if code == "workspace_not_git_backed" && !strings.Contains(err.Error(), "shared") {
				t.Fatalf("missing shared hint: %v", err)
			}
		}
		if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state='add_failed'") != 2 || len(h.children) != 0 {
			t.Fatal("child failure created a live member or lost its reservation")
		}
	})
}

func TestAddCapacityAndFence(t *testing.T) {
	t.Parallel()
	t.Run("Should count live and adding members and enforce swarm state", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		startTestSwarm(t, p, c)
		applySQL(t, c.db, "UPDATE swarms SET limit_live_members=2")
		for _, name := range []string{"a", "b"} {
			if _, err := p.add(t.Context(), c, addTestInput(name)); err != nil {
				t.Fatal(err)
			}
		}
		_, err := p.add(t.Context(), c, addTestInput("api"))
		wantCode(t, err, "limit_live_members")
		applySQL(t, c.db, "UPDATE members SET state='adding' WHERE name='b'")
		_, err = p.add(t.Context(), c, addTestInput("api"))
		wantCode(t, err, "limit_live_members")
		applySQL(t, c.db, "UPDATE members SET state='retired' WHERE name='b'")
		oversize := addTestInput("big")
		oversize.Brief = strings.Repeat("a", 128*1024+1)
		_, err = p.add(t.Context(), c, oversize)
		wantCode(t, err, "too_large")
		if _, err := p.add(t.Context(), c, addTestInput("api")); err != nil {
			t.Fatal(err)
		}
		for _, state := range []string{statePaused, stateFinished} {
			applySQL(t, c.db, "UPDATE swarms SET state=?", state)
			_, err := p.add(t.Context(), c, addTestInput("invoices"))
			wantCode(t, err, "swarm_state")
		}
	})
	t.Run("Should count retired members against the lifetime limit", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		id := startTestSwarm(t, p, c).SwarmID
		applySQL(t, c.db, `WITH RECURSIVE roster(n) AS (VALUES(1) UNION ALL SELECT n + 1 FROM roster WHERE n < ?)
			INSERT INTO members (swarm_id, name, kind, state, added_by, request_id, request_json)
			SELECT ?, 'retired-' || n, 'member', 'retired', 'lead', 'retired-' || n, '{}' FROM roster`, maxLifetimeMembers, id)
		_, err := p.add(t.Context(), c, addTestInput("api"))
		wantCode(t, err, "limit_lifetime_members")
	})
	t.Run("Should reserve the final slot once under concurrent adds", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		startTestSwarm(t, p, c)
		applySQL(t, c.db, "UPDATE swarms SET limit_live_members=1")
		var wg sync.WaitGroup
		begin := make(chan struct{})
		results := make(chan error, 2)
		for _, name := range []string{"api", "ui"} {
			wg.Go(func() {
				<-begin
				_, err := p.add(t.Context(), c, addTestInput(name))
				results <- err
			})
		}
		close(begin)
		wg.Wait()
		close(results)
		var passed, limited int
		for err := range results {
			if err == nil {
				passed++
			} else {
				wantCode(t, err, "limit_live_members")
				limited++
			}
		}
		if passed != 1 || limited != 1 {
			t.Fatalf("success=%d, limit=%d", passed, limited)
		}
	})
	t.Run("Should retire a new child when finish overtakes provisioning", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		startTestSwarm(t, p, c)
		h.onCreate = func() { applySQL(t, c.db, "UPDATE swarms SET state='finished', epoch=epoch+1") }
		_, err := p.add(t.Context(), c, addTestInput("api"))
		wantCode(t, err, "swarm_state")
		methods := []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive,
			sdk.HostAPIMethodWorktreesGet, sdk.HostAPIMethodWorktreesRemove}
		if number(t, c.db, "SELECT COUNT(*) FROM members WHERE name='api' AND state='retired'") != 1 ||
			len(h.prompts) != 0 || !slices.Equal(h.retired, methods) {
			t.Fatalf("expected an archived child without first prompt, retirement calls = %v", h.retired)
		}
	})
	t.Run("Should reject helper creation by a retiring member", func(t *testing.T) {
		t.Parallel()
		p, c, _ := newTestSwarm(t)
		startTestSwarm(t, p, c)
		child, err := p.add(t.Context(), c, addTestInput("api"))
		if err != nil {
			t.Fatal(err)
		}
		applySQL(t, c.db, "UPDATE members SET state='retiring' WHERE name='api'")
		c.caller.SessionID = child.SessionID
		_, err = p.add(t.Context(), c, addTestInput("helper"))
		wantCode(t, err, "swarm_state")
	})
}

func TestAddHelpers(t *testing.T) {
	t.Parallel()
	t.Run("Should authorize one helper level and cascade retirement [UT-031]", func(t *testing.T) {
		t.Parallel()
		p, c, h := newTestSwarm(t)
		id := startTestSwarm(t, p, c).SwarmID
		ctx := t.Context()
		member := addTestInput("api")
		member.Workspace = checkoutShared
		if _, err := p.add(ctx, c, member); err != nil {
			t.Fatal(err)
		}
		api := memberCall(c, "api")
		helper := addTestInput("worker")
		if _, err := changeLimits(ctx, c, limitsInput{Helpers: new(false)}); err != nil {
			t.Fatal(err)
		}
		_, err := p.add(ctx, api, helper)
		wantCode(t, err, "helpers_disabled")
		if _, err := changeLimits(ctx, c, limitsInput{LiveMembers: new(2), Helpers: new(true)}); err != nil {
			t.Fatal(err)
		}
		addedHelper, err := p.add(ctx, api, helper)
		if err != nil {
			t.Fatal(err)
		}
		briefRef := fmt.Sprintf("#%d", addedHelper.BriefSeq)
		if addedHelper.Next == "" || !strings.Contains(addedHelper.Next, briefRef) ||
			!strings.Contains(addedHelper.Next, "@api") || !strings.Contains(addedHelper.Next, "worker") ||
			!strings.Contains(addedHelper.Next, "ext__swarm__done") {
			t.Fatalf("helper next hint = %q", addedHelper.Next)
		}
		replayHelper, err := p.add(ctx, api, helper)
		if err != nil || replayHelper.Next == "" || replayHelper.Next == addedHelper.Next ||
			!strings.Contains(replayHelper.Next, briefRef) || !strings.Contains(replayHelper.Next, "worker") ||
			!strings.Contains(replayHelper.Next, "ext__swarm__read") ||
			!strings.Contains(replayHelper.Next, "ext__swarm__done") {
			t.Fatalf("helper replay = %#v, %v", replayHelper, err)
		}
		roster, err := readStatus(ctx, c.db, id)
		if err != nil || len(roster.Members) != 3 || roster.Members[2].Kind != roleHelper ||
			roster.Members[2].AddedBy != "api" || h.creates[1].InvocationID != api.invocation ||
			h.creates[1].Worktree == nil || h.creates[1].Worktree.Base != "caller_head" {
			t.Fatalf("helper roster = %#v, creates = %#v, error = %v", roster.Members, h.creates, err)
		}
		_, err = p.add(ctx, memberCall(c, "worker"), addTestInput("nested"))
		wantCode(t, err, "limit_depth")
		_, err = p.add(ctx, c, addTestInput("over-capacity"))
		wantCode(t, err, "limit_live_members")
		_, err = retire(ctx, api, retireInput{Name: "api"})
		wantCode(t, err, "forbidden")
		var landedIn string
		h.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
			if method != sdk.HostAPIMethodWorktreesRemove {
				return false, nil
			}
			landedIn = in.(contracts.WorktreesRemoveParams).LandedIn.SessionID
			out.(*contracts.WorktreesRemoveResult).Removed = true
			return true, nil
		}
		if _, err := retire(ctx, c, retireInput{Name: "api"}); err != nil {
			t.Fatal(err)
		}
		if landedIn != "sess-api" || number(t, c.db, "SELECT COUNT(*) FROM members WHERE state = 'retired'") != 2 {
			t.Fatalf("helper retirement did not land against its parent: landed_in = %q", landedIn)
		}
	})
}

// UT-013. A caller must be able to distinguish each refusal before it retries an add.
func TestInstanceChildRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ code, word string }{
		{codeChildDepth, "main session"}, {codeChildrenDisabled, "disabled"}, {codeChildWorktree, "worktree"},
		{codeChildBudget, "spending limit"}, {codeChildLimit, "limit is 4"}, {codeChildTools, "ext__swarm__*"},
	} {
		t.Run("Should explain "+tc.code, func(t *testing.T) {
			t.Parallel()
			p, c, h := newTestSwarm(t)
			refusal := sdk.NewRPCError(-32001, "host refusal", details{"code": tc.code, "live": 4, "limit": 4})
			var err error
			if tc.code == codeChildTools {
				h.annotateErr = refusal
				h.onAnnotate = func(req contracts.SessionsAnnotateParams) {
					if !req.RequireChildEligible || !slices.Contains(req.RequiredChildTools, "done") {
						t.Errorf("missing tool check: %+v", req)
					}
				}
				_, err = p.start(t.Context(), c, startInput{Objective: "Review", RequestID: "start"})
				if number(t, c.db, "SELECT COUNT(*) FROM swarms") != 0 {
					t.Fatal("refused start retained its reservation")
				}
			} else {
				startTestSwarm(t, p, c)
				h.childErr = refusal
				_, err = p.add(t.Context(), c, addTestInput("worker"))
				if number(t, c.db, "SELECT COUNT(*) FROM members WHERE state='add_failed'") != 1 {
					t.Fatal("refusal kept the slot")
				}
			}
			wantCode(t, err, tc.code)
			if !strings.Contains(err.Error(), tc.word) || len(h.children) != 0 {
				t.Fatalf("refusal: %v, children: %v", err, h.children)
			}
		})
	}
}

// IT-015. The extension owns the local Swarm database and the restart path.
func TestInstanceSwarmSpend(t *testing.T) {
	t.Parallel()
	t.Run("Should use the original model only while a regular lead has a temporary route (IT-016)", func(t *testing.T) {
		t.Parallel()
		lead := contracts.SessionStatus{
			Runtime: contracts.SessionRuntimePayload{
				Requested: &contracts.PromptRuntimeSelectionPayload{Provider: "claude", Model: "original"},
				Effective: &contracts.RuntimeSelectionPayload{Provider: "codex", Model: "reserve"},
			},
			LimitFallback: &contracts.LimitFallbackPayload{Reason: "provider_limit"},
		}
		if selection := memberSelection(&lead); selection == nil || selection.Model != "original" {
			t.Fatalf("temporary route inherited: %+v", selection)
		}
		lead.LimitFallback = nil
		if selection := memberSelection(&lead); selection == nil || selection.Model != "reserve" {
			t.Fatalf("effective selection lost: %+v", selection)
		}
	})
	t.Run("Should retain agent limits and token totals after a restart", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		p, c, h := newTestSwarm(t)
		team := contracts.AgentInstanceTeam{State: "active", Limit: 4}
		usage := leadUsage(new(int64(350)))
		h.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
			if method == sdk.HostAPIMethodSessionsStatus {
				status := out.(*contracts.SessionStatus)
				status.InstanceTeam = &team
				status.Runtime.Requested = &contracts.PromptRuntimeSelectionPayload{
					Provider: "codex",
					Model:    "original",
				}
			}
			return usage(method, in, out)
		}
		applySQL(
			t,
			c.db,
			`INSERT INTO settings(key,value) VALUES('defaults',
 '{"default_live_members":8,"default_spend_tokens":1,"helpers":true}')`,
		)
		run := startTestSwarm(t, p, c)
		if run.Limits.Helpers || run.Limits.SpendTokens != nil || run.Limits.LiveMembers != 4 {
			t.Fatalf("agent limits: %+v", run.Limits)
		}
		_, err := changeLimits(ctx, c, limitsInput{SpendTokens: []byte("2")})
		wantCode(t, err, "invalid_input")
		_, err = changeLimits(ctx, c, limitsInput{Helpers: new(true)})
		wantCode(t, err, codeChildDepth)
		c.db = reopenStore(t, c.db, c.db.dir)
		p = freshProvider()
		p.stores = &stores{opened: map[string]*swarmStore{c.workspace: c.db}}
		lead := snapshot(run.SwarmID, c.caller.SessionID, roleLead, roleLead, "idle")
		lead.InstanceTeam = &team
		setReconcileCatalog(t, h, lead)
		requireReconciliation(t, p, c, time.Now())
		got, err := status(ctx, c, statusInput{})
		if err != nil || got.State != stateOpen || got.Limits.SpendTokens != nil || got.Usage.TotalTokens != 350 {
			t.Fatalf("recovered status: %+v %v", got, err)
		}
		if _, err := p.add(ctx, c, addTestInput("worker")); err != nil {
			t.Fatal(err)
		}
		if len(h.creates) != 1 || h.creates[0].Runtime == nil || h.creates[0].Runtime.Model != "original" {
			t.Fatalf("route: %+v", h.creates)
		}
		held, ok := rejectedWake(hostFailure(codeChildBudget, ""), codeChildBudget)
		if !ok || held.state != wakeHeld || held.reason != codeChildBudget {
			t.Fatalf("budget refusal: %+v", held)
		}
		team.State, team.Reason, team.Live = statePaused, agentDailyLimit, 1
		got, err = status(ctx, c, statusInput{})
		if err != nil || got.State != statePaused || got.PauseCause != agentDailyLimit || got.Team == nil ||
			got.Team.Live != 1 {
			t.Fatalf("budget pause: %+v %v", got, err)
		}
		source, err := newPanelRefresh().loadSource(ctx, c, run.SwarmID)
		if err != nil || source.status.currentPause().Text != "swarm_pause_daily_budget" {
			t.Fatalf("panel pause: %+v %v", source.status.currentPause(), err)
		}
	})
}
