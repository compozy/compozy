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
		name                    string
		operator, replace, fail bool
	}{
		{name: "Should keep the agent wait and restore scroll once after the opening deadline"},
		{name: "Should discard the saved scroll when a reload replaces the slow document", replace: true},
		{name: "Should publish an operator wake at the main request and restore scroll after load", operator: true},
		{name: "Should restore scroll at the next refresh if the first attempt fails", operator: true, fail: true},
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
								if tc.fail && len(scrolls) == 1 {
									return context.DeadlineExceeded
								}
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
				want := 1
				if tc.fail {
					want = 2
				}
				for range 2 {
					tab.queueMetadata()
					synctest.Wait()
				}
				if tc.replace {
					if len(scrolls) != 0 {
						t.Fatal("The replacement document received the previous scroll position.")
					}
				} else if len(scrolls) != want || !strings.Contains(scrolls[want-1], "left:17,top:430") {
					t.Fatalf("Scroll commands = %v", scrolls)
				}
			})
		})
	}
}

type stalledRestoreGuest struct{ mockPage }

func (stalledRestoreGuest) Supports(name string) bool                        { return name == "page_position" }
func (stalledRestoreGuest) RestorePage(context.Context, *PagePosition) error { return nil }

func testStoppedWake(t *testing.T) {
	t.Helper()
	for _, kind := range []RuntimeKind{RuntimeDesktop, RuntimeHeadless} {
		t.Run(
			"Should keep the saved address and position when Stop interrupts a wake on "+string(kind),
			func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				const address = "https://example.org/saved"
				position := &PagePosition{
					Entries: []HistoryEntry{
						{URL: "https://example.org/back"},
						{URL: address},
						{URL: "https://example.org/next"},
					},
					Index:   1,
					ScrollY: 800,
				}
				m := NewService(&ServiceConfig{})
				actor := Actor{Kind: ActorHuman, ID: "operator", IsOperator: true}
				req := OpenRequest{URL: address, Runtime: kind, position: position}
				tab := m.newLiveTab(actor, "wake", req)
				tab.restore = &tabRestore{}
				tab.media.mainFrameID = "main"
				tab.control = NewSessionControl(fenceDriver{})
				defer tab.control.Close()
				var retried string
				page := mockPage{
					call: func(work context.Context, _ string, _ uint64, method string, params, out any) error {
						switch method {
						case "Page.navigate":
							if tab.opening {
								tab.releaseGuardedOpen("main")
								return work.Err()
							}
							retried = params.(map[string]string)[fieldURL]
							var commit pageEvent
							commit.Frame.ID, commit.Frame.URL, commit.Frame.LoaderID = "main", retried, "retry"
							requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, commit))
							return json.Unmarshal([]byte(`{"loaderId":"retry"}`), out)
						case getHistory:
							return json.Unmarshal([]byte(`{"entries":[{"id":1,"url":"`+retried+`"}]}`), out)
						case cdpEvaluate:
							return json.Unmarshal([]byte(`{"result":{"value":{"url":"about:blank"}}}`), out)
						case "Page.stopLoading", "Page.resetNavigationHistory":
							return nil
						default:
							t.Fatalf("Unexpected command %s", method)
						}
						return nil
					},
				}
				tab.driver = page
				if kind == RuntimeDesktop {
					tab.driver = stalledRestoreGuest{page}
				}
				requireOK(t, tab.openDocument(ctx, req))
				tab.opening = false
				view := tab.snapshot()
				if !view.Loading || view.URL != address {
					t.Fatalf("Pending wake = %+v", view)
				}
				_, err := tab.stopNavigation(
					ctx,
					actor,
					NavigateRequest{Direction: "stop", NavigationID: view.NavigationID},
				)
				requireOK(t, err)
				if kind == RuntimeDesktop {
					// PageRestore gives the empty guest a document after did-stop-loading.
					requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameLoading}, pageEvent{FrameID: "main"}))
					var blank pageEvent
					blank.Frame.ID, blank.Frame.URL, blank.Frame.LoaderID = "main", blankURL, "empty"
					requireOK(t, tab.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, blank))
					requireOK(t, tab.updatePageEvent(CDPEvent{Method: frameStopped}, pageEvent{FrameID: "main"}))
				}
				_, err = tab.metadata(ctx)
				requireOK(t, err)
				if got := tab.snapshot(); got.Loading || got.URL != address ||
					tab.savedPosition().encode() != position.encode() {
					t.Fatalf("After Stop = %+v, position = %+v", got, tab.savedPosition())
				}
				work, err := tab.reserveNavigation(ctx, actor, false)
				requireOK(t, err)
				defer tab.completeAttempt(work)
				_, err = tab.navigate(work, 1, NavigateRequest{Reload: true, Readiness: readinessNone}, NavGuard{})
				requireOK(t, err)
				if retried != address || tab.savedPosition().encode() != position.encode() ||
					tab.nav.pendingScroll == nil {
					t.Fatalf("Reload = %q, position = %+v", retried, tab.savedPosition())
				}
			},
		)
	}
}
