//go:build integration

package core_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	"github.com/compozy/compozy/internal/store/workspacedb"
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
		send := browserTabRequests(t, host, socket, root)
		request := func(local bool, method, path, body string, out any) {
			t.Helper()
			send(local, method, path, body, http.StatusOK, out)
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
	t.Run("Should place new tabs after an opener only in the same Browser", testBrowserOpener)
	t.Run("Should filter before each page and protect reopened tabs on both transports", testBrowserTabLifetimes)
}

func testBrowserOpener(t *testing.T) {
	t.Parallel()
	m := browser.NewService(&browser.ServiceConfig{
		OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) {
			return new(delayedBrowserPage), nil
		},
		Sessions: browserTabDirectory{},
	})
	defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
	send := browserTabRequests(t, browserHTTP(t, m), browserSocket(t, m), "/api/workspaces/")
	const path = "ws/browsers"
	const direct = `{"ephemeral":true,"session_id":"team"}`
	var source, last browser.TabSnapshot
	send(false, http.MethodPost, path, direct, http.StatusOK, &source)
	send(true, http.MethodPost, path, direct, http.StatusOK, &last)
	body := fmt.Sprintf(`{"ephemeral":true,"session_id":"child","opener_tab_id":%q}`, source.TabID)
	for i, local := range []bool{false, true} {
		var child browser.TabSnapshot
		send(local, http.MethodPost, path, body, http.StatusOK, &child)
		if child.OpenerTabID != source.TabID || child.HomeSessionID != "team" || child.Origin == nil ||
			child.Origin.CreatorKind != browser.ActorHuman || child.Position != source.Position+int64(i)+1 {
			t.Fatalf("Child over local=%v = %+v", local, child)
		}
	}
	var moved browser.TabSnapshot
	send(false, http.MethodGet, path+"/"+last.TabID, "", http.StatusOK, &moved)
	if moved.Position != last.Position+2 {
		t.Fatalf("Last tab moved from %d to %d", last.Position, moved.Position)
	}
	missing := func(local bool, route, input string) {
		t.Helper()
		var problem browser.Error
		send(local, http.MethodPost, route, input, http.StatusNotFound, &problem)
		if problem.Code != browser.ErrorCodeTabNotFound || problem.Reason != "" {
			t.Fatalf("Invalid opener over local=%v = %+v", local, problem)
		}
	}
	missing(false, path, strings.Replace(body, "child", "another", 1))
	missing(false, path, strings.Replace(body, `"ephemeral":true`, `"browser_profile":"default"`, 1))
	missing(true, path, fmt.Sprintf(`{"opener_tab_id":%q}`, source.TabID))
	missing(false, "other/browsers", body)
	var closed browser.CloseResult
	send(true, http.MethodDelete, path+"/"+source.TabID, "", http.StatusOK, &closed)
	if !closed.Closed {
		t.Fatal("The source tab did not close.")
	}
	missing(false, path, body)
}

func browserTabRequests(
	t *testing.T,
	host string,
	socket *http.Client,
	root string,
) func(bool, string, string, string, int, any) {
	t.Helper()
	return func(local bool, method, path, body string, status int, out any) {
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
		if resp.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, raw)
		}
		browserCheck(t, json.Unmarshal(raw, out))
	}
}

type browserTabDirectory struct{}

func (browserTabDirectory) Home(_ context.Context, _ browser.SessionScope, id string) (browser.SessionFact, error) {
	if id == "child" {
		id = "team"
	}
	return browser.SessionFact{ID: id}, nil
}

func (browserTabDirectory) Describe(
	_ context.Context,
	_ browser.SessionScope,
	ids []string,
) (map[string]browser.SessionFact, error) {
	facts := make(map[string]browser.SessionFact, len(ids))
	for _, id := range ids {
		facts[id] = browser.SessionFact{ID: id, Name: id}
	}
	return facts, nil
}

