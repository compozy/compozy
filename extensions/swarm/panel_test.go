package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	hoststore "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

// The Swarm provider owns projections from its SQLite roster and the Host API catalog.
func TestSwarmPanel(t *testing.T) {
	t.Parallel()
	t.Run("Should sum the sessions of a member before and after finish [UT-002]", testRestartTokens)
	t.Run("Should select the swarm from an earlier session [UT-004]", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		switchTestSession(t, c.db, id)
		got, err := selectPanelSwarm(t.Context(), c.db, "sess-api", "")
		if err != nil || got != id {
			t.Fatalf("previous session selected %q, want %q: %v", got, id, err)
		}
	})
	t.Run("Should list the earlier sessions of a member from the newest [UT-017]", testPanelEarlierSessions)
	t.Run("Should show that a member restarts in each list of the team [UT-017]", testPanelRestarting)
	t.Run("Should isolate panel languages while sharing the same Swarm", testPanelLanguages)
	t.Run("Should show no cost and keep the stored amount [UT-018]", testPanelWithoutCost)
	t.Run("Should send the short facts of a run and of its notifications", testPanelRunFacts)
	t.Run("Should agree on operator attention across read, open, status and badge [UT-053]", testPanelAttention)
	t.Run("Should dismiss only the selected occurrence and keep questions open", testDismissNeed)
	t.Run("Should give the host one ID for each action, for each valid member name", testPanelActionIDs)
	t.Run("Should bound a large feed and fold retired members [UT-054]", testPanelMessagesAndMembers)
	t.Run("Should draw the active waits from their blocked messages [UT-010]", testPanelWaits)
	t.Run("Should keep the groups of the plan and nest the helpers of one group", testPanelRosterGroups)
	t.Run("Should send one tab in each frame of a full team [IT-009]", testPanelLiveFrames)
	t.Run("Should open a member from each tab and keep it after an error [IT-021]", testPanelMemberPart)
	t.Run("Should answer a repeated part request when nothing changed [IT-021]", testPanelPartRetry)
	t.Run("Should combine feed filters and persist the operator read cursor", testPanelMessageFilters)
	t.Run("Should tell in the feed which question is open", testPanelQuestionStatus)
	t.Run("Should discard delayed feed actions after the lead starts another Swarm", testPanelFeedScope)
	t.Run("Should select earlier swarms as read-only history [UT-067]", testPanelHistory)
	t.Run("Should bound feed items and find older indexed messages", testPanelBoundedFeed)
	t.Run("Should keep each complete message inside the byte limit of its list", testPanelItemLimit)
	t.Run("Should show the highlights and fold the messages between them [IT-019]", testPanelHighlights)
	t.Run("Should send a long text in parts without a cut character [UT-019]", testPanelTextParts)
	t.Run("Should page the lead history selector", testPanelHistoryPages)
	t.Run("Should show stored turns and open the messages of a pair [UT-055]", testPanelActivity)
	t.Run("Should page all entries without a loss or a repeat [IT-007]", testPanelActivityPages)
	t.Run("Should count the last turns of a member in the limit of the newest entries", testPanelActivityLimit)
	t.Run("Should keep the end of an old turn in the newest entries", testPanelActivityOldTurn)
	t.Run("Should refuse a cursor that no page gave", testPanelActivityCursors)
	t.Run("Should show the heaviest pairs and page all of them [IT-008]", testPanelPairPages)
	t.Run("Should store the tokens and the model of each turn [IT-020]", testPanelTurnTokens)
	t.Run("Should ask for an old turn behind 200 turns without a report", testOldTurnTokens)
	t.Run("Should continue after the last turn of a check that ended early", testOldTurnReads)
	t.Run("Should project capture series in time order [UT-055]", testPanelProgress)
	t.Run("Should preserve the selected tab when a capture jump crosses Swarms", testPanelCaptureRollover)
	t.Run("Should navigate history beyond the panel wire cap [UT-055]", testPanelHistoryWindows)
	t.Run("Should keep selected and overview details within the overall byte budget", testPanelBudget)
	t.Run("Should keep the open items of a result that fills the frame", testPanelLargeResult)
	t.Run("Should keep the team view and the read of a member with many images", testPanelMemberImages)
	t.Run("Should keep the latest tab after late and failed selections [UT-029]", testPanelTabSequence)
	t.Run("Should order roster focus and clear independently per view", testPanelMemberSequence)
	t.Run("Should isolate member focus when following or selecting Swarm history", testPanelMemberHistory)
	t.Run("Should bind focus and message filters to the published Swarm", testPanelMemberRollover)
	t.Run("Should recover the latest member intent after render and patch failures", testPanelMemberRecovery)
	t.Run("Should share source reads across views during one workspace refresh", testPanelSharedRefresh)
	t.Run("Should retry the same foreground patch after a definitive rate refusal", testPanelPatchBackpressure)
	t.Run("Should send a full tree after an uncertain patch", testPanelPatchRecovery)
}

func testDismissNeed(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	requirePost(t, memberCall(c, "api"), postInput{Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask"})
	lead := snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)
	api := snapshot(id, "sess-api", roleMember, "api", activityFailed)
	api.StopSeq = 1
	read := func() statusResult {
		t.Helper()
		setReconcileCatalog(t, host, lead, api)
		r, err := readStatus(t.Context(), c.db, id)
		if err != nil {
			t.Fatal(err)
		}
		r.applySessionActivity(map[string]contracts.AnnotatedSessionSummary{lead.ID: lead, api.ID: api})
		return r
	}
	r := read()
	rows := needRows(&r)
	if len(rows) != 2 {
		t.Fatalf("initial needs = %+v", rows)
	}
	for i := range rows {
		actions := rows[i].Actions
		action := actions[len(actions)-1]
		var in dismissNeedInput
		if action.Tool != "ext__swarm__dismiss_need" || json.Unmarshal(action.Input["key"], &in.Key) != nil ||
			json.Unmarshal(action.Input["occurrence"], &in.Occurrence) != nil {
			t.Fatalf("dismiss action = %+v", action)
		}
		if _, err := dismissNeed(t.Context(), c, in); err == nil {
			t.Fatal("lead dismissed a need")
		}
		for range 2 {
			if _, err := dismissNeed(t.Context(), operatorCall(c, lead.ID), in); err != nil {
				t.Fatal(err)
			}
		}
		r = read()
		if got := operatorAttention(&r).count; got != 1-i || len(r.questions) != 1 {
			t.Fatalf("attention = %d, questions = %+v", got, r.questions)
		}
	}
	api.StopSeq++
	r = read()
	if got := needRows(&r); len(got) != 1 || got[0].Code != needStopped {
		t.Fatalf("new occurrence = %+v", got)
	}
	api.AttentionSeen = true
	r = read()
	if operatorAttention(&r).count != 0 {
		t.Fatal("seen failure still needs attention")
	}
	api.Pending.Questions = 1
	api.AttentionAcknowledged = true
	r = read()
	if operatorAttention(&r).count != 0 {
		t.Fatal("acknowledged request still needs attention")
	}
}

func testPanelTabSequence(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	startTestSwarm(t, p, c)
	view := openActivityView(t, p, c)
	selectTab := func(tab string, sequence int64) {
		t.Helper()
		err := p.panelEvent(t.Context(), sdk.PanelEvent{
			ViewSession: "view", Seq: sequence, Args: []any{tab},
			Name: panelEventTabSelect, Updates: &panelTestUpdates{},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	selectTab(overviewTab, 2)
	selectTab(messagesTab, 1)
	if view.input.Tab != overviewTab {
		t.Fatalf("delayed tab selection replaced the latest choice: %q", view.input.Tab)
	}
	assertOpenTab(t, view.tree, overviewTab)
	selectTab(messagesTab, 3)
	if view.input.Tab != messagesTab {
		t.Fatalf("newer tab selection was ignored: %q", view.input.Tab)
	}
	assertOpenTab(t, view.tree, messagesTab)
	selectTab(progressTab, 4)
	assertOpenTab(t, view.tree, messagesTab)

	view.updates = &panelTestUpdates{}
	err := p.panelEvent(t.Context(), sdk.PanelEvent{
		ViewSession: "view", Seq: 5, Args: []any{membersTab},
		Name: panelEventTabSelect, Updates: &panelTestUpdates{patchOnce: errInterrupted},
	})
	if !errors.Is(err, errInterrupted) {
		t.Fatalf("failed tab selection = %v", err)
	}
	p.refreshPanelViews(t.Context(), c.workspace, nil)
	assertOpenTab(t, view.tree, membersTab)
}

// assertOpenTab checks that a live frame has the four tabs and the content of one of them.
func assertOpenTab(t *testing.T, tree contracts.Panel, want string) {
	t.Helper()
	var ids []string
	for _, tab := range tree.Tabs {
		ids = append(ids, tab.ID)
		if open := tab.ID == want; tab.Deferred == open || len(tab.Blocks) > 0 != open {
			t.Fatalf("tab %q is deferred %t with %d blocks, want the content of %q",
				tab.ID, tab.Deferred, len(tab.Blocks), want)
		}
	}
	if !slices.Equal(ids, []string{overviewTab, activityTab, messagesTab, membersTab}) {
		t.Fatalf("live tabs = %v", ids)
	}
}

// selectPanelTab opens a tab, because a live frame has the content of one tab only.
func selectPanelTab(t *testing.T, p *provider, session, tab string) *swarmPanelView {
	t.Helper()
	view, found, err := p.panelView(session)
	if !found || err != nil {
		t.Fatalf("view %q: found %t, %v", session, found, err)
	}
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: session, Seq: view.tabSeq + 1, Name: panelEventTabSelect, Args: []any{tab},
		Updates: &panelTestUpdates{},
	})
	return view
}

// panelTabTree gives the content of another tab for the current input, and does not change the view.
func panelTabTree(t *testing.T, view *swarmPanelView, tab string) contracts.Panel {
	t.Helper()
	input := view.input
	input.Tab = tab
	tree, _, err := renderSwarmPanel(t.Context(), view.scope, input)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func testPanelBoundedFeed(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, c.db, `WITH RECURSIVE history(n) AS (VALUES(10) UNION ALL SELECT n+1 FROM history WHERE n < 2200)
		INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
		SELECT ?, n, '2026-12-10T12:00:00Z', 'lead', 'lead', 'note', 'ordinary history' FROM history`, id)
	applySQL(t, c.db, `UPDATE messages SET text = ? WHERE swarm_id = ? AND seq = 10`,
		"unique indexed phrase "+strings.Repeat("世", 48*1024), id)
	q := panelMessageQuery{search: "INDEXED phrase"}
	got, err := readPanelMessages(t.Context(), c.db, id, q)
	if err != nil || got.window.Total != 1 || len(got.items) != 1 || *got.items[0].Number != 10 ||
		!got.items[0].Truncated || got.items[0].Part != panelPartRef(partKindText, id, partSourceMessage, "10") {
		t.Fatalf("bounded old search result = %v, items = %d, error = %v", got.window, len(got.items), err)
	}
	short, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{search: "un"})
	if err != nil || short.window.Total != 1 || len(short.items) != 1 || *short.items[0].Number != 10 {
		t.Fatalf("short query missed an older item: %v, %v", short.window, err)
	}
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 2201, 'lead', 'lead', 'note', 'urgent uncertainty')`, id)
	updated, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{search: "un"})
	if err != nil || updated.window.Total != 2 {
		t.Fatalf("short query did not include the newly appended match: %v, %v", updated.window, err)
	}
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 2202, 'lead', 'lead', 'note', ?)`, id, "literal\x00boundary")
	nul, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{search: "l\x00b"})
	if err != nil || nul.window.Total != 1 || len(nul.items) != 1 || *nul.items[0].Number != 2202 {
		t.Fatalf("literal NUL search = %+v, %v", nul.window, err)
	}
	raw, err := json.Marshal(got.items)
	if err != nil || len(raw) > panelFeedBytes {
		t.Fatalf("feed items use %d bytes: %v", len(raw), err)
	}
}

