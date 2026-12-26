//go:build integration

package core_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/remotehost"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gorilla/websocket"
)

type browserSessions struct{ core.SessionManager }
type browserObserver struct{ core.Observer }
type browserWorkspace struct{ core.WorkspaceService }

func (browserWorkspace) Resolve(_ context.Context, id string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{ID: id}, nil
}
func browserCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func browserHTTP(t *testing.T, m core.BrowserService, opts ...httpapi.Option) string {
	t.Helper()
	srv, err := httpapi.New(append([]httpapi.Option{
		httpapi.WithHost("127.0.0.1"),
		httpapi.WithPort(0),
		httpapi.WithSessionManager(browserSessions{}),
		httpapi.WithObserver(browserObserver{}),
		httpapi.WithWorkspaceResolver(browserWorkspace{}),
		httpapi.WithBrowser(m),
	}, opts...)...)
	browserCheck(t, err)
	browserCheck(t, srv.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return fmt.Sprintf("http://127.0.0.1:%d", srv.Port())
}
func browserSocket(t *testing.T, m core.BrowserService, opts ...udsapi.Option) *http.Client {
	t.Helper()
	// Keep the socket below the 103-byte limit regardless of TMPDIR and the subtest name.
	socketDir, err := os.MkdirTemp("/tmp", "cz-br-")
	browserCheck(t, err)
	t.Cleanup(func() {
		if err := os.RemoveAll(socketDir); err != nil {
			t.Errorf("remove browser socket directory: %v", err)
		}
	})
	path := filepath.Join(socketDir, "api.sock")
	srv, err := udsapi.New(append([]udsapi.Option{
		udsapi.WithSocketPath(path),
		udsapi.WithSessionManager(browserSessions{}),
		udsapi.WithObserver(browserObserver{}),
		udsapi.WithWorkspaceResolver(browserWorkspace{}),
		udsapi.WithBrowser(m),
	}, opts...)...)
	browserCheck(t, err)
	browserCheck(t, srv.Start(t.Context()))
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}},
	}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return client
}

type delayedBrowserPage struct {
	browser.PageDriver
	frame            string
	started, drained chan struct{}
	fenced           atomic.Bool
}

func (p *delayedBrowserPage) DriverGeneration() uint64 { return 1 }
func (p *delayedBrowserPage) SubscribeEvents(context.Context) (<-chan browser.CDPEvent, error) {
	return nil, nil
}
func (p *delayedBrowserPage) Close(context.Context) error { return nil }
func (p *delayedBrowserPage) Call(ctx context.Context, _ string, _ uint64, method string, _ any, result any) error {
	switch method {
	case "Runtime.evaluate":
		if result == nil {
			return nil
		}
		return json.Unmarshal([]byte(`{"result":{"value":{"url":"about:blank","title":"Blank","text":""}}}`), result)
	case "Page.captureScreenshot":
		return json.Unmarshal([]byte(`{"data":"`+p.frame+`"}`), result)
	case "Input.dispatchKeyEvent":
		if p.started == nil {
			return ctx.Err()
		}
		close(p.started)
		<-ctx.Done()
		close(p.drained)
		return ctx.Err()
	}
	return nil
}
func (p *delayedBrowserPage) FenceTakeover(ctx context.Context, _ uint64) error {
	if p.drained == nil {
		return ctx.Err()
	}
	select {
	case <-p.drained:
		p.fenced.Store(true)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type journalTransport struct{ core.BrowserService }

func (journalTransport) GetArtifact(_ context.Context, a browser.Actor, id string) (browser.ArtifactHandle, error) {
	if a.WorkspaceID != "ws" || id != "capture" {
		return browser.ArtifactHandle{}, &browser.Error{Code: browser.ErrorCodePermissionDenied}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 640, 32))); err != nil {
		return browser.ArtifactHandle{}, err
	}
	return browser.ArtifactHandle{MIMEType: "image/png", Bytes: int64(data.Len()), Body: io.NopCloser(&data)}, nil
}

