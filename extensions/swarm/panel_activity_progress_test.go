package swarm

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

var panelFixtureStart = time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)

func testPanelActivity(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, "UPDATE swarms SET created_at = ? WHERE id = ?", panelFixtureStart.Format(time.RFC3339Nano), id)
	storePanelFixtureActivity(t, c, id, host)
	openActivityView(t, p, c)
	view := selectPanelTab(t, p, "view", activityTab)
	live := view.tree
	timeline := findSwarmPanelBlock(live.Tabs, activityLanes)
	graph := findSwarmPanelBlock(live.Tabs, activityGraph)
	if timeline == nil || len(timeline.Lanes) != 2 || timeline.Lanes[0].ID != roleLead ||
		len(timeline.Spans) != 2 || timeline.Spans[0].ID != "first" || timeline.Spans[1].ID != "second" ||
		len(timeline.Marks) != 2 || !timeline.Replay {
		t.Fatalf("live timeline = %+v", timeline)
	}
	edge := contracts.PanelEdge{From: "api", To: roleLead, Weight: 2}
	if graph == nil || len(graph.Nodes) != 2 || !slices.Equal(graph.Edges, []contracts.PanelEdge{edge}) {
		t.Fatalf("live mention graph = %+v", graph)
	}

	at := panelFixtureStart.Add(5 * time.Second).UnixMilli()
	sendPanelFixtureEvent(t, p, "replay", map[string]any{"swarm_id": "other", "block": activityLanes, "at": at})
	if view.input.selection.replay != nil {
		t.Fatal("a stale replay changed the current timeline")
	}
	sendPanelFixtureEvent(
		t,
		p,
		"replay",
		map[string]any{"swarm_id": id, "block": activityLanes, "at": at, "live": false},
	)
	timeline = findSwarmPanelBlock(view.tree.Tabs, activityLanes)
	graph = findSwarmPanelBlock(view.tree.Tabs, activityGraph)
	edge.Weight = 1
	if timeline == nil || timeline.Playhead == nil || *timeline.Playhead != at ||
		len(timeline.Spans) != 2 || timeline.Spans[1].To != at || timeline.Spans[1].Tone != "working" ||
		len(timeline.Marks) != 1 || graph == nil || !slices.Equal(graph.Edges, []contracts.PanelEdge{edge}) {
		t.Fatalf("replay timeline = %+v, graph = %+v", timeline, graph)
	}
	sendPanelFixtureEvent(t, p, "focus", map[string]any{"swarm_id": "other", "block": activityGraph, "node": "api"})
	assertFocusedPanelMessages(t, panelTabTree(t, view, messagesTab), 1, 2, 3, 4)
	assertActivitySheet(t, view.tree, "")
	sendPanelFixtureEvent(t, p, "focus", map[string]any{"swarm_id": id, "block": activityGraph, "node": "api"})
	if view.input.selection.node != "api" {
		t.Fatalf("node focus = %+v", view.input.selection)
	}
	assertFocusedPanelMessages(t, panelTabTree(t, view, messagesTab), 1, 2, 4)
	assertActivitySheet(t, view.tree, "Messages involving api", 1)
	sendPanelFixtureEvent(t, p, "focus", map[string]any{
		"block": activityGraph, "edge": map[string]any{"from": "api", "to": roleLead},
	})
	if view.input.selection.edge != (panelMention{From: "api", To: roleLead}) {
		t.Fatalf("edge focus = %+v", view.input.selection)
	}
	assertFocusedPanelMessages(t, panelTabTree(t, view, messagesTab), 1, 2)
	assertActivitySheet(t, view.tree, "Messages where api mentioned lead", 1)
	sendPanelFixtureEvent(t, p, "focus", map[string]any{"block": activityGraph})
	if view.input.selection.node != "" || view.input.selection.edge.From != "" {
		t.Fatalf("focus was not cleared: %+v", view.input.selection)
	}
	assertFocusedPanelMessages(t, panelTabTree(t, view, messagesTab), 1, 2, 3, 4)
	assertActivitySheet(t, view.tree, "")

	sendPanelFixtureEvent(t, p, "replay", map[string]any{"block": activityLanes, "at": at, "live": true})
	if timeline := findSwarmPanelBlock(view.tree.Tabs, activityLanes); timeline.Playhead != nil ||
		timeline.Spans[1].To != panelFixtureStart.Add(7*time.Second).UnixMilli() {
		t.Fatalf("timeline did not return to live: %+v", timeline)
	}
}