func testPanelItemLimit(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 'api', 'member', 'live', 'sess-api')`, id)
	texts := map[int64]string{
		10: "A short report",
		// The text alone fits the limit of each list with its two quotes.
		11: strings.Repeat("a", memberMessageBytes-2),
		12: strings.Repeat("a", panelMessageBytes-2),
		13: strings.Repeat("@lead <é> ", 1<<10),
		14: strings.Repeat("a", 900),
	}
	for _, author := range []string{"api", roleOperator} {
		for seq, text := range texts {
			if author == roleOperator {
				seq += 10
			}
			applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
				VALUES (?, ?, '2026-12-10T12:00:00Z', ?, IIF(?3 = 'api', 'member', ?3), 'note', ?)`, id, seq, author, text)
		}
	}
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i < 8)
		INSERT INTO captures (id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			asset_id, thumb_asset_id) SELECT 'image-' || i, ?, 14, 'api', 'Billing', ?, 'image/png', 10, 100, 100,
			i || '.png', i || '-thumb.png' FROM n`, id, strings.Repeat("<", 280))
	applySQL(t, c.db, `INSERT INTO message_receipts (swarm_id, seq, member_name)
		SELECT ?, seq, 'api' FROM messages WHERE author_kind = 'operator'`, id)

	page, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{first: 10, flat: true})
	if err != nil {
		t.Fatal(err)
	}
	requireItemLimit(t, id, page.items, panelMessageBytes, map[string]bool{
		"10": true, "11": true, "12": false, "13": false, "14": false,
		"20": true, "21": true, "22": false, "23": false, "24": true,
	})
	read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", Part: panelPartRef(partKindMember, id, "api"),
	})
	if err != nil {
		t.Fatal(err)
	}
	blocks := read.Tree.Detail.Blocks
	index := slices.IndexFunc(blocks, func(block contracts.PanelBlock) bool { return block.Role == roleMessages })
	if index < 0 {
		t.Fatalf("the member view has no messages: %+v", blocks)
	}
	requireItemLimit(t, id, blocks[index].Items, memberMessageBytes, map[string]bool{
		"10": true, "11": false, "12": false, "13": false, "14": false,
	})
}

// requireItemLimit checks the encoded items. complete tells which messages have all their content without a part.
func requireItemLimit(t *testing.T, id string, items []contracts.PanelItem, limit int, complete map[string]bool) {
	t.Helper()
	if len(items) != len(complete) {
		t.Fatalf("the list has %d messages, want %d", len(items), len(complete))
	}
	for i := range items {
		item := &items[i]
		wire, err := json.Marshal(item)
		if err != nil || len(wire) > limit {
			t.Fatalf("message #%s uses %d bytes, want at most %d: %v", item.Key, len(wire), limit, err)
		}
		want := ""
		if !complete[item.Key] {
			want = panelPartRef(partKindText, id, partSourceMessage, item.Key)
		}
		if item.Part != want || item.Truncated == complete[item.Key] {
			t.Fatalf("message #%s in a list of %d bytes = truncated %t, part %q, want %q",
				item.Key, limit, item.Truncated, item.Part, want)
		}
		if item.Author == roleOperator && len(item.Receipts) != 1 {
			t.Fatalf("message #%s has %d receipts, want 1", item.Key, len(item.Receipts))
		}
	}
}

func testPanelHighlights(t *testing.T) {
	t.Parallel()
	const total = 382
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, c.db, `WITH RECURSIVE history(n) AS (VALUES(2) UNION ALL SELECT n+1 FROM history WHERE n < ?2)
		INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
		SELECT ?1, n, 'lead', 'lead', IIF(n <= 100 AND n % 10 = 0, 'decision', 'note'), 'Message ' || n,
			CASE WHEN n IN (20, 30) THEN '["operator"]' WHEN n BETWEEN 40 AND 42 THEN '["docs"]' ELSE '[]' END
		FROM history`, id, total)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 'docs', 'member', 'live', 'sess-docs')`, id)
	view := openActivityView(t, p, c)
	tab := view.tree.Tabs[slices.IndexFunc(view.tree.Tabs, func(tab contracts.PanelTab) bool {
		return tab.ID == messagesTab
	})]
	if !tab.Deferred || tab.Badge == nil || *tab.Badge != 2 || !tab.Unread {
		t.Fatalf("unread messages of a deferred tab: badge %v, other %t", tab.Badge, tab.Unread)
	}
	selectPanelTab(t, p, "view", messagesTab)

	var highlights []int64
	var folds []contracts.PanelItem
	folded := 0
	for _, item := range messagesBlock(view.tree).Items {
		if item.Kind == itemFold {
			folds, folded = append(folds, item), folded+item.Count
			continue
		}
		highlights = append(highlights, *item.Number)
	}
	if want := []int64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}; !slices.Equal(highlights, want) ||
		folded != total-len(want) {
		t.Fatalf("highlights = %v with %d folded messages", highlights, folded)
	}
	last := folds[len(folds)-1]
	var numbers []int64
	for _, part := range readPartChunks(t, c, last.Part) {
		for _, item := range part.Blocks[0].Items {
			numbers = append(numbers, *item.Number)
		}
	}
	if len(numbers) != last.Count || numbers[0] != 101 || numbers[len(numbers)-1] != total ||
		!slices.IsSorted(numbers) {
		t.Fatalf("fold row %+v opened %d messages", last, len(numbers))
	}

	send := func(name string, args map[string]any) {
		t.Helper()
		args["block"] = messagesFeed
		sendPanelFixtureEvent(t, p, name, args)
	}
	for _, tc := range []struct {
		filter, query string
		want          int
	}{
		{memberFilterPrefix + roleLead, "", 0}, {"kind:decision", "", 0}, {filterAll, "Message", 0},
		{filterHighlights, "", total}, {filterAll, "", total},
	} {
		applySQL(t, c.db, "UPDATE swarms SET operator_read_seq = 0")
		send(panelEventFilter, map[string]any{"filters": []string{tc.filter}, "query": tc.query})
		send(panelEventFocus, map[string]any{"newest": true})
		if got := number(t, c.db, "SELECT operator_read_seq FROM swarms WHERE id = ?", id); got != tc.want {
			t.Fatalf("read mark after %q with search %q = %d, want %d", tc.filter, tc.query, got, tc.want)
		}
	}
	assertReceivedMessages(t, c, id)
}

// assertReceivedMessages reads the messages of docs and the operator, who sent none.
func assertReceivedMessages(t *testing.T, c call, id string) {
	t.Helper()
	docs, all := memberFilterPrefix+"docs", filterAll
	for _, tc := range []struct {
		name          string
		query         panelMessageQuery
		want          []int64
		total         int64
		earlier, more bool
	}{
		{"docs", panelMessageQuery{filters: []string{docs, all}}, []int64{40, 41, 42}, 3, false, false},
		{"operator", panelMessageQuery{filters: []string{memberFilterPrefix + roleOperator, all}},
			[]int64{20, 30}, 2, false, false},
		{"newest page", panelMessageQuery{filters: []string{docs, all}, limit: 1}, []int64{42}, 3, true, false},
		{"middle page", panelMessageQuery{filters: []string{docs, all}, first: 41, limit: 1}, []int64{41}, 3, true, true},
		{"search", panelMessageQuery{filters: []string{docs, all}, search: "Message 41"}, []int64{41}, 1, false, false},
		{"short search", panelMessageQuery{filters: []string{docs, all}, search: "42"}, []int64{42}, 1, false, false},
		{"member view", panelMessageQuery{filters: []string{docs}, flat: true, authored: true}, nil, 0, false, false},
	} {
		page, err := readPanelMessages(t.Context(), c.db, id, tc.query)
		if err != nil {
			t.Fatal(err)
		}
		if got := messageNumbers(page.items); !slices.Equal(got, tc.want) || page.window.Total != tc.total ||
			page.window.HasEarlier != tc.earlier || page.more != tc.more {
			t.Errorf(
				"%s = %v of %d, earlier %t, more %t",
				tc.name,
				got,
				page.window.Total,
				page.window.HasEarlier,
				page.more,
			)
		}
	}
	page, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{filters: []string{docs, filterHighlights}})
	if err != nil || len(page.items) != 2 || page.items[0].Number == nil || *page.items[0].Number != 40 ||
		page.items[1].Kind != itemFold || page.items[1].Count != 2 {
		t.Fatalf("highlights of docs = %+v, %v", page.items, err)
	}
	chunks := readPartChunks(t, c, page.items[1].Part)
	if got := messageNumbers(chunks[0].Blocks[0].Items); len(chunks) != 1 || !slices.Equal(got, []int64{41, 42}) {
		t.Fatalf("the fold row of docs opened %v", got)
	}
}

func messageNumbers(items []contracts.PanelItem) []int64 {
	var numbers []int64
	for i := range items {
		if items[i].Number != nil {
			numbers = append(numbers, *items[i].Number)
		}
	}
	return numbers
}

// requireDaemonRead checks the complete answer of the daemon, which has the tree and its text.
func requireDaemonRead(t *testing.T, result contracts.PanelSourceResult) {
	t.Helper()
	tree, err := json.Marshal(result.Tree)
	if err != nil {
		t.Fatal(err)
	}
	size, err := sessionpanel.MeasureReadResponse("ext.swarm.swarm", tree, result.More)
	if err != nil || size > cmdpalette.MaxViewWireBytes {
		t.Fatalf("the daemon answer has %d bytes, limit %d: %v", size, cmdpalette.MaxViewWireBytes, err)
	}
}

// readPartChunks follows the cursors of a part from the first chunk to the last one.
func readPartChunks(t *testing.T, c call, ref string) []contracts.PanelPart {
	t.Helper()
	var chunks []contracts.PanelPart
	for cursor := ""; ; {
		result, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
			SessionID: "sess-lead", Part: ref, Cursor: cursor,
		})
		if err != nil {
			t.Fatalf("read part %q at %q: %v", ref, cursor, err)
		}
		requireDaemonRead(t, result)
		part := *result.Tree.Part
		wire, err := json.Marshal(part)
		if err != nil || len(wire) > panelPartBudget {
			t.Fatalf("part %q at %q uses %d bytes: %v", ref, cursor, len(wire), err)
		}
		if chunks = append(chunks, part); part.Next == "" {
			return chunks
		}
		if len(chunks) > 64 {
			t.Fatalf("part %q does not end", ref)
		}
		cursor = part.Next
	}
}

