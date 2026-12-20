//go:build integration

package core_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store"
	"github.com/gorilla/websocket"
)

type browserAppAuth struct{ registry remotehost.ConnectionRegistry }

func (a browserAppAuth) Connections() remotehost.ConnectionRegistry { return a.registry }
func (browserAppAuth) AuthenticateAppToken(context.Context, string) (apptoken.Token, error) {
	return apptoken.Token{ID: "test-app", Origins: []string{"https://client.example"}}, nil
}
func (browserAppAuth) TouchAppTokenLastSeen(context.Context, string, uint64) error { return nil }

func (browserAppAuth) AppTokenOriginAllowed(
	s string,
) bool {
	return s == "https://client.example"
}
func (browserAppAuth) AcquireMutation(ctx context.Context, _ string, _ uint64) (context.Context, error) {
	return ctx, nil
}
func (browserAppAuth) RevalidateForCommit(context.Context, string, uint64) error { return nil }

func TestBrowserAccess(t *testing.T) {
	t.Run("Should enforce app read mode and terminate the stream on revocation", func(t *testing.T) { // IT-008
		t.Parallel()
		ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
		defer stop()
		var frame bytes.Buffer
		browserCheck(t, jpeg.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil))
		p := &delayedBrowserPage{frame: base64.StdEncoding.EncodeToString(frame.Bytes())}
		m := browser.NewService(
			&browser.ServiceConfig{
				OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return p, nil },
			},
		)
		defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
		auth := browserAppAuth{remotehost.NewConnectionRegistry()}
		origin := browserHTTP(
			t,
			m,
			httpapi.WithAppTokenAuth(auth, func(_, route string) bool { return strings.HasSuffix(route, "/stream") }),
		)
		app := browser.Actor{
			Kind:        browser.ActorApp,
			ID:          "test-app",
			WorkspaceID: "ws",
			ProfileID:   store.DefaultProfileID,
			AppAllowed:  true,
		}
		tab, err := m.Open(ctx, app, browser.OpenRequest{Ephemeral: true})
		browserCheck(t, err)
		ticket, err := m.MintAttachTicket(
			ctx,
			app,
			browser.AttachBinding{
				WorkspaceID: "ws",
				ProfileID:   app.ProfileID,
				TabID:       tab.TabID,
				Mode:        browser.AttachRead,
			},
		)
		browserCheck(t, err)
		url := "ws" + strings.TrimPrefix(
			origin,
			"http",
		) + "/api/workspaces/ws/browsers/" + tab.TabID + "/stream?ticket=" + ticket.Token
		conn, resp, err := websocket.DefaultDialer.DialContext(
			ctx,
			url,
			http.Header{"Origin": {"https://client.example"}, "Authorization": {"Bearer cpz_app_fixture"}},
		)
		if resp != nil {
			browserCheck(t, resp.Body.Close())
		}
		browserCheck(t, err)
		defer func() { browserCheck(t, conn.Close()) }()
		browserCheck(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		browserCheck(t, conn.WriteJSON(map[string]string{"type": "take_control"}))
		for {
			_, data, err := conn.ReadMessage()
			browserCheck(t, err)
			if bytes.Contains(data, []byte("permission_denied")) {
				break
			}
		}
		n, err := auth.registry.CancelDevice(ctx, app.ID)
		browserCheck(t, err)
		if n != 1 {
			t.Fatalf("revoked %d streams", n)
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				if !websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.CloseNormalClosure) {
					t.Fatalf("close = %v", err)
				}
				break
			}
		}
	})
	t.Run("Should share tabs, navigation, ownership and closure between HTTP and UDS", func(t *testing.T) {
		t.Parallel()
		m := browser.NewService(
			&browser.ServiceConfig{OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) {
				return new(delayedBrowserPage), nil
			}},
		)
		defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
		host := browserHTTP(t, m)
		socket := browserSocket(t, m)
		const root = "/api/workspaces/ws/browsers"
		request := func(local bool, method, path, body string, out any) {
			t.Helper()
			client := &http.Client{Timeout: 5 * time.Second}
			base := host
			if local {
				client = socket
				base = "http://localhost"
			}
			req, err := http.NewRequestWithContext(t.Context(), method, base+root+path, strings.NewReader(body))
			browserCheck(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			browserCheck(t, err)
			raw, err := io.ReadAll(resp.Body)
			browserCheck(t, err)
			browserCheck(t, resp.Body.Close())
			if resp.StatusCode != 200 {
				t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
			}
			browserCheck(t, json.Unmarshal(raw, out))
		}
		var tab, got browser.TabSnapshot
		request(false, "POST", "", `{"ephemeral":true}`, &tab)
		path := "/" + tab.TabID
		request(true, "GET", path, "", &got)
		var list browser.TabPage
		request(false, "GET", "", "", &list)
		if tab.TabID == "" || got.TabID != tab.TabID || len(list.Tabs) != 1 || list.Tabs[0].TabID != tab.TabID {
			t.Fatalf("inconsistent tabs = %+v, %+v", got, list)
		}
		var nav browser.NavigateResult
		request(true, "POST", path+"/navigate", `{"url":"about:blank","readiness":"none"}`, &nav)
		if nav.URL != "about:blank" {
			t.Fatalf("navigation = %+v", nav)
		}
		var control browser.ControlResult
		request(false, "POST", path+"/control", `{"action":"take"}`, &control)
		if control.Control.Owner != "human:operator" {
			t.Fatalf("control = %+v", control)
		}
		var closed browser.CloseResult
		request(true, "DELETE", path, "", &closed)
		if !closed.Closed || closed.TabID != tab.TabID {
			t.Fatalf("close = %+v", closed)
		}
		for ws, reason := range map[string]browser.CloseReason{"ws": browser.CloseByUser, "other": ""} {
			endpoint := host + "/api/workspaces/" + ws + "/browsers" + path
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, http.NoBody)
			browserCheck(t, err)
			client := &http.Client{Timeout: 5 * time.Second}
			response, err := client.Do(req)
			browserCheck(t, err)
			var missing browser.Error
			err = json.NewDecoder(response.Body).Decode(&missing)
			browserCheck(t, response.Body.Close())
			browserCheck(t, err)
			if response.StatusCode != http.StatusNotFound || missing.Code != browser.ErrorCodeTabNotFound ||
				missing.Reason != reason {
				t.Fatalf("Closed tab in %s = %d %+v", ws, response.StatusCode, missing)
			}
		}
	})
}