func assertActivitySheet(t *testing.T, tree contracts.Panel, title string, want ...int64) {
	t.Helper()
	graph := findSwarmPanelBlock(tree.Tabs, activityGraph)
	if graph == nil {
		t.Fatal("activity graph was missing")
	}
	if title == "" {
		if len(graph.Blocks) != 0 {
			t.Fatalf("cleared activity still showed a sheet: %+v", graph.Blocks)
		}
		return
	}
	if len(graph.Blocks) != 1 {
		t.Fatalf("activity graph children = %+v, want one message sheet", graph.Blocks)
	}
	feed := graph.Blocks[0]
	if feed.Type != "feed" || feed.Title != title || len(feed.Items) != len(want) {
		t.Fatalf("activity sheet = %+v, want %q with messages %v", feed, title, want)
	}
	for i, seq := range want {
		if number := feed.Items[i].Number; number == nil || *number != seq {
			t.Fatalf("activity sheet items = %+v, want %v", feed.Items, want)
		}
	}
}

func storePanelFixtureActivity(t *testing.T, c call, id string, host *testHost) {
	t.Helper()
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(
		t,
		c.db,
		`INSERT INTO members (swarm_id, name, kind, state) VALUES (?, 'retired', 'member', 'retired')`,
		id,
	)
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text, mentions_json)
		VALUES (?, 1, '2026-12-09T20:00:02Z', 'api', 'member', 'note', 'First', '["lead"]'),
			(?, 2, '2026-12-09T20:00:06Z', 'api', 'member', 'note', 'Second', '["lead","retired"]'),
			(?, 3, '2026-12-09T20:00:07Z', 'retired', 'member', 'note', 'Last', '["lead"]'),
			(?, 4, '2026-12-09T20:00:08Z', 'operator', 'operator', 'note', 'Review', '["api"]')`, id, id, id, id)
	host.onRequest = func(method sdk.HostAPIMethod, _, result any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsEvents {
			return false, nil
		}
		*(result.(*[]contracts.SessionEvent)) = []contracts.SessionEvent{
			{Sequence: 1, TurnID: "first", Type: "user_message", Timestamp: panelFixtureStart.Add(time.Second)},
			{Sequence: 2, TurnID: "first", Type: "done", Timestamp: panelFixtureStart.Add(3 * time.Second)},
			{Sequence: 3, TurnID: "second", Type: "user_message", Timestamp: panelFixtureStart.Add(4 * time.Second)},
			{Sequence: 4, TurnID: "second", Type: "done", Timestamp: panelFixtureStart.Add(7 * time.Second)},
		}
		return true, nil
	}
	member := memberCheck{name: "api", sessionID: "sess-api"}
	turn := &contracts.ExtensionSessionTurn{ID: "second"}
	if err := catchUpTurnSpans(t.Context(), c, id, member, turn); err != nil {
		t.Fatal(err)
	}
	if number(t, c.db, "SELECT events_cursor FROM members WHERE swarm_id = ? AND name = 'api'", id) != 4 {
		t.Fatal("the event cursor did not cover both turns")
	}
}

func testPanelProgress(t *testing.T) {
	t.Parallel()
	p, c, id, _ := reconciliationFixture(t)
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text)
		VALUES (?, 1, 'lead', 'lead', 'note', 'Before'), (?, 2, 'api', 'member', 'note', 'After')`, id, id)
	applySQL(t, c.db, `INSERT INTO captures
		(id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			asset_id, thumb_asset_id, created_at)
		VALUES ('late', ?, 2, 'api', 'Billing', 'After', 'image/png', 10, 100, 100,
				'late.png', 'late-thumb.png', '2026-12-09T20:01:00Z'),
			('one', ?, 2, 'api', 'Receipts', 'Saved', 'image/png', 10, 100, 100,
				'one.png', 'one-thumb.png', '2026-12-09T20:02:00Z'),
			('early', ?, 1, 'lead', 'Billing', 'Before', 'image/png', 10, 100, 100,
				'early.png', 'early-thumb.png', '2026-12-09T20:00:00Z')`, id, id, id)
	view := openActivityView(t, p, c)
	block := findSwarmPanelBlock(view.tree.Tabs, progressCaptures)
	if block == nil || len(block.Series) != 2 || len(block.Series[1].Items) != 1 {
		t.Fatalf("progress series = %+v", block)
	}
	billing := block.Series[0]
	want := []contracts.PanelMedia{
		{Asset: "early-thumb.png", Caption: "Before", Meta: "lead", Ref: "1", Time: "2026-12-09T20:00:00Z"},
		{Asset: "late-thumb.png", Caption: "After", Meta: "api", Ref: "2", Time: "2026-12-09T20:01:00Z"},
	}
	if billing.Title != "Billing" || !slices.Equal(billing.Items, want) ||
		!slices.Equal(billing.Originals, []string{"early.png", "late.png"}) {
		t.Fatalf("billing series = %+v", billing)
	}
	sendPanelFixtureEvent(t, p, "focus", map[string]any{"swarm_id": "other", "block": progressCaptures, "ref": "#1"})
	if view.tree.Focus != nil || view.input.Tab == messagesTab {
		t.Fatal("a stale capture moved the current Swarm to Messages")
	}
	sendPanelFixtureEvent(t, p, "focus", map[string]any{"swarm_id": id, "block": progressCaptures, "ref": "#1"})
	focus := view.tree.Focus
	if focus == nil || focus.Tab != messagesTab || focus.Ref != 1 {
		t.Fatalf("capture jump = %+v", focus)
	}
	assertFocusedPanelMessages(t, view.tree, 1, 2)
	selectPanelTab(t, p, "view", overviewTab)
	if view.tree.Focus != nil || view.input.Tab != overviewTab {
		t.Fatal("returning to Overview retained the capture jump")
	}
	assertProgressRead(t, c, block.Series)
}

