package swarm

import (
	"errors"
	"testing"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func memberFocusEvent(seq int64, block, member string, updates sdk.PanelSession) sdk.PanelEvent {
	return sdk.PanelEvent{
		ViewSession: "view", Seq: seq, Name: panelEventFocus, Updates: updates,
		Args: []any{map[string]any{"block": block, "member": member}},
	}
}

func requirePanelEvent(t *testing.T, p *provider, event sdk.PanelEvent) {
	t.Helper()
	if err := p.panelEvent(t.Context(), event); err != nil {
		t.Fatal(err)
	}
}

func testPanelMemberSequence(t *testing.T) {
	t.Parallel()
	p, c, id, _ := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	view := openActivityView(t, p, c)
	updates := &panelTestUpdates{}
	focus := func(seq int64, block, member, want string) {
		t.Helper()
		requirePanelEvent(t, p, memberFocusEvent(seq, block, member, updates))
		if got := view.input.selection.member; got != want {
			t.Fatalf("after %s focus %q at %d got %q, want %q", block, member, seq, got, want)
		}
	}

	focus(2, membersList+"-1", "", "")
	focus(1, membersList, "api", "")
	focus(2, membersList, roleLead, "")
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "view", Seq: 10, Name: panelEventTabSelect, Args: []any{membersTab}, Updates: updates,
	})
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "view", Seq: 9, Name: panelEventFocus, Updates: updates,
		Args: []any{map[string]any{"block": messagesFeed, "newest": true}},
	})
	focus(3, membersList, "api", "api")
	focus(3, membersList+"-1", "", "api")
	focus(8, membersList+"-invalid", roleLead, "api")
	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "view", Seq: 7, Name: panelEventFocus, Updates: updates,
		Args: []any{map[string]any{"block": membersList}},
	})
	focus(5, membersList+"-1", roleLead, roleLead)
	focus(4, membersList, "", roleLead)
	focus(6, membersList, "", "")

	_, err := p.openScopedPanel(t.Context(), c, sdk.PanelOpenRequest{
		ViewSession: "other", Session: sdk.PanelSessionContext{ID: c.caller.SessionID},
	})
	if err != nil {
		t.Fatal(err)
	}
	other := memberFocusEvent(1, membersList, "api", &panelTestUpdates{})
	other.ViewSession = "other"
	requirePanelEvent(t, p, other)
	value, ok := p.panelViews.Load("other")
	if !ok || value.(*swarmPanelView).input.selection.member != "api" || view.input.selection.member != "" {
		t.Fatal("member focus leaked across views or reused another view's sequence")
	}
}

func testPanelMemberHistory(t *testing.T) {
	t.Parallel()
	p, c, _ := newTestSwarm(t)
	previous := startTestSwarm(t, p, c)
	view := openActivityView(t, p, c)
	updates := &panelTestUpdates{}
	requirePanelEvent(t, p, memberFocusEvent(1, membersList, roleLead, updates))
	if _, err := finish(t.Context(), c, finishInput{Summary: "Billing migrated."}); err != nil {
		t.Fatal(err)
	}
	current, err := p.start(t.Context(), c, startInput{RequestID: "next", Objective: "Reconcile receipts"})
	if err != nil {
		t.Fatal(err)
	}
	postLeadReports(t, c)
	requirePanelEvent(t, p, sdk.PanelEvent{ViewSession: "view", Seq: 2, Name: "resync", Updates: updates})
	if view.tree.Header.ID != current.SwarmID {
		t.Fatal("view did not follow the lead to the new Swarm")
	}
	assertLeadReports(t, updates.reset, 1)

	requirePanelEvent(t, p, sdk.PanelEvent{
		ViewSession: "view", Seq: 4, Name: panelEventFilter, Updates: updates,
		Args: []any{panelHistoryFilter, previous.SwarmID},
	})
	requirePanelEvent(t, p, memberFocusEvent(3, membersList, roleLead, updates))
	if view.tree.Header.ID != previous.SwarmID || view.input.selection.member != "" {
		t.Fatal("a late focus replaced the history selection")
	}
	requirePanelEvent(t, p, memberFocusEvent(5, membersList, roleLead, updates))
	if view.input.selection.swarmID != previous.SwarmID || view.input.selection.member != roleLead {
		t.Fatal("a new focus did not target the selected Swarm")
	}
}

func testPanelMemberRecovery(t *testing.T) {
	t.Parallel()
	p, c, host := newTestSwarm(t)
	startTestSwarm(t, p, c)
	postLeadReports(t, c)
	view := openActivityView(t, p, c)
	updates := &panelTestUpdates{}
	view.updates = updates
	host.onList = func(contracts.SessionsListParams) (contracts.SessionsAnnotatedListResult, error) {
		return contracts.SessionsAnnotatedListResult{}, errInterrupted
	}
	err := p.panelEvent(t.Context(), memberFocusEvent(1, membersList, roleLead, updates))
	if !errors.Is(err, errInterrupted) {
		t.Fatalf("render failure = %v", err)
	}
	assertLeadReports(t, view.tree, 1)
	host.onList = nil
	requirePanelEvent(t, p, sdk.PanelEvent{ViewSession: "view", Seq: 2, Name: "resync", Updates: updates})
	assertLeadReports(t, updates.reset, 2)

	updates.patchOnce = errInterrupted
	err = p.panelEvent(t.Context(), memberFocusEvent(4, membersList, "", updates))
	if !errors.Is(err, errInterrupted) || !view.needsReset {
		t.Fatalf("clear patch failure = %v, needs reset = %v", err, view.needsReset)
	}
	assertLeadReports(t, view.tree, 2)
	requirePanelEvent(t, p, memberFocusEvent(3, membersList, roleLead, updates))
	if !view.needsReset {
		t.Fatal("a stale focus published a reset before refresh")
	}
	p.refreshPanelViews(t.Context(), c.workspace, nil)
	assertLeadReports(t, updates.reset, 1)
	assertLeadReports(t, view.tree, 1)
	if view.needsReset {
		t.Fatal("refresh left the view waiting for a full reset")
	}
}

func postLeadReports(t *testing.T, c call) {
	t.Helper()
	requirePost(t, c, postInput{Text: "Invoices reconciled", RequestID: "invoices"})
	requirePost(t, c, postInput{Text: "Receipts reconciled", RequestID: "receipts"})
}

func assertLeadReports(t *testing.T, tree contracts.Panel, want int) {
	t.Helper()
	block := findSwarmPanelBlock(tree.Tabs, membersList)
	if block == nil || len(block.Groups) == 0 || len(block.Groups[0].Rows) == 0 {
		t.Fatal("missing lead roster row")
	}
	lead := &block.Groups[0].Rows[0]
	for i := range lead.Detail {
		detail := &lead.Detail[i]
		if detail.Type == "section" {
			if lead.ID != roleLead || len(detail.Blocks) != want {
				t.Fatalf("got %d recent reports for %q, want %d for lead", len(detail.Blocks), lead.ID, want)
			}
			return
		}
	}
	t.Fatal("missing lead reports")
}
