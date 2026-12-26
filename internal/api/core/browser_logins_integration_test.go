//go:build integration

package core_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/httpapi"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/browserdata"
	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/importer"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/windowmanager"
)

const (
	loginsPath         = "/api/browser/logins"
	loginSourceProfile = "Default"
	loginSourceName    = "Synthetic person"
	loginSite          = "login.example"
	loginAgentSession  = "session-agent"
	loginIdleSession   = "session-idle"
	loginImportBody    = `{"source_profile":"Default","sites":null,"prompt_announced":true}`
	loginAllowSyncBody = `{"keep_in_sync":true,"prompt_announced":true}`
)

// loginStatuses is the HTTP column of the error table of the feature.
var loginStatuses = map[browser.ErrorCode]int{
	browser.ErrorCodeInvalidRequest:            http.StatusBadRequest,
	browser.ErrorCodeCookieImportDisabled:      http.StatusForbidden,
	browser.ErrorCodeOperatorOnly:              http.StatusForbidden,
	browser.ErrorCodePermissionDenied:          http.StatusForbidden,
	browser.ErrorCodeLoginImportLocalOnly:      http.StatusForbidden,
	browser.ErrorCodeLoginImportMissing:        http.StatusConflict,
	browser.ErrorCodeLoginImportNeedsApp:       http.StatusConflict,
	browser.ErrorCodeLoginImportBusy:           http.StatusConflict,
	browser.ErrorCodeLoginImportPromptRequired: http.StatusConflict,
	browser.ErrorCodeUnsupportedPlatform:       http.StatusUnprocessableEntity,
	browser.ErrorCodeLoginImportUnsignedDaemon: http.StatusUnprocessableEntity,
	browser.ErrorCodeLoginImportUnprotected:    http.StatusUnprocessableEntity,
	browser.ErrorCodeLoginImportCustomBrowser:  http.StatusUnprocessableEntity,
	browser.ErrorCodeImportUnavailable:         http.StatusServiceUnavailable,
}

func TestBrowserLogins(t *testing.T) {
	t.Run("Should give each identity the same rights over HTTP and UDS", testBrowserLoginRights)       // IT-006
	t.Run("Should give each refusal the same status over HTTP and UDS", testBrowserLoginRefusals)      // IT-006
	t.Run("Should let one import run for both transports", testBrowserLoginTurn)                       // IT-006
	t.Run("Should parse the retired import and name its replacement", testRetiredBrowserImportRequest) // IT-006
}