func testPanelTextParts(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	const line = "\"𝄞\"\n<é>"
	text := strings.Repeat(line, 128*1024/len(line)+1)
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 10, 'lead', 'lead', 'note', ?)`, id, text)
	applySQL(t, c.db, `INSERT INTO captures (id, swarm_id, seq, author_name, series, caption, content_type, bytes,
		width, height, asset_id, thumb_asset_id) VALUES ('one', ?, 10, 'lead', 'Billing', 'Invoices', 'image/png', 10,
		100, 100, 'one.png', 'one-thumb.png')`, id)
	ref := panelPartRef(partKindText, id, partSourceMessage, "10")
	var joined strings.Builder
	chunks := readPartChunks(t, c, ref)
	for i, chunk := range chunks {
		if !utf8.ValidString(chunk.Text) || (len(chunk.Media) != 0) != (i == 0) || chunk.Total != int64(len(text)) {
			t.Fatalf("chunk %d has %d media and total %d", i, len(chunk.Media), chunk.Total)
		}
		joined.WriteString(chunk.Text)
	}
	if len(chunks) < 2 || joined.String() != text {
		t.Fatalf("%d chunks do not give the text", len(chunks))
	}
	insideCharacter := strconv.Itoa(strings.Index(text, "𝄞") + 1)
	for _, cursor := range []string{insideCharacter, "end", "-1", strconv.Itoa(len(text))} {
		_, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
			SessionID: "sess-lead", Part: ref, Cursor: cursor,
		})
		wantCode(t, err, "invalid_input")
	}
}

func testPanelHistoryPages(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	startTestSwarm(t, p, c)
	applySQL(t, c.db, `WITH RECURSIVE history(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM history WHERE n < ?)
		INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state,
			request_id, limit_live_members, helpers_enabled, stall_minutes)
		SELECT 'sw-past-' || n, ?, ?, 'Past objective', 'Past title', 'finished', 'past-' || n, 8, 1, 5 FROM history`,
		panelHistoryPageSize, c.workspace, c.caller.SessionID)
	first, err := panelHistory(t.Context(), c.db, c.caller.SessionID, 0, "en")
	if err != nil || len(first) != panelHistoryPageSize+1 || first[len(first)-1].ID != panelHistoryOlder {
		t.Fatalf("first history page = %v, %v", first, err)
	}
	second, err := panelHistory(t.Context(), c.db, c.caller.SessionID, panelHistoryPageSize, "en")
	if err != nil || len(second) != 2 || second[0].ID != panelHistoryNewer ||
		slices.ContainsFunc(first, func(item contracts.PanelFilter) bool { return item.ID == second[1].ID }) {
		t.Fatalf("second history page = %v, %v", second, err)
	}
	empty, err := panelHistory(t.Context(), c.db, c.caller.SessionID, 2*panelHistoryPageSize, "en")
	if err != nil || len(empty) != 1 || empty[0].ID != panelHistoryNewer {
		t.Fatalf("an empty older page hid the return control: %v, %v", empty, err)
	}
}

func testPanelBudget(t *testing.T) {
	t.Parallel()
	large := panel.Text(contracts.PanelBlock{Text: strings.Repeat("x", 80*1024)})
	overview := panel.Text(contracts.PanelBlock{Text: "Current status"})
	tree := panel.New(panel.Header(contracts.PanelBlock{ID: "swarm", Title: "Swarm"}), panel.Tabs(
		panel.Tab(overviewTab, "Overview", overview),
		panel.Tab(progressTab, "Progress", large),
		panel.Tab(activityTab, "Activity", large),
		panel.Tab(membersTab, "Members", large),
		panel.Tab(messagesTab, "Messages", large),
	))
	for _, limit := range []int{panelLiveTreeBudget, panelReadTreeBudget} {
		bounded, err := limitSwarmPanel(tree, limit, progressTab, "en")
		if err != nil {
			t.Fatal(err)
		}
		if fits, err := panelFitsBudget(bounded, limit); !fits || err != nil {
			t.Fatalf("reduced tree exceeds %d bytes: %v", limit, err)
		}
		if panelTabWasReduced(bounded, progressTab) || panelTabWasReduced(bounded, overviewTab) ||
			!panelTabWasReduced(bounded, activityTab) {
			t.Fatal("the reduced tree must prioritize the selected tab and keep the overview")
		}
	}
}

func testPanelLargeResult(t *testing.T) {
	t.Parallel()
	const page = "https://example.org/?"
	for _, tc := range []struct {
		name, label, url, title string
		// links is the number of links that a live tree and a headless tree must keep.
		links int
	}{
		{"short titles", "Report", page + strings.Repeat("&", 2000), "Approve the invoice", maxResultLinks - 1},
		{
			"the longest titles and links", strings.Repeat("<", maxLinkLabel),
			page + strings.Repeat("&", maxLinkURL-len(page)), strings.Repeat("<", maxLeftTitle), 1,
		},
	} {
		t.Run("Should keep them with "+tc.name, func(t *testing.T) {
			t.Parallel()
			p, c, _ := newTestSwarm(t)
			id := startTestSwarm(t, p, c).SwarmID
			detail, summary := strings.Repeat("<", maxLeftDetail), strings.Repeat("<", panelTextLimit)
			_, err := finish(t.Context(), c, finishInput{
				Summary: summary,
				Links:   slices.Repeat([]resultLink{{Label: tc.label, URL: tc.url}}, maxResultLinks),
				Left:    slices.Repeat([]leftInput{{Title: tc.title, Detail: detail}}, maxLeftItems),
			})
			if err != nil {
				t.Fatal(err)
			}
			read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{SessionID: "sess-lead"})
			if err != nil {
				t.Fatal(err)
			}
			for limit, tree := range map[int]contracts.Panel{
				panelLiveTreeBudget: openActivityView(t, p, c).tree, panelReadTreeBudget: *read.Tree,
			} {
				if fits, err := panelFitsBudget(tree, limit); !fits || err != nil {
					t.Fatalf("the tree is over %d bytes: %v", limit, err)
				}
				if len(tree.Header.Links) < tc.links {
					t.Fatalf("a tree of %d bytes has %d links, want %d", limit, len(tree.Header.Links), tc.links)
				}
				rows, short := leftRowsAndSummary(tree)
				if len(rows) != maxLeftItems || !short.Truncated ||
					short.Part != panelPartRef(partKindText, id, partSourceSummary) {
					t.Fatalf(
						"a tree of %d bytes has %d open items and the summary part %q",
						limit,
						len(rows),
						short.Part,
					)
				}
				for i := range rows {
					row := &rows[i]
					if row.Title != tc.title || len(row.Actions) != 1 || row.Subtitle == "" ||
						row.Part != panelPartRef(partKindText, id, partSourceLeft, strconv.Itoa(i+1)) {
						t.Fatalf("open item %d in a tree of %d bytes = %+v", i+1, limit, *row)
					}
				}
			}
			for ref, want := range map[string]string{
				panelPartRef(partKindText, id, partSourceLeft, "1"): detail,
				panelPartRef(partKindText, id, partSourceSummary):   summary,
			} {
				var joined strings.Builder
				for _, chunk := range readPartChunks(t, c, ref) {
					joined.WriteString(chunk.Text)
				}
				if joined.String() != want {
					t.Fatalf("the part %q has %d bytes, want %d", ref, joined.Len(), len(want))
				}
			}
		})
	}
}

func testPanelMemberImages(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 10, 'lead', 'lead', 'note', 'Six screens')`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 48)
		INSERT INTO captures (id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			asset_id, thumb_asset_id, created_at)
		SELECT printf('capture-%d', i), ?, 10, 'lead', printf('%s%02d', ?, i % 24), ?, 'image/png', 10, 100, 100,
			printf('full-%d.png', i), printf('thumb-%d.png', i),
			strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09', '+'||i||' seconds') FROM n`,
		id, strings.Repeat("<", 60), strings.Repeat("<", 280))
	const page = "https://example.org/?"
	_, err := finish(t.Context(), c, finishInput{Summary: "Billing migrated.", Links: slices.Repeat(
		[]resultLink{{Label: "Report", URL: page + strings.Repeat("&", maxLinkURL-len(page))}}, maxResultLinks)})
	if err != nil {
		t.Fatal(err)
	}
	ref := panelPartRef(partKindMember, id, roleLead)
	view := openActivityView(t, p, c)
	sendPanelPart(t, p, view, ref, false)
	tree := view.tree
	if fits, err := panelFitsBudget(tree, panelLiveTreeBudget); !fits || err != nil {
		t.Fatalf("the tree is over %d bytes: %v", panelLiveTreeBudget, err)
	}
	if tree.Presentation != contracts.PanelPresentationTeam || len(tree.Tabs) != 4 || tree.Header.Title == swarmTitle {
		t.Fatalf("the open member removed the team view: %q with %d tabs, header %+v",
			tree.Presentation, len(tree.Tabs), tree.Header)
	}
	assertOpenTab(t, tree, "")
	read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{SessionID: "sess-lead", Part: ref})
	if err != nil {
		t.Fatal(err)
	}
	requireDaemonRead(t, read)
	for _, detail := range []*contracts.PanelPart{tree.Detail, read.Tree.Detail} {
		if fits, err := panelFitsBudget(detail, panelDetailBudget); !fits || err != nil {
			t.Fatalf("the member view is over %d bytes: %v", panelDetailBudget, err)
		}
		images := detail.Blocks[len(detail.Blocks)-1]
		if images.Role != roleImages || len(images.Series) == 0 {
			t.Fatalf("the member view has no images: %+v", images)
		}
		newest := images.Series[len(images.Series)-1]
		if len(newest.Items) != 2 || newest.Items[0].Asset != "thumb-24.png" ||
			newest.Items[1].Asset != "thumb-48.png" {
			t.Fatalf("the newest series does not have its first and its last image: %+v", newest)
		}
	}
}

func leftRowsAndSummary(tree contracts.Panel) (rows []contracts.PanelRow, summary contracts.PanelBlock) {
	for _, tab := range tree.Tabs {
		for i := range tab.Blocks {
			switch block := &tab.Blocks[i]; block.Role {
			case roleLeft:
				rows = block.Groups[0].Rows
			case roleSummary:
				summary = *block
			}
		}
	}
	return rows, summary
}

func panelTabWasReduced(tree contracts.Panel, tab string) bool {
	return slices.ContainsFunc(tree.Tabs, func(item contracts.PanelTab) bool {
		return item.ID == tab && len(item.Blocks) == 1 && item.Blocks[0].Role == roleNotice &&
			item.Blocks[0].ID == panelSizeNoticeID+"-"+tab
	})
}

func testPanelSharedRefresh(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "idle")
	updates := []*panelTestUpdates{{}, {}}
	for index, sink := range updates {
		_, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
			ViewSession: string(rune('a' + index)), Session: sdk.PanelSessionContext{ID: lead.ID}, Updates: sink,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	requirePost(t, c, postInput{Text: "Shared refresh update", RequestID: "shared-refresh"})
	reads, usageReads := 0, 0
	host.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		reads++
		return contracts.SessionsAnnotatedListResult{
			Sessions: []contracts.AnnotatedSessionSummary{lead},
			Complete: true,
		}, nil
	}
	host.onRequest = func(method sdk.HostAPIMethod, _, _ any) (bool, error) {
		if method == sdk.HostAPIMethodSessionsUsageSummary {
			usageReads++
			return true, nil
		}
		return false, nil
	}
	for range 40 {
		p.queuePanelRefresh(c.workspace)
	}
	p.runBackgroundBatch(t.Context(), host)
	if reads != 1 || usageReads != 1 || updates[0].patchCalls != 1 || updates[1].patchCalls != 1 {
		t.Fatalf("refresh read catalog %d times and usage %d times, updated %d and %d views",
			reads, usageReads, updates[0].patchCalls, updates[1].patchCalls)
	}
	p.queuePanelRefresh(c.workspace)
	p.runBackgroundBatch(t.Context(), host)
	if usageReads != 1 {
		t.Fatalf("unchanged turns caused %d usage reads", usageReads)
	}
}

