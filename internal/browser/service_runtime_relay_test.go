package browser

import (
	"context"
	"testing"
)

func testBlockedOpeningRedirect(t *testing.T) {
	t.Helper()
	const (
		start    = "https://example.org/"
		target   = "https://denied.test/page"
		redirect = target + "?private=1#fragment"
	)
	for _, kind := range []RuntimeKind{RuntimeDesktop, RuntimeHeadless} {
		t.Run("Should report a blocked redirect after open returns on "+string(kind), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			actor := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "profile", WorkspaceID: "ws", IsOperator: true}
			m := NewService(&ServiceConfig{PreNavigate: func(_ context.Context, r NavigationRequest, _ bool) error {
				if r.URL == start {
					return nil
				}
				return navigationBlocked()
			}})
			req := OpenRequest{Runtime: kind, URL: start, Readiness: readinessNone}
			tab := m.newLiveTab(actor, "tab", req)
			m.tabs[tab.id] = tab
			tab.media.mainFrameID = "main"
			binding := m.desktopTab(tab, ProfileRecord{})
			tab.driver = mockPage{
				PageDriver: &servicePage{},
				call: func(work context.Context, _ string, _ uint64, method string, _, _ any) error {
					if method != "Page.navigate" {
						return nil
					}
					if kind == RuntimeDesktop {
						requireOK(t, binding.Guard(ctx, start, "mainFrame", true))
					} else {
						first := pageEvent{ResourceType: resourceDocument, FrameID: "main"}
						first.Request.URL = start
						requireOK(t, tab.continueRequest(ctx, &m.cfg, "", first))
					}
					return work.Err()
				},
			}
			tab.control = NewSessionControl(tab.driver)
			defer tab.control.Close()
			requireOK(t, tab.openDocument(ctx, req))
			tab.ready, tab.opening = true, false
			if !tab.snapshot().Loading {
				t.Fatal("The first hop did not release the loading tab.")
			}
			if kind == RuntimeDesktop {
				requireCode(t, binding.Guard(ctx, redirect, "image", false), ErrorCodeNavigationBlocked)
				if !tab.snapshot().Loading {
					t.Fatal("A subresource ended the page load.")
				}
				requireCode(t, binding.Guard(ctx, redirect, "mainFrame", true), ErrorCodeNavigationBlocked)
				binding.OpeningBlocked(start)
				binding.LoadFailed(start, -101)
			} else {
				hop := pageEvent{ResourceType: resourceDocument, FrameID: "main", RedirectedRequestID: "first"}
				hop.Request.URL = redirect
				requireOK(t, tab.continueRequest(ctx, &m.cfg, "", hop))
			}
			view := tab.snapshot()
			if view.Loading || view.URL != start || view.LoadError == nil || tab.nav.published.failure == nil {
				t.Fatalf("The tab did not publish the blocked redirect = %+v", view)
			}
			if view.LoadError.Code != loadBlocked || view.LoadError.URL != target || view.LoadError.RetryURL != "" {
				t.Fatalf("Blocked redirect = %+v, error = %+v", view, view.LoadError)
			}
			_, err := tab.beginNavigation(ctx)
			requireOK(t, err)
			if kind == RuntimeDesktop {
				requireCode(t, binding.Guard(ctx, redirect, "mainFrame", true), ErrorCodeNavigationBlocked)
				binding.LoadFailed(redirect, -20)
				if current := tab.snapshot(); !current.Loading || current.LoadError != nil {
					t.Fatalf("A stale failure changed the replacement = %+v", current)
				}
			}
		})
	}
}
