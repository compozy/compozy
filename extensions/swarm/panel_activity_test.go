package swarm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func testPanelActivityPages(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api", "gone")
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-09T20:00:00Z' WHERE id = ?", id)
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `UPDATE members SET state = 'retired', retired_at = '2026-12-09T20:00:30Z'
		WHERE swarm_id = ? AND name = 'gone'`, id)
	// 25 entries have each time, so the limits of the pages fall between entries with the same time.
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (0) UNION ALL SELECT i+1 FROM n WHERE i < 309)
		INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
		SELECT ?, CASE WHEN i < 5 THEN 'gone' ELSE 'api' END, printf('turn-%03d', i),
			strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:00:01', '+'||(i*2/25)||' seconds'),
			CASE WHEN i < 309 THEN '2026-12-09T20:01:00Z' END FROM n`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (0) UNION ALL SELECT i+1 FROM n WHERE i < 309)
		INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text, headline, mentions_json)
		SELECT ?, i+1, strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:00:01', '+'||(i*2/25)||' seconds'),
			'api', 'member', 'note', 'Text', ?, '["lead"]' FROM n`, id, strings.Repeat("🐝", 120))

	seen := make(map[string]int)
	pages := 0
	for cursor := ""; ; pages++ {
		part := readActivityPart(t, c, panelPartRef(partKindActivity, id), cursor)
		block := part.Blocks[0]
		count := len(block.Spans) + len(block.Marks)
		if count == 0 || count > activityEntryLimit {
			t.Fatalf("page %d has %d entries", pages, count)
		}
		for i := range block.Spans {
			seen["turn "+block.Spans[i].ID]++
		}
		for i := range block.Marks {
			seen["message "+block.Marks[i].Ref]++
		}
		if part.Next == "" {
			gone := slices.IndexFunc(block.Lanes, func(lane contracts.PanelNode) bool { return lane.ID == "gone" })
			if gone < 0 || block.Lanes[gone].Status != laneLeft {
				t.Fatalf("lanes of the oldest page = %+v", block.Lanes)
			}
			break
		}
		if pages == 0 {
			applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
				VALUES (?, 311, '2026-12-09T20:02:00Z', 'lead', 'lead', 'note', 'New')`, id)
			applySQL(t, c.db, `UPDATE turn_spans SET ended_at = '2026-12-09T20:02:00Z'
				WHERE swarm_id = ? AND ended_at IS NULL`, id)
		}
		if pages > 64 {
			t.Fatal("the pages do not end")
		}
		cursor = part.Next
	}
	reported := memberNode(&statusResult{State: stateOpen}, &memberSummary{
		Name: "gone", State: stateRetired, Assignment: &assignment{State: taskFinished},
	})
	if reported.Status != memberFinished {
		t.Fatalf("lane of a member that reported and left = %+v", reported)
	}
	if len(seen) != 620 {
		t.Fatalf("the pages have %d entries, want 620", len(seen))
	}
	for entry, count := range seen {
		if count != 1 {
			t.Fatalf("%s is in %d pages", entry, count)
		}
	}

	result, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", Tab: activityTab,
	})
	if err != nil {
		t.Fatal(err)
	}
	live := findSwarmPanelBlock(result.Tree.Tabs, activityEntries)
	if live == nil || live.Next == "" || len(live.Lanes) != 3 || !slices.ContainsFunc(
		live.Spans, func(span contracts.PanelSpan) bool { return span.Lane == "gone" }) {
		t.Fatalf("the newest entries do not keep the member that left: %+v", live)
	}
}

// The newest entries show the last turns of each member, also when newer messages fill the page.
func testPanelActivityLimit(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-09T20:00:00Z' WHERE id = ?", id)
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at) VALUES
		(?, 'api', 'turn-1', '2026-12-09T20:00:01Z', '2026-12-09T20:00:02Z'),
		(?, 'api', 'turn-2', '2026-12-09T20:00:03Z', '2026-12-09T20:00:04Z')`, id, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 201)
		INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
		SELECT ?, i, strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:01:00', '+'||i||' seconds'),
			'api', 'member', 'note', 'Text' FROM n`, id)

	result, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", Tab: activityTab,
	})
	if err != nil {
		t.Fatal(err)
	}
	live := findSwarmPanelBlock(result.Tree.Tabs, activityEntries)
	if live == nil || live.Next == "" || len(live.Spans) != 2 || len(live.Spans)+len(live.Marks) != activityEntryLimit {
		t.Fatalf("newest entries = %+v, want 2 turns in %d entries and an older page", live, activityEntryLimit)
	}
	turns, messages := make(map[string]bool), make(map[string]int)
	collect := func(block *contracts.PanelBlock) {
		for i := range block.Spans {
			turns[block.Spans[i].ID] = true
		}
		for i := range block.Marks {
			messages[block.Marks[i].Ref]++
		}
	}
	collect(live)
	for next, pages := live.Next, 0; next != ""; pages++ {
		if pages > 8 {
			t.Fatal("the pages do not end")
		}
		part := readActivityPart(t, c, live.Part, next)
		collect(&part.Blocks[0])
		next = part.Next
	}
	if len(turns) != 2 || len(messages) != 201 {
		t.Fatalf("the pages have %d turns and %d messages, want 2 and 201", len(turns), len(messages))
	}
	for ref, count := range messages {
		if count != 1 {
			t.Fatalf("message %s is in %d pages", ref, count)
		}
	}
}

// More members than the limit have two turns. The end of an old turn is in the newest entries.
func testPanelActivityOldTurn(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-09T20:00:00Z' WHERE id = ?", id)
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 50)
		INSERT INTO members (swarm_id, name, kind, state, session_id, retired_at)
		SELECT ?, printf('m%03d', i), 'member', 'retired', printf('sess-%03d', i), '2026-12-09T20:30:00Z' FROM n`, id)
	applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at) VALUES
		(?1, 'lead', 'first', '2026-12-09T20:00:01Z', '2026-12-09T20:00:02Z'),
		(?1, 'lead', 'long', '2026-12-09T20:00:03Z', NULL)`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 50)
		INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at)
		SELECT ?, printf('m%03d', i), printf('turn-%03d-%d', i, j), printf('2026-12-09T20:0%d:00Z', j),
			printf('2026-12-09T20:0%d:30Z', j) FROM n JOIN (SELECT 1 AS j UNION ALL SELECT 2)`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 201)
		INSERT INTO messages (swarm_id, seq, time, author_name, author_kind, kind, text)
		SELECT ?, i, strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:10:00', '+'||i||' seconds'),
			'api', 'member', 'note', 'Text' FROM n`, id)

	end := time.Date(2026, 12, 9, 20, 20, 0, 0, time.UTC)
	for _, want := range []int64{0, end.UnixMilli()} {
		if want != 0 {
			applySQL(t, c.db, "UPDATE turn_spans SET ended_at = ? WHERE swarm_id = ? AND turn_id = 'long'",
				end.Format(time.RFC3339), id)
		}
		result, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
			SessionID: "sess-lead", Tab: activityTab,
		})
		if err != nil {
			t.Fatal(err)
		}
		live := findSwarmPanelBlock(result.Tree.Tabs, activityEntries)
		if live == nil || live.Next == "" || !slices.ContainsFunc(live.Spans, func(span contracts.PanelSpan) bool {
			return span.ID == "long" && span.To == want
		}) {
			t.Fatalf("the newest entries do not have the old turn with the end %d: %+v", want, live)
		}
	}
}

func testPanelActivityCursors(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	requirePost(t, memberCall(c, "api"), postInput{Text: "@lead The schema is ready.", RequestID: "one"})
	requirePost(t, memberCall(c, "api"), postInput{Text: "@lead The routes are ready.", RequestID: "two"})
	newest := number(t, c.db, "SELECT MAX(seq) FROM messages WHERE swarm_id = ?", id)
	last := strconv.Itoa(newest)
	oldest := number(t, c.db, "SELECT MIN(seq) FROM messages WHERE swarm_id = ? AND author_kind <> 'system'", id)
	entries := readActivityPart(t, c, panelPartRef(partKindActivity, id), "").Blocks[0]
	first := activityKey{at: entries.Marks[0].At, kind: activityMessage, id: fmt.Sprintf("%012d", oldest)}
	for _, part := range []struct{ kind, cursor string }{
		{partKindActivity, "-1:1:x"},
		{partKindActivity, "1:1:000000000001"},
		{partKindActivity, first.cursor()},
		{partKindPairs, "999:1"},
		{partKindPairs, last + ":1"},
		{partKindTalk, ""},
		{partKindTalk + ":api:lead", "0"},
		{partKindTalk + ":api:lead", "x"},
		{partKindTalk + ":api:lead", "999"},
		{partKindTalk + ":api:lead", last},
		{partKindTalk + ":api:lead", strconv.Itoa(newest - 2)},
		{partKindTalk + ":api:nobody", ""},
	} {
		kind, pair, _ := strings.Cut(part.kind, ":")
		ref := panelPartRef(kind, id)
		if pair != "" {
			ref += ":" + pair
		}
		_, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
			SessionID: "sess-lead", Part: ref, Cursor: part.cursor,
		})
		wantCode(t, err, "invalid_input")
	}
}

func readActivityPart(t *testing.T, c call, ref, cursor string) contracts.PanelPart {
	t.Helper()
	result, err := panelRead(t.Context(), operatorCall(c, "sess-lead"), panelReadInput{
		SessionID: "sess-lead", Part: ref, Cursor: cursor,
	})
	if err != nil {
		t.Fatalf("read part %q at %q: %v", ref, cursor, err)
	}
	part := *result.Tree.Part
	wire, err := json.Marshal(part)
	if err != nil || len(wire) > panelPartBudget || len(part.Blocks) != 1 {
		t.Fatalf("part %q at %q uses %d bytes in %d blocks: %v", ref, cursor, len(wire), len(part.Blocks), err)
	}
	return part
}

// talkNumbers reads all pages of a pair and returns the message numbers, oldest first.
func talkNumbers(t *testing.T, c call, ref string) []int64 {
	t.Helper()
	var numbers []int64
	for cursor, pages := "", 0; ; pages++ {
		part := readActivityPart(t, c, ref, cursor)
		page := make([]int64, 0, len(part.Blocks[0].Items))
		for i := range part.Blocks[0].Items {
			page = append(page, *part.Blocks[0].Items[i].Number)
		}
		numbers = append(page, numbers...)
		if part.Next == "" {
			return numbers
		}
		if pages > 8 {
			t.Fatal("the pages of the pair do not end")
		}
		cursor = part.Next
	}
}

// The first 128 pairs have 7 messages, the next 11 pairs have 6, and the last pair has 5 in two directions.
func testPanelPairPages(t *testing.T) {
	t.Parallel()
	p, c, id, _ := reconciliationFixture(t)
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 140)
		INSERT INTO members (swarm_id, name, kind, state, session_id)
		SELECT ?, printf('m%03d', i), 'member', 'live', printf('sess-%03d', i) FROM n`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 139),
		w(j) AS (VALUES (1) UNION ALL SELECT j+1 FROM w WHERE j < 7)
		INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
		SELECT ?, ROW_NUMBER() OVER (ORDER BY i, j), printf('m%03d', i), 'member', 'note', 'Text', '["lead"]'
		FROM n JOIN w ON j < 7 OR i <= 128`, id)
	last := number(t, c.db, "SELECT MAX(seq) FROM messages WHERE swarm_id = ?", id)
	for i := range 5 {
		author, reader := "m140", roleLead
		if i > 2 {
			author, reader = reader, author
		}
		applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
			VALUES (?, ?, ?, 'member', 'note', 'Text', ?)`, id, last+1+i, author, string(panelJSON([]string{reader})))
	}
	view := openActivityView(t, p, c)
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "view", Seq: 1, Name: panelEventTabSelect, Args: []any{activityTab}, Updates: &panelTestUpdates{},
	})
	graph := findSwarmPanelBlock(view.tree.Tabs, activityGraph)
	if graph == nil || graph.Next == "" || len(graph.Edges) != activityPairLimit || graph.Edges[0].From != "m001" ||
		graph.Edges[0].Weight != 7 || graph.Edges[127].From != "m128" {
		t.Fatalf("graph = %+v", graph)
	}

	ref := panelPartRef(partKindPairs, id)
	weights := make(map[string]float64)
	talks := make(map[string]string)
	for cursor, page := "", 0; ; page++ {
		part := readActivityPart(t, c, ref, cursor)
		for _, edge := range part.Blocks[0].Edges {
			name, direction := edge.From, "to lead"
			if name == roleLead {
				name, direction = edge.To, "from lead"
			}
			key := name + " " + direction
			if weights[key] != 0 {
				t.Fatalf("pair %s is in two pages", key)
			}
			weights[key] = edge.Weight
			talks[key] = edge.Part
		}
		if part.Next == "" {
			break
		}
		if page == 0 {
			// A message of a light pair moves it before the end of the first page.
			applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i < 200)
				INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
				SELECT ?, ? + i, 'm139', 'member', 'note', 'Text', '["lead"]' FROM n`, id, last+5)
		}
		cursor = part.Next
	}
	if len(weights) != 141 || weights["m140 to lead"] != 3 || weights["m140 from lead"] != 2 ||
		weights["m139 to lead"] != 6 {
		t.Fatalf("pairs of the table = %d, %v", len(weights), weights)
	}
	if talks["m140 to lead"] == "" || talks["m140 to lead"] != talks["m140 from lead"] {
		t.Fatalf("the directions of one pair have the parts %q and %q", talks["m140 to lead"], talks["m140 from lead"])
	}
	if both := talkNumbers(t, c, talks["m140 to lead"]); len(both) != 5 {
		t.Fatalf("messages of the pair with two directions = %v", both)
	}
	// 206 messages are more than one page. Each message is in one page, from the newest page to the oldest.
	if all := talkNumbers(t, c, talks["m139 to lead"]); len(all) != 206 || !slices.IsSorted(all) ||
		len(slices.Compact(all)) != 206 {
		t.Fatalf("messages of the pair with more than one page = %v", all)
	}

	sendPanelFixtureEvent(t, p, panelEventFocus, map[string]any{
		"swarm_id": id, "block": activityGraph, "edge": map[string]any{"from": roleLead, "to": "m135"},
	})
	talk := findSwarmPanelBlock(view.tree.Tabs, activityGraph).Blocks
	if len(talk) != 1 || talk[0].Title != "Messages between lead and m135" || talk[0].Window.Total != 6 {
		t.Fatalf("talk of pair 135 = %+v", talk)
	}
	sendPanelFixtureEvent(t, p, panelEventFocus, map[string]any{
		"swarm_id": id, "block": activityGraph, "edge": map[string]any{"from": "m001", "to": "m002"},
	})
	if view.input.selection.edge.To != "m135" {
		t.Fatalf("a pair without messages opened: %+v", view.input.selection.edge)
	}
}

func testPanelTurnTokens(t *testing.T) {
	t.Parallel()
	p, c, id, host := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, "UPDATE swarms SET created_at = '2026-12-09T20:00:00.000Z' WHERE id = ?", id)
	applySQL(t, c.db, `UPDATE messages SET time = '2026-12-09T20:00:00.000Z' WHERE swarm_id = ?`, id)
	applySQL(t, c.db, "UPDATE members SET brief_seq = 1 WHERE swarm_id = ? AND name = 'api'", id)
	applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at, end_reason) VALUES
		(?1, 'lead', 'before', '2026-12-09T19:00:00Z', '2026-12-09T19:30:00Z', 'done'),
		(?1, 'lead', 'same', '2026-12-09T20:01:00Z', '2026-12-09T20:05:00Z', 'done'),
		(?1, 'api', 'same', '2026-12-09T20:02:00Z', '2026-12-09T20:05:00Z', 'done'),
		(?1, 'api', 'zero', '2026-12-09T20:05:00Z', '2026-12-09T20:06:00Z', 'done'),
		(?1, 'api', 'broken', '2026-12-09T20:06:00Z', '2026-12-09T20:07:00Z', 'error')`, id)

	reported := map[string]int64{"sess-lead same": 10, "sess-api same": 20, "sess-api zero": 0, "sess-api one": 30}
	failed := true
	var asked []string
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return method == sdk.HostAPIMethodSessionsEvents, nil
		}
		asked = nil
		result := out.(*contracts.SessionsUsageSummaryResult)
		for _, turns := range in.(contracts.SessionsUsageSummaryParams).Turns {
			for _, turn := range turns.TurnIDs {
				key := turns.SessionID + " " + turn
				asked = append(asked, key)
				if tokens, ok := reported[key]; ok {
					result.Turns = append(result.Turns, contracts.SessionTurnUsage{
						SessionID: turns.SessionID, TurnID: turn, TotalTokens: tokens,
					})
				}
			}
		}
		if failed {
			return true, errInterrupted
		}
		result.Complete = true
		result.Sessions = []contracts.SessionUsageRow{
			{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(15))}},
			{SessionID: "sess-api", Usage: contracts.SessionUsage{TotalTokens: new(int64(50))}},
		}
		return true, nil
	}
	// The session change of an open turn has the model, and the next turn has another one.
	for i, model := range []string{"model-a", "model-b"} {
		turn := []string{"one", "two"}[i]
		applySQL(t, c.db, `INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at)
			VALUES (?, 'api', ?, ?)`, id, turn, fmt.Sprintf("2026-12-09T20:1%d:00Z", i))
		row := snapshot(id, "sess-api", roleMember, "api", "working")
		row.Turn = &contracts.ExtensionSessionTurn{ID: turn, State: turnStateRunning}
		row.Runtime = contracts.SessionRuntimePayload{
			Effective: &contracts.RuntimeSelectionPayload{Provider: "provider", Model: model},
		}
		if err := reconcileMember(t.Context(), c, id, memberCheck{
			name: "api", state: stateLive, sessionID: "sess-api",
		}, row); err != nil {
			t.Fatal(err)
		}
		applySQL(t, c.db, `UPDATE turn_spans SET ended_at = ? WHERE swarm_id = ? AND turn_id = ?`,
			fmt.Sprintf("2026-12-09T20:1%d:30Z", i), id, turn)
	}

	if _, err := readSwarmUsage(t.Context(), c, id); err == nil {
		t.Fatal("the failed usage read had no error")
	}
	if number(t, c.db, "SELECT COUNT(*) FROM turn_spans WHERE total_tokens IS NOT NULL") != 0 {
		t.Fatal("a failed usage read stored tokens")
	}
	failed = false
	if _, err := readSwarmUsage(t.Context(), c, id); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(asked, "sess-lead before") || !slices.Contains(asked, "sess-api broken") {
		t.Fatalf("turns of the usage read = %v", asked)
	}
	for turn, want := range map[string]int{"lead same": 10, "api same": 20, "api zero": 0, "api one": 30} {
		member, turnID, _ := strings.Cut(turn, " ")
		if got := number(t, c.db, `SELECT COALESCE(total_tokens, -1) FROM turn_spans
			WHERE swarm_id = ? AND member_name = ? AND turn_id = ?`, id, member, turnID); got != want {
			t.Fatalf("tokens of %s = %d, want %d", turn, got, want)
		}
	}
	if _, err := readSwarmUsage(t.Context(), c, id); err != nil {
		t.Fatal(err)
	}
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"sess-api broken", "sess-api two"}) {
		t.Fatalf("a later read asked for %v", asked)
	}

	openActivityView(t, p, c)
	view := selectPanelTab(t, p, "view", activityTab)
	entries := findSwarmPanelBlock(view.tree.Tabs, activityEntries)
	for turn, model := range map[string]string{"one": "model-a", "two": "model-b", "zero": ""} {
		if !slices.ContainsFunc(entries.Spans, func(span contracts.PanelSpan) bool {
			return span.ID == turn && span.Model == model && (span.Tokens == nil) == (turn == "two")
		}) {
			t.Fatalf("turn %s with model %q is not in %+v", turn, model, entries.Spans)
		}
	}
	var rows []string
	for _, row := range findSwarmPanelBlock(view.tree.Tabs, activityTokens).Groups[0].Rows {
		if want := panelPartRef(partKindMember, id, row.Title); row.Part != want {
			t.Fatalf("the token row of %s opens %q, want %q", row.Title, row.Part, want)
		}
		rows = append(rows, fmt.Sprintf("%s %s %d", row.Title, row.Subtitle, *row.Tokens))
	}
	if want := []string{
		"api model-a 30", "api Unknown model 20", "lead Unknown model 10", "lead Not assigned to a turn 5",
	}; !slices.Equal(rows, want) {
		t.Fatalf("token rows = %q, want %q", rows, want)
	}
}