func testBrowserTabLifetimes(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := workspacedb.Open(ctx, workspacedb.Options{
		HomeDir: t.TempDir(), WorkspaceID: "ws", WorkspaceRoot: t.TempDir(),
	})
	browserCheck(t, err)
	defer func() { browserCheck(t, db.Close(ctx)) }()
	m := browser.NewService(&browser.ServiceConfig{
		OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) {
			return new(delayedBrowserPage), nil
		},
		Database: func(context.Context, string) (*workspacedb.DB, error) { return db, nil },
		Sessions: browserTabDirectory{},
	})
	defer func() { browserCheck(t, m.Shutdown(ctx)) }()
	send := browserTabRequests(t, browserHTTP(t, m), browserSocket(t, m), "/api/workspaces/ws/")
	agent := browser.Actor{Kind: browser.ActorAgent, ID: "child", ProfileID: store.DefaultProfileID,
		WorkspaceID: "ws", RunID: "run", RunGeneration: 1}
	child, err := m.Open(ctx, agent, browser.OpenRequest{})
	browserCheck(t, err)
	for _, local := range []bool{false, true} {
		var problem browser.Error
		send(local, "GET", "browser-login-requests", "", http.StatusBadRequest, &problem)
		if problem.Code != browser.ErrorCodeInvalidRequest {
			t.Fatalf("Missing login session over local=%v: %+v", local, problem)
		}
		var logins browser.LoginPage
		send(local, "GET", "browser-login-requests?session_id=", "", http.StatusOK, &logins)
		if logins.Requests == nil || len(logins.Requests) != 0 {
			t.Fatalf("Workspace logins over local=%v: %+v", local, logins)
		}
		var tab browser.TabSnapshot
		send(local, "POST", "browsers", "{}", 200, &tab)
		var team browser.TabPage
		send(
			local,
			"GET",
			"browsers?session_id=child&creator_session_id=child&group=agent%3Achild&state=awake&limit=1",
			"",
			200,
			&team,
		)
		if team.Total != 1 || len(team.Tabs) != 1 || team.Tabs[0].TabID != child.TabID ||
			team.Tabs[0].HomeSessionID != "team" || team.Awake != 1 || team.NextCursor != "" {
			t.Fatalf("Team filter over local=%v: %+v", local, team)
		}
	}
	var first, second browser.TabPage
	const mine = "browsers?mine=true&session_id=&limit=1"
	send(false, "GET", mine, "", 200, &first)
	if first.Catalog.Epoch == "" || first.Total != 2 || len(first.Tabs) != 1 || first.NextCursor == "" {
		t.Fatalf("First operator page = %+v", first)
	}
	tab := &first.Tabs[0]
	path := "browsers/" + tab.TabID
	conditional := fmt.Sprintf("%s?life=%d", path, tab.Life)
	for _, local := range []bool{true, false} {
		var result browser.CloseResult
		send(local, "DELETE", conditional, "", 200, &result)
		if !result.Closed || result.TabID != tab.TabID {
			t.Fatalf("Close over local=%v: %+v", local, result)
		}
	}
	for _, local := range []bool{true, false} {
		var result browser.CloseResult
		send(local, "DELETE", conditional+"&window_close=true", "", http.StatusOK, &result)
		if result.Closed || result.Tab != nil || result.TabID != tab.TabID {
			t.Fatalf("Window claimed a previous close over local=%v: %+v", local, result)
		}
	}
	send(true, "GET", mine+"&cursor="+first.NextCursor, "", 200, &second)
	if second.Catalog.Epoch != first.Catalog.Epoch || second.Catalog.Seq <= first.Catalog.Seq ||
		second.Total != 1 || len(second.Tabs) != 1 || second.Tabs[0].TabID == tab.TabID || second.NextCursor != "" {
		t.Fatalf("First page = %+v, second page = %+v", first, second)
	}
	var closed browser.TabPage
	send(false, "GET", "browsers?mine=true&closed=true", "", 200, &closed)
	if len(closed.Tabs) != 1 || closed.Tabs[0].TabID != tab.TabID || closed.Tabs[0].ClosedAt.IsZero() {
		t.Fatalf("Closed list = %+v", closed)
	}
	var rejected browser.Error
	send(false, "POST", fmt.Sprintf("%s/reopen?life=%d", path, tab.Life+2), "", http.StatusConflict, &rejected)
	if rejected.Code != browser.ErrorCodeTabNotReopenable {
		t.Fatalf("Unexpected result for a different tab lifetime: %+v", rejected)
	}
	var back browser.TabSnapshot
	send(true, "POST", fmt.Sprintf("%s/reopen?life=%d", path, tab.Life), "{}", 200, &back)
	if back.TabID != tab.TabID || back.Life <= tab.Life || back.State != "dormant" {
		t.Fatalf("Reopened tab = %+v", back)
	}
	var retry browser.CloseResult
	send(false, "DELETE", conditional, "", 200, &retry)
	if retry.Closed || retry.Tab == nil || retry.Tab.Life != back.Life {
		t.Fatalf("Stale close = %+v", retry)
	}
	var bulk browser.BulkCloseResult
	body := fmt.Sprintf(`{"tabs":[{"tab_id":%q,"life":%d}]}`, tab.TabID, tab.Life)
	send(true, "POST", "browser-close", body, 200, &bulk)
	if len(bulk.Closed) != 0 || len(bulk.Failed) != 1 || bulk.Failed[0].Reason != "reopened" ||
		bulk.Failed[0].Code != browser.ErrorCodeTabNotFound || bulk.Failed[0].TabID != tab.TabID {
		t.Fatalf("Stale bulk close = %+v", bulk)
	}
	var changed browser.TabSnapshot
	send(false, "PATCH", path, `{"muted":true,"pinned":true,"after_tab_id":""}`, 200, &changed)
	if !changed.Pinned || !changed.Muted || changed.Life != back.Life {
		t.Fatalf("Updated tab = %+v", changed)
	}
	for _, invalid := range []string{"{}", `{"session_id":"child"}`, `{"mine":true,"session_id":""}`, `{"group":"operator"}`} {
		var problem browser.Error
		send(false, "POST", "browser-close", invalid, 400, &problem)
		if problem.Code != browser.ErrorCodeInvalidRequest {
			t.Fatalf("Invalid close %s = %+v", invalid, problem)
		}
	}
	send(false, "POST", "browser-close", `{"group":"agent:child","session_id":"team"}`, 200, &bulk)
	if len(bulk.Closed) != 1 || bulk.Closed[0] != child.TabID || len(bulk.Failed) != 0 {
		t.Fatalf("Team close = %+v", bulk)
	}
	var missing browser.Error
	send(true, "GET", "browsers/"+child.TabID, "", 404, &missing)
	if missing.Reason != browser.CloseByUser ||
		missing.Message != "The operator closed this tab. Do not open it again unless the task needs it." {
		t.Fatalf("Closed tab error = %+v", missing)
	}
	var latest browser.TabSnapshot
	send(true, "POST", "browser-reopen", `{"session_id":"team"}`, 200, &latest)
	if latest.TabID != child.TabID || latest.Group.Color != child.Group.Color {
		t.Fatalf("Reopened group = %+v", latest)
	}
}