func testBrowserLoginRights(t *testing.T) {
	t.Parallel()
	h := newLoginHost(t)
	const (
		needsApp = browser.ErrorCodeLoginImportNeedsApp
		operator = browser.ErrorCodeOperatorOnly
		denied   = browser.ErrorCodePermissionDenied
	)
	rows := []struct {
		loginRequest
		status int
		// An empty code means that the identity gets the status of the row. The app window always gets it.
		withoutWindow, agent browser.ErrorCode
	}{
		{loginRequest{http.MethodGet, loginsPath, ""}, 200, "", ""},
		{loginRequest{http.MethodPost, loginsPath + "/source-profiles", ""}, 200, "", operator},
		{
			loginRequest{http.MethodGet, loginsPath + "/sites?source_profile=" + loginSourceProfile, ""},
			200, "", operator,
		},
		{loginRequest{http.MethodPost, loginsPath + "/import", loginImportBody}, 202, needsApp, operator},
		{loginRequest{http.MethodGet, loginsPath + "/operations/bli_0", ""}, 200, needsApp, operator},
		{loginRequest{http.MethodPatch, loginsPath, loginAllowSyncBody}, 202, needsApp, operator},
		{loginRequest{http.MethodPatch, loginsPath, `{"keep_in_sync":false}`}, 200, "", operator},
		{loginRequest{http.MethodPatch, loginsPath, `{"offer_dismissed":true}`}, 200, "", operator},
		{loginRequest{http.MethodDelete, loginsPath, ""}, 200, "", operator},
		{loginRequest{http.MethodDelete, loginsPath + "?outstanding=true", ""}, 200, "", operator},
	}
	remote := httpapi.NewRemoteOperatorHandler(true, httpapi.WithBrowserLogins(h.service))
	device := apitestutil.RemoteRequestContext(t, remoteproto.ScopeBrowserR, remoteproto.ScopeBrowserW)
	for _, row := range rows {
		// An agent has a CompozyOS profile only during a run, so an idle agent cannot read the coarse state.
		idle := row.agent
		if idle == "" {
			idle = denied
		}
		for _, caller := range []struct {
			name    string
			headers http.Header
			refusal browser.ErrorCode
		}{
			{"the app window", h.window, ""},
			{"the operator", nil, row.withoutWindow},
			{"an agent", loginAgent(loginAgentSession), row.agent},
			{"an agent without a run", loginAgent(loginIdleSession), idle},
			{"an unknown agent", loginAgent("session-unknown"), denied},
			{"a window with a wrong token", loginWindow("client:web", "wrong"), denied},
		} {
			answer := h.both(t, caller.headers, row.loginRequest)
			if caller.refusal != "" {
				answer.requireRefusal(t, caller.name, row.loginRequest, caller.refusal)
				continue
			}
			if answer.status != row.status || answer.header.Get("Cache-Control") != "no-store" {
				t.Fatalf(
					"%s of %s = %d %s, want %d",
					row.loginRequest,
					caller.name,
					answer.status,
					answer.body,
					row.status,
				)
			}
			if caller.name == "an agent" && answer.body != `{"supported":true,"enabled":true,"state":"paused"}` {
				t.Fatalf("The status of an agent = %s, want only the coarse state", answer.body)
			}
		}
		// An app token exists only over HTTP. Without an Origin, no route policy stops it before the handler.
		h.save(t)
		app := h.send(t, false, http.Header{"Authorization": {"Bearer cpz_app_fixture"}}, row.loginRequest)
		app.requireRefusal(t, "an app token", row.loginRequest, operator)
		reply := httptest.NewRecorder()
		remote.ServeHTTP(
			reply, httptest.NewRequestWithContext(device, row.method, row.path, strings.NewReader(row.body)),
		)
		loginAnswer{status: reply.Code, body: reply.Body.String()}.requireRefusal(
			t, "a remote device", row.loginRequest, browser.ErrorCodeLoginImportLocalOnly,
		)
	}
	var status importer.LoginImportStatus
	h.both(t, nil, loginRequest{http.MethodGet, loginsPath, ""}).decode(t, &status)
	if status.LoginImportDetails == nil || status.SourceProfile == nil ||
		status.SourceProfile.Name != loginSourceName || status.PausedReason != browserdata.LoginPausedKeyAccess {
		t.Fatalf("The status of the operator = %+v, want the details", status)
	}
}

