package swarm

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/panel"
)

func testPanelWaits(t *testing.T) {
	t.Parallel()
	_, c, id, _ := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id, group_name) VALUES
		(?1,'qa','member','live','sess-qa','checks'), (?1,'docs','member','live','sess-docs','')`, id)
	applySQL(t, c.db, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state,
		request_id, limit_live_members, helpers_enabled, stall_minutes)
		SELECT 'other', workspace_id, lead_session_id, objective, title, 'finished', 'history', 4, 1, 5
		FROM swarms WHERE id = ?`, id)
	const at = "2026-12-11T13:30:00.000Z"
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text, time, mentions_json)
		VALUES (?1,11,'member','api','blocked','@docs older',?2,'["lead","docs"]'),
			(?1,12,'member','api','blocked','@checks verify @qa',?2,'["lead","qa"]'),
			(?1,13,'member','qa','blocked','@api receipt',?2,'["lead","api"]'),
			(?1,14,'member','docs','blocked','@api schema',?2,'["lead","api"]'),
			(?1,15,'member','api','note','Retrying', '2026-12-11T13:32:00.000Z','[]'),
			('other',12,'member','api','blocked','@lead elsewhere',?2,'["lead"]'),
			('other',16,'member','api','blocked','@lead later',?2,'["lead"]')`, id, at)

	rows := panelWaitRows(t, c, id)
	if len(rows) != 3 || rows[0].ID != "waiting-api" || rows[0].SessionID != "sess-api" {
		t.Fatalf("wait rows = %+v", rows)
	}
	evidence := rows[0].Detail
	if len(evidence) != 4 || evidence[0].ID != "wait-targets-api" ||
		!slices.Equal(waitNames(&evidence[0]), []string{"qa"}) ||
		evidence[1].ID != "wait-report-api" || len(evidence[1].Spans) != 2 ||
		evidence[1].Spans[0].Type != panelSpanTab || evidence[1].Spans[0].ID != messagesTab ||
		evidence[1].Spans[0].Ref != "12" || strings.TrimSpace(evidence[1].Spans[1].Text) != "@checks verify @qa" ||
		evidence[2].ID != "wait-time-api" || evidence[2].Text != at {
		t.Fatalf("report evidence = %+v", evidence)
	}
	for _, row := range rows[:2] {
		if len(row.Detail) != 4 || row.Detail[3].ID != "wait-cycle-"+row.Title ||
			!slices.Equal(waitNames(&row.Detail[3]), []string{"api", "qa"}) {
			t.Fatalf("missing mutual reports for %s: %+v", row.Title, row.Detail)
		}
	}
	if len(rows[2].Detail) != 3 || !slices.Equal(waitNames(&rows[2].Detail[0]), []string{"api"}) {
		t.Fatalf("outside reporter joined the cycle: %+v", rows[2])
	}
	assertWaitLifecycle(t, c, id)
}

func waitNames(block *contracts.PanelBlock) []string {
	var names []string
	for _, span := range block.Spans {
		if span.Type == panelSpanMention {
			names = append(names, span.Name)
		}
	}
	return names
}

func panelWaitRows(t *testing.T, c call, id string) []contracts.PanelRow {
	t.Helper()
	status, err := readStatus(t.Context(), c.db, id)
	if err != nil {
		t.Fatal(err)
	}
	blocks := panelOverview(&status, operatorAttention(&status))
	for i := range blocks {
		block := &blocks[i]
		if block.ID == waitingChainID && len(block.Groups) == 1 {
			return block.Groups[0].Rows
		}
	}
	return nil
}

func assertWaitLifecycle(t *testing.T, c call, id string) {
	t.Helper()
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text)
		VALUES (?1,16,'member','api','done','Fixed')`, id)
	applySQL(t, c.db, `UPDATE members SET done_summary_seq = 16, assignment_state = 'open'
		WHERE swarm_id = ? AND name = 'api'`, id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused' WHERE id = ?", id)
	if rows := panelWaitRows(t, c, id); len(rows) != 2 || rows[0].Title != "qa" || len(rows[0].Detail) != 3 {
		t.Fatalf("reopened assignment revived an old cycle: %+v", rows)
	}
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text)
		VALUES (?,17,'member','qa','blocked','Waiting for access')`, id)
	if rows := panelWaitRows(t, c, id); len(rows) != 1 || rows[0].Title != "docs" {
		t.Fatalf("superseded wait remained: %+v", rows)
	}
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ? AND name = 'api'", id)
	if rows := panelWaitRows(t, c, id); len(rows) != 0 {
		t.Fatalf("retired target remained: %+v", rows)
	}
}

func testPanelWaitBudget(t *testing.T) {
	t.Parallel()
	r := statusResult{State: stateOpen, Members: []memberSummary{
		{Name: "qa", State: stateLive, BlockedOn: []string{"api"}, blockedSeq: 18,
			blockedAt: "2026-12-11T13:30:00Z", blockedText: "@api " + strings.Repeat("日", 100)},
	}}
	tree := panel.New(panel.Tabs(panel.Tab(overviewTab, "Overview", panelOverview(&r, swarmAttention{})...),
		panel.Tab(progressTab, "Progress", panel.Text(contracts.PanelBlock{Text: "Capture"}))))
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	reduced, err := limitSwarmPanel(tree, len(raw)-1, overviewTab, "en")
	if err != nil {
		t.Fatal(err)
	}
	wait := findSwarmPanelBlock(reduced.Tabs, waitingChainID)
	if wait == nil || len(wait.Groups) != 1 || len(wait.Groups[0].Rows) != 1 ||
		len(wait.Groups[0].Rows[0].Detail) != 0 || wait.Groups[0].Rows[0].Subtitle != "waits on api" ||
		panelTabWasReduced(reduced, progressTab) {
		t.Fatalf("reduced tree = %+v", reduced)
	}
	original := findSwarmPanelBlock(tree.Tabs, waitingChainID)
	if original == nil || len(original.Groups[0].Rows[0].Detail) != 3 {
		t.Fatal("budget reduction changed the original evidence")
	}
	excerpt := original.Groups[0].Rows[0].Detail[1].Spans[1].Text
	if !utf8.ValidString(excerpt) || len(strings.TrimSpace(excerpt)) > 160 {
		t.Fatalf("invalid or unbounded excerpt: %q", excerpt)
	}
	r.State = stateFinished
	if rows := waitingChain(&r); len(rows) != 0 {
		t.Fatalf("finished swarm still reports current waits: %+v", rows)
	}
}
