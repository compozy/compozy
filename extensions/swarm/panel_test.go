package swarm

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

// The Swarm provider owns projections from its SQLite roster and the Host API catalog.
func TestSwarmPanel(t *testing.T) {
	t.Parallel()
	t.Run("Should agree on operator attention across read, open, status and badge [UT-053]", testPanelAttention)
	t.Run("Should select earlier swarms as read-only history [UT-067]", testPanelHistory)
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

	in := panelReadInput{PanelReadRequest: sdk.PanelReadRequest{SessionID: lead.ID}}
	c.sessionID, c.caller = lead.ID, sdk.ToolCaller{Kind: "daemon"}
	source, err := panelRead(t.Context(), c, in)
	if err != nil {
		t.Fatal(err)
	}
	open, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "view", Session: sdk.PanelSessionContext{ID: lead.ID},
	})
	if err != nil || !reflect.DeepEqual(source.Tree, &open) {
		t.Fatalf("open and read differ: open = %+v, read = %+v, error = %v", open, source.Tree, err)
	}
	status, err := status(t.Context(), c, statusInput{SwarmID: id})
	if err != nil {
		t.Fatal(err)
	}
	assertPanelAttention(t, open, status, badges[lead.ID])
}

func assertPanelAttention(t *testing.T, tree contracts.Panel, status statusResult, badge contracts.PanelsBadgeParams) {
	t.Helper()
	metrics := tree.Header.Metrics
	index := slices.IndexFunc(metrics, func(metric contracts.PanelMetric) bool { return metric.Label == "Needs you" })
	if index < 0 || string(metrics[index].Value) != "2" || status.Counts.NeedsOperator != 2 ||
		badge.Count != 2 || badge.Tone != "attention" || !badge.OpenOnce {
		t.Fatalf("metrics = %+v; status = %+v; badge = %+v", metrics, status.Counts, badge)
	}
	tab := tree.Tabs[0]
	attention := tab.Blocks[0]
	if tab.Badge == nil || *tab.Badge != 2 || attention.Type != "attention" ||
		!slices.Equal(attention.Sessions, []string{"sess-api"}) ||
		len(attention.Items) != 1 || attention.Items[0].ID != "add-bad" {
		t.Fatalf("Overview = %+v; attention = %+v", tab, attention)
	}
}

func testPanelHistory(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	old := startTestSwarm(t, p, c)
	operator := c
	operator.caller, operator.subject = sdk.ToolCaller{Kind: "human"}, c.caller.SessionID
	in := panelReadInput{PanelReadRequest: sdk.PanelReadRequest{SessionID: c.caller.SessionID}}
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