func testBrowserLoginRefusals(t *testing.T) {
	t.Parallel()
	h := newLoginHost(t)
	start := loginRequest{http.MethodPost, loginsPath + "/import", loginImportBody}
	profiles := loginRequest{http.MethodPost, loginsPath + "/source-profiles", ""}
	sites := loginRequest{http.MethodGet, loginsPath + "/sites?source_profile=" + loginSourceProfile, ""}
	allow := loginRequest{http.MethodPatch, loginsPath, loginAllowSyncBody}
	stop := loginRequest{http.MethodPatch, loginsPath, `{"keep_in_sync":false}`}
	remove := loginRequest{http.MethodDelete, loginsPath, ""}
	for _, code := range []browser.ErrorCode{
		browser.ErrorCodeCookieImportDisabled, browser.ErrorCodeUnsupportedPlatform,
		browser.ErrorCodeLoginImportUnprotected, browser.ErrorCodeLoginImportUnsignedDaemon, browser.ErrorCodeLoginImportCustomBrowser,
	} {
		h.computer.refusal.Store(&code)
		for _, request := range []loginRequest{start, profiles, sites, allow} {
			h.both(t, h.window, request).requireRefusal(t, "the app window", request, code)
		}
		// The operator can always end the sync and remove the logins.
		for _, request := range []loginRequest{stop, remove} {
			if answer := h.both(t, nil, request); answer.status != http.StatusOK {
				t.Fatalf("%s with %s = %d %s, want 200", request, code, answer.status, answer.body)
			}
		}
	}
	h.computer.refusal.Store(nil)
	for _, request := range []loginRequest{
		{http.MethodPost, loginsPath + "/import", `{"source_profile":"","prompt_announced":true}`},
		{http.MethodPost, loginsPath + "/import", `{"source_profile":"Default","sites":[],"prompt_announced":true}`},
		{http.MethodPost, loginsPath + "/import", `{"source_profile":"Default","all":true}`},
		{http.MethodPost, loginsPath + "/import", loginImportBody + loginImportBody},
		{http.MethodPost, loginsPath + "/import", ""},
		{http.MethodPatch, loginsPath, `{"keep_in_sync":"yes"}`},
		{http.MethodGet, loginsPath + "/sites", ""},
		{http.MethodGet, loginsPath + "/sites?source=other&source_profile=" + loginSourceProfile, ""},
		{http.MethodPost, loginsPath + "/source-profiles?source=other", ""},
		{
			http.MethodPost, loginsPath + "/import",
			`{"source":"other","source_profile":"Default","prompt_announced":true}`,
		},
		// The daemon must not guess here, because the other removal ends the import.
		{http.MethodDelete, loginsPath + "?outstanding=maybe", ""},
		{http.MethodDelete, loginsPath + "?outstanding=", ""},
	} {
		h.both(t, h.window, request).requireRefusal(t, "the app window", request, browser.ErrorCodeInvalidRequest)
	}
	for _, request := range []loginRequest{
		{http.MethodPost, loginsPath + "/import", `{"source_profile":"Default","sites":null}`},
		{http.MethodPatch, loginsPath, `{"keep_in_sync":true}`},
	} {
		h.both(t, h.window, request).requireRefusal(
			t, "the app window", request, browser.ErrorCodeLoginImportPromptRequired,
		)
	}
	absent := loginRequest{http.MethodPost, loginsPath + "/source-profiles?source=" + importer.SourceDia, ""}
	h.both(t, h.window, absent).requireRefusal(
		t, "the app window", absent, browser.ErrorCodeUnsupportedPlatform,
	)
	h.row = browserdata.LoginImport{State: browserdata.LoginImportNone}
	for _, request := range []loginRequest{allow, stop, remove} {
		h.both(t, h.window, request).requireRefusal(t, "the app window", request, browser.ErrorCodeLoginImportMissing)
	}
	// An alert can be older than the end of its removal.
	finish := loginRequest{http.MethodDelete, loginsPath + "?outstanding=true", ""}
	if answer := h.both(t, h.window, finish); answer.status != http.StatusOK ||
		answer.body != `{"removed_sites":0,"waiting_destinations":[],"failed_destinations":[]}` {
		t.Fatalf("%s = %d %s, want an empty removal", finish, answer.status, answer.body)
	}
}

func testBrowserLoginTurn(t *testing.T) {
	t.Parallel()
	h := newLoginHost(t)
	start := loginRequest{http.MethodPost, loginsPath + "/import", loginImportBody}
	h.save(t)
	var status importer.LoginImportStatus
	h.computer.whilePromptOpen(func() {
		h.send(t, false, h.window, start).decode(t, &status)
		var joined importer.LoginImportStatus
		h.send(t, true, h.window, start).decode(t, &joined)
		if status.LoginImportDetails == nil || status.OperationID == "" || joined.LoginImportDetails == nil ||
			joined.OperationID != status.OperationID || joined.State != importer.StateImporting {
			t.Fatalf("The import over HTTP = %+v, over UDS = %+v, want one operation", status, joined)
		}
		for _, request := range []loginRequest{
			{http.MethodPost, loginsPath + "/import", `{"source_profile":"Default","sites":["login.example"]}`},
			{http.MethodPatch, loginsPath, loginAllowSyncBody},
			{http.MethodPatch, loginsPath, `{"keep_in_sync":false}`},
			{http.MethodDelete, loginsPath, ""},
		} {
			for _, local := range []bool{false, true} {
				h.send(t, local, h.window, request).requireRefusal(
					t, "the app window", request, browser.ErrorCodeLoginImportBusy,
				)
			}
		}
	})
	if operation := h.finish(t, status.OperationID); operation.Result != importer.OperationDone {
		t.Fatalf("The operation = %+v, want done", operation)
	}
	request := loginRequest{http.MethodGet, loginsPath + "/operations/bli_0", ""}
	var unknown importer.LoginImportOperation
	h.both(t, h.window, request).decode(t, &unknown)
	if unknown.OperationID != "bli_0" || unknown.Result != importer.OperationUnknown {
		t.Fatalf("An operation of an earlier daemon = %+v, want unknown", unknown)
	}
}