// assertProgressRead checks the old tab, which only the public read gives.
func assertProgressRead(t *testing.T, c call, want []contracts.PanelMediaSeries) {
	t.Helper()
	read := func(tab string) *contracts.Panel {
		t.Helper()
		source, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
			PanelReadRequest: sdk.PanelReadRequest{SessionID: "sess-lead", Tab: tab},
		})
		if err != nil {
			t.Fatal(err)
		}
		return source.Tree
	}
	if tree := read(""); len(tree.Tabs) != 4 || len(tree.Warnings) != 0 {
		t.Fatalf("a read without a tab has %d tabs and warnings %q", len(tree.Tabs), tree.Warnings)
	}
	tree := read(progressTab)
	if len(tree.Tabs) != 5 || tree.Tabs[4].ID != progressTab || len(tree.Warnings) != 1 ||
		!strings.Contains(tree.Warnings[0], "Progress") {
		t.Fatalf("the Progress read has %d tabs and warnings %q", len(tree.Tabs), tree.Warnings)
	}
	if got := tree.Tabs[4].Blocks[0]; got.ID != progressCaptures || !reflect.DeepEqual(got.Series, want) {
		t.Fatalf("Progress images = %+v, want %+v", got.Series, want)
	}
}

func testPanelCaptureRollover(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	addCapture := func(id string) {
		t.Helper()
		applySQL(t, c.db, `INSERT INTO captures
			(id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
				asset_id, thumb_asset_id, created_at)
			VALUES (?, ?, 2, 'lead', 'Billing', 'Invoices', 'image/png', 10, 100, 100,
				?, ?, '2026-12-09T20:00:00Z')`, id, id, id+".png", id+"-thumb.png")
	}
	previous := startTestSwarm(t, p, c).SwarmID
	postLeadReports(t, c)
	addCapture(previous)
	view := openActivityView(t, p, c)
	current := nextPanelSwarm(t, p, c)
	addCapture(current)

	jump := func(id string) {
		t.Helper()
		sendPanelFixtureEvent(t, p, panelEventFocus, map[string]any{
			"swarm_id": id, "block": progressCaptures, "ref": "#2",
		})
	}
	jump(previous)
	if view.tree.Header.ID != current || view.tree.Focus != nil || view.input.Tab != overviewTab {
		t.Fatalf(
			"stale jump published Swarm %q, focus %+v, tab %q",
			view.tree.Header.ID,
			view.tree.Focus,
			view.input.Tab,
		)
	}
	if !panelHasCaptureRef(view.tree.Tabs, 2) {
		t.Fatal("Overview has no image of the new Swarm")
	}
	assertFocusedPanelMessages(t, panelTabTree(t, view, messagesTab), 1, 2, 3)

	jump(current)
	focus := view.tree.Focus
	if focus == nil || focus.Tab != messagesTab || focus.Ref != 2 || view.input.Tab != messagesTab {
		t.Fatalf("current jump published focus %+v, tab %q", focus, view.input.Tab)
	}
	assertFocusedPanelMessages(t, view.tree, 2, 3)
}