func testPanelPatchRecovery(t *testing.T) {
	t.Parallel()
	initial := panel.New(panel.Text(contracts.PanelBlock{Text: "initial"}))
	next := panel.New(panel.Text(contracts.PanelBlock{Text: "updated"}))
	view := swarmPanelView{tree: initial}
	updates := &panelTestUpdates{patchErr: errInterrupted}
	if err := view.patchTree(t.Context(), next, updates); !errors.Is(err, errInterrupted) {
		t.Fatalf("ambiguous patch error = %v", err)
	}
	if !reflect.DeepEqual(view.tree, initial) {
		t.Fatal("the failed patch committed the new local tree")
	}
	if err := view.patchTree(t.Context(), next, updates); err != nil {
		t.Fatal(err)
	}
	if updates.patchCalls != 1 || !reflect.DeepEqual(updates.reset, next) || !reflect.DeepEqual(view.tree, next) {
		t.Fatalf("patch recovery sent %d incremental patches and reset %+v", updates.patchCalls, updates.reset)
	}
}

func testPanelPatchBackpressure(t *testing.T) {
	t.Parallel()
	initial := panel.New(panel.Text(contracts.PanelBlock{Text: "initial"}))
	next := panel.New(panel.Text(contracts.PanelBlock{Text: "filtered results"}))
	view := swarmPanelView{tree: initial}
	updates := &panelTestUpdates{patchOnce: sdk.NewRPCError(extensioncontract.HostAPIRateLimitedCode,
		"Rate limited", details{"retry_after_ms": 1})}
	if err := view.patchTree(t.Context(), next, updates); err != nil {
		t.Fatal(err)
	}
	if updates.patchCalls != 2 || !reflect.DeepEqual(updates.firstPatch, updates.patch) ||
		!reflect.DeepEqual(view.tree, next) || view.needsReset {
		t.Fatalf("foreground patch did not recover in order: calls=%d reset=%v", updates.patchCalls, view.needsReset)
	}
}

func testPanelAttention(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id, assignment_title)
		VALUES (?, 'schema', 'member', 'live', 'sess-schema', 'Plan schema'),
			(?, 'web', 'member', 'live', 'sess-web', 'Update web'),
			(?, 'bad', 'member', 'add_failed', NULL, 'Update docs')`, id, id, id)
	lead := snapshot(id, "sess-lead", roleLead, roleLead, "working")
	api := snapshot(id, "sess-api", roleMember, "api", "idle")
	api.Pending.Questions = 1
	rows := []contracts.AnnotatedSessionSummary{
		lead, api, snapshot(id, "sess-schema", roleMember, "schema", "working"),
		snapshot(id, "sess-web", roleMember, "web", "idle"),
	}
	setReconcileCatalog(t, host, rows...)
	badges := capturePanelBadges(host)
	catalog, err := annotatedSessions(t.Context(), c, id)
	if err != nil {
		t.Fatal(err)
	}
	p.refreshPanelBadges(t.Context(), c, catalog)

	in := panelReadInput{SessionID: lead.ID}
	c.sessionID, c.caller = lead.ID, sdk.ToolCaller{Kind: "daemon"}
	source, err := panelRead(t.Context(), c, in)
	if err != nil {
		t.Fatal(err)
	}
	open, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "view", Session: sdk.PanelSessionContext{ID: lead.ID},
	})
	if err != nil || !reflect.DeepEqual(source.Tree.Header, open.Header) ||
		!reflect.DeepEqual(source.Tree.Tabs[0], open.Tabs[0]) {
		t.Fatalf("open and read differ: open = %+v, read = %+v, error = %v", open, source.Tree, err)
	}
	requireReconciliation(t, p, c, time.Now())
	status, err := status(t.Context(), c, statusInput{SwarmID: id})
	if err != nil {
		t.Fatal(err)
	}
	assertPanelAttention(t, open, &status, badges[lead.ID])
}

// A question, a retry and a message to a member all call the post tool. A complete read has all of them.
func testPanelActionIDs(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "retry-api")
	question := requirePost(t, memberCall(c, "retry-api"), postInput{
		Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask",
	})
	answer := "answer-" + strconv.Itoa(question.Seq)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, ?, 'member', 'live', ?)`, id, answer, "sess-"+answer)
	applySQL(t, c.db, "UPDATE members SET assignment_title = 'Check the API' WHERE name = 'api'")
	setReconcileCatalog(t, host,
		snapshot(id, "sess-lead", roleLead, roleLead, activityWorking),
		snapshot(id, "sess-api", roleMember, "api", activityStopped),
		snapshot(id, "sess-retry-api", roleMember, "retry-api", activityWorking),
		snapshot(id, "sess-"+answer, roleMember, answer, activityWorking))

	tree := readPanelTree(t, c, id)
	needs := findSwarmPanelBlock(tree.Tabs, needsList)
	if needs == nil || len(needs.Groups[0].Rows) != 2 || len(needs.Groups[0].Rows[0].Detail) != 1 ||
		len(needs.Groups[0].Rows[1].Actions) != 2 {
		t.Fatalf("the question and the stopped member = %+v", needs)
	}
	if err := hostPanelRead(t, tree); err != nil {
		t.Fatalf("the host refused the panel: %v", err)
	}
}

type panelSource struct {
	tools.Registry
	wire json.RawMessage
}

func (s panelSource) Call(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error) {
	return tools.ToolResult{Structured: s.wire}, nil
}

// hostPanelRead reads the tree through the host, which validates each block and each action.
func hostPanelRead(t *testing.T, tree *contracts.Panel) error {
	t.Helper()
	source, err := json.Marshal(contracts.PanelSourceResult{Tree: tree})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(swarmPanelManifest())
	if err != nil {
		t.Fatal(err)
	}
	var manifest extensionprotocol.SessionPanelManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	info := &session.Info{
		ID: "sess-lead", ProfileID: hoststore.DefaultProfileID, WorkspaceID: "workspace",
		Annotation: &hoststore.SessionAnnotation{Namespace: Name, Kind: roleLead},
	}
	service := sessionpanel.New(
		func(context.Context, string) (*session.Info, error) { return info, nil },
		func(string, cmdpalette.ProfileLens) ([]sessionpanel.Contribution, error) {
			return []sessionpanel.Contribution{{Manifest: manifest, Extension: Name, Healthy: true}}, nil
		},
		nil, panelSource{wire: source}, nil,
		func(context.Context, string, []string) ([]hoststore.PendingInteraction, error) { return nil, nil },
	)
	scope := sessionpanel.Scope{
		Profile:   cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(hoststore.DefaultProfileID), "default"),
		Workspace: info.WorkspaceID, Session: info.ID,
	}
	_, err = service.Read(t.Context(), scope, "ext."+Name+"."+manifest.ID, sessionpanel.PanelReadQuery{})
	return err
}

func assertPanelAttention(t *testing.T, tree contracts.Panel, status *statusResult, badge contracts.PanelsBadgeParams) {
	t.Helper()
	metrics := tree.Header.Metrics
	index := slices.IndexFunc(metrics, func(metric contracts.PanelMetric) bool { return metric.Label == "Needs you" })
	if index < 0 || string(metrics[index].Value) != "2" || status.Counts.NeedsOperator != 2 ||
		badge.Count != 2 || badge.Tone != "attention" || !badge.OpenOnce {
		t.Fatalf("metrics = %+v; status = %+v; badge = %+v", metrics, status.Counts, badge)
	}
	tab := tree.Tabs[0]
	attention, needs := tab.Blocks[0], findSwarmPanelBlock(tree.Tabs, needsList)
	if tab.Badge == nil || *tab.Badge != 2 || attention.Type != "attention" ||
		!slices.Equal(attention.Sessions, []string{"sess-api"}) || needs == nil ||
		len(needs.Groups[0].Rows) != 1 || needs.Groups[0].Rows[0].ID != "add-bad" ||
		needs.Groups[0].Rows[0].Code != needOther {
		t.Fatalf("Overview = %+v; attention = %+v; needs = %+v", tab, attention, needs)
	}
}

func testPanelHistory(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	old := startTestSwarm(t, p, c)
	operator := c
	operator.caller, operator.subject = sdk.ToolCaller{Kind: "human"}, c.caller.SessionID
	in := panelReadInput{SessionID: c.caller.SessionID}
	only, err := panelRead(t.Context(), operator, in)
	if err != nil || len(only.Tree.Header.Filters) != 0 {
		t.Fatalf("one swarm read = %+v, %v", only.Tree, err)
	}
	if _, err := finish(t.Context(), c, finishInput{Summary: "Billing migrated."}); err != nil {
		t.Fatal(err)
	}
	current, err := p.start(t.Context(), c, startInput{RequestID: "new", Objective: "Reconcile receipts"})
	if err != nil {
		t.Fatal(err)
	}
	active, err := panelRead(t.Context(), operator, in)
	if err != nil {
		t.Fatal(err)
	}
	assertPanelHistory(t, active.Tree.Header, current.SwarmID, old.SwarmID)
	in.SwarmID = old.SwarmID
	previous, err := panelRead(t.Context(), operator, in)
	if err != nil {
		t.Fatal(err)
	}
	header := previous.Tree.Header
	if header.State.Word != "Finished" || header.Subtitle != "Billing migrated." ||
		len(header.Actions) != 0 || len(header.Menu) != 0 ||
		slices.ContainsFunc(header.Blocks, func(block contracts.PanelBlock) bool { return block.Submit != nil }) {
		t.Fatalf("finished header = %+v", header)
	}

	in.SessionID = "unrelated-session"
	_, err = panelRead(t.Context(), operator, in)
	wantCode(t, err, "swarm_not_found")
	badges := capturePanelBadges(host)
	catalog, err := annotatedSessions(t.Context(), c, "")
	if err != nil {
		t.Fatal(err)
	}
	p.refreshPanelBadges(t.Context(), c, catalog)
	if badges[operator.subject].OpenOnce {
		t.Fatal("starting a later swarm requested another auto-open")
	}
	assertNextSwarmBadge(t, p, c, badges)
}