func testRetiredBrowserImportRequest(t *testing.T) {
	t.Parallel()
	h := newLoginHost(t)
	const (
		consent = `{"source":"chrome","source_profile":"Default","host_filter":"","import_consent_id":"consent-1"}`
		confirm = `{"source":"chrome","source_profile":"Default","confirm":true}`
		profile = "/browser-profiles/default"
	)
	imports := []loginRequest{
		{http.MethodPost, "/api" + profile + "/cookies/import", consent},
		{http.MethodPost, "/api" + profile + "/cookies/import", confirm},
		{http.MethodPost, "/api" + profile + "/cookies/import-batch", consent},
		{http.MethodPost, "/api/workspaces/ws" + profile + "/import", consent},
		{http.MethodPost, "/api/workspaces/ws" + profile + "/import", confirm},
		{http.MethodPost, "/api/workspaces/ws" + profile + "/cookies/import-batch", consent},
	}
	sources := loginRequest{http.MethodGet, "/api/browser/import-sources", ""}
	for _, request := range append(slices.Clone(imports), sources) {
		replacement := loginsPath + "/import"
		if request == sources {
			replacement = loginsPath + "/source-profiles"
		}
		answer := h.both(t, nil, request)
		answer.requireRefusal(t, "the operator", request, browser.ErrorCodeImportUnavailable)
		if answer.header.Get("Deprecation") != "true" ||
			!strings.Contains(answer.header.Get("Warning"), "Use "+replacement+" before v0.10.0.") ||
			!strings.Contains(answer.body, "POST "+loginsPath+"/import") {
			t.Fatalf("%s names no replacement: %v %s", request, answer.header, answer.body)
		}
		h.both(t, loginAgent(loginAgentSession), request).requireRefusal(
			t, "an agent", request, browser.ErrorCodeOperatorOnly,
		)
	}
	for _, request := range imports {
		request.body = `{"source":"chrome","source_profile":"Default"}`
		h.both(t, nil, request).requireRefusal(t, "the operator", request, browser.ErrorCodeInvalidRequest)
	}
	h.computer.refusal.Store(new(browser.ErrorCodeCookieImportDisabled))
	for _, request := range append(slices.Clone(imports), sources) {
		h.both(t, nil, request).requireRefusal(t, "the operator", request, browser.ErrorCodeCookieImportDisabled)
	}
}

// loginHost is one import service behind the HTTP server and the UDS server of a daemon.
type loginHost struct {
	computer *loginComputer
	service  *importer.Service
	host     string
	socket   *http.Client
	window   http.Header
	// row is the stored import before each request.
	row browserdata.LoginImport
}