// deadlineHost never answers the usage requests that it holds, so each one ends at its own time limit.
type deadlineHost struct {
	*testHost
	hold func(asked []string) bool
}

func (h *deadlineHost) Request(ctx context.Context, method sdk.HostAPIMethod, params, result any) error {
	if usage, ok := params.(contracts.SessionsUsageSummaryParams); ok && h.hold(askedTurns(usage)) {
		<-ctx.Done()
		return ctx.Err()
	}
	return h.testHost.Request(ctx, method, params, result)
}

func askedTurns(params contracts.SessionsUsageSummaryParams) (asked []string) {
	for _, turns := range params.Turns {
		asked = append(asked, turns.TurnIDs...)
	}
	return asked
}

func testOldTurnTokens(t *testing.T) {
	t.Parallel()
	for _, state := range []string{stateOpen, stateFinished} {
		p, c, id, host := reconciliationFixture(t)
		setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "working"))
		applySQL(t, c.db, `UPDATE swarms SET created_at = '2026-12-09T20:00:00.000Z', limit_spend_tokens = 15
			WHERE id = ?`, id)
		applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (0) UNION ALL SELECT i+1 FROM n WHERE i < 200)
			INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at, end_reason)
			SELECT ?, 'lead', printf('turn-%03d', i), '2026-12-09T20:00:00Z',
				strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:01:00', '+'||i||' seconds'), 'done' FROM n`, id)
		if state == stateFinished {
			applySQL(t, c.db, `UPDATE swarms SET state = 'finished', finished_at = '2026-12-09T21:00:00.000Z'
				WHERE id = ?`, id)
		}
		holdOlder := true
		c.host = &deadlineHost{testHost: host, hold: func(asked []string) bool {
			return holdOlder && slices.Contains(asked, "turn-000")
		}}
		c.db.options.olderTurnsTimeout = 20 * time.Millisecond
		host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
			if method != sdk.HostAPIMethodSessionsUsageSummary {
				return false, nil
			}
			asked := askedTurns(in.(contracts.SessionsUsageSummaryParams))
			if len(asked) > usageTurnLimit {
				t.Errorf("one call of the %s swarm has %d turns", state, len(asked))
			}
			result := out.(*contracts.SessionsUsageSummaryResult)
			result.Complete = true
			result.Sessions = []contracts.SessionUsageRow{
				{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(15))}},
			}
			if slices.Contains(asked, "turn-000") {
				result.Turns = []contracts.SessionTurnUsage{
					{SessionID: "sess-lead", TurnID: "turn-000", TotalTokens: 15},
				}
			}
			return true, nil
		}
		check := func(at time.Time) {
			if state == stateFinished {
				if err := backfillFinishedUsage(t.Context(), c, at); err != nil {
					t.Fatal(err)
				}
				return
			}
			// The first answer reaches the limit. A later page without an answer must not prevent the pause.
			requireReconciliation(t, p, c, time.Now())
			assertReconcileState(t, c.db, id, statePaused)
		}
		at := time.Unix(500, 0)
		check(at)
		if number(t, c.db, "SELECT usage_finalized FROM swarms WHERE id = ?", id) != 0 {
			t.Fatal("a failed page of turns ended the checks of the usage")
		}
		if number(t, c.db, "SELECT usage_snapshot ->> '$.total_tokens' FROM swarms WHERE id = ?", id) != 15 {
			t.Fatalf("the %s swarm lost its known total", state)
		}
		holdOlder = false
		c.db.options.olderTurnsTimeout = defaultRuntimeOptions().olderTurnsTimeout
		check(at.Add(usageRetryCap))
		if number(t, c.db, "SELECT COALESCE(SUM(total_tokens), 0) FROM turn_spans WHERE swarm_id = ?", id) != 15 {
			t.Fatalf("the oldest turn of the %s swarm has no tokens", state)
		}
	}
}