// The next swarm of the lead has the same count, but the host hides the badge of the previous annotation.
func assertNextSwarmBadge(t *testing.T, p *provider, c call, badges map[string]contracts.PanelsBadgeParams) {
	t.Helper()
	lead := c.caller.SessionID
	for _, request := range []string{"second", "third"} {
		requirePost(t, c, postInput{Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask-" + request})
		delete(badges, lead)
		catalog, err := annotatedSessions(t.Context(), c, "")
		if err != nil {
			t.Fatal(err)
		}
		p.refreshPanelBadges(t.Context(), c, catalog)
		if badge := badges[lead]; badge.Count != 1 || badge.Tone != panelToneAttention || badge.OpenOnce {
			t.Fatalf("badge of the %s swarm = %+v", request, badge)
		}
		if _, err := finish(t.Context(), c, finishInput{Summary: "Receipts reconciled."}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.start(t.Context(), c, startInput{RequestID: "after-" + request, Objective: "Next"}); err != nil {
			t.Fatal(err)
		}
	}
}

func assertPanelHistory(t *testing.T, header *contracts.PanelBlock, current, old string) {
	t.Helper()
	if len(header.Filters) != 2 || header.ID != current ||
		header.Filters[0] != (contracts.PanelFilter{ID: current, Label: "Reconcile receipts"}) ||
		header.Filters[1].ID != old {
		t.Fatalf("selector = %+v for %s, want %s followed by %s", header.Filters, header.ID, current, old)
	}
	title, date, found := strings.Cut(header.Filters[1].Label, " · ")
	if !found || title != "Migrate billing" {
		t.Fatalf("previous swarm label = %q", header.Filters[1].Label)
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		t.Fatalf("previous swarm date = %q, %v", date, err)
	}
}

func capturePanelBadges(host *testHost) map[string]contracts.PanelsBadgeParams {
	badges := make(map[string]contracts.PanelsBadgeParams)
	host.badges = badges
	previous := host.onRequest
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method == sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge) {
			badge := in.(contracts.PanelsBadgeParams)
			badges[badge.SessionID] = badge
			return true, nil
		}
		if previous != nil {
			return previous(method, in, out)
		}
		return false, nil
	}
	return badges
}

func testPanelMessagesAndMembers(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 'ui', 'member', 'live', 'sess-ui'), (?, 'db', 'member', 'live', 'sess-db')`, id, id)
	applySQL(t, c.db, `WITH RECURSIVE previous(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM previous WHERE n<82)
		INSERT INTO members (swarm_id, name, kind, state) SELECT ?, 'old-' || n, 'member', 'retired' FROM previous`, id)
	applySQL(t, c.db, `WITH RECURSIVE history(n) AS (SELECT 2 UNION ALL SELECT n+1 FROM history WHERE n<300)
		INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		SELECT ?, n, 'api', 'member', 'note', 'A message' FROM history`, id)
	setReconcileCatalog(t, host,
		snapshot(id, "sess-lead", roleLead, roleLead, "working"),
		snapshot(id, "sess-api", roleMember, "api", "working"),
		snapshot(id, "sess-ui", roleMember, "ui", "idle"),
		snapshot(id, "sess-db", roleMember, "db", "idle"))

	updates := &panelTestUpdates{}
	_, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "volume", Session: sdk.PanelSessionContext{ID: "sess-lead"}, Updates: updates,
	})
	if err != nil {
		t.Fatal(err)
	}
	view := selectPanelTab(t, p, "volume", membersTab)
	assertVolumeRoster(t, view.tree)
	selectPanelTab(t, p, "volume", messagesTab)
	filter := &panelTestUpdates{}
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "volume", Name: panelEventFilter, Updates: filter,
		Args: []any{map[string]any{"block": messagesFeed, "filters": []string{filterAll}}},
	})
	feed := messagesBlock(view.tree)
	if feed == nil || !feed.Rail || len(feed.Items) != 200 || !feed.Window.HasEarlier || feed.Window.Last != 300 {
		t.Fatalf("latest feed = %+v", feed)
	}

	err = p.panelEvent(t.Context(), sdk.PanelEvent{
		ViewSession: "volume", Args: []any{
			map[string]any{"block": messagesFeed, "first": 1, "last": 50},
		},
		Name: "range", Updates: updates,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updates.collection.Block != "" || updates.patchCalls != 1 {
		t.Fatalf(
			"range published collection %q and %d patches, want one patch",
			updates.collection.Block,
			updates.patchCalls,
		)
	}
	assertMessageRangePatch(t, updates.patch)
}

func assertMessageRangePatch(t *testing.T, ops []contracts.PatchOp) {
	t.Helper()
	var result contracts.PanelBlock
	for _, op := range ops {
		var dest any
		switch {
		case strings.HasSuffix(op.Path, "/window"):
			dest = &result.Window
		case strings.HasSuffix(op.Path, "/items"):
			dest = &result.Items
		case strings.HasSuffix(op.Path, "/label"):
			dest = &result.Label
		default:
			t.Fatalf("unexpected range patch path %q", op.Path)
		}
		if err := json.Unmarshal(op.Value, dest); err != nil {
			t.Fatalf("decode %s: %v", op.Path, err)
		}
	}
	wantWindow := contracts.PanelWindow{First: 1, Last: 50, Total: 300}
	if result.Window == nil || *result.Window != wantWindow || result.Label != "Go to newest" {
		t.Fatalf("range navigation = %+v, %q", result.Window, result.Label)
	}
	if len(result.Items) != 50 {
		t.Fatalf("range returned %d items, want 50", len(result.Items))
	}
	for i, item := range result.Items {
		if item.Number == nil || *item.Number != int64(i+1) {
			t.Fatalf("range item %d = %+v", i, item)
		}
	}
}

func assertVolumeRoster(t *testing.T, tree contracts.Panel) {
	t.Helper()
	index := slices.IndexFunc(tree.Tabs, func(tab contracts.PanelTab) bool { return tab.ID == membersTab })
	if index < 0 || len(tree.Tabs[index].Blocks) != 1 || !tree.Tabs[index].Blocks[0].Roster {
		t.Fatalf("missing single roster block: %+v", tree.Tabs)
	}
	groups := tree.Tabs[index].Blocks[0].Groups
	if len(groups) != 2 || groups[0].ID != roleLead || groups[0].Count != 1 || groups[1].Title != "Ungrouped" ||
		groups[1].Count != 85 || len(groups[1].Rows) != 85 {
		t.Fatalf("roster groups = %+v", groups)
	}
	stopAction := func(action contracts.PanelAction) bool { return action.Tool == "ext__swarm__stop_member" }
	closed := 0
	for _, row := range groups[1].Rows {
		stop := slices.IndexFunc(row.Actions, stopAction)
		if row.ID != "api" && stop >= 0 {
			t.Fatalf("member %q is not working and has a stop action: %+v", row.ID, row.Actions)
		}
		if row.ID == "api" && (stop < 0 || row.Actions[stop].Confirm == nil ||
			string(row.Actions[stop].Input["name"]) != `"api"`) {
			t.Fatalf("working member actions = %+v", row.Actions)
		}
		if row.Status == memberClosed {
			closed++
		}
	}
	if closed != 82 {
		t.Fatalf("%d members left the swarm, want 82", closed)
	}
}

func testPanelRosterGroups(t *testing.T) {
	t.Parallel()
	members := []memberSummary{
		{Name: "lead", Kind: roleLead, Activity: "working"},
		{Name: "review", Kind: roleMember, Activity: "needs_operator"},
		{Name: "api", Kind: roleMember, Group: "build", Activity: "working"},
		{Name: "api-tests", Kind: roleHelper, Group: "build", AddedBy: "api", BlockedOn: []string{"review"}},
		{Name: "api-old", Kind: roleHelper, Group: "build", AddedBy: "api", State: stateRetired},
		{Name: "api-docs", Kind: roleHelper, Group: "docs", AddedBy: "api", Activity: "working"},
	}
	catalog := make(map[string]contracts.AnnotatedSessionSummary, len(members))
	for i := range members {
		m := &members[i]
		if m.SessionID = "sess-" + m.Name; m.State == "" {
			m.State = stateLive
		}
		catalog[m.SessionID] = snapshot("swarm", m.SessionID, m.Kind, m.Name, m.Activity)
	}
	roster := &panelRoster{
		catalog: catalog, Members: members,
		Groups: []group{
			{Name: "docs", Title: "Write docs", Kind: "docs"}, {Name: "build", Title: "Build it", Kind: "build"},
			{Name: "later", Title: "Later"},
		},
	}
	var got []string
	for _, group := range roster.memberBlocks()[0].Groups {
		line := group.ID + "/" + group.Title + "/" + group.Kind + ":" + strconv.Itoa(group.Count)
		for _, row := range group.Rows {
			line += " " + row.ID
			for _, helper := range row.Children {
				line += "+" + helper.ID
			}
		}
		got = append(got, line)
	}
	if want := []string{
		"lead/Lead/:1 lead", "docs/Write docs/docs:1 api-docs", "build/Build it/build:3 api+api-tests api-old",
		"later/Later/:0", "/Ungrouped/:1 review",
	}; !slices.Equal(got, want) {
		t.Fatalf("groups = %q, want %q", got, want)
	}
	for _, left := range []struct {
		work *assignment
		want string
	}{
		{want: "Left the swarm"},
		{work: &assignment{State: taskFinished}, want: "Left the swarm"},
		{work: &assignment{State: taskClosed}, want: "Closed without a report"},
	} {
		leftAt := "2026-12-09T20:00:30Z"
		row := roster.teamRow(memberSummary{
			Name: "gone", Kind: roleMember, State: stateRetired, Assignment: left.work,
			LastTurnAt: "2026-12-09T20:00:10Z", retiredAt: &leftAt,
		})
		if row.Code != laneLeft || row.Since != leftAt {
			t.Fatalf("row of a member that left with work %+v = %+v, want the time when it left", left.work, row)
		}
		if row.SecondaryState != left.want {
			t.Fatalf(
				"words of a member that left with work %+v = %q, want %q",
				left.work,
				row.SecondaryState,
				left.want,
			)
		}
	}
}

const fullTeam = 26

// fullTeamFixture has the largest texts, a brief of 128 KiB and a member in each group.
func fullTeamFixture(t *testing.T) (p *provider, c call, id string) {
	t.Helper()
	p, c, id, host := reconciliationFixture(t)
	long := strings.Repeat("\"𝄞\"\n<é>", 1<<10)
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 2, 'lead', 'lead', 'brief', ?)`, id, strings.Repeat("Check each invoice. ", 128<<10/20+1))
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < ?2)
		INSERT INTO members (swarm_id, name, kind, state, session_id, group_name, assignment_title, brief_seq)
		SELECT ?1, 'm' || i, 'member', 'live', 'sess-m' || i, 'group-' || (i % 5), printf('Assignment %d ', i) ||
			?3, 2 FROM n`, id, fullTeam, strings.Repeat("a", 160))
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (3) UNION ALL SELECT i+1 FROM n WHERE i < 300)
		INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
		SELECT ?1, i, 'm' || (1 + i % ?2), 'member', IIF(i % 2 = 0, 'decision', 'note'), i || ' ' || ?3, '["lead"]'
		FROM n`, id, fullTeam, long)
	rows := []contracts.AnnotatedSessionSummary{snapshot(id, "sess-lead", roleLead, roleLead, activityWorking)}
	for i := range fullTeam {
		name := "m" + strconv.Itoa(i+1)
		rows = append(rows, snapshot(id, "sess-"+name, roleMember, name, activityWorking))
	}
	setReconcileCatalog(t, host, rows...)
	return p, c, id
}

func requireFrameBudget(t *testing.T, tree contracts.Panel) {
	t.Helper()
	if fits, err := panelFitsBudget(tree, panelFrameBudget); !fits || err != nil {
		t.Fatalf("the frame is over %d bytes: %v", panelFrameBudget, err)
	}
}