func newLoginHost(t *testing.T) *loginHost {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
	browserCheck(t, err)
	t.Cleanup(func() { browserCheck(t, db.Close(context.WithoutCancel(t.Context()))) })
	computer := &loginComputer{BrowserLogins: &globaldb.BrowserLogins{DB: db.DB(), ReadDB: db.ReadDB()}}
	service := importer.New(t.Context(), importer.Config{
		Sources: map[string]importer.Source{importer.SourceChrome: computer}, Records: computer, Destinations: computer,
		SignIns: computer, RecordKey: computer, Gate: computer, KeyAnswer: computer,
		Enabled: func() bool { return computer.refuses(browser.ErrorCodeCookieImportDisabled) == "" },
		Report:  func(context.Context, importer.Event) {},
		Logger:  slog.New(slog.DiscardHandler),
	})
	t.Cleanup(func() { browserCheck(t, service.Close(context.WithoutCancel(t.Context()))) })
	windows, err := windowmanager.NewService(
		windowmanager.NewMemoryRepository(),
		windowmanager.NewMemoryWorkspaceResolver(windowmanager.UserDesktopWorkspaceID),
		nil,
		windowmanager.DefaultConfig(),
	)
	browserCheck(t, err)
	t.Cleanup(func() { browserCheck(t, windows.Close()) })
	window, err := windows.RegisterClient(t.Context(), windowmanager.ClientRegistration{
		WorkspaceID: windowmanager.UserDesktopWorkspaceID,
		ClientID:    "client:web",
		Kind:        windowmanager.ClientKindBrowser,
	})
	browserCheck(t, err)
	m := browser.NewService(&browser.ServiceConfig{
		OpenPage: func(context.Context, headless.Profile) (browser.PageDriver, error) {
			return new(delayedBrowserPage), nil
		},
	})
	t.Cleanup(func() { browserCheck(t, m.Shutdown(context.WithoutCancel(t.Context()))) })
	provider := apitestutil.SingleProfileWindowManagers{Manager: windows}
	sessions := loginSessions()
	auth := browserAppAuth{remotehost.NewConnectionRegistry()}
	return &loginHost{
		computer: computer,
		service:  service,
		host: browserHTTP(
			t, m,
			httpapi.WithSessionManager(sessions), httpapi.WithWindowManagerProvider(provider),
			httpapi.WithBrowserLogins(service),
			httpapi.WithAppTokenAuth(auth, func(string, string) bool { return true }),
		),
		socket: browserSocket(
			t, m,
			udsapi.WithSessionManager(sessions), udsapi.WithWindowManagerProvider(provider),
			udsapi.WithBrowserLogins(service),
		),
		window: loginWindow("client:web", window.AttachmentToken),
		row: browserdata.LoginImport{
			Source: importer.SourceChrome, SourceProfile: loginSourceProfile, SourceProfileName: loginSourceName,
			AllSites: true, KeepInSync: true,
			State: browserdata.LoginImportPaused, PausedReason: browserdata.LoginPausedKeyAccess,
			LastSyncedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC).UnixMilli(),
		},
	}
}

// loginSessions knows two sessions of an agent. Only one of them has an active run.
func loginSessions() *apitestutil.StubSessionManager {
	return &apitestutil.StubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			if id != loginAgentSession && id != loginIdleSession {
				return nil, session.ErrSessionNotFound
			}
			return apitestutil.NewSessionInfo(id), nil
		},
		ActivePromptRunFn: func(_ context.Context, id string) (session.PromptRunIdentity, error) {
			if id != loginAgentSession {
				return session.PromptRunIdentity{}, session.ErrPromptNotActive
			}
			return session.PromptRunIdentity{
				SessionID: id, RunID: "run-1", Generation: 1, ProfileID: store.DefaultProfileID,
			}, nil
		},
	}
}

func loginAgent(sessionID string) http.Header {
	headers := http.Header{}
	headers.Set(agentidentity.HeaderSessionID, sessionID)
	headers.Set(agentidentity.HeaderAgent, "coder")
	return headers
}

func loginWindow(clientID, token string) http.Header {
	headers := http.Header{}
	headers.Set("X-Compozy-Client-ID", clientID)
	headers.Set("X-Compozy-Client-Token", token)
	return headers
}

type loginRequest struct{ method, path, body string }

func (r loginRequest) String() string { return r.method + " " + r.path + " " + r.body }

type loginAnswer struct {
	status int
	header http.Header
	body   string
}

func (a loginAnswer) decode(t *testing.T, out any) {
	t.Helper()
	if a.status >= http.StatusBadRequest {
		t.Fatalf("answer = %d %s, want a success", a.status, a.body)
	}
	browserCheck(t, json.Unmarshal([]byte(a.body), out))
}