// The host answers one page of old turns in each check, and then the time limit ends the check.
func testOldTurnReads(t *testing.T) {
	t.Parallel()
	_, c, id, host := reconciliationFixture(t)
	applySQL(t, c.db, `UPDATE swarms SET created_at = '2026-12-09T20:00:00.000Z', state = 'finished',
		finished_at = '2026-12-09T21:00:00.000Z' WHERE id = ?`, id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (0) UNION ALL SELECT i+1 FROM n WHERE i < 600)
		INSERT INTO turn_spans (swarm_id, member_name, turn_id, started_at, ended_at, end_reason)
		SELECT ?, 'lead', printf('turn-%03d', i), '2026-12-09T20:00:00Z',
			strftime('%Y-%m-%dT%H:%M:%SZ', '2026-12-09 20:01:00', '+'||i||' seconds'), 'done' FROM n`, id)
	var answered []string
	pages := 0
	c.host = &deadlineHost{testHost: host, hold: func(asked []string) bool {
		if asked[0] == "turn-600" {
			pages = 0
			return false
		}
		if pages++; pages > 1 {
			return true
		}
		answered = append(answered, asked[0])
		return false
	}}
	host.onRequest = func(method sdk.HostAPIMethod, in, out any) (bool, error) {
		if method != sdk.HostAPIMethodSessionsUsageSummary {
			return false, nil
		}
		result := out.(*contracts.SessionsUsageSummaryResult)
		result.Complete = true
		result.Sessions = []contracts.SessionUsageRow{
			{SessionID: "sess-lead", Usage: contracts.SessionUsage{TotalTokens: new(int64(15))}},
		}
		if slices.Contains(askedTurns(in.(contracts.SessionsUsageSummaryParams)), "turn-000") {
			result.Turns = []contracts.SessionTurnUsage{{SessionID: "sess-lead", TurnID: "turn-000", TotalTokens: 15}}
		}
		return true, nil
	}
	c.db.options.olderTurnsTimeout = 500 * time.Millisecond
	at := time.Unix(500, 0)
	check := func(finalized int) {
		t.Helper()
		if err := backfillFinishedUsage(t.Context(), c, at); err != nil {
			t.Fatal(err)
		}
		at = at.Add(usageRetryCap)
		if got := number(t, c.db, "SELECT usage_finalized FROM swarms WHERE id = ?", id); got != finalized {
			t.Fatalf("usage_finalized = %d after the pages %v, want %d", got, answered, finalized)
		}
	}
	check(0)
	check(0)
	check(1)
	if number(t, c.db, "SELECT COALESCE(SUM(total_tokens), 0) FROM turn_spans WHERE swarm_id = ?", id) != 15 {
		t.Fatal("the oldest turn has no tokens")
	}
	applySQL(t, c.db, "UPDATE swarms SET usage_finalized = 0 WHERE id = ?", id)
	check(0)
	if want := []string{"turn-400", "turn-200", "turn-000", "turn-400"}; !slices.Equal(answered, want) {
		t.Fatalf("first turns of the answered pages = %v, want %v", answered, want)
	}
}
