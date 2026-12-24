package browser

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func testLateOpeningScroll(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name              string
		operator, replace bool
	}{
		{name: "Should keep the agent wait and restore scroll once after the opening deadline"},
		{name: "Should discard the saved scroll when a reload replaces the slow document", replace: true},
		{name: "Should publish an operator wake at the main request and restore scroll after load", operator: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				const address = "https://example.org/page"
				position := &PagePosition{Entries: []HistoryEntry{{URL: address}}, ScrollX: 17, ScrollY: 430}
				var scrolls []string
				var tab *liveTab
				page := mockPage{
					call: func(work context.Context, _ string, _ uint64, method string, params, out any) error {
						switch method {
						case "Page.navigate":
							first := pageEvent{ResourceType: resourceDocument, FrameID: "main"}
							first.Request.URL = address
							requireOK(t, tab.continueRequest(ctx, &tab.manager.cfg, "", first))
							<-work.Done()
							return work.Err()
						case getHistory:
							return json.Unmarshal([]byte(`{"entries":[{"id":1,"url":"`+address+`"}]}`), out)
						case cdpEvaluate:
							expr := params.(map[string]any)[fieldExpression].(string)
							if strings.Contains(expr, "scrollTo(") {
								scrolls = append(scrolls, expr)
								return json.Unmarshal([]byte(`{"result":{"value":true}}`), out)
							}
							return json.Unmarshal([]byte(`{"result":{"value":{"url":"`+address+`"}}}`), out)
						}
						return nil
					},
				}
				m := NewService(&ServiceConfig{})
				req := OpenRequest{URL: address, position: position, Runtime: RuntimeHeadless}
				actor, delay := Actor{Kind: ActorAgent}, 30*time.Second
				if tc.operator {
					actor, delay = Actor{Kind: ActorHuman, IsOperator: true}, 0
				}
				tab = m.newLiveTab(actor, "slow", req)
				tab.restore = &tabRestore{}
				tab.media.mainFrameID = "main"
				tab.driver = page
				tab.nav.refresh = make(chan struct{}, 1)
				go tab.watchMetadata(ctx)
				start := time.Now()
				requireOK(t, tab.openDocument(ctx, req))
				view := tab.snapshot()
				if time.Since(start) != delay || !view.Loading || view.URL != address || view.NavigationID == 0 {
					t.Fatalf("Wake after %v = %+v", time.Since(start), view)
				}
				var commit pageEvent
				commit.Frame.ID, commit.Frame.URL, commit.Frame.LoaderID = "main", address, "first"
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
				synctest.Wait()
				if len(scrolls) != 0 {
					t.Fatal("The page scrolled before the load finished.")
				}
				if tc.replace {
					_, err := tab.beginNavigation(ctx)
					requireOK(t, err)
					commit.Frame.LoaderID = "second"
					requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
				}
				requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{FrameID: "main"}))
				synctest.Wait()
				tab.queueMetadata()
				synctest.Wait()
				if tc.replace {
					if len(scrolls) != 0 {
						t.Fatal("The replacement document received the previous scroll position.")
					}
				} else if len(scrolls) != 1 || !strings.Contains(scrolls[0], "left:17,top:430") {
					t.Fatalf("Scroll commands = %v", scrolls)
				}
			})
		})
	}
}