func testPanelHistoryWindows(t *testing.T) {
	t.Parallel()
	p, c, id, _ := reconciliationFixture(t)
	const historyCount = 2500
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
		SELECT ?, 'lead', printf('turn-%d', i), strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09', '+'||i||' hours'),
			strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09', '+'||(i+1)||' hours') FROM n`, historyCount, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < ?)
		INSERT INTO captures (id, swarm_id, seq, author_name, series, caption, content_type, bytes, width, height,
			asset_id, thumb_asset_id, created_at)
		SELECT printf('capture-%d', i), ?, 1, 'lead', 'Screens', ?, 'image/png', 10, 100, 100,
			printf('full-%d.png', i), printf('thumb-%d.png', i),
			strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09', '+'||i||' seconds') FROM n`,
		historyCount, id, strings.Repeat("x", 240))
	if size := number(t, c.db, "SELECT SUM(length(caption)) FROM captures"); size <= 256<<10 {
		t.Fatalf("stored capture history must exceed the panel cap, got %d bytes", size)
	}
	view := openActivityView(t, p, c)
	for _, open := range []struct{ tab, block string }{
		{overviewTab, progressCaptures}, {activityTab, activityLanes},
	} {
		blockID := open.block
		selectPanelTab(t, p, "view", open.tab)
		initial := requirePanelWindow(t, view.tree, blockID)
		if initial.First <= 1 || initial.Last != initial.Total || initial.Total < historyCount {
			t.Fatalf("%s initial window = %+v", blockID, initial)
		}
		sendPanelFixtureEvent(
			t,
			p,
			"range",
			map[string]any{"swarm_id": "other", "block": blockID, "first": 1, "last": 15},
		)
		if got := requirePanelWindow(t, view.tree, blockID); got != initial {
			t.Fatalf("a stale range changed the %s window to %+v", blockID, got)
		}
		sendPanelFixtureEvent(t, p, "range", map[string]any{"swarm_id": id, "block": blockID, "first": 1, "last": 15})
		window := requirePanelWindow(t, view.tree, blockID)
		if window.First != 1 || window.Last != 15 || window.HasEarlier {
			t.Fatalf("%s earliest window = %+v", blockID, window)
		}
		block := findSwarmPanelBlock(view.tree.Tabs, blockID)
		switch blockID {
		case activityLanes:
			if len(block.Spans) != 15 || block.Spans[0].ID != "turn-1" {
				t.Fatalf("earliest spans = %+v", block.Spans)
			}
		case progressCaptures:
			if len(block.Series) != 1 || len(block.Series[0].Items) != 15 ||
				block.Series[0].Items[0].Asset != "thumb-1.png" {
				t.Fatalf("earliest captures = %+v", block.Series)
			}
		}
		sendPanelFixtureEvent(t, p, "range", map[string]any{"block": blockID, "first": 16, "last": 30})
		if window := requirePanelWindow(t, view.tree, blockID); window.First != 16 || window.Last != 30 {
			t.Fatalf("%s next window = %+v", blockID, window)
		}
	}
	sendPanelFixtureEvent(t, p, "range", map[string]any{"block": activityLanes, "first": 625, "last": 640})
	window := requirePanelWindow(t, view.tree, activityLanes)
	middle := findSwarmPanelBlock(view.tree.Tabs, activityLanes)
	if window.First != 625 || window.Last != 640 || len(middle.Spans) != 16 || middle.Spans[0].ID != "turn-625" {
		t.Fatalf("middle timeline window = %+v, spans=%+v", window, middle.Spans)
	}
}