func (journalTransport) Execute(_ context.Context, _ browser.Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case "journal-facets":
		var req browser.JournalListRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if req.Outcome != "failed" || req.Q != "checkout" || req.ActorKind != browser.ActorAgent {
			return nil, errors.New("missing journal filters")
		}
		return browser.JournalFacets{
			Outcomes: []browser.JournalFacet{{Value: "failed", Label: "Failed", Count: 2}},
		}, nil
	case "recent-visits":
		return browser.RecentVisits{Visits: []browser.RecentVisit{{
			URL: "https://shop.test/checkout", Title: "Checkout", VisitedAt: time.Unix(100, 0).UTC(),
		}}}, nil
	case "downloads", "download-dismiss":
		if id != "tab" {
			return nil, errors.New("missing tab ID")
		}
		item := browser.DownloadInfo{DownloadID: "dl_1", Filename: "receipt.pdf", State: "ready", Size: 42}
		if op == "downloads" {
			return browser.DownloadList{Downloads: []browser.DownloadInfo{item}}, nil
		}
		var req struct {
			DownloadID string `json:"download_id"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if req.DownloadID != item.DownloadID {
			return nil, errors.New("incorrect download ID")
		}
		return map[string]bool{"ok": true}, nil
	case "journal-export":
		var req browser.JournalExportRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, err := z.Create(req.Format)
		if err != nil {
			return nil, err
		}
		_, err = io.WriteString(f, "evidence")
		if err = errors.Join(err, z.Close()); err != nil {
			return nil, err
		}
		return browser.JournalExport{Format: req.Format, Content: b.Bytes()}, nil
	}
	if id == "stale" {
		return nil, &browser.Error{Code: browser.ErrorCodeStaleRef, Message: "Get a new snapshot."}
	}
	return browser.UnrecordedResult{
		Result:  browser.ActResult{TabID: id, OK: true, Outcome: "applied_unrecorded"},
		Warning: browser.JournalWarning{Code: "applied_unrecorded"},
	}, nil
}

type pendingDocumentPage struct {
	delayedBrowserPage
	events chan browser.CDPEvent
}

func (p *pendingDocumentPage) SubscribeEvents(context.Context) (<-chan browser.CDPEvent, error) {
	return p.events, nil
}

func (p *pendingDocumentPage) Call(
	ctx context.Context,
	sid string,
	epoch uint64,
	method string,
	params, out any,
) error {
	switch method {
	case "Page.navigate":
		for _, event := range []browser.CDPEvent{
			{
				Method: "Network.requestWillBeSent",
				Params: []byte(`{"requestId":"preload","type":"Image","request":{"url":"https://slow.test/icon"}}`),
			},
			{
				Method: "Page.frameNavigated",
				Params: []byte(`{"frame":{"id":"root","url":"https://slow.test/","loaderId":"main"}}`),
			},
		} {
			select {
			case p.events <- event:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return json.Unmarshal([]byte(`{"loaderId":"main"}`), out)
	case "Runtime.evaluate":
		if out != nil {
			if args, ok := params.(map[string]any); ok && args["expression"] == "document.readyState" {
				return json.Unmarshal([]byte(`{"result":{"value":"complete"}}`), out)
			}
			return json.Unmarshal([]byte(`{"result":{"value":{"url":"https://slow.test/"}}}`), out)
		}
	}
	return p.delayedBrowserPage.Call(ctx, sid, epoch, method, params, out)
}

func TestBrowserLocalTransports(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should return the loading tab on open over UDS=%t", local), func(t *testing.T) {
			t.Parallel()
			page := &pendingDocumentPage{events: make(chan browser.CDPEvent)}
			m := browser.NewService(
				&browser.ServiceConfig{
					OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return page, nil },
				},
			)
			defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
			send := browserTabRequests(t, browserHTTP(t, m), browserSocket(t, m), "/api/workspaces/")
			const request = `{"url":"https://slow.test/","readiness":"none","runtime":"headless","ephemeral":true}`
			var tab browser.TabSnapshot
			send(local, "POST", "ws/browsers", request, 200, &tab)
			if tab.TabID == "" || tab.URL != "https://slow.test/" || tab.NavigationID == 0 || !tab.Loading ||
				tab.LoadError != nil {
				t.Fatalf("Open = %+v", tab)
			}
		})
		t.Run(
			fmt.Sprintf("Should report a committed navigation on readiness timeout over UDS=%t", local),
			func(t *testing.T) {
				t.Parallel()
				page := &pendingDocumentPage{events: make(chan browser.CDPEvent)}
				m := browser.NewService(&browser.ServiceConfig{
					OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return page, nil },
				})
				defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
				send := browserTabRequests(t, browserHTTP(t, m), browserSocket(t, m), "/api/workspaces/")
				var tab browser.TabSnapshot
				send(local, "POST", "ws/browsers", `{"ephemeral":true,"runtime":"headless"}`, 200, &tab)
				path := "ws/browsers/" + tab.TabID
				const request = `{"url":"https://slow.test/","readiness":"network_idle","timeout_ms":1000}`
				var failure browser.Error
				send(local, "POST", path+"/navigate", request, http.StatusGatewayTimeout, &failure)
				if failure.Code != browser.ErrorCodeTimeout || failure.EffectMayHaveCommitted == nil ||
					!*failure.EffectMayHaveCommitted {
					t.Fatalf("Readiness timeout = %+v", failure)
				}
				var current browser.TabSnapshot
				send(local, "GET", path, "", 200, &current)
				if current.URL != "https://slow.test/" || current.LoadError != nil || !current.Loading {
					t.Fatalf("Committed page = %+v", current)
				}
			},
		)
	}
	t.Run("Should serve only the requested thumbnail size over the local socket", func(t *testing.T) {
		t.Parallel()
		client := browserSocket(t, journalTransport{})
		const path = "http://localhost/api/workspaces/ws/browser-artifacts/capture"
		for _, tc := range []struct {
			query string
			width int
		}{{"", 640}, {"?w=320", 320}, {"?w=480", 480}, {"?w=999", 0}} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, path+tc.query, nil)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			if tc.width == 0 {
				browserCheck(t, resp.Body.Close())
				if resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("Invalid width returned %s", resp.Status)
				}
				continue
			}
			cfg, err := png.DecodeConfig(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != http.StatusOK || cfg.Width != tc.width ||
				resp.Header.Get("Cache-Control") != "no-store" {
				t.Fatalf(
					"Thumbnail %s returned %s, width %d, headers %v",
					tc.query,
					resp.Status,
					cfg.Width,
					resp.Header,
				)
			}
		}
	})
	t.Run("Should return a stale reference for expired dialog and element identifiers", func(t *testing.T) {
		t.Parallel()
		base := browserHTTP(t, journalTransport{}) + "/api/workspaces/ws/browsers/stale/act"
		client := http.Client{Timeout: 5 * time.Second}
		for _, body := range []string{
			`{"action":"dialog","dialog":{"dialog_id":"old","document_gen":7,"accept":true}}`,
			`{"action":"dialog","dialog":{"accept":false}}`,
			`{"action":"click","ref":"old"}`,
		} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base, strings.NewReader(body))
			browserCheck(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			browserCheck(t, err)
			var got browser.Error
			browserCheck(t, errors.Join(json.NewDecoder(resp.Body).Decode(&got), resp.Body.Close()))
			if resp.StatusCode != http.StatusConflict || got.Code != browser.ErrorCodeStaleRef {
				t.Fatalf("Action %s returned %s and %s", body, resp.Status, got.Code)
			}
		}
	})
	t.Run("Should reject a file chooser answer for a document the upload service cannot verify", func(t *testing.T) {
		t.Parallel()
		client := browserSocket(t, browserMediaFixture{})
		const path = "http://localhost/api/workspaces/ws/browsers/tab/uploads?chooser_id=old&document_gen=7"
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader("--end--\r\n"))
		browserCheck(t, err)
		req.Header.Set("Content-Type", "multipart/form-data; boundary=end")
		resp, err := client.Do(req)
		browserCheck(t, err)
		var got browser.Error
		browserCheck(t, errors.Join(json.NewDecoder(resp.Body).Decode(&got), resp.Body.Close()))
		if resp.StatusCode != http.StatusConflict || got.Code != browser.ErrorCodeStaleRef {
			t.Fatalf("File chooser returned %s and %s", resp.Status, got.Code)
		}
	})
	t.Run("Should serve journal facets, recent visits and download operations over HTTP", func(t *testing.T) {
		t.Parallel()
		base := browserHTTP(t, journalTransport{}) + "/api"
		client := http.Client{Timeout: 5 * time.Second}
		for _, tc := range []struct {
			method, path, want string
		}{
			{
				http.MethodGet, "/workspaces/ws/browser-journal/facets?actor_kind=agent&q=checkout&outcome=failed",
				`"outcomes":[{"value":"failed","label":"Failed","count":2}]`,
			},
			{http.MethodGet, "/browser-journal/recent-visits", `"url":"https://shop.test/checkout"`},
			{http.MethodGet, "/workspaces/ws/browsers/tab/downloads", `"download_id":"dl_1"`},
			{http.MethodPost, "/workspaces/ws/browsers/tab/downloads/dl_1/dismiss", `"ok":true`},
		} {
			req, err := http.NewRequestWithContext(t.Context(), tc.method, base+tc.path, nil)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			body, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(tc.want)) {
				t.Fatalf("%s returned %d, body %s", tc.path, resp.StatusCode, body)
			}
		}
	})
	t.Run("Should preserve applied actions, conflicts and journal archives over HTTP", func(t *testing.T) {
		t.Parallel()
		base := browserHTTP(t, journalTransport{}) + "/api/workspaces/ws"
		client := http.Client{Timeout: 5 * time.Second}
		for _, tc := range []struct {
			id     string
			status int
		}{{"applied", 200}, {"stale", 409}} {
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				base+"/browsers/"+tc.id+"/act",
				strings.NewReader(`{"action":"click","selector":"button"}`),
			)
			browserCheck(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != tc.status ||
				tc.status == 200 &&
					(!bytes.Contains(data, []byte(`"outcome":"applied_unrecorded"`)) || !bytes.Contains(data, []byte(`"retryable":false`))) {
				t.Fatalf("HTTP %d: %s", resp.StatusCode, data)
			}
		}
		for _, format := range []string{"markdown-zip", "json-zip"} {
			req, err := http.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				base+"/browser-journal/export?format="+format,
				nil,
			)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			browserCheck(t, err)
			if resp.StatusCode != 200 || len(archive.File) != 1 || archive.File[0].Name != format ||
				resp.Header.Get("Content-Type") != "application/zip" {
				t.Fatal(resp.Status, resp.Header)
			}
		}
	})
	t.Run("Should return the same browser status on HTTP and UDS", func(t *testing.T) { // IT-008
		t.Parallel()
		service := browser.NewService(&browser.ServiceConfig{})
		defer func() { browserCheck(t, service.Shutdown(t.Context())) }()
		origin := browserHTTP(t, service)
		read := func(client *http.Client, base string) browser.StatusResult {
			req, err := http.NewRequestWithContext(t.Context(), "GET", base+"/api/browser/engine", nil)
			browserCheck(t, err)
			resp, err := client.Do(req)
			browserCheck(t, err)
			data, err := io.ReadAll(resp.Body)
			browserCheck(t, errors.Join(err, resp.Body.Close()))
			if resp.StatusCode != 200 {
				t.Fatalf("status %d: %s", resp.StatusCode, data)
			}
			var result browser.StatusResult
			browserCheck(t, json.Unmarshal(data, &result))
			return result
		}
		a := read(&http.Client{Timeout: 5 * time.Second}, origin)
		b := read(browserSocket(t, service), "http://localhost")
		if a.Engine.State == "" || a.Engine != b.Engine {
			t.Fatalf("different engine states: %v and %v", a.Engine, b.Engine)
		}
	})
	t.Run("Should send JPEG frames and drain agent input before human takeover", func(t *testing.T) { // IT-012
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		var buf bytes.Buffer
		browserCheck(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil))
		p := &delayedBrowserPage{
			frame:   base64.StdEncoding.EncodeToString(buf.Bytes()),
			started: make(chan struct{}),
			drained: make(chan struct{}),
		}
		m := browser.NewService(
			&browser.ServiceConfig{
				OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return p, nil },
			},
		)
		defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
		origin := browserHTTP(t, m)
		a := browser.Actor{
			Kind:          browser.ActorAgent,
			ID:            "session",
			RunID:         "run",
			RunGeneration: 1,
			ProfileID:     store.DefaultProfileID,
			WorkspaceID:   "ws",
		}
		tab, err := m.Open(ctx, a, browser.OpenRequest{Ephemeral: true})
		browserCheck(t, err)
		human := browser.Actor{
			Kind:        browser.ActorHuman,
			ID:          "operator",
			IsOperator:  true,
			WorkspaceID: a.WorkspaceID,
			ProfileID:   a.ProfileID,
		}
		ticket, err := m.MintAttachTicket(
			ctx,
			human,
			browser.AttachBinding{
				WorkspaceID: a.WorkspaceID,
				ProfileID:   a.ProfileID,
				TabID:       tab.TabID,
				Mode:        browser.AttachOperate,
			},
		)
		browserCheck(t, err)
		endpoint := "ws" + strings.TrimPrefix(
			origin,
			"http",
		) + "/api/workspaces/ws/browsers/" + tab.TabID + "/stream?ticket=" + ticket.Token
		conn, resp, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
		if resp != nil {
			browserCheck(t, resp.Body.Close())
		}
		browserCheck(t, err)
		defer func() { browserCheck(t, conn.Close()) }()
		browserCheck(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		browserCheck(t, conn.SetWriteDeadline(time.Now().Add(5*time.Second)))
		for {
			kind, data, err := conn.ReadMessage()
			browserCheck(t, err)
			if kind == websocket.BinaryMessage && len(data) > 0 {
				_, err = jpeg.Decode(bytes.NewReader(data))
				browserCheck(t, err)
				browserCheck(t, conn.WriteJSON(map[string]string{"type": "ack"}))
				break
			}
		}
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			origin+"/api/workspaces/other/browsers/"+tab.TabID,
			nil,
		)
		browserCheck(t, err)
		denied, err := http.DefaultClient.Do(req)
		browserCheck(t, err)
		body, err := io.ReadAll(denied.Body)
		browserCheck(t, denied.Body.Close())
		browserCheck(t, err)
		if denied.StatusCode != http.StatusNotFound || !bytes.Contains(body, []byte("browser_tab_not_found")) ||
			bytes.Contains(body, []byte(`"stream"`)) {
			t.Fatalf("Cross-workspace result = %d %s", denied.StatusCode, body)
		}
		list, err := m.List(ctx, human, browser.ListRequest{})
		browserCheck(t, err)
		data, err := json.Marshal(list)
		browserCheck(t, err)
		if bytes.Contains(data, []byte(`"stream"`)) {
			t.Fatalf("List included stream metrics: %s", data)
		}
		result := make(chan error, 1)
		go func() {
			_, err := m.Act(ctx, a, tab.TabID, browser.ActRequest{Action: "press", Key: "Enter"})
			result <- err
		}()
		select {
		case <-p.started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		browserCheck(t, conn.WriteJSON(map[string]string{"type": "take_control"}))
		select {
		case err := <-result:
			if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost}) {
				t.Fatalf("act = %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for {
			_, data, err := conn.ReadMessage()
			browserCheck(t, err)
			if bytes.Contains(data, []byte(human.OwnerKey())) {
				break
			}
		}
		if !p.fenced.Load() {
			t.Fatal("takeover preceded input drain")
		}
	})
}

type countedBrowser struct {
	core.BrowserService
	hits atomic.Int32
}

func (s *countedBrowser) Execute(context.Context, browser.Actor, string, string, []byte) (any, error) {
	s.hits.Add(1)
	return browser.StatusResult{}, nil
}
func TestBrowserLoopbackIsolation(t *testing.T) {
	t.Run("Should block browser requests to the daemon and reject alias hosts", func(t *testing.T) { // IT-019
		t.Parallel()
		target := new(countedBrowser)
		origin := browserHTTP(t, target)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", origin+"/api/browser/engine", nil)
		browserCheck(t, err)
		req.Host = "alias.example"
		resp, err := http.DefaultClient.Do(req)
		browserCheck(t, err)
		browserCheck(t, resp.Body.Close())
		if resp.StatusCode != 403 {
			t.Fatalf("DNS alias = %d", resp.StatusCode)
		}
		conn, resp, err := websocket.DefaultDialer.DialContext(
			ctx,
			"ws"+strings.TrimPrefix(origin, "http")+"/api/workspaces/ws/browsers/id/stream",
			http.Header{"Origin": {"https://evil.example"}},
		)
		if conn != nil {
			browserCheck(t, conn.Close())
		}
		if resp != nil {
			browserCheck(t, resp.Body.Close())
		}
		if err == nil || resp == nil || resp.StatusCode != 403 {
			t.Fatalf("upgrade = %v, %v", resp, err)
		}
		installer := headless.NewInstaller("", "")
		if installer.Status().State != "installed" {
			if os.Getenv("GITHUB_ACTIONS") == "true" {
				t.Fatal("Missing Chromium cache")
			}
			t.Skip("Chromium is unavailable")
		}
		pool := headless.NewPool(
			headless.Config{
				Installer:      installer,
				ProfileRoot:    t.TempDir(),
				DisableSandbox: os.Getenv("GITHUB_ACTIONS") == "true",
			},
		)
		m := browser.NewService(
			&browser.ServiceConfig{
				Installer: installer,
				Pool:      pool,
				Guard:     browser.NavGuard{Origins: []string{origin}},
			},
		)
		defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
		a := browser.Actor{Kind: browser.ActorHuman, ID: "operator", WorkspaceID: "ws", ProfileID: "profile"}
		tab, err := m.Open(ctx, a, browser.OpenRequest{Ephemeral: true})
		browserCheck(t, err)
		url := origin + "/api/browser/engine"
		_, err = m.Navigate(ctx, a, tab.TabID, browser.NavigateRequest{URL: url})
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeNavigationBlocked}) {
			t.Fatalf("navigation = %v", err)
		}
		_, err = m.Evaluate(
			ctx,
			a,
			tab.TabID,
			browser.EvaluateRequest{Expression: fmt.Sprintf("fetch(%q)", url), AwaitPromise: true},
		)
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeNavigationBlocked}) || target.hits.Load() != 0 {
			t.Fatalf("fetch = %v, hits = %d", err, target.hits.Load())
		}
	})
}

// Report a real TLS fixture through the same CDP exchange as a failed main document.
type certificatePage struct {
	delayedBrowserPage
	events chan browser.CDPEvent
	action chan string
	calls  atomic.Int32
}

func (p *certificatePage) SubscribeEvents(context.Context) (<-chan browser.CDPEvent, error) {
	return p.events, nil
}

func (p *certificatePage) Call(ctx context.Context, sid string, epoch uint64, method string, params, out any) error {
	switch method {
	case "Page.getFrameTree":
		return json.Unmarshal([]byte(`{"frameTree":{"frame":{"id":"root"}}}`), out)
	case "Security.handleCertificateError":
		p.action <- params.(map[string]any)["action"].(string)
		return nil
	case "Page.navigate":
		p.calls.Add(1)
		target := params.(map[string]string)["url"]
		for _, e := range []struct{ name, data string }{
			{"Network.requestWillBeSent", fmt.Sprintf(`{"type":"Document","requestId":"doc","frameId":"root","request":{"url":%q}}`, target)},
			{"Security.certificateError", fmt.Sprintf(`{"eventId":1,"requestURL":%q,"errorType":"net::ERR_CERT_AUTHORITY_INVALID"}`, target)},
		} {
			select {
			case p.events <- browser.CDPEvent{Method: e.name, Params: []byte(e.data)}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		select {
		case answer := <-p.action:
			if answer == "continue" {
				return nil
			}
			return json.Unmarshal([]byte(`{"errorText":"net::ERR_CERT_AUTHORITY_INVALID"}`), out)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return p.delayedBrowserPage.Call(ctx, sid, epoch, method, params, out)
}

func TestBrowserTrustCertificate(t *testing.T) {
	t.Parallel()
	for _, local := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should bind trust to one failure and workspace over UDS=%t", local), func(t *testing.T) {
			t.Parallel()
			site := httptest.NewTLSServer(http.NotFoundHandler())
			defer site.Close()
			other := httptest.NewTLSServer(http.NotFoundHandler())
			defer other.Close()
			p := &certificatePage{events: make(chan browser.CDPEvent), action: make(chan string, 1)}
			m := browser.NewService(
				&browser.ServiceConfig{
					OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) { return p, nil },
				},
			)
			defer func() { browserCheck(t, m.Shutdown(t.Context())) }()
			host := browserHTTP(t, m)
			socket := browserSocket(t, m)
			send := browserTabRequests(t, host, socket, "/api/workspaces/")
			var tab browser.TabSnapshot
			send(local, "POST", "ws/browsers", `{"ephemeral":true,"runtime":"headless"}`, 200, &tab)
			path := "ws/browsers/" + tab.TabID
			route := path + "/certificate-trust"
			navigate := func(target string) browser.TabSnapshot {
				t.Helper()
				var nav browser.NavigateResult
				send(local, "POST", path+"/navigate", fmt.Sprintf(`{"url":%q,"readiness":"none"}`, target), 200, &nav)
				var v browser.TabSnapshot
				send(local, "GET", path, "", 200, &v)
				if v.LoadError == nil || v.LoadError.Code != "net::ERR_CERT_AUTHORITY_INVALID" {
					t.Fatalf("missing certificate error for %s: %+v", target, v)
				}
				if nav.LoadError != v.LoadError.Code || nav.URL != v.LoadError.URL || nav.HTTPStatus != 0 {
					t.Fatalf("Navigate = %+v, tab failure = %+v", nav, v.LoadError)
				}
				return v
			}
			challenge := func(target string) string {
				t.Helper()
				v := navigate(target)
				if v.LoadError.Certificate == nil || !v.LoadError.Certificate.Trustable {
					t.Fatal(v.LoadError)
				}
				return fmt.Sprintf(`{"challenge_id":%q}`, v.LoadError.Certificate.ChallengeID)
			}
			var failure browser.Error
			first := challenge(site.URL + "/")
			send(local, "POST", "other/browsers/"+tab.TabID+"/certificate-trust", first, 404, &failure)
			for _, target := range []string{site.URL + "/", other.URL + "/"} {
				current := challenge(target)
				before := p.calls.Load()
				send(local, "POST", route, first, 409, &failure)
				if failure.Code != browser.ErrorCodeControlLost || p.calls.Load() != before {
					t.Fatal(failure)
				}
				first = current
			}
			if remote := navigate("https://example.org/"); remote.LoadError.Certificate != nil {
				t.Fatalf("Unexpected certificate details for a remote host: %+v", remote.LoadError.Certificate)
			}
			send(local, "POST", route, first, 400, &failure)
			body := challenge(site.URL + "/")
			base, client := host, http.DefaultClient
			if local {
				base, client = "http://localhost", socket
			}
			req, err := http.NewRequestWithContext(
				t.Context(),
				"POST",
				base+"/api/workspaces/"+route,
				strings.NewReader(body),
			)
			browserCheck(t, err)
			req.Header.Set(agentidentity.HeaderSessionID, "agent")
			resp, err := client.Do(req)
			browserCheck(t, err)
			browserCheck(t, resp.Body.Close())
			if resp.StatusCode != 403 {
				t.Fatal(resp.Status)
			}
			var result browser.TrustedCertificate
			send(local, "POST", route, body, 200, &result)
			if result.TabID != tab.TabID || result.Origin != site.URL || result.Fingerprint == "" {
				t.Fatal(result)
			}
			send(local, "POST", route, body, 409, &failure)
		})
	}
	t.Run("Should deny an App before dispatch", func(t *testing.T) {
		t.Parallel()
		auth := browserAppAuth{remotehost.NewConnectionRegistry()}
		host := browserHTTP(
			t,
			journalTransport{},
			httpapi.WithAppTokenAuth(auth, func(_, _ string) bool { return false }),
		)
		req, err := http.NewRequestWithContext(
			t.Context(),
			"POST",
			host+"/api/workspaces/ws/browsers/tab/certificate-trust",
			strings.NewReader(`{"challenge_id":"crt"}`),
		)
		browserCheck(t, err)
		req.Header.Set("Authorization", "Bearer cpz_app_fixture")
		req.Header.Set("Origin", "https://client.example")
		resp, err := http.DefaultClient.Do(req)
		browserCheck(t, err)
		browserCheck(t, resp.Body.Close())
		if resp.StatusCode != 403 {
			t.Fatal(resp.Status)
		}
	})
}