func sendPanelPart(t *testing.T, p *provider, view *swarmPanelView, ref string, closed bool) {
	t.Helper()
	err := p.panelPartEvent(t.Context(), sdk.PanelPartRequest{
		ViewSession: "view", Seq: max(view.detailSeq, view.partSeq) + 1,
		Ref: ref, Close: closed, Updates: &panelTestUpdates{},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testPanelLiveFrames(t *testing.T) {
	t.Parallel()
	p, c, id := fullTeamFixture(t)
	view := openActivityView(t, p, c)
	assertOpenTab(t, view.tree, overviewTab)
	text := panelPartRef(partKindText, id, partSourceBrief, "m7")
	for _, tab := range []string{activityTab, messagesTab, membersTab, overviewTab} {
		selectPanelTab(t, p, "view", tab)
		sendPanelPart(t, p, view, text, false)
		assertOpenTab(t, view.tree, tab)
		requireFrameBudget(t, view.tree)
		if panelTabWasReduced(view.tree, tab) || view.tree.Part == nil || view.tree.Part.Next == "" {
			t.Fatalf("tab %q lost its content or its open text: %+v", tab, view.tree.Part)
		}
	}
	sendPanelPart(t, p, view, panelPartRef(partKindMember, id, "m7"), false)
	requireFrameBudget(t, view.tree)
	if view.tree.Detail == nil || view.tree.Detail.Error != nil || view.tree.Part == nil {
		t.Fatalf("open member = %+v, open text = %+v", view.tree.Detail, view.tree.Part)
	}
	source, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead",
	})
	if err != nil || len(source.Tree.Tabs) != 4 {
		t.Fatalf("headless tabs = %+v, %v", source.Tree, err)
	}
	for _, tab := range source.Tree.Tabs {
		if tab.Deferred || len(tab.Blocks) == 0 {
			t.Fatalf("headless tab %q is deferred %t with %d blocks", tab.ID, tab.Deferred, len(tab.Blocks))
		}
	}
}

func testPanelMemberPart(t *testing.T) {
	t.Parallel()
	p, c, id := fullTeamFixture(t)
	view := openActivityView(t, p, c)
	ref := panelPartRef(partKindMember, id, "m7")
	for _, tab := range []string{overviewTab, activityTab, messagesTab} {
		selectPanelTab(t, p, "view", tab)
		sendPanelPart(t, p, view, ref, false)
		assertOpenTab(t, view.tree, "")
		assertMemberPart(t, view.tree.Detail, ref)
		sendPanelPart(t, p, view, ref, true)
		assertOpenTab(t, view.tree, tab)
		if view.tree.Detail != nil {
			t.Fatal("the closed member is still in the frame")
		}
	}

	late := panelPartRef(partKindMember, id, "late")
	sendPanelPart(t, p, view, late, false)
	if part := view.tree.Detail; part == nil || part.Ref != late || part.Error == nil || part.Error.Code == "" {
		t.Fatalf("a member that does not exist = %+v", part)
	}
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 'late', 'member', 'live', 'sess-late')`, id)
	sendPanelPart(t, p, view, late, false)
	if part := view.tree.Detail; part == nil || part.Error != nil || len(part.Blocks) == 0 {
		t.Fatalf("the retry of a member = %+v", part)
	}
	sendPanelPart(t, p, view, ref, false)
	updates := &panelTestUpdates{}
	requirePanelEvent(t, p, sdk.PanelEvent{ViewSession: "view", Seq: 1, Name: "resync", Updates: updates})
	assertMemberPart(t, updates.reset.Detail, ref)

	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ? AND kind = 'member'", id)
	c.host.(*testHost).onList = nil
	current := nextPanelSwarm(t, p, c)
	requirePanelEvent(t, p, sdk.PanelEvent{ViewSession: "view", Seq: 2, Name: "resync", Updates: updates})
	if view.tree.Header.ID != current || view.tree.Detail != nil {
		t.Fatalf("Swarm %q has the member of the previous one: %+v", view.tree.Header.ID, view.tree.Detail)
	}
	sendPanelPart(t, p, view, ref, false)
	if part := view.tree.Detail; part == nil || part.Ref != ref || part.Error == nil || len(part.Blocks) != 0 {
		t.Fatalf("a late answer has content of the previous Swarm: %+v", part)
	}
	assertOpenTab(t, view.tree, messagesTab)
	view.updates = updates
	p.refreshPanelViews(t.Context(), c.workspace, nil)
	assertOpenTab(t, view.tree, messagesTab)
	if view.tree.Detail != nil {
		t.Fatalf("the refused member stays in the view: %+v", view.tree.Detail)
	}
	read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", Part: ref,
	})
	if err != nil {
		t.Fatal(err)
	}
	if row := read.Tree.Detail.Blocks[0].Groups[0].Rows[0]; read.Tree.Header.ID != id || row.ID != "m7" ||
		row.Status != memberClosed {
		t.Fatalf("member of the earlier Swarm %q = %+v", read.Tree.Header.ID, row)
	}
}

func testPanelPartRetry(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	if _, err := finish(t.Context(), c, finishInput{Summary: "Billing migrated."}); err != nil {
		t.Fatal(err)
	}
	view := openActivityView(t, p, c)
	frames := func(updates *panelTestUpdates) int {
		if updates.reset.Header != nil {
			return updates.patchCalls + 1
		}
		return updates.patchCalls
	}
	seq := int64(0)
	for _, tc := range []struct {
		name, ref string
		failed    bool
	}{
		{name: "text", ref: panelPartRef(partKindText, id, partSourceSummary)},
		{name: "text that does not exist", ref: panelPartRef(partKindText, id, partSourceMessage, "999"), failed: true},
		{name: "text of another Swarm", ref: panelPartRef(partKindText, "sw_other", partSourceSummary), failed: true},
	} {
		for _, attempt := range []string{"first", "repeated"} {
			seq++
			updates := &panelTestUpdates{}
			err := p.panelPartEvent(t.Context(), sdk.PanelPartRequest{
				ViewSession: "view", Seq: seq, Ref: tc.ref, Updates: updates,
			})
			part := view.tree.Part
			if err != nil || frames(updates) != 1 || part == nil || part.Ref != tc.ref ||
				(part.Error != nil) != tc.failed {
				t.Fatalf("%s request for a %s gave %d frames and %+v, %v", attempt, tc.name, frames(updates), part, err)
			}
			if attempt == "repeated" && (updates.reset.Part == nil || updates.reset.Part.Ref != tc.ref) {
				t.Fatalf("the repeated request for a %s has no complete tree: %+v", tc.name, updates.reset.Part)
			}
		}
	}
	sendPanelPart(t, p, view, panelPartRef(partKindText, id, partSourceSummary), false)
	updates := &panelTestUpdates{}
	view.updates = updates
	p.refreshPanelViews(t.Context(), c.workspace, nil)
	if frames(updates) != 0 {
		t.Fatalf("a background refresh without a change sent %d frames", frames(updates))
	}
}

func assertMemberPart(t *testing.T, part *contracts.PanelPart, ref string) {
	t.Helper()
	if part == nil || part.Ref != ref || part.Error != nil {
		t.Fatalf("member part = %+v, want %q", part, ref)
	}
	var roles []string
	for i := range part.Blocks {
		roles = append(roles, part.Blocks[i].Role)
	}
	if !slices.Equal(roles, []string{roleMember, roleBrief, roleMessages}) {
		t.Fatalf("roles of the member view = %q", roles)
	}
	row, brief, feed := part.Blocks[0].Groups[0].Rows[0], part.Blocks[1], part.Blocks[2]
	if row.ID != "m7" || len(row.Actions) == 0 || !brief.Truncated || brief.Part == "" ||
		len(panelJSON(brief)) > memberTextBytes || len(feed.Items) != memberMessages {
		t.Fatalf("member row = %+v, brief part = %q, %d messages", row, brief.Part, len(feed.Items))
	}
}

func testPanelFeedScope(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	previous := startTestSwarm(t, p, c).SwarmID
	postLeadReports(t, c)
	openActivityView(t, p, c)
	view := selectPanelTab(t, p, "view", messagesTab)
	current := nextPanelSwarm(t, p, c)
	requirePanelEvent(t, p, sdk.PanelEvent{ViewSession: "view", Seq: 6, Name: "resync", Updates: &panelTestUpdates{}})
	if view.tree.Header.ID != current {
		t.Fatal("the panel did not follow the lead")
	}

	send := func(seq int64, id, name string, args map[string]any) {
		t.Helper()
		args["block"], args["swarm_id"] = messagesFeed, id
		updates := &panelTestUpdates{}
		requirePanelEvent(t, p, sdk.PanelEvent{
			ViewSession: "view", Seq: seq, Name: name, Args: []any{args}, Updates: updates,
		})
		if id == previous &&
			(updates.patchCalls != 0 || updates.collection.Block != "" || updates.reset.Header != nil) {
			t.Fatalf("a stale %s event published a frame", name)
		}
	}
	const cursor = "SELECT operator_read_seq FROM swarms WHERE id = ?"
	send(7, current, "search", map[string]any{"query": "Receipts"})
	assertFocusedPanelMessages(t, view.tree, 3)
	send(1, previous, panelEventFocus, map[string]any{"newest": true})
	send(2, previous, panelEventFocus, map[string]any{"read_through": 2})
	send(3, previous, "search", map[string]any{"query": "Invoices"})
	send(4, previous, panelEventFilter, map[string]any{"filters": []string{"kind:system"}})
	send(5, previous, panelEventRange, map[string]any{"first": 1, "last": 2, "citation": true})
	if got := number(t, c.db, cursor, current); got != 0 {
		t.Fatalf("delayed reads advanced the current Swarm cursor to %d", got)
	}
	assertFocusedPanelMessages(t, view.tree, 3)

	send(7, current, panelEventFilter, map[string]any{"filters": []string{filterAll}, "query": ""})
	send(8, current, panelEventFocus, map[string]any{"read_through": 2})
	if got := number(t, c.db, cursor, current); got != 2 {
		t.Fatalf("read through #2 left the cursor at %d", got)
	}
	send(9, current, panelEventFocus, map[string]any{"newest": true})
	if got := number(t, c.db, cursor, current); got != 3 {
		t.Fatalf("newest left the cursor at %d", got)
	}
	send(10, current, panelEventFilter, map[string]any{"filters": []string{"kind:note"}, "query": ""})
	assertFocusedPanelMessages(t, view.tree, 2, 3)
	send(11, current, panelEventRange, map[string]any{"first": 1, "last": 2, "citation": true})
	assertFocusedPanelMessages(t, view.tree, 1, 2)
	if got := number(t, c.db, cursor, previous); got != 0 {
		t.Fatalf("current reads changed the previous Swarm cursor to %d", got)
	}

	openMessage := func(id string) {
		t.Helper()
		selectPanelTab(t, p, "view", overviewTab)
		if view.tree.Focus != nil {
			t.Fatalf("Overview keeps the message %+v", view.tree.Focus)
		}
		requirePanelEvent(t, p, sdk.PanelEvent{
			ViewSession: "view", Seq: view.tabSeq + 1, Name: panelEventTabSelect, Updates: &panelTestUpdates{},
			Args: []any{messagesTab, map[string]any{"swarm_id": id, "ref": "2"}},
		})
		assertOpenTab(t, view.tree, messagesTab)
	}
	openMessage(previous)
	if view.tree.Focus != nil {
		t.Fatalf("a message of the previous Swarm opened: %+v", view.tree.Focus)
	}
	openMessage(current)
	if focus := view.tree.Focus; focus == nil || focus.Tab != messagesTab || focus.Ref != 2 {
		t.Fatalf("message jump from Overview = %+v", focus)
	}
	assertFocusedPanelMessages(t, view.tree, 2, 3)
}

func testPanelQuestionStatus(t *testing.T) {
	t.Parallel()
	p, c, id, _ := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	view := openActivityView(t, p, c)
	selectPanelTab(t, p, "view", messagesTab)
	var asked postResult
	wantStatus := func(step, want string) {
		t.Helper()
		items := messagesBlock(view.tree).Items
		index := slices.IndexFunc(items, func(item contracts.PanelItem) bool {
			return item.Number != nil && *item.Number == int64(asked.Seq)
		})
		if index < 0 || items[index].Status != want {
			t.Fatalf("%s: the status of question %d is not %q in %+v", step, asked.Seq, want, items)
		}
	}
	asked = requirePost(t, memberCall(c, "api"), postInput{
		Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask",
	})
	selectPanelTab(t, p, "view", messagesTab)
	wantStatus("new question", questionOpen)
	sendPanelFixtureEvent(t, p, panelEventRange, map[string]any{
		"block": messagesFeed, "first": asked.Seq, "last": asked.Seq,
	})
	wantStatus("page of the feed", questionOpen)
	requirePost(t, operatorCall(c, c.caller.SessionID), postInput{Text: "@api Port 4000", RequestID: "answer"})
	selectPanelTab(t, p, "view", messagesTab)
	wantStatus("answered question", "")
}

func testPanelMessageFilters(t *testing.T) {
	t.Parallel()
	_, c, id, _ := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	post := requirePost(t, memberCall(c, "api"), postInput{
		Text: "@operator Invoice needs review #1", Kind: kindBlocked, RequestID: "interesting",
	})
	operator := c
	operator.caller, operator.subject = sdk.ToolCaller{Kind: "human"}, c.caller.SessionID
	operator.invocation = "panel-invocation"
	operatorPost := requirePost(t, operator, postInput{Text: "Invoice updated"})
	replay := requirePost(t, operator, postInput{Text: "Invoice updated"})
	if replay.Seq != operatorPost.Seq {
		t.Fatalf("operator invocation replay = %+v, want %+v", replay, operatorPost)
	}
	requirePost(t, c, postInput{Text: "Invoice update acknowledged", RequestID: "different-author"})
	requirePost(t, memberCall(c, "api"), postInput{Text: "Invoice moved", RequestID: "different-kind"})
	query := panelMessageQuery{
		filters: []string{"member:api", "kind:blocked", mentionsOperator},
		search:  "invoice",
	}
	page, err := readPanelMessages(t.Context(), c.db, id, query)
	if err != nil || page.window.Total != 1 || len(page.items) != 1 || page.unreadFrom == nil ||
		*page.unreadFrom != int64(post.Seq) {
		t.Fatalf("filtered panel = %+v, %v", page, err)
	}
	item := page.items[0]
	if !slices.ContainsFunc(item.Spans, func(span contracts.PanelSpan) bool {
		return span.Type == "mention" && span.Name == "operator"
	}) || !slices.ContainsFunc(item.Spans, func(span contracts.PanelSpan) bool {
		return span.Type == "cite" && span.Ref == "1"
	}) {
		t.Fatalf("message spans = %+v", item.Spans)
	}
	if err := markPanelRead(t.Context(), c.db, id, int64(post.Seq), false); err != nil {
		t.Fatal(err)
	}
	page, err = readPanelMessages(t.Context(), c.db, id, query)
	if err != nil || page.unreadFrom != nil || page.unread != 0 || !page.unreadOther {
		t.Fatalf("after mark read = %+v, %v", page, err)
	}
}

type panelTestUpdates struct {
	sdk.PanelSession
	collection contracts.ViewCollection
	patch      []contracts.PatchOp
	patchCalls int
	patchErr   error
	patchOnce  error
	firstPatch []contracts.PatchOp
	reset      contracts.Panel
}

func (u *panelTestUpdates) Collection(update contracts.ViewCollection) error {
	u.collection = update
	return nil
}

func (u *panelTestUpdates) Reset(tree contracts.Panel) error {
	u.reset = tree
	return nil
}

func (u *panelTestUpdates) Patch(ops ...contracts.PatchOp) error {
	u.patchCalls++
	if u.patchOnce != nil {
		err := u.patchOnce
		u.patchOnce = nil
		u.firstPatch = slices.Clone(ops)
		return err
	}
	u.patch = append(u.patch, ops...)
	return u.patchErr
}

func testPanelLanguages(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 2, 'system', 'system', 'system', ?), (?, 3, 'lead', 'lead', 'note', ?)`,
		id, agyPlanFeed, id, agyPlanFeed)
	openActivityView(t, p, c)
	english := selectPanelTab(t, p, "view", messagesTab)
	_, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "view-br",
		Session:     sdk.PanelSessionContext{ID: c.caller.SessionID},
		Host:        sdk.PanelHostCapabilities{Capabilities: []string{"locale:pt-BR"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pt := selectPanelTab(t, p, "view-br", messagesTab).tree
	for _, view := range []struct {
		locale string
		tree   contracts.Panel
		notice string
		fold   string
	}{
		{"en", english.tree, agyPlanFeed, "3 notes"},
		{"pt-BR", pt, "O Antigravity informou um erro ao iniciar o swarm. O Swarm agendou uma verificação de status.",
			"3 notas"},
	} {
		t.Run("Should render only the system notice in "+view.locale, func(t *testing.T) {
			feed := messagesBlock(view.tree)
			if feed == nil || len(feed.Items) != 1 || feed.Items[0].Text != view.fold {
				t.Fatalf("fold row = %+v, want %q", feed, view.fold)
			}
			page, err := readPanelMessages(t.Context(), c.db, id, panelMessageQuery{
				locale: panelLanguage(view.locale), filters: []string{filterAll},
			})
			if err != nil || len(page.items) != 3 || len(page.items[1].Spans) != 1 || len(page.items[2].Spans) != 1 ||
				page.items[1].Spans[0].Text != view.notice || page.items[2].Spans[0].Text != agyPlanFeed {
				t.Fatalf("localized system notice and original lead message = %+v, %v", page.items, err)
			}
		})
	}
	for _, search := range []struct {
		locale panelLanguage
		term   string
		want   []int64
	}{
		{"pt-BR", "VERIFICAÇÃO", []int64{2}},
		{"pt-BR", "ão", []int64{2}},
		{"en", "ão", nil},
		{"pt-BR", "scheduled", []int64{3}},
		{"en", "scheduled", []int64{2, 3}},
	} {
		t.Run("Should match visible "+string(search.locale)+" messages for "+search.term, func(t *testing.T) {
			q := panelMessageQuery{locale: search.locale, search: search.term}
			page, err := readPanelMessages(t.Context(), c.db, id, q)
			if err != nil || page.window.Total != int64(len(search.want)) || len(page.items) != len(search.want) {
				t.Fatalf("search window = %+v, %v", page.window, err)
			}
			for i, seq := range search.want {
				if *page.items[i].Number != seq {
					t.Fatalf("got message %d, want %d", *page.items[i].Number, seq)
				}
			}
		})
	}
	if pt.Tabs[0].Title != "Visão geral" || english.tree.Tabs[0].Title != "Overview" {
		t.Fatalf("tab titles = %q and %q", pt.Tabs[0].Title, english.tree.Tabs[0].Title)
	}
	if pt.Header.ID != english.tree.Header.ID || pt.Header.Title != english.tree.Header.Title ||
		pt.Tabs[0].ID != english.tree.Tabs[0].ID {
		t.Fatal("localization changed the Swarm identity or title")
	}
	if len(pt.Header.Actions) == 0 || pt.Header.Actions[0].Label != "Pausar swarm" ||
		pt.Header.Actions[0].Tool != "ext__swarm__pause" {
		t.Fatalf("unexpected localized actions: %+v", pt.Header.Actions)
	}
}

// The Web reads these facts from their roles and IDs, so the suite of its mapper has the same blocks.
func testPanelRunFacts(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api", "docs")
	setReconcileCatalog(t, host,
		snapshot(id, "sess-lead", roleLead, roleLead, activityWorking),
		snapshot(id, "sess-api", roleMember, "api", "idle"),
		snapshot(id, "sess-docs", roleMember, "docs", activityWorking))
	applySQL(t, c.db, `UPDATE swarms SET created_at = '2026-12-09T20:00:00Z', limit_spend_tokens = 2000
		WHERE id = ?`, id)
	applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
		VALUES (?, 'api', 'turn-1', '2026-12-09T20:01:00Z', '2026-12-09T20:03:00Z')`, id)
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text, mentions_json)
		VALUES (?, 900, '2026-12-09T20:03:00Z', 'api', 'member', 'blocked', '@docs schema', '["docs"]')`, id)
	// The message is from a member, so no item of the operator reports its lost notification.
	applySQL(
		t,
		c.db,
		`INSERT INTO outbox (swarm_id, target_name, first_unread_seq, reason, origin, state, idempotency_key)
		VALUES (?, 'docs', 900, 'mention', 'invocation', 'lost', 'lost-1')`,
		id,
	)

	tree := readPanelTree(t, c, id)
	titles := make([]string, 0, len(tree.Tabs))
	for i := range tree.Tabs {
		titles = append(titles, tree.Tabs[i].Title)
	}
	if want := []string{"Overview", "Activity", "Conversation", "Team"}; !slices.Equal(titles, want) {
		t.Errorf("tab titles = %q, want %q", titles, want)
	}
	tiles := make(map[string]string)
	for _, metric := range overviewBlock(t, tree, roleTiles).Metrics {
		tiles[metric.ID] = string(metric.Value)
	}
	if want := map[string]string{"waiting": "1", "work_time": "120000", "tokens": "0"}; !maps.Equal(tiles, want) {
		t.Errorf("tiles = %v, want %v", tiles, want)
	}
	usage := headerBlock(t, tree, roleUsage)
	if usage.Type != "progress" || usage.Total != 2000 || usage.Complete == nil || *usage.Complete {
		t.Errorf("usage without a token report = %+v", usage)
	}
	if delivery := headerBlock(t, tree, roleDelivery); len(delivery.Spans) != 1 ||
		delivery.Spans[0].Text != "1 notification had a problem" ||
		!strings.HasPrefix(delivery.Hint, "1 not confirmed.") {
		t.Errorf("lost notification = %+v", delivery)
	}
	if slices.ContainsFunc(
		tree.Tabs[0].Blocks,
		func(block contracts.PanelBlock) bool { return block.Role == roleNeeds },
	) {
		t.Error("a lost notification of a member is an item of the operator")
	}
}