func requirePanelWindow(t *testing.T, tree contracts.Panel, id string) contracts.PanelWindow {
	t.Helper()
	wire, err := json.Marshal(tree)
	if err != nil || len(wire) > 256<<10 {
		t.Fatalf("panel tree size = %d, err %v", len(wire), err)
	}
	block := findSwarmPanelBlock(tree.Tabs, id)
	if block == nil || block.Window == nil {
		t.Fatalf("%s did not publish a window", id)
	}
	return *block.Window
}

func testPanelReplayRetirement(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, "UPDATE swarms SET created_at = ? WHERE id = ?", panelFixtureStart.Format(time.RFC3339Nano), id)
	storePanelFixtureActivity(t, c, id, host)
	retiredAt := panelFixtureStart.Add(6*time.Second + 500*time.Millisecond)
	applySQL(t, c.db, "UPDATE members SET retired_at = ? WHERE name = 'retired'", retiredAt.Format(time.RFC3339Nano))
	openActivityView(t, p, c)
	view := selectPanelTab(t, p, "view", activityTab)
	for _, test := range []struct {
		at   time.Time
		live bool
	}{{retiredAt.Add(-time.Millisecond), true}, {retiredAt, false}} {
		sendPanelFixtureEvent(t, p, "replay", map[string]any{"block": activityLanes, "at": test.at.UnixMilli()})
		lanes := findSwarmPanelBlock(view.tree.Tabs, activityLanes).Lanes
		graph := findSwarmPanelBlock(view.tree.Tabs, activityGraph)
		includesRetired := func(node contracts.PanelNode) bool { return node.ID == "retired" }
		hasEdge := slices.ContainsFunc(graph.Edges, func(edge contracts.PanelEdge) bool {
			return edge.From == "api" && edge.To == "retired" && edge.Weight == 1
		})
		if slices.ContainsFunc(lanes, includesRetired) != test.live ||
			slices.ContainsFunc(graph.Nodes, includesRetired) != test.live || hasEdge != test.live {
			t.Fatalf("replay at %v: lanes = %+v, graph = %+v", test.at, lanes, graph)
		}
	}
}