// requireRefusal also checks that the refusal gives no name of the import.
func (a loginAnswer) requireRefusal(t *testing.T, caller string, r loginRequest, want browser.ErrorCode) {
	t.Helper()
	var problem browser.Error
	browserCheck(t, json.Unmarshal([]byte(a.body), &problem))
	if a.status != loginStatuses[want] || problem.Code != want || problem.Message == "" {
		t.Fatalf("%s of %s = %d %s, want %d %s", r, caller, a.status, a.body, loginStatuses[want], want)
	}
	if strings.Contains(a.body, loginSourceName) || strings.Contains(a.body, loginSite) {
		t.Fatalf("%s of %s names the source or a site: %s", r, caller, a.body)
	}
}

func (h *loginHost) send(t *testing.T, local bool, headers http.Header, r loginRequest) loginAnswer {
	t.Helper()
	client, base := &http.Client{Timeout: 5 * time.Second}, h.host
	if local {
		client, base = h.socket, "http://localhost"
	}
	req, err := http.NewRequestWithContext(t.Context(), r.method, base+r.path, strings.NewReader(r.body))
	browserCheck(t, err)
	maps.Copy(req.Header, headers)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	browserCheck(t, err)
	body, err := io.ReadAll(resp.Body)
	browserCheck(t, err)
	browserCheck(t, resp.Body.Close())
	return loginAnswer{status: resp.StatusCode, header: resp.Header, body: string(body)}
}

// both sends one request over HTTP and then over UDS, each time with the same stored import. The answers must be
// equal. An import that starts here stays open until both transports have an answer, and it ends before both
// returns.
func (h *loginHost) both(t *testing.T, headers http.Header, r loginRequest) loginAnswer {
	t.Helper()
	var overHTTP, overUDS loginAnswer
	h.computer.whilePromptOpen(func() {
		h.save(t)
		overHTTP = h.send(t, false, headers, r)
		h.save(t)
		overUDS = h.send(t, true, headers, r)
	})
	if overHTTP.status != overUDS.status || overHTTP.body != overUDS.body {
		t.Fatalf("%s over HTTP = %d %s, over UDS = %d %s",
			r, overHTTP.status, overHTTP.body, overUDS.status, overUDS.body)
	}
	for _, name := range []string{"Cache-Control", "Content-Type", "Deprecation", "Warning"} {
		if got, want := overUDS.header.Get(name), overHTTP.header.Get(name); got != want {
			t.Fatalf("%s: the header %s over UDS = %q, over HTTP = %q", r, name, got, want)
		}
	}
	if overHTTP.status == http.StatusAccepted {
		var status importer.LoginImportStatus
		overHTTP.decode(t, &status)
		h.finish(t, status.OperationID)
	}
	return overHTTP
}

// save writes row as the stored import, whatever the last request did with it.
func (h *loginHost) save(t *testing.T) {
	t.Helper()
	stored, err := h.computer.LoginImport(t.Context(), store.DefaultProfileID)
	browserCheck(t, err)
	row := h.row
	row.ProfileID, row.CreatedAt, row.UpdatedAt = stored.ProfileID, stored.CreatedAt, stored.UpdatedAt
	_, err = h.computer.SaveLoginImport(t.Context(), row)
	browserCheck(t, err)
}

// finish waits until the operation ends.
func (h *loginHost) finish(t *testing.T, operationID string) importer.LoginImportOperation {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var operation importer.LoginImportOperation
		h.send(t, true, h.window, loginRequest{
			http.MethodGet, loginsPath + "/operations/" + operationID, "",
		}).decode(t, &operation)
		if operation.Result != importer.OperationRunning {
			return operation
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatalf("The operation = %+v, want an end", operation)
		}
	}
}

// loginComputer is the part of the import outside this layer: Chrome, macOS and the open browsers. The stored
// import is real.
type loginComputer struct {
	*globaldb.BrowserLogins
	// refusal is the reason why this computer cannot import logins. Nil means that it can.
	refusal atomic.Pointer[browser.ErrorCode]
	prompt  sync.Mutex
}