func headerBlock(t *testing.T, tree *contracts.Panel, role string) contracts.PanelBlock {
	t.Helper()
	index := slices.IndexFunc(tree.Header.Blocks, func(block contracts.PanelBlock) bool { return block.Role == role })
	if index < 0 {
		t.Fatalf("the header has no block with role %q: %+v", role, tree.Header.Blocks)
	}
	return tree.Header.Blocks[index]
}

func testPanelWithoutCost(t *testing.T) {
	t.Parallel()
	var source statusResult
	source.Usage.TotalTokens = 1234567
	source.Usage.cost = 1234.567
	source.Usage.costCurrency = "USD"
	source.Usage.Complete = true
	source.Limits.SpendTokens = new(int64(2000000))
	view := source
	view.locale = "pt-BR"
	usage := panelUsage(&view)
	if usage.Label != "1.234.567 de 2.000.000 tokens" {
		t.Fatalf("localized usage = %q", usage.Label)
	}
	if usage.Total != 2000000 || len(usage.Segments) != 1 || usage.Segments[0].Value != 1234567 {
		t.Fatalf("progress totals changed: %+v", usage)
	}
	if source.Usage.TotalTokens != 1234567 || *source.Limits.SpendTokens != 2000000 ||
		source.Usage.cost != 1234.567 || source.Usage.costCurrency != "USD" {
		t.Fatal("formatting changed the stored usage")
	}
	if got := panelUsage(&source).Label; got != "1234567 of 2000000 tokens" {
		t.Fatalf("default usage after Portuguese render = %q", got)
	}
}

