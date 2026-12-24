package browser

import (
	"context"
	"encoding/json"
	"testing"
)

func testCertificateNavigation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		runtime RuntimeKind
		actor   ActorKind
		reload  bool
	}{
		{RuntimeDesktop, ActorAgent, false},
		{RuntimeHeadless, ActorHuman, false},
		{RuntimeDesktop, ActorHuman, true},
	} {
		t.Run(string(tc.runtime)+" with "+string(tc.actor), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			m, agent, operator, _ := loginService(t)
			actor := agent
			if tc.actor == ActorHuman {
				actor = operator
			}
			const address = "https://untrusted.example.test/page"
			const target = address + "?private=value"
			const code = "net::ERR_CERT_AUTHORITY_INVALID"
			req := NavigateRequest{URL: target}
			previous := "https://example.test/home"
			if tc.reload {
				previous = target
				req = NavigateRequest{Reload: true, Readiness: readinessDOM}
			}
			tab := m.newLiveTab(agent, "brw_test", OpenRequest{
				Runtime: tc.runtime, BrowserProfile: profileIncognito, URL: previous,
			})
			tab.ready, tab.opening = true, false
			tab.info.Title, tab.status = "Previous page", 200
			tab.media.mainFrameID = "root"
			tab.driver = mockPage{
				PageDriver: &servicePage{},
				call: func(ctx context.Context, _ string, _ uint64, method string, _, out any) error {
					if method != "Page.navigate" && method != "Page.reload" {
						return nil
					}
					if tc.runtime == RuntimeHeadless {
						request := pageEvent{FrameID: "root", Type: resourceDocument}
						request.Request.URL = target
						tab.mu.Lock()
						tab.startRequestLocked("", "doc", request)
						nav, life := tab.info.NavigationID, tab.info.Life
						tab.mu.Unlock()
						tab.inspectCertificate(ctx, target, code, "doc", nav, life)
						return json.Unmarshal([]byte(`{"errorText":"net::ERR_ABORTED"}`), out)
					}
					tab.desktopCertificate(DesktopCertificate{
						RequestID: "initial", Origin: "https://untrusted.example.test", URL: target,
						ErrorCode: code, Details: CertificateDetails{Fingerprint: "first"},
					})
					if tc.reload {
						tab.mu.Lock()
						tab.acceptCommitLocked("error-page", false)
						tab.mu.Unlock()
						return nil
					}
					return &DesktopNavigationError{Code: loadAborted}
				},
			}
			tab.control = NewSessionControl(tab.driver)
			tab.hub = tab.newHub()
			m.tabs[tab.id] = tab
			requireOK(t, tab.control.Take(ctx, actor))
			got, loaded, err := m.navigatePage(ctx, actor, tab, req)
			requireOK(t, err)
			view, err := m.Get(ctx, actor, tab.id)
			requireOK(t, err)
			want := NavigateResult{TabID: tab.id, URL: address, LoadError: code}
			if loaded || got != want || view.LoadError == nil || view.LoadError.Code != got.LoadError ||
				view.LoadError.URL != got.URL {
				t.Fatalf("Navigate = %+v, loaded = %t, tab failure = %+v", got, loaded, view.LoadError)
			}
		})
	}
}
