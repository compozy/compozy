package browser

import (
	"context"
	"slices"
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
				if r.IsRedirect != (r.URL == redirect) {
					t.Errorf("Wrong redirect flag for %q: %t", r.URL, r.IsRedirect)
				}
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
						requireOK(t, binding.Guard(ctx, start, "mainFrame", true, false))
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
				requireCode(t, binding.Guard(ctx, redirect, "image", false, true), ErrorCodeNavigationBlocked)
				if !tab.snapshot().Loading {
					t.Fatal("A subresource ended the page load.")
				}
				requireCode(t, binding.Guard(ctx, redirect, "mainFrame", true, true), ErrorCodeNavigationBlocked)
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
				requireCode(t, binding.Guard(ctx, redirect, "mainFrame", true, true), ErrorCodeNavigationBlocked)
				binding.LoadFailed(redirect, -20)
				if current := tab.snapshot(); !current.Loading || current.LoadError != nil {
					t.Fatalf("A stale failure changed the replacement = %+v", current)
				}
			}
		})
	}
}

func TestDesktopFailureRecovery(t *testing.T) {
	t.Parallel()
	const source = "https://example.org/second"
	const address = "https://missing.invalid/path"
	const retry = address + "?order=42#details"
	for _, tc := range []struct{ name, code string }{
		{"Should retain a denied link after the guest closes", loadBlocked},
		{"Should retain an unknown host after the guest closes", desktopNetworkErrors[-105]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, operator, desktop, _ := runtimeService(t)
			var binding DesktopTab
			desktop.onAttach = func(_ context.Context, b DesktopTab) { binding = b }
			tab, err := m.Open(ctx, operator, OpenRequest{Runtime: RuntimeDesktop, Reveal: true})
			requireOK(t, err)
			page, err := m.lookup(ctx, operator, tab.TabID)
			requireOK(t, err)
			page.mu.Lock()
			page.info.URL = source
			page.nav.history.live = PagePosition{
				Index:   1,
				Entries: []HistoryEntry{{URL: "https://example.org/first"}, {URL: source}},
			}
			page.nav.documentRequest = "link"
			page.finishRequestLocked("link", LogEntry{URL: retry, ErrorText: tc.code})
			page.mu.Unlock()
			requireOK(t, binding.Notify(ctx, "crashed", false, 0, operator.ID))
			view, err := m.Get(ctx, operator, tab.TabID)
			requireOK(t, err)
			if view.Loading || view.LoadError == nil || view.LoadError.Code != tc.code ||
				view.LoadError.RetryURL != retry ||
				view.LoadError.URL != address ||
				!view.CanGoBack {
				t.Fatal("The local operator lost the error or the retry address.")
			}
			if len(desktop.pages) != 2 || binding.Restores ||
				slices.Contains(desktop.pages[1].recordedMethods(), "Page.navigate") {
				t.Fatal("Recovery attempted a navigation.")
			}
			agent := Actor{
				Kind:          ActorAgent,
				ID:            "agent",
				ProfileID:     operator.ProfileID,
				WorkspaceID:   operator.WorkspaceID,
				RunID:         "run",
				RunGeneration: 1,
			}
			raw, err := m.Execute(ctx, agent, opGet, tab.TabID, nil)
			requireOK(t, err)
			shared, ok := raw.(TabSnapshot)
			if !ok {
				t.Fatal("The browser tool did not return a tab.")
			}
			if shared.LoadError == nil || shared.LoadError.Code != tc.code || shared.LoadError.URL != address ||
				shared.LoadError.RetryURL != "" {
				t.Fatal("The shared snapshot lost the error or exposed the private address.")
			}
			replacement, err := m.lookup(ctx, operator, tab.TabID)
			requireOK(t, err)
			var attach pageEvent
			attach.Frame.ID = "main"
			attach.Frame.URL = blankURL + "#tab=fixture"
			requireOK(t, replacement.updatePageEvent(CDPEvent{Method: cdpPageFrameNavigated}, attach))
			if replacement.snapshot().LoadError == nil {
				t.Fatal("The attach document erased the restored card.")
			}
			back, err := replacement.historyEntry(ctx, 1, "back", m.cfg.Guard)
			requireOK(t, err)
			if back.saved == nil || !back.saved.current(source) || back.saved.Index != 1 {
				t.Fatal("Back did not select the last committed document.")
			}
			reload, err := replacement.navigationTarget(ctx, 1, NavigateRequest{Reload: true}, m.cfg.Guard)
			requireOK(t, err)
			if reload.url != retry {
				t.Fatal("Reload lost the failed address.")
			}
		})
	}
	for _, tc := range []struct {
		name, address string
		before, after int
	}{
		{"Should keep the failed page behind a new address", "https://example.org/new", 2, 0},
		{"Should keep both history ranges when the failed page loads again", source, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tab := NewService(&ServiceConfig{}).newLiveTab(Actor{}, "page", OpenRequest{Runtime: RuntimeDesktop})
			tab.restoreDesktopFailure(OpenRequest{
				URL:            source,
				desktopFailure: &TabLoadError{Code: loadFailed, URL: source, RetryURL: source},
				position: &PagePosition{Index: 1, Entries: []HistoryEntry{
					{URL: "https://example.org/first"}, {URL: source}, {URL: "https://example.org/third"},
				}},
			})
			ctx := context.WithValue(t.Context(), navigationKey{}, &navigationAttempt{address: tc.address})
			_, err := tab.beginNavigation(ctx)
			requireOK(t, err)
			h := &tab.nav.history
			if len(h.before) != tc.before || len(h.after) != tc.after || h.before[tc.before-1].URL == tc.address {
				t.Fatalf("History before = %+v, after = %+v", h.before, h.after)
			}
		})
	}
}