func testRestartTokens(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, id, host := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-01T09:00:00Z'")
	applySQL(t, c.db, "UPDATE members SET usage_baseline_tokens = 100 WHERE name = 'api'")
	switchTestSession(t, c.db, id)
	applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at) VALUES
		(?1, 'api', 'first', '2026-12-01T10:01:00Z', '2026-12-01T10:05:00Z'),
		(?1, 'api', 'second', '2026-12-01T11:01:00Z', '2026-12-01T11:05:00Z')`, id)
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, activityIdle),
		snapshot(id, "sess-new", roleMember, "api#1", activityIdle))
	missing := true
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		params := in.(contracts.SessionsUsageSummaryParams)
		result := out.(*contracts.SessionsUsageSummaryResult)
		result.Complete = !missing
		result.Sessions = []contracts.SessionUsageRow{
			{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(0))}},
			{SessionID: "sess-new", Usage: contracts.SessionUsage{TotalTokens: new(int64(500))}},
		}
		if missing {
			return true, nil
		}
		old := int64(1000)
		if len(params.Windows) > 0 {
			want := []contracts.SessionUsageWindow{
				{SessionID: "sess-lead", From: "2026-12-01T09:00:00Z", To: "2026-12-01T12:00:00Z"},
				{SessionID: "sess-api", From: "2026-12-01T10:00:00Z", To: "2026-12-01T11:00:00Z"},
				{SessionID: "sess-new", From: "2026-12-01T11:00:00Z", To: "2026-12-01T12:00:00Z"},
			}
			if !slices.Equal(params.Windows, want) {
				t.Errorf("windows = %+v, want %+v", params.Windows, want)
			}
			old = 900
		}
		result.Sessions = append(result.Sessions, contracts.SessionUsageRow{
			SessionID: "sess-api", Usage: contracts.SessionUsage{TotalTokens: &old},
		})
		for _, group := range params.Turns {
			for _, turn := range group.TurnIDs {
				tokens := map[string]int64{"sess-api first": 700, "sess-new second": 500}[group.SessionID+" "+turn]
				result.Turns = append(result.Turns, contracts.SessionTurnUsage{
					SessionID: group.SessionID, TurnID: turn, TotalTokens: tokens,
				})
			}
		}
		return true, nil
	}
	sample, err := readSwarmUsage(ctx, c, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeUsageSample(ctx, c.db, id, sample, nil, false); err != nil {
		t.Fatal(err)
	}
	r, err := status(ctx, c, statusInput{})
	if err != nil || r.Usage.Complete || !slices.Equal(r.Usage.MissingMembers, []string{"api"}) {
		t.Fatalf("missing previous usage = %+v, %v", r.Usage, err)
	}
	missing = false
	assertRestartTokens(t, c, id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'finished', finished_at = '2026-12-01T12:00:00Z'")
	pending, err := readFinishedUsage(ctx, c, id)
	if err != nil || pending.complete || pending.totalTokens != 1400 {
		t.Fatalf("usage during turn repair = %+v, %v", pending, err)
	}
	applySQL(t, c.db, "UPDATE member_restarts SET events_read = 1")
	history, err := readFinishedUsage(ctx, c, id)
	if err != nil || !history.complete || history.totalTokens != 1400 {
		t.Fatalf("finished usage = %+v, %v", history, err)
	}
	if err := storeUsageSample(ctx, c.db, id, history, nil, true); err != nil {
		t.Fatal(err)
	}
	assertRestartTokens(t, c, id)
}

func assertRestartTokens(t *testing.T, c call, id string) {
	t.Helper()
	source, err := newPanelRefresh().loadSource(t.Context(), c, id)
	if err != nil {
		t.Fatal(err)
	}
	r := panelRoster{statusResult: source.status, usage: source.usage, catalog: source.catalog}
	if !r.Usage.Complete || r.Usage.TotalTokens != 1400 {
		t.Fatalf("%s swarm usage = %+v", r.State, r.Usage)
	}
	member := r.memberRow(r.Members[1])
	blocks := []contracts.PanelBlock{r.memberBlocks()[0], r.overviewTeam()[0], member}
	for i := range blocks {
		block := &blocks[i]
		group := block.Groups[len(block.Groups)-1]
		row := group.Rows[0]
		if row.ID != "api" || row.Tokens == nil || *row.Tokens != 1400 {
			t.Fatalf("%s %s row = %+v", r.State, block.ID, row)
		}
	}
	if !slices.ContainsFunc(member.Groups[0].Rows[0].Detail, func(b contracts.PanelBlock) bool {
		return b.Text == r.locale.tokens(1400)
	}) {
		t.Fatalf("%s member detail lacks the full token count", r.State)
	}
	block, ok, err := r.tokensBlock(t.Context(), c.db, 1<<20)
	if err != nil || !ok {
		t.Fatalf("activity tokens: %v", err)
	}
	var total, unassigned int64
	for _, row := range block.Groups[0].Rows {
		if row.Title == "api" && row.Tokens != nil {
			total += *row.Tokens
			if row.Code == tokensUnassigned {
				unassigned = *row.Tokens
			}
		}
	}
	if total != 1400 || unassigned != 200 {
		t.Fatalf("%s activity tokens = %d, unassigned = %d", r.State, total, unassigned)
	}
}

// addTestRestarts adds complete restarts of api. Restart n ended the session old-n, and the current one stays.
func addTestRestarts(t *testing.T, db *swarmStore, id string, count int) {
	t.Helper()
	applySQL(t, db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < ?2)
		INSERT INTO member_restarts (swarm_id, member_name, requested_by, request_id, request_json, runtime_json,
			state, step, epoch, started_ms, child_name, previous_session_id, session_id, joined_at, left_at)
		SELECT ?1, 'api', 'lead', printf('again-%d', i), '{}', '{}', 'done', 6, 0, i, printf('api#%d', i),
			printf('old-%d', i), CASE i WHEN ?2 THEN 'sess-api' ELSE printf('old-%d', i+1) END,
			strftime('%Y-%m-%dT%H:%M:%fZ', '2026-12-01', printf('+%d hours', i-1)),
			strftime('%Y-%m-%dT%H:%M:%fZ', '2026-12-01', printf('+%d hours', i)) FROM n`, id, count)
	applySQL(t, db, "UPDATE members SET restarts = ? WHERE swarm_id = ? AND name = 'api'", count, id)
}

func readMemberDetail(t *testing.T, c call, id string, locale panelLanguage) *contracts.PanelPart {
	t.Helper()
	read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", SwarmID: id, Part: panelPartRef(partKindMember, id, "api"), locale: locale,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireDaemonRead(t, read)
	detail := read.Tree.Detail
	if detail == nil || detail.Error != nil {
		t.Fatalf("member view = %+v", detail)
	}
	if fits, err := panelFitsBudget(detail, panelDetailBudget); !fits || err != nil {
		t.Fatalf("the member view is over %d bytes: %v", panelDetailBudget, err)
	}
	return detail
}

func earlierSessionsBlock(detail *contracts.PanelPart) *contracts.PanelBlock {
	for i := range detail.Blocks {
		if detail.Blocks[i].Role == roleSessions {
			return &detail.Blocks[i]
		}
	}
	return nil
}

func testPanelEarlierSessions(t *testing.T) {
	t.Parallel()
	const restarts = 20
	c, id, host := messageFixture(t, "api")
	host.onRequest = func(method sdk.HostAPIMethod, _, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		out.(*contracts.SessionsUsageSummaryResult).Sessions = []contracts.SessionUsageRow{
			{SessionID: "old-20", Usage: contracts.SessionUsage{TotalTokens: new(int64(1200))}},
		}
		return true, nil
	}
	sessions := []contracts.AnnotatedSessionSummary{
		snapshot(id, "sess-lead", roleLead, roleLead, activityIdle),
		snapshot(id, "sess-api", roleMember, "api", activityIdle),
	}
	var newest []string
	for n := restarts; n > 0; n-- {
		newest = append(newest, "old-"+strconv.Itoa(n))
		sessions = append(sessions, snapshot(id, newest[len(newest)-1], roleMember, "api", activityIdle))
	}
	setReconcileCatalog(t, host, sessions...)
	if block := earlierSessionsBlock(readMemberDetail(t, c, id, "en")); block != nil {
		t.Fatalf("a member without a restart has %+v", block)
	}
	addTestRestarts(t, c.db, id, restarts)
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-01T00:00:00Z' WHERE id = ?", id)
	type words struct{ title, count, ended, tokens string }
	text := map[panelLanguage]words{
		"en":    {"Earlier sessions", "Restarts: 20", "2026-12-01 20:00 UTC", "1200 tokens"},
		"pt-BR": {"Sessões anteriores", "Reinícios: 20", "01/12/2026 20:00 UTC", "1.200 tokens"},
	}
	for _, tc := range []struct {
		name, state, deleted string
		failed               bool
		locale               panelLanguage
	}{
		{name: "an open swarm", state: stateOpen, locale: "en"},
		{name: "an open swarm with a deleted session", state: stateOpen, deleted: "old-7", locale: "pt-BR"},
		{name: "a finished swarm", state: stateFinished, locale: "en"},
		{name: "a finished swarm with a deleted session", state: stateFinished, deleted: "old-7", locale: "en"},
		{name: "a finished swarm without a session list", state: stateFinished, failed: true, locale: "pt-BR"},
	} {
		// The cases share the store and the host, so they run in sequence.
		t.Run("Should show the earlier sessions of "+tc.name, func(t *testing.T) {
			applySQL(
				t,
				c.db,
				"UPDATE swarms SET state = ?, finished_at = '2026-12-03T00:00:00Z' WHERE id = ?",
				tc.state,
				id,
			)
			setReconcileCatalog(t, host, slices.DeleteFunc(slices.Clone(sessions),
				func(row contracts.AnnotatedSessionSummary) bool { return row.ID == tc.deleted })...)
			if tc.failed {
				host.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
					return contracts.SessionsAnnotatedListResult{}, errInterrupted
				}
			}
			shown := text[tc.locale]
			block := earlierSessionsBlock(readMemberDetail(t, c, id, tc.locale))
			if block == nil || block.Title != shown.title || block.Text != shown.count || len(block.Groups) != 1 ||
				block.Groups[0].Count != restarts {
				t.Fatalf("%s has the block %+v", tc.name, block)
			}
			var ids, opens []string
			for i := range block.Groups[0].Rows {
				row := &block.Groups[0].Rows[i]
				ids, opens = append(ids, row.ID), append(opens, row.SessionID)
			}
			want := slices.DeleteFunc(slices.Clone(newest), func(session string) bool { return session == tc.deleted })
			canOpen := want
			if tc.failed {
				canOpen = make([]string, restarts)
			}
			if !slices.Equal(ids, want) || !slices.Equal(opens, canOpen) {
				t.Fatalf("%s has the rows %q that open %q", tc.name, ids, opens)
			}
			first, second := block.Groups[0].Rows[0], block.Groups[0].Rows[1]
			if first.Title != shown.ended || first.Since != "2026-12-01T20:00:00Z" || first.Subtitle != shown.tokens ||
				first.Tokens == nil || *first.Tokens != 1200 || second.Tokens != nil || second.Subtitle == "" {
				t.Fatalf("%s has the first rows %+v and %+v", tc.name, first, second)
			}
		})
	}
}

func testPanelRestarting(t *testing.T) {
	t.Parallel()
	c, id, host := messageFixture(t, "api")
	// The catalog does not have the new session yet, and the last work of the member is complete.
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, activityIdle))
	addTestRestarts(t, c.db, id, 1)
	applySQL(t, c.db, `UPDATE member_restarts SET state = 'running', step = 5 WHERE swarm_id = ?`, id)
	applySQL(t, c.db, `UPDATE members SET assignment_title = 'Update billing', assignment_state = 'finished'
		WHERE swarm_id = ? AND name = 'api'`, id)
	requireRestarting := func(place string, blocks []contracts.PanelBlock, role string) {
		t.Helper()
		for b := range blocks {
			for g := range blocks[b].Groups {
				rows := blocks[b].Groups[g].Rows
				i := slices.IndexFunc(rows, func(row contracts.PanelRow) bool { return row.ID == "api" })
				if blocks[b].Role != role || i < 0 {
					continue
				}
				if rows[i].Status != memberRestarting || rows[i].SecondaryState != "Restarting" {
					t.Fatalf("%s shows %q with %q", place, rows[i].Status, rows[i].SecondaryState)
				}
				return
			}
		}
		t.Fatalf("%s has no row of the member: %+v", place, blocks)
	}
	requireRestarting("the member view", readMemberDetail(t, c, id, "en").Blocks, roleMember)
	read, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{SessionID: "sess-lead"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{overviewTab, membersTab} {
		i := slices.IndexFunc(read.Tree.Tabs, func(tab contracts.PanelTab) bool { return tab.ID == name })
		if i < 0 {
			t.Fatalf("the panel has no tab %q", name)
		}
		requireRestarting(name, read.Tree.Tabs[i].Blocks, roleTeam)
	}
}