func assertFocusedPanelMessages(t *testing.T, tree contracts.Panel, want ...int64) {
	t.Helper()
	feed := messagesBlock(tree)
	if feed == nil || feed.Window == nil {
		t.Fatalf("messages feed = %+v, want %v", feed, want)
	}
	// A fold row covers consecutive messages, so the view still has each of them.
	var covered []int64
	for i := range feed.Items {
		item := &feed.Items[i]
		if item.Kind == itemFold && item.Last-item.First+1 != int64(item.Count) {
			t.Fatalf("fold row %+v does not cover consecutive messages", item)
		}
		for seq := itemFirst(item); seq <= itemLast(item); seq++ {
			covered = append(covered, seq)
		}
	}
	if !slices.Equal(covered, want) {
		t.Fatalf("messages feed covers %v, want %v", covered, want)
	}
}

func openActivityView(t *testing.T, p *provider, c call) *swarmPanelView {
	t.Helper()
	_, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "view", Session: sdk.PanelSessionContext{ID: c.caller.SessionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	value, ok := p.panelViews.Load("view")
	if !ok {
		t.Fatal("panel view was not registered")
	}
	return value.(*swarmPanelView)
}

func sendPanelFixtureEvent(t *testing.T, p *provider, name string, payload map[string]any) {
	t.Helper()
	event := sdk.PanelEvent{
		Name: name, Updates: &panelTestUpdates{},
		ViewSession: "view", Args: []any{payload},
	}
	if err := p.panelEvent(t.Context(), event); err != nil {
		t.Fatal(err)
	}
}

func TestRunSummary(t *testing.T) {
	t.Parallel()
	t.Run("Should join the turns of a long run and keep the limits of each lane [UT-009]", func(t *testing.T) {
		t.Parallel()
		const minute = int64(60_000)
		var turns []runInterval
		limits := make(map[string][2]int64)
		for i := range 900 {
			lane := fmt.Sprintf("m%02d", i%26)
			from := int64(i) * minute
			turn := runInterval{Lane: lane, From: from, To: from + int64(1+i%7)*minute}
			turns = append(turns, turn)
			bounds, found := limits[lane]
			if !found {
				bounds[0] = turn.From
			}
			limits[lane] = [2]int64{bounds[0], max(bounds[1], turn.To)}
		}
		got := summarizeRun(turns, runIntervalLimit)
		if len(got) > runIntervalLimit {
			t.Fatalf("run summary has %d intervals", len(got))
		}
		shown := make(map[string][2]int64)
		for _, interval := range got {
			bounds, found := shown[interval.Lane]
			if !found {
				bounds[0] = interval.From
			}
			shown[interval.Lane] = [2]int64{bounds[0], max(bounds[1], interval.To)}
		}
		if !maps.Equal(shown, limits) {
			t.Fatalf("limits of the lanes = %v, want %v", shown, limits)
		}
	})
	t.Run("Should show the run only after the first turn [UT-009]", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		shown := func() bool {
			t.Helper()
			r, err := readStatus(t.Context(), c.db, id)
			if err != nil {
				t.Fatal(err)
			}
			if r.run, err = loadRunFacts(t.Context(), c.db, &r, time.Now()); err != nil {
				t.Fatal(err)
			}
			_, run := runBlock(&r, runTimeline)
			if _, split := timeSplitBlock(&r); split && !run {
				t.Fatal("the time split has no run")
			}
			return run
		}
		if shown() {
			t.Fatal("a swarm without a turn has a run block")
		}
		applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
			VALUES (?, 'api', 'first', '2026-12-09T20:00:00Z', '2026-12-09T20:05:00Z')`, id)
		if !shown() {
			t.Fatal("a swarm with a turn has no run block")
		}
	})
	t.Run("Should divide the time of overlapping turns and a wait [UT-009]", func(t *testing.T) {
		t.Parallel()
		got := splitTime(
			[]runInterval{{"a", 0, 100}, {"b", 0, 50}},
			[]runInterval{{"a", 10, 30}, {"a", 20, 40}, {"b", 0, 60}},
			[]runInterval{{"a", 35, 60}},
		)
		if want := (timeSplit{Work: 80, Waiting: 20, Idle: 50}); got != want {
			t.Fatalf("time split = %+v, want %+v", got, want)
		}
	})
}