var (
	_ importer.Source       = (*loginComputer)(nil)
	_ importer.Records      = (*loginComputer)(nil)
	_ importer.Destinations = (*loginComputer)(nil)
	_ importer.SignIns      = (*loginComputer)(nil)
	_ importer.RecordKey    = (*loginComputer)(nil)
	_ importer.Gate         = (*loginComputer)(nil)
	_ importer.KeyAnswer    = (*loginComputer)(nil)
)

// whilePromptOpen runs check while macOS waits for the operator, so an import that check starts does not end.
func (c *loginComputer) whilePromptOpen(check func()) {
	c.prompt.Lock()
	defer c.prompt.Unlock()
	check()
}

// refuses returns the current refusal if it is one of codes.
func (c *loginComputer) refuses(codes ...browser.ErrorCode) browser.ErrorCode {
	if code := c.refusal.Load(); code != nil && slices.Contains(codes, *code) {
		return *code
	}
	return ""
}

func (c *loginComputer) Installed() bool {
	return c.refuses(browser.ErrorCodeUnsupportedPlatform) == ""
}

func (*loginComputer) Profiles(context.Context) ([]importer.SourceProfile, error) {
	return []importer.SourceProfile{{ID: loginSourceProfile, Name: loginSourceName, LastUsed: true}}, nil
}

func (*loginComputer) Sites(context.Context, string) ([]importer.Site, error) {
	return []importer.Site{{Site: loginSite, CookieCount: 1}}, nil
}

func (*loginComputer) Changed(
	_ context.Context, _ string, prev importer.SourceState,
) (importer.SourceState, []string, error) {
	return prev, nil, nil
}

func (c *loginComputer) Cookies(
	ctx context.Context, _ string, _ []string, access importer.KeyAccess,
) ([]browser.LoginSiteCookies, error) {
	if err := c.ProbeKey(ctx, access); err != nil {
		return nil, err
	}
	return []browser.LoginSiteCookies{{Site: loginSite, Fingerprint: []byte("synthetic")}}, nil
}

// ProbeKey always needs the operator, because the operator never selects Always Allow here.
func (c *loginComputer) ProbeKey(_ context.Context, access importer.KeyAccess) error {
	if access == importer.KeySilent {
		return importer.ErrPromptRequired
	}
	c.prompt.Lock()
	defer c.prompt.Unlock()
	return nil
}

// ApplyLogins stores only the import. The jars belong to the tests of the browser package.
func (c *loginComputer) ApplyLogins(
	ctx context.Context, profileID string, change browser.LoginChange,
) (browser.LoginApplyResult, error) {
	row, err := c.LoginImport(ctx, profileID)
	if err != nil {
		return browser.LoginApplyResult{}, err
	}
	next, err := change.Import(row)
	if err != nil {
		return browser.LoginApplyResult{}, err
	}
	if _, err := c.SaveLoginImport(ctx, *next); err != nil {
		return browser.LoginApplyResult{}, err
	}
	return browser.LoginApplyResult{Sites: 1}, nil
}

func (*loginComputer) LoginImportTarget(
	context.Context, browser.Actor, string, string,
) (browser.LoginImportTarget, error) {
	return browser.LoginImportTarget{Site: loginSite, BrowserProfile: importer.DefaultDestination}, nil
}

func (*loginComputer) CompleteLoginImport(context.Context, browser.Actor, string, string) error {
	return nil
}

func (*loginComputer) Prepare(context.Context) error { return nil }

func (*loginComputer) State(context.Context) browser.LoginKeyState { return browser.LoginKeyReady }

func (*loginComputer) Known() browser.LoginKeyState { return browser.LoginKeyReady }

func (c *loginComputer) Check(context.Context) browser.ErrorCode {
	return c.refuses(
		browser.ErrorCodeLoginImportUnprotected,
		browser.ErrorCodeLoginImportUnsignedDaemon,
		browser.ErrorCodeLoginImportCustomBrowser,
	)
}

func (*loginComputer) ProtectionMissing() bool { return false }

func (*loginComputer) KeyGranted(context.Context, string) (bool, error) { return false, nil }

func (*loginComputer) SetKeyGranted(context.Context, string, bool) error { return nil }
