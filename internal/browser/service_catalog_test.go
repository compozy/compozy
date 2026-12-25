package browser

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestBrowserCatalogStream(t *testing.T) {
	t.Parallel()
	a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p", WorkspaceID: "ws", IsOperator: true}
	change := CatalogEvent{Kind: "upserted", ProfileID: "p", WorkspaceID: "ws", TabID: "tab"}
	t.Run("Should remove the attaching view when the caller cancels a new tab", func(t *testing.T) {
		t.Parallel()
		m, op, desktop, _ := runtimeService(t)
		events, err := m.CatalogStream(t.Context(), op, CatalogRequest{WorkspaceID: op.WorkspaceID})
		requireOK(t, err)
		<-events
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var preview TabSnapshot
		desktop.onAttach = func(work context.Context, tab DesktopTab) {
			var getErr error
			preview, getErr = m.Get(work, op, tab.ID)
			requireOK(t, getErr)
			cancel()
		}
		_, err = m.Open(ctx, op, OpenRequest{Runtime: RuntimeDesktop, URL: firstVisitURL})
		if !errors.Is(err, context.Canceled) || preview.State != "attaching" || preview.TabID == "" {
			t.Fatalf("Preview = %+v, open error = %v", preview, err)
		}
		if len(events) != 1 {
			t.Fatalf("Expected one immediate removal, got %d changes", len(events))
		}
		event := <-events
		if event.Kind != catalogRemoved || event.TabID != preview.TabID ||
			event.HomeSessionID != preview.HomeSessionID {
			t.Fatalf("Change after cancellation = %+v", event)
		}
		_, err = m.Get(t.Context(), op, event.TabID)
		requireCode(t, err, ErrorCodeTabNotFound)
	})
	t.Run("Should update only tabs that show a renamed creator or active agent", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			m := NewService(&ServiceConfig{})
			tab := m.newLiveTab(a, change.TabID, OpenRequest{})
			tab.ready, tab.opening = true, false
			tab.control = NewSessionControl(&servicePage{})
			defer tab.control.Close()
			tab.agents = map[string]*agentActivity{"worker": {waits: 1}}
			m.tabs[tab.id] = tab
			for _, creator := range []string{"author", "other"} {
				m.dormant[creator] = dormantTab{
					profile: a.ProfileID, workspace: a.WorkspaceID,
					request: OpenRequest{
						origin:    TabOrigin{CreatorKind: ActorAgent, SessionID: creator},
						placement: tabPlacement{home: "author"},
					},
				}
			}
			events, err := m.CatalogStream(ctx, a, CatalogRequest{WorkspaceID: a.WorkspaceID})
			requireOK(t, err)
			<-events
			m.SessionNamesChanged(ctx, actorScope(a), map[string]bool{"author": true, "worker": true})
			time.Sleep(catalogMergeWindow)
			synctest.Wait()
			if len(events) != 2 {
				t.Fatalf("Expected only the creator and waiting agent updates, got %d events", len(events))
			}
			requireTabUpserts(ctx, t, events, "author", tab.id)
		})
	})
	t.Run("Should announce only the first input request and the last dismissal on a hidden tab", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		m := NewService(&ServiceConfig{})
		agent := Actor{Kind: ActorAgent, ID: "agent", ProfileID: a.ProfileID, WorkspaceID: a.WorkspaceID}
		tab := m.newLiveTab(agent, change.TabID, OpenRequest{URL: blankURL, BrowserProfile: profileIncognito})
		tab.ready, tab.opening = true, false
		tab.info.HomeSessionID = "home"
		tab.driver = &servicePage{}
		tab.control = NewSessionControl(tab.driver)
		tab.hub = tab.newHub()
		m.tabs[tab.id] = tab
		events, err := m.CatalogStream(ctx, a, CatalogRequest{WorkspaceID: a.WorkspaceID})
		requireOK(t, err)
		<-events
		check := func(waiting bool, count int) {
			t.Helper()
			if len(events) != count {
				t.Fatalf("Got %d catalog events for waiting=%t, want %d", len(events), waiting, count)
			}
			if count != 0 {
				if event := <-events; event.Kind != change.Kind || event.TabID != tab.id ||
					event.HomeSessionID != "home" {
					t.Fatalf("Unexpected input update: %+v", event)
				}
			}
			page, err := m.List(ctx, a, ListRequest{})
			requireOK(t, err)
			if len(page.Tabs) != 1 ||
				(page.Tabs[0].PendingDialog != nil || len(page.Tabs[0].PendingFileChoosers) != 0) != waiting {
				t.Fatalf("Expected waiting=%t, got %+v", waiting, page.Tabs)
			}
		}
		emit := func(method, params string) {
			t.Helper()
			requireOK(t, tab.handle(ctx, &m.cfg, CDPEvent{Method: method, Params: []byte(params)}))
		}
		choose := func() {
			t.Helper()
			emit("Page.fileChooserOpened", `{"frameId":"child","backendNodeId":42}`)
		}

		setPageAlert(t, tab, true)
		check(true, 1)
		setPageAlert(t, tab, false)
		check(false, 1)
		choose()
		check(true, 1)
		previous := tab.media.chooser
		choose()
		check(true, 0)
		if tab.consumeChooser(previous) {
			t.Fatal("A late upload consumed the next chooser.")
		}
		check(true, 0)
		if !tab.consumeChooser(tab.media.chooser) {
			t.Fatal("The current chooser was unavailable.")
		}
		check(false, 1)
		setPageAlert(t, tab, true)
		check(true, 1)
		choose()
		check(true, 0)
		setPageAlert(t, tab, false)
		check(true, 0)
		emit(cdpFrameDetached, `{"frameId":"child"}`)
		check(false, 1)
		choose()
		check(true, 1)
		setPageAlert(t, tab, true)
		check(true, 0)
		emit(cdpPageFrameNavigated, `{"frame":{"id":"main","url":"about:blank"}}`)
		check(false, 1)
		setPageAlert(t, tab, false)
		check(false, 0)
		emit("Fetch.authRequired", `{"requestId":"auth"}`)
		check(true, 1)
		pending := tab.snapshot().PendingDialog
		requireCode(t, tab.answerDialog(ctx, a, 0, DialogAnswer{}), ErrorCodeStaleRef)
		check(true, 0)
		requireOK(
			t,
			tab.answerDialog(ctx, a, 0, DialogAnswer{DialogID: pending.DialogID, DocumentGen: pending.DocumentGen}),
		)
		check(false, 1)
		choose()
		check(true, 1)
		requireOK(t, m.closeTab(ctx, tab, CloseByUser))
		if len(events) != 1 || (<-events).Kind != catalogRemoved {
			t.Fatal("Closing a tab with a pending chooser must publish only the removal.")
		}
	})
	t.Run("Should preserve each move and removal while merging repeated updates", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			m := NewService(&ServiceConfig{})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			events, err := m.CatalogStream(ctx, a, CatalogRequest{WorkspaceID: "ws"})
			if err != nil {
				t.Fatal(err)
			}
			ready := <-events
			if ready.Kind != "ready" || ready.Cursor != m.catalogCursor() || ready.EventID == "" {
				t.Fatal(ready)
			}
			m.publishCatalog(change)
			m.publishCatalog(change)
			time.Sleep(249 * time.Millisecond)
			if len(events) != 0 {
				t.Fatal("early update")
			}
			time.Sleep(time.Millisecond)
			synctest.Wait()
			if got := <-events; got.Cursor.Seq != 1 || got.Kind != change.Kind {
				t.Fatal(got)
			}
			m.publishCatalog(change)
			m.publishCatalog(change)
			move := change
			move.HomeSessionID = "home"
			m.publishCatalogMove(move)
			move.PreviousHomeSessionID, move.HomeSessionID = "home", ""
			m.publishCatalogMove(move)
			removed := change
			removed.Kind, removed.Reason = "removed", CloseByUser
			m.publishCatalog(removed)
			m.publishReveal(RevealEvent{WorkspaceID: "ws", ProfileID: "p", TabID: "tab", ExpiresIn: 10 * time.Second})
			for i, kind := range []string{"upserted", "upserted", "upserted", "removed", "browser_reveal"} {
				got := <-events
				if got.Kind != kind || got.HomeChanged != (i == 1 || i == 2) ||
					(i == 2 && got.PreviousHomeSessionID != "home") ||
					(i == 4 && (got.Reveal == nil || got.EventID != "")) ||
					(i != 4 && got.Cursor.Seq != uint64(i+2)) {
					t.Fatal(i, got)
				}
			}
			cancel()
			if _, ok := <-events; ok {
				t.Fatal("subscription survived cancellation")
			}
			replay, err := m.CatalogStream(
				t.Context(),
				a,
				CatalogRequest{WorkspaceID: "ws", LastEventID: ready.EventID},
			)
			if err != nil {
				t.Fatal(err)
			}
			for seq := uint64(1); seq <= 5; seq++ {
				if got := <-replay; got.Cursor.Seq != seq || got.Reveal != nil {
					t.Fatal(seq, got)
				}
			}
			if got := <-replay; got.Kind != "ready" || got.Cursor.Seq != 5 {
				t.Fatal(got)
			}
		})
	})
	t.Run("Should isolate live workspaces and reset expired cursors", func(t *testing.T) {
		t.Parallel()
		m := NewService(&ServiceConfig{})
		events, err := m.CatalogStream(t.Context(), a, CatalogRequest{WorkspaceID: "ws"})
		if err != nil {
			t.Fatal(err)
		}
		ready := <-events
		foreign := change
		foreign.WorkspaceID = "other"
		m.publishCatalogNow(foreign)
		foreign.ProfileID, foreign.WorkspaceID = "other", "ws"
		m.publishCatalogNow(foreign)
		m.publishCatalogNow(change)
		if got := <-events; got.ProfileID != a.ProfileID || got.WorkspaceID != a.WorkspaceID || got.Cursor.Seq != 3 {
			t.Fatal(got)
		}
		for range catalogRetention {
			m.publishCatalogNow(change)
		}
		replay, err := m.CatalogStream(t.Context(), a, CatalogRequest{WorkspaceID: "ws", LastEventID: ready.EventID})
		if err != nil {
			t.Fatal(err)
		}
		if reset, next := <-replay, <-replay; reset.Kind != "reset" || next.Kind != "ready" ||
			next.Cursor != m.catalogCursor() {
			t.Fatal(reset, next)
		}
	})
}
