package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	mcppkg "github.com/compozy/compozy/internal/mcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/procutil"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	toolspkg "github.com/compozy/compozy/internal/tools"
	compozyupdate "github.com/compozy/compozy/internal/update"
	"github.com/compozy/compozy/internal/vault"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
	mcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSettingsRuntimeInstalledExtensionsPalette(t *testing.T) {
	t.Parallel()

	t.Run("Should attach populated and dormant palette contributions", func(t *testing.T) {
		t.Parallel()
		var receivedLens extensionpkg.ProfileLens
		cfg := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()})
		cfg.WindowManager.Shortcuts["session.new"] = windowmanager.ShortcutBinding{"meta+KeyN"}
		cfg.WindowManager.Shortcuts["ext.notes.capture"] = windowmanager.ShortcutBinding{"alt+shift+KeyN"}
		surface := &settingsRuntimeSurface{
			config: cfg,
			extensions: settingsExtensionListStub{items: []contract.ExtensionPayload{{
				Name: "notes", Version: "0.1.0", Enabled: true, State: "running",
			}}},
			extensionRuntime: func() extensionRuntime {
				return settingsPaletteRuntimeStub{lens: &receivedLens, projection: extensionpkg.CmdPaletteProjection{
					Commands: []extensionpkg.CmdPaletteProjectedCommand{
						{ID: "ext.notes.capture", Title: "Capture note", Extension: "notes"},
						{
							ID: "ext.notes.recent", Title: "Recent notes", Extension: "notes",
							UnavailableReason: "extension notes is unhealthy (crash loop)",
						},
					},
					Views: []extensionpkg.CmdPaletteProjectedView{{
						ID: "ext.notes.browse", Title: "Browse notes", Extension: "notes",
						UnavailableReason: "extension notes is unhealthy (crash loop)",
					}},
					Defaults: []extensionpkg.CmdPaletteDefaultShortcut{{
						CommandID: "ext.notes.recent", Chord: "meta+KeyN", Extension: "notes", Active: true,
					}},
				}}
			},
		}
		installed, err := surface.InstalledExtensions(t.Context())
		if err != nil {
			t.Fatalf("InstalledExtensions() error = %v", err)
		}
		if len(installed) != 1 || installed[0].Palette == nil {
			t.Fatalf("InstalledExtensions() = %#v, want one palette attachment", installed)
		}
		if receivedLens.ID != string(cmdpalette.DefaultProfileLensID) || receivedLens.Name != "default" {
			t.Fatalf("CmdPaletteSettings() lens = %#v, want default profile lens", receivedLens)
		}
		palette := installed[0].Palette
		if len(palette.Commands) != 2 || len(palette.Views) != 1 {
			t.Fatalf("palette = %#v, want two commands and one view", palette)
		}
		if !slices.Equal(palette.Commands[0].Bindings, []string{"alt+shift+KeyN"}) || !palette.Commands[0].Available {
			t.Fatalf("capture command = %#v, want populated binding", palette.Commands[0])
		}
		if !palette.Commands[1].DefaultDormant || palette.Commands[1].Available ||
			palette.Commands[1].ConflictWith != "session.new" {
			t.Fatalf("recent command = %#v, want dormant unavailable contribution", palette.Commands[1])
		}
		if palette.Views[0].Available || !strings.Contains(palette.Views[0].Reason, "crash loop") {
			t.Fatalf("view contribution = %#v, want unhealthy reason", palette.Views[0])
		}
	})

	t.Run("Should wrap palette projection failures", func(t *testing.T) {
		t.Parallel()
		want := errors.New("palette projection failed")
		surface := &settingsRuntimeSurface{
			config: compozyconfig.DefaultWithHome(compozyconfig.HomePaths{HomeDir: t.TempDir()}),
			extensions: settingsExtensionListStub{items: []contract.ExtensionPayload{{
				Name: "notes", Enabled: true,
			}}},
			extensionRuntime: func() extensionRuntime {
				return settingsPaletteRuntimeStub{err: want}
			},
		}
		_, err := surface.InstalledExtensions(t.Context())
		if !errors.Is(err, want) {
			t.Fatalf("InstalledExtensions() error = %v, want wrapped %v", err, want)
		}
	})
}

// Invariant: the general section reads live counts and one catalog count. It hydrates no session and builds
// no health report, because a client that needs one setting of the section waits for it.
func TestSettingsRuntimeGeneralStatus(t *testing.T) {
	t.Parallel()
	listErr := errors.New("full catalog read")
	sessions := &fakeSessionManager{listAllErr: listErr}
	catalog := &settingsSessionCounterStub{total: 7}
	surface := &settingsRuntimeSurface{
		sessions: sessions, sessionCatalog: catalog, observer: &settingsSummaryObserver{},
	}
	status, err := surface.GeneralRuntimeStatus(t.Context())
	if err != nil {
		t.Fatalf("GeneralRuntimeStatus() error = %v", err)
	}
	if status.TotalSessions != 7 || status.ActiveSessions != 3 || status.ActiveAgents != 2 ||
		status.UptimeSeconds != 60 || status.Version != "1.2.3" {
		t.Fatalf("GeneralRuntimeStatus() = %+v, want the catalog count and the live summary", status)
	}
	catalog.err = errors.New("count failed")
	if _, err := surface.GeneralRuntimeStatus(t.Context()); !errors.Is(err, catalog.err) {
		t.Fatalf("GeneralRuntimeStatus() error = %v, want wrapped %v", err, catalog.err)
	}
	surface.sessionCatalog = nil
	if _, err := surface.GeneralRuntimeStatus(t.Context()); !errors.Is(err, listErr) {
		t.Fatalf("GeneralRuntimeStatus() fallback error = %v, want wrapped %v", err, listErr)
	}
}

type settingsSessionCounterStub struct {
	total int64
	err   error
}

func (s *settingsSessionCounterStub) CountSessions(context.Context) (int64, error) {
	return s.total, s.err
}

type settingsSummaryObserver struct {
	fakeObserver
}

func (*settingsSummaryObserver) Health(context.Context) (observe.Health, error) {
	return observe.Health{}, errors.New("unexpected health report")
}

func (*settingsSummaryObserver) RuntimeSummary(context.Context) (observe.RuntimeSummary, error) {
	return observe.RuntimeSummary{UptimeSeconds: 60, ActiveSessions: 3, ActiveAgents: 2, Version: "1.2.3"}, nil
}

type settingsExtensionListStub struct {
	items []contract.ExtensionPayload
	err   error
}

func (s settingsExtensionListStub) List(context.Context) ([]contract.ExtensionPayload, error) {
	return s.items, s.err
}

type settingsPaletteRuntimeStub struct {
	projection extensionpkg.CmdPaletteProjection
	err        error
	lens       *extensionpkg.ProfileLens
}

func (s settingsPaletteRuntimeStub) Start(context.Context) error  { return nil }
func (s settingsPaletteRuntimeStub) Stop(context.Context) error   { return nil }
func (s settingsPaletteRuntimeStub) Reload(context.Context) error { return nil }
func (s settingsPaletteRuntimeStub) Get(string) (*extensionpkg.Extension, error) {
	return nil, errors.New("unexpected Get")
}
func (s settingsPaletteRuntimeStub) HookDeclarations(context.Context) ([]hookspkg.HookDecl, error) {
	return nil, nil
}
func (s settingsPaletteRuntimeStub) InspectPackageResources(
	context.Context,
	string,
) (*extensionpkg.Extension, error) {
	return nil, errors.New("unexpected InspectPackageResources")
}
func (s settingsPaletteRuntimeStub) CmdPaletteSettings(
	_ string,
	profileLens extensionpkg.ProfileLens,
) (extensionpkg.CmdPaletteProjection, error) {
	if s.lens != nil {
		*s.lens = profileLens
	}
	return s.projection, s.err
}

func TestSettingsRuntimeSurfaceTransportParityStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                   string
		host                   string
		wantHTTPMutationParity bool
	}{
		{
			name:                   "loopback ipv4",
			host:                   "127.0.0.1",
			wantHTTPMutationParity: true,
		},
		{
			name:                   "localhost",
			host:                   "localhost",
			wantHTTPMutationParity: true,
		},
		{
			name:                   "wildcard ipv4",
			host:                   "0.0.0.0",
			wantHTTPMutationParity: false,
		},
		{
			name:                   "non loopback",
			host:                   "192.168.1.25",
			wantHTTPMutationParity: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			surface := &settingsRuntimeSurface{
				config: compozyconfig.Config{
					HTTP: compozyconfig.HTTPConfig{Host: tc.host},
				},
			}

			status, err := surface.TransportParityStatus(t.Context())
			if err != nil {
				t.Fatalf("TransportParityStatus() error = %v", err)
			}

			want := settingspkg.TransportParityStatus{
				Known:          true,
				SettingsHTTP:   tc.wantHTTPMutationParity,
				SettingsUDS:    true,
				ExtensionsHTTP: tc.wantHTTPMutationParity,
				ExtensionsUDS:  true,
			}
			if status != want {
				t.Fatalf("TransportParityStatus() = %#v, want %#v", status, want)
			}
		})
	}
}

func TestSettingsRuntimeSurfaceMCPAuthStatusSurvivesStoreReopen(t *testing.T) {
	t.Run("Should preserve MCP auth status after reopening the backing store", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		path := filepath.Join(t.TempDir(), store.GlobalDatabaseName)
		first, err := openDaemonTestGlobalDBAtPath(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(first) error = %v", err)
		}

		expiresAt := time.Date(2126, 5, 1, 12, 0, 0, 0, time.UTC)
		target := globalMCPTestTarget("remote-docs")
		server := compozyconfig.MCPServer{
			Name: "remote-docs", Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://mcp.example.com",
			Auth: compozyconfig.MCPAuthConfig{
				Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
				IssuerURL:    "https://issuer.example.com",
				ClientID:     "compozy-cli",
				Scopes:       []string{"mcp.read", "mcp.write"},
			},
		}
		cfg, err := mcpauth.ServerConfigFromMCP(ctx, target, server, nil)
		if err != nil {
			t.Fatalf("ServerConfigFromMCP() error = %v", err)
		}
		fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
		if err != nil {
			t.Fatalf("ServerDefinitionFingerprint() error = %v", err)
		}
		if err := first.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
			Target: target, DefinitionFingerprint: fingerprint, Issuer: "https://issuer.example.com",
			ClientID: "compozy-cli", Scopes: []string{"mcp.read", "mcp.write"},
			AccessToken: "access-secret", RefreshToken: "refresh-secret", TokenType: "Bearer",
			ExpiresAt: expiresAt, ObtainedAt: expiresAt.Add(-time.Hour),
		}); err != nil {
			t.Fatalf("SaveMCPAuthToken() error = %v", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		reopened, err := openDaemonTestGlobalDBAtPath(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		defer func() {
			if err := reopened.Close(ctx); err != nil {
				t.Fatalf("Close(reopened) error = %v", err)
			}
		}()

		manager, err := newSettingsMCPAuthManagerWithConfig(reopened, nil)
		if err != nil {
			t.Fatalf("newSettingsMCPAuthManagerWithConfig() error = %v", err)
		}
		surface := &settingsRuntimeSurface{
			digestKey:      []byte("test installation key"),
			mcpAuthStore:   reopened,
			mcpAuthManager: manager,
		}
		status, err := surface.MCPAuthStatus(ctx, target, server)
		if err != nil {
			t.Fatalf("MCPAuthStatus() error = %v", err)
		}
		if status.Status != mcpauth.StatusAuthenticated {
			t.Fatalf("MCPAuthStatus().Status = %q, want %q", status.Status, mcpauth.StatusAuthenticated)
		}
		if !status.TokenPresent || !status.Refreshable {
			t.Fatalf("MCPAuthStatus() = %#v, want token present and refreshable", status)
		}
		if status.ExpiresAt == nil || !status.ExpiresAt.Equal(expiresAt) {
			t.Fatalf("MCPAuthStatus().ExpiresAt = %v, want %v", status.ExpiresAt, expiresAt)
		}
	})
}

func TestSettingsRuntimeSurfaceMCPAuthAllowsOperatorLoopback(t *testing.T) {
	// Invariant: boot and status reads can renew a stored grant without discovery or browser login.
	// Owner: daemon OAuth composition. Canonical suite: operator-loopback auth, real SQLite/HTTP.
	t.Run("Should renew stored OAuth at boot", func(t *testing.T) {
		t.Parallel()
		testMCPBackgroundRenewal(t, "boot")
	})
	t.Run("Should renew OAuth after a status read without blocking the reader", func(t *testing.T) {
		t.Parallel()
		testMCPBackgroundRenewal(t, "settings")
	})
	t.Run("Should renew OAuth after a native status read", func(t *testing.T) {
		t.Parallel()
		testMCPBackgroundRenewal(t, "native")
	})
	// Invariant: the background renewal owns one live occurrence without a session or replay.
	t.Run("Should publish one live notice when background renewal ends a grant", func(t *testing.T) {
		t.Parallel()
		testMCPBackgroundGrantRejection(t)
	})
	// Invariant: a stored grant never renews while its source is unapproved or off.
	// Owner: daemon OAuth composition. Canonical suite: operator-loopback auth, real SQLite/HTTP.
	t.Run("Should renew a project grant only while consent is current and the server is enabled", func(t *testing.T) {
		t.Parallel()
		testMCPBackgroundRenewalConsent(t)
	})
	// Invariant: successful login and call-time renewal clear only the server's auth-related dead mark.
	// Owner: daemon OAuth/reliability composition; canonical suite: operator-loopback auth, real SQLite/HTTP.
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should recover durable auth failures with manual exchange %t", manual), func(t *testing.T) {
			t.Parallel()
			testSettingsMCPAuthRecovery(t, manual)
		})
	}
	t.Run("Should discover tools by renewing an expired token from a stored CIMD registration", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		fixture := mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026),
			mcpfixture.OAuthConfig{ClientIDMetadataDocumentSupported: true, OmitRefreshScope: true})
		db := openDaemonTestGlobalDB(t)
		const redirectURI = "http://127.0.0.1:2123/api/mcp/oauth/callback"
		oauthConfig := compozyconfig.MCPOAuthConfig{RedirectURI: redirectURI}
		manager, err := newSettingsMCPAuthManagerWithAuthorization(db, nil, db, nil, oauthConfig, nil)
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{
			digestKey: []byte("test installation key"), mcpAuthStore: db, mcpAuthManager: manager,
			config: compozyconfig.Config{MCP: compozyconfig.MCPConfig{OAuth: oauthConfig}},
		}
		target := globalMCPTestTarget("cimd-fixture")
		server := compozyconfig.MCPServer{
			Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: fixture.Endpoints.MCPURL,
		}
		cfg, err := mcpauth.ServerConfigFromMCP(ctx, target, server, nil)
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
		if err != nil {
			t.Fatal(err)
		}
		const clientID = "https://client.example/.well-known/mcp-client.json"
		if _, err := db.SaveMCPAuthRegistration(ctx, mcpauth.ClientRegistration{
			Target: target, DefinitionFingerprint: fingerprint, ResourceURL: fixture.Endpoints.MCPURL,
			Issuer: fixture.Endpoints.IssuerURL, ClientID: clientID,
			RedirectURL: redirectURI,
		}, mcpauth.RegistrationSecrets{}); err != nil {
			t.Fatal(err)
		}
		expiredAt := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		if err := db.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
			Target: target, DefinitionFingerprint: fingerprint, Issuer: fixture.Endpoints.IssuerURL,
			ClientID: clientID, AccessToken: "expired-fixture-access", RefreshToken: mcpfixture.RefreshToken,
			Scopes: []string{"tools.read"}, ObtainedAt: expiredAt.Add(-time.Hour), ExpiresAt: expiredAt,
		}); err != nil {
			t.Fatal(err)
		}
		before, err := surface.MCPAuthStatus(ctx, target, server)
		if err != nil || before.Status != mcpauth.StatusExpired || !before.Refreshable || !before.TokenPresent {
			t.Fatalf("expired auth status = %+v, err = %v", before, err)
		}
		runtime, err := surface.MCPServerRuntimeStatus(ctx, target, server)
		if err != nil || runtime.State != settingspkg.MCPServerRuntimeStateReady || runtime.ToolCount == 0 {
			t.Fatalf("discovery across CIMD expiry: %+v, err = %v", runtime, err)
		}
		after, err := surface.MCPAuthStatus(ctx, target, server)
		if err != nil || after.Status != mcpauth.StatusAuthenticated || !after.Refreshable || !after.TokenPresent {
			t.Fatalf("renewed auth status = %+v, err = %v", after, err)
		}
		if !slices.Equal(after.Scopes, []string{"tools.read"}) {
			t.Fatalf("renewed auth status scopes = %v, want tools.read", after.Scopes)
		}
		requests := fixture.Requests()
		if len(requests.Registration) != 0 || len(requests.Token) != 1 ||
			requests.Token[0].Get("grant_type") != "refresh_token" || requests.Token[0].Get("client_id") != clientID ||
			requests.Token[0].Has("client_secret") {
			t.Fatal("discovery did not renew through the original CIMD client")
		}
	})
	t.Run("Should discover and complete OAuth for optional plugin header credentials", func(t *testing.T) {
		t.Parallel()
		fixture := mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026),
			mcpfixture.OAuthConfig{MCPPath: "/v1/mcp"})
		db := openDaemonTestGlobalDB(t)
		secrets, err := vault.NewService(db, compozyconfig.NewVaultKeyProvider(filepath.Dir(db.Path()), nil))
		if err != nil {
			t.Fatal(err)
		}
		manager, err := newSettingsMCPAuthManagerWithAuthorization(
			db, nil, db, secrets.ResolveRef, compozyconfig.MCPOAuthConfig{}, nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{
			digestKey: []byte("test installation key"), mcpAuthManager: manager, mcpAuthStore: db,
			secretResolver: secrets.ResolveRef, secretRefs: secrets,
		}
		target := globalMCPTestTarget("mcp")
		target.Owner = "extension:fixture"
		server := compozyconfig.MCPServer{
			AgentPlugin: true,
			Name:        target.ServerName, Owner: target.Owner, Transport: compozyconfig.MCPServerTransportHTTP,
			URL: fixture.Endpoints.MCPURL + "?referrer_ide=claude-code-plugin&plugin_version=0.7.17",
			Headers: map[string]string{
				"DD_API_KEY": "${DD_API_KEY:-}", "DD_APPLICATION_KEY": "${DD_APPLICATION_KEY:-}",
				"X-Datadog-MCP-Toolsets": "${DD_MCP_TOOLSETS:-}",
			},
			InputValues: map[string]compozyconfig.MCPInputValue{
				"DD_API_KEY": {}, "DD_APPLICATION_KEY": {}, "DD_MCP_TOOLSETS": {},
			},
		}
		ctx := t.Context()
		status, err := surface.MCPServerRuntimeStatus(ctx, target, server)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateAuthRequired {
			t.Fatalf("runtime state = %q, err = %v, want OAuth challenge", status.State, err)
		}
		const callback = "http://127.0.0.1:2123/api/mcp/oauth/callback"
		begin, err := surface.MCPAuthBegin(ctx, target, server, callback)
		if err != nil {
			t.Fatal(err)
		}
		loginURL, err := url.Parse(begin.AuthorizationURL)
		if err != nil || loginURL.Query().Get("resource") != fixture.Endpoints.MCPURL {
			t.Fatal("sign-in did not use the advertised query-free resource")
		}
		auth, err := surface.MCPAuthExchange(ctx, target, server, mcpauth.ExchangeInput{
			RedirectURL: callback + "?state=" + url.QueryEscape(begin.State) + "&code=" + mcpfixture.AuthorizationCode,
		})
		if err != nil || auth.Status != mcpauth.StatusAuthenticated {
			t.Fatalf("exchange status = %q, err = %v", auth.Status, err)
		}
		status, err = surface.MCPServerRuntimeStatus(ctx, target, server)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateReady || status.ToolCount == 0 {
			t.Fatalf("authenticated runtime = %#v, err = %v", status, err)
		}
		for _, headers := range fixture.Requests().MCPHeaders {
			if headers.Values("DD_API_KEY") != nil || headers.Values("DD_APPLICATION_KEY") != nil {
				t.Fatal("an unset credential header reached the MCP server")
			}
		}
	})

	t.Run("Should render template inputs through OAuth begin status and callback", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int32
		var authorizationServer *httptest.Server
		authorizationHandler := http.HandlerFunc(func(
			writer http.ResponseWriter,
			request *http.Request,
		) {
			if request.URL.Path == "/token" {
				writer.Header().Set("Content-Type", "application/json")
				payload := []byte(`{"access_token":"test-token","token_type":"Bearer","expires_in":3600}`)
				if _, err := writer.Write(payload); err != nil {
					t.Error(err)
				}
				return
			}
			requests.Add(1)
			if request.URL.Path != "/.well-known/oauth-authorization-server" {
				http.NotFound(writer, request)
				return
			}
			writer.Header().Set("Content-Type", "application/json")
			if _, err := fmt.Fprintf(
				writer,
				`{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,`+
					`"code_challenge_methods_supported":["S256"]}`,
				authorizationServer.URL,
				authorizationServer.URL+"/authorize",
				authorizationServer.URL+"/token",
			); err != nil {
				t.Errorf("write authorization metadata: %v", err)
			}
		})
		authorizationServer = httptest.NewServer(authorizationHandler)
		defer authorizationServer.Close()

		ctx := t.Context()
		database, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		defer func() {
			if err := database.Close(t.Context()); err != nil {
				t.Fatalf("Close() error = %v", err)
			}
		}()
		manager, err := newSettingsMCPAuthManagerWithConfig(database, database)
		if err != nil {
			t.Fatalf("newSettingsMCPAuthManagerWithConfig() error = %v", err)
		}
		target := globalMCPTestTarget("local-oauth")
		server := compozyconfig.MCPServer{
			Name:        target.ServerName,
			Transport:   compozyconfig.MCPServerTransportHTTP,
			URL:         "${BASE}/mcp",
			InputValues: map[string]compozyconfig.MCPInputValue{"BASE": {Value: authorizationServer.URL}},
			Auth: compozyconfig.MCPAuthConfig{
				Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
				IssuerURL:    "${BASE}",
				ClientID:     "compozy-local",
			},
		}

		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key"), mcpAuthManager: manager}
		result, err := surface.MCPAuthBegin(
			ctx,
			target,
			server,
			"http://127.0.0.1:2123/api/mcp/oauth/callback",
		)
		if err != nil {
			t.Fatalf("MCPAuthBegin() error = %v", err)
		}
		if !strings.HasPrefix(result.AuthorizationURL, authorizationServer.URL+"/authorize?") {
			t.Fatalf("AuthorizationURL = %q, want local authorization endpoint", result.AuthorizationURL)
		}
		status, err := surface.MCPAuthStatus(ctx, target, server)
		if err != nil || status.RemoteURL != authorizationServer.URL+"/mcp" {
			t.Fatalf("status = %+v, error = %v", status, err)
		}
		authorize, err := url.Parse(result.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		callback := "http://127.0.0.1:2123/api/mcp/oauth/callback?code=test-code&state=" + url.QueryEscape(
			authorize.Query().Get("state"),
		)
		status, err = surface.MCPAuthCompleteCallback(ctx, target, server, callback)
		if err != nil || status.Status != mcpauth.StatusAuthenticated {
			t.Fatalf("callback status = %+v, error = %v", status, err)
		}
		if server.URL != "${BASE}/mcp" || server.Auth.IssuerURL != "${BASE}" {
			t.Fatalf("auth mutated published templates: %+v", server)
		}
		if got := requests.Load(); got != 1 {
			t.Fatalf("authorization metadata requests = %d, want 1", got)
		}
	})
}

func testMCPBackgroundRenewal(t *testing.T, trigger string) {
	t.Helper()
	ctx := t.Context()
	fixture := mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026), mcpfixture.OAuthConfig{})
	db := openDaemonTestGlobalDB(t)
	target := globalMCPTestTarget("renewal-fixture")
	server := compozyconfig.MCPServer{
		Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: fixture.Endpoints.MCPURL,
		Auth: compozyconfig.MCPAuthConfig{
			Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
			IssuerURL:    fixture.Endpoints.IssuerURL, ClientID: "fixture-client", Scopes: []string{"tools.read"},
		},
	}
	state := &bootState{
		cfg: compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{server}}, registry: db,
		mcpDigestKeys:     vault.NewMCPDigestKeyProvider(t.TempDir()),
		mcpAuthGeneration: mcpauth.NewMutationGeneration(), mcpAuthRenewal: newMCPAuthRenewalQueue(),
	}
	surface, err := newSettingsRuntimeSurface(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	saveExpiredMCPGrant(t, surface, target, server)
	if trigger != "boot" {
		// Isolate the read trigger from the startup scan. The manager still uses real SQLite.
		surface.mcpAuthStore = nil
	}
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var firstRequest sync.Once
	surface.mcpAuthManager, err = newSettingsMCPAuthManagerWithAuthorization(
		db, nil, db, nil, compozyconfig.MCPOAuthConfig{},
		func(ctx context.Context, cfg mcpauth.ServerConfig) error {
			firstRequest.Do(func() { close(entered) })
			select {
			case <-release:
				return authorizeMCPAuthNetwork(ctx, state, cfg)
			case <-ctx.Done():
				return ctx.Err()
			}
		}, state.mcpAuthGeneration,
	)
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	surface.startMCPAuthRenewal(ctx, ready, &bootCleanup{})
	t.Cleanup(func() {
		unblock()
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stopOwnedWorker(stopCtx, mcpAuthRenewalLabel, state.runtimeWorkers.mcpAuthRenewal); err != nil {
			t.Error(err)
		}
	})
	close(ready)
	readExpired := func() {
		t.Helper()
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		status, err := surface.MCPAuthStatus(readCtx, target, server)
		if err != nil || !status.CanRenewExpired() {
			t.Fatalf("status before renewal = %+v, err = %v", status, err)
		}
	}
	switch trigger {
	case "settings":
		readExpired()
	case "native":
		_, provider, err := (*Daemon)(nil).newDaemonMCPToolProvider(state)
		if err != nil {
			t.Fatal(err)
		}
		status, err := provider.Status(
			ctx,
			toolspkg.SourceRef{Kind: toolspkg.SourceMCP, RawServerName: server.Name},
			"",
		)
		if err != nil || status.Status != string(mcpauth.StatusExpired) || !status.Refreshable {
			t.Fatalf("native status before renewal = %+v, err = %v", status, err)
		}
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the first OAuth request")
	}
	for range 3 {
		readExpired()
	}
	unblock()
	waitForConditionWithin(t, "renewed MCP OAuth token", 5*time.Second, func() bool {
		status, err := surface.MCPAuthStatus(ctx, target, server)
		return err == nil && status.Status == mcpauth.StatusAuthenticated && status.Refreshable
	})
	requests := fixture.Requests()
	if len(requests.Token) != 1 || requests.Token[0].Get("grant_type") != "refresh_token" ||
		len(requests.Authorization) != 0 {
		t.Fatal("expected one refresh grant and no browser authorization")
	}
}

func testMCPBackgroundGrantRejection(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	var requests atomic.Int32
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			base := "http://" + r.Host
			if _, err := fmt.Fprintf(
				w,
				`{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"code_challenge_methods_supported":["S256"]}`,
				base,
				base+"/authorize",
				base+"/token",
			); err != nil {
				t.Error(err)
			}
		case "/token":
			requests.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			if _, err := io.WriteString(
				w,
				`{"error":"invalid_grant","error_description":"private provider text"}`,
			); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(issuer.Close)
	db := openDaemonTestGlobalDB(t)
	target := globalMCPTestTarget("renewal-fixture")
	server := compozyconfig.MCPServer{
		Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: issuer.URL + "/mcp",
		Auth: compozyconfig.MCPAuthConfig{
			Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
			IssuerURL:    issuer.URL,
			ClientID:     "fixture-client",
		},
	}
	manager := &session.Manager{}
	state := &bootState{
		cfg: compozyconfig.Config{MCPServers: []compozyconfig.MCPServer{server}}, registry: db, sessions: manager,
		mcpDigestKeys: vault.NewMCPDigestKeyProvider(t.TempDir()), mcpAuthGeneration: mcpauth.NewMutationGeneration(),
	}
	state.mcpAuthGeneration.SetGrantRejectionNotifier(state.publishMCPAuthGrantRejected)
	surface, err := newSettingsRuntimeSurface(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	saveExpiredMCPGrant(t, surface, target, server)
	scope := session.CatalogScope{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AllWorkspaces: true}
	events, cancel, err := manager.SubscribeSessionCatalogEvents(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()

	surface.renewMCPAuthAtBoot(ctx)
	surface.renewMCPAuthAtBoot(ctx)
	status, err := surface.MCPAuthStatus(ctx, target, server)
	if err != nil || status.Status != mcpauth.StatusNeedsLogin || requests.Load() != 1 {
		t.Fatalf("background rejection status = %+v, err = %v, refresh attempts = %d", status, err, requests.Load())
	}
	select {
	case event := <-events:
		notice := event.MCPAuthGrantRejection
		if event.Name != session.CatalogEventNameMCPAuthGrantRejected || event.SessionID != "" ||
			notice == nil || notice.Target != target.Normalize() || notice.Failure.OAuthError != "invalid_grant" {
			t.Fatalf("unexpected rejection event: %+v", event)
		}
	default:
		t.Fatal("background renewal emitted no live notice")
	}
	select {
	case event := <-events:
		t.Fatalf("repeated renewal emitted another notice: %+v", event)
	default:
	}
	scope.Replay = true
	replayed, cancelReplay, err := manager.SubscribeSessionCatalogEvents(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelReplay()
	select {
	case event := <-replayed:
		t.Fatalf("reconnect replayed the desktop notice: %+v", event)
	default:
	}
}

func testMCPBackgroundRenewalConsent(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	state, req := newMCPConsentFixture(t)
	fixture := mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026), mcpfixture.OAuthConfig{})
	req.Server.Command = ""
	req.Server.Transport = compozyconfig.MCPServerTransportHTTP
	req.Server.URL = fixture.Endpoints.MCPURL
	req.Server.Auth = compozyconfig.MCPAuthConfig{
		Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
		IssuerURL:    fixture.Endpoints.IssuerURL, ClientID: "fixture-client", Scopes: []string{"tools.read"},
	}
	target := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: req.Server.Name}
	publish := func(revision int64, disabled bool) {
		server := req.Server
		server.Disabled = new(disabled)
		state.mcpServerCatalog.Replace(revision, []resources.Record[compozyconfig.MCPServer]{
			{ID: "workspace-server", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace,
				ID: req.WorkspaceID}, Spec: server},
		})
	}
	publish(2, false)
	state.mcpAuthGeneration = mcpauth.NewMutationGeneration()
	surface, err := newSettingsRuntimeSurface(nil, state)
	if err != nil {
		t.Fatal(err)
	}
	saveExpiredMCPGrant(t, surface, target, req.Server)
	key := mcpAuthRenewalKey{target: target.Normalize()}
	surface.renewMCPAuth(ctx, key)
	if got := len(fixture.Requests().Token); got != 0 {
		t.Fatalf("unapproved source sent %d OAuth grants", got)
	}
	digest, err := state.mcpDefinitionDigest(req.Server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (settingsMCPConsent{state: state}).ApproveMCP(ctx, req, digest, false); err != nil {
		t.Fatal(err)
	}
	publish(3, true)
	surface.renewMCPAuth(ctx, key)
	if got := len(fixture.Requests().Token); got != 0 {
		t.Fatalf("disabled source sent %d OAuth grants", got)
	}
	publish(4, false)
	surface.renewMCPAuth(ctx, key)
	status, err := surface.MCPAuthStatus(ctx, target, req.Server)
	if err != nil || status.Status != mcpauth.StatusAuthenticated || len(fixture.Requests().Token) != 1 {
		t.Fatalf("approved renewal status = %+v, %v", status, err)
	}
}

func saveExpiredMCPGrant(
	t *testing.T, surface *settingsRuntimeSurface, target mcpauth.Target, server compozyconfig.MCPServer,
) {
	t.Helper()
	ctx := t.Context()
	cfg, err := surface.mcpAuthServerConfig(ctx, target, server)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
	if err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := surface.mcpAuthStore.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
		Target: target, DefinitionFingerprint: fingerprint, Issuer: cfg.IssuerURL,
		ClientID: cfg.ClientID, AccessToken: "expired-fixture-access", RefreshToken: mcpfixture.RefreshToken,
		Scopes: cfg.Scopes, ExpiresAt: expiredAt, ObtainedAt: expiredAt.Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
}

func testSettingsMCPAuthRecovery(t *testing.T, manual bool) {
	t.Helper()
	ctx := t.Context()
	fixture := mcpfixture.StartOAuthHTTP(t, mcpfixture.MustNew(mcpfixture.ProfileModern2026), mcpfixture.OAuthConfig{})
	db := openDaemonTestGlobalDB(t)
	now := time.Now().UTC()
	for _, id := range []string{"ws-auth-recovery", "ws-other"} {
		if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID: id, Name: id, RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	generation := mcpauth.NewMutationGeneration()
	manager, err := newSettingsMCPAuthManagerWithAuthorization(db, nil, db, nil,
		compozyconfig.MCPOAuthConfig{}, nil, generation)
	if err != nil {
		t.Fatal(err)
	}
	surface := &settingsRuntimeSurface{
		digestKey: []byte("test installation key"), mcpAuthStore: db, mcpAuthManager: manager,
		mcpAuthGeneration: generation, deadEntities: deadentity.New(db, deadentity.WithPermanentFailureThreshold(1)),
	}
	target := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "ws-auth-recovery", ServerName: "fixture"}
	server := compozyconfig.MCPServer{Name: target.ServerName, Transport: "http", URL: fixture.Endpoints.MCPURL,
		Auth: compozyconfig.MCPAuthConfig{Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
			IssuerURL: fixture.Endpoints.IssuerURL, ClientID: "fixture-client"}}
	key, tracked, err := surface.settingsMCPDeadEntityKey(ctx, target, server.Name)
	if err != nil || !tracked {
		t.Fatalf("dead entity key: %v, tracked=%t", err, tracked)
	}
	other := key
	other.WorkspaceID = "ws-other"
	mark := func(key store.DeadEntityKey, reason string) {
		t.Helper()
		if err := surface.deadEntities.RecordFailure(ctx, key, deadentity.FailurePermanent, reason); err != nil {
			t.Fatal(err)
		}
	}
	assertDead := func(key store.DeadEntityKey, want bool) {
		t.Helper()
		status, err := surface.deadEntities.Status(ctx, key)
		if err != nil || status.Dead != want {
			t.Fatalf("dead status=%+v, err=%v, want dead=%t", status, err, want)
		}
	}
	mark(key, "mcp_auth_expired")
	mark(other, "mcp_auth_expired")
	login := func() {
		t.Helper()
		begin, err := surface.MCPAuthBegin(ctx, target, server, "http://127.0.0.1:2123/api/mcp/oauth/callback")
		if err != nil {
			t.Fatal(err)
		}
		callback := begin.CallbackURL + "?state=" + url.QueryEscape(
			begin.State,
		) + "&code=" + mcpfixture.AuthorizationCode
		var status mcpauth.Status
		if manual {
			status, err = surface.MCPAuthExchange(ctx, target, server, mcpauth.ExchangeInput{RedirectURL: callback})
		} else {
			status, err = surface.MCPAuthCompleteCallback(ctx, target, server, callback)
		}
		if err != nil || status.Status != mcpauth.StatusAuthenticated {
			t.Fatalf("login status=%+v, %v", status, err)
		}
	}
	login()
	assertDead(key, false)
	assertDead(other, true)
	mark(key, "connection refused")
	login()
	assertDead(key, true)
	if err := surface.deadEntities.RecordSuccess(ctx, key); err != nil {
		t.Fatal(err)
	}
	mark(key, "mcp auth refresh failed")
	token, err := db.GetMCPAuthToken(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	token.ExpiresAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := db.SaveMCPAuthToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	executor, err := surface.newMCPProbeExecutor(target, server)
	if err != nil {
		t.Fatal(err)
	}
	source := toolspkg.SourceRef{Kind: toolspkg.SourceMCP, Owner: server.Name, RawServerName: server.Name}
	if tools, err := executor.ListTools(ctx, source); err != nil || len(tools) == 0 {
		t.Fatalf("real discovery across expiry: %d tools, %v", len(tools), err)
	}
	assertDead(key, false)
	assertDead(other, true)
	requests := fixture.Requests().Token
	if len(requests) != 3 || requests[2].Get("grant_type") != "refresh_token" {
		t.Fatal("expected two sign-ins followed by one call-time refresh")
	}
}

func TestSettingsRuntimeSurfaceMCPAuthStatusResolvesClientSecretRef(t *testing.T) {
	// Invariant: unavailable auth status preserves normalized definition ownership.
	// Owner: daemon settings runtime surface; canonical suite: settings_test.go.
	t.Run("Should keep bare status available after the token database closes", func(t *testing.T) {
		t.Parallel()
		database := openDaemonTestGlobalDB(t)
		manager, err := newSettingsMCPAuthManagerWithConfig(database, database)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key"), mcpAuthManager: manager}
		target := globalMCPTestTarget("bare-remote")
		server := compozyconfig.MCPServer{
			Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://mcp.example.com",
		}
		status, err := surface.MCPAuthStatus(t.Context(), target, server)
		if err != nil {
			t.Fatal(err)
		}
		if status.Status != mcpauth.StatusUnconfigured || status.AuthType != "" || status.Diagnostic != "" ||
			status.TokenPresent {
			t.Fatalf("bare remote was gated by a token read failure: %#v", status)
		}
		if status.Owner != target.Normalize().Owner || status.ServerName != target.ServerName ||
			status.Scope != target.Scope || status.WorkspaceID != target.WorkspaceID {
			t.Fatalf("storage failure lost target identity: %#v", status)
		}
		server.Auth = compozyconfig.MCPAuthConfig{Registration: compozyconfig.MCPAuthRegistrationAuto}
		if _, err := surface.MCPAuthStatus(
			t.Context(),
			target,
			server,
		); err == nil ||
			!strings.Contains(err.Error(), "closed") {
			t.Fatalf("explicit OAuth lost its database error: %v", err)
		}
	})

	t.Run("Should leave a bare remote unconfigured when the token store is unavailable", func(t *testing.T) {
		t.Parallel()
		target := globalMCPTestTarget("bare-remote")
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
		status, err := surface.MCPAuthStatus(t.Context(), target, compozyconfig.MCPServer{
			Name: target.ServerName, Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://mcp.example.com",
		})
		if err != nil {
			t.Fatal(err)
		}
		if status.Status != mcpauth.StatusUnconfigured || status.AuthType != "" || status.Diagnostic != "" ||
			status.TokenPresent {
			t.Fatalf("bare remote was incorrectly gated by unavailable OAuth storage: %#v", status)
		}
		if status.Owner != target.Normalize().Owner || status.ServerName != target.ServerName ||
			status.Scope != target.Scope || status.WorkspaceID != target.WorkspaceID {
			t.Fatalf("unconfigured status lost target identity: %#v, want %#v", status, target.Normalize())
		}
	})

	for _, owner := range []string{"", "manual", "extension:remote-docs"} {
		t.Run("Should retain auth owner when the token store is unavailable "+owner, func(t *testing.T) {
			t.Parallel()
			target := globalMCPTestTarget("remote-docs")
			target.Owner = owner
			surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
			status, err := surface.MCPAuthStatus(t.Context(), target, compozyconfig.MCPServer{
				Name: "remote-docs", Owner: owner,
				Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://mcp.example.com",
				Auth: compozyconfig.MCPAuthConfig{Registration: compozyconfig.MCPAuthRegistrationAuto},
			})
			if err != nil {
				t.Fatal(err)
			}
			if status.Owner != target.Normalize().Owner || status.ServerName != target.ServerName ||
				status.Scope != target.Scope || status.WorkspaceID != target.WorkspaceID {
				t.Fatalf("unavailable status lost target identity: %#v, want %#v", status, target.Normalize())
			}
			if status.Status != mcpauth.StatusNeedsLogin || status.Diagnostic != "token store unavailable" ||
				status.TokenPresent {
				t.Fatalf("unexpected unavailable status: %#v", status)
			}
		})
	}

	t.Run("Should resolve MCP client_secret_ref before computing auth status", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		secrets, err := vault.NewService(db, vault.NewFileKeyProvider(t.TempDir(), nil))
		if err != nil {
			t.Fatal(err)
		}
		canonicalRef := "vault:mcp/user/remote-docs/oauth/client-secret"
		if _, err := secrets.PutSecret(ctx, canonicalRef, "oauth-client-secret", "client-secret"); err != nil {
			t.Fatal(err)
		}
		called := false
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key"),
			secretResolver: func(_ context.Context, ref string) (string, error) {
				called = true
				if ref != canonicalRef {
					t.Fatalf("secret resolver ref = %q, want remote-docs client secret ref", ref)
				}
				value, err := secrets.ResolveRef(ctx, ref)
				if err == nil && value != "client-secret" {
					t.Fatal("stored client secret did not decrypt")
				}
				return value, err
			},
		}

		status, err := surface.MCPAuthStatus(ctx, globalMCPTestTarget("remote-docs"), compozyconfig.MCPServer{
			Name:      "remote-docs",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       "https://mcp.example.com",
			Auth: compozyconfig.MCPAuthConfig{
				Registration:    compozyconfig.MCPAuthRegistrationPreRegistered,
				IssuerURL:       "https://issuer.example.com",
				ClientID:        "compozy-cli",
				ClientSecretRef: "vault:mcp/global/remote-docs/oauth/client-secret",
			},
		})
		if err != nil {
			t.Fatalf("MCPAuthStatus() error = %v", err)
		}
		if !called {
			t.Fatal("MCPAuthStatus() did not resolve client_secret_ref")
		}
		if got, want := status.Status, mcpauth.StatusNeedsLogin; got != want {
			t.Fatalf("MCPAuthStatus().Status = %q, want %q", got, want)
		}
	})
}

func TestSettingsRuntimeSurfaceMCPServerRuntimeStatus(t *testing.T) {
	// Invariant: settings keeps a safe upstream diagnostic and reflects an observed bearer rejection.
	// Owner: daemon Settings runtime; canonical suite: TestSettingsRuntimeSurfaceMCPServerRuntimeStatus.
	t.Run(
		"Should redact upstream diagnostics and require sign-in after a bound token gets HTTP 401",
		func(t *testing.T) {
			t.Parallel()
			const access, refresh = "opaque-fixture-access", "opaque-fixture-refresh"
			var httpStatus atomic.Int32
			httpStatus.Store(http.StatusBadRequest)
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if r.Header.Get("Authorization") != "Bearer "+access {
					t.Error("MCP request missing the bound bearer credential")
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if code := int(httpStatus.Load()); code != http.StatusBadRequest {
					w.WriteHeader(code)
					return
				}
				var request struct{ ID json.RawMessage }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				if err := json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      request.ID,
					"error": map[string]any{
						"code":    -32047,
						"message": "upstream fixture refused discovery " + access + " " + refresh,
					},
				}); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(endpoint.Close)
			definition := compozyconfig.MCPServer{
				Name: "fixture", Transport: compozyconfig.MCPServerTransportHTTP, URL: endpoint.URL,
				Auth: compozyconfig.MCPAuthConfig{
					Registration: compozyconfig.MCPAuthRegistrationPreRegistered, ClientID: "fixture-client",
					IssuerURL: "https://issuer.example.test",
				},
			}
			target := globalMCPTestTarget(definition.Name)
			store := openDaemonTestGlobalDB(t)
			generation := mcpauth.NewMutationGeneration()
			manager, err := newSettingsMCPAuthManagerWithAuthorization(
				store, nil, store, nil, compozyconfig.MCPOAuthConfig{}, nil, generation,
			)
			if err != nil {
				t.Fatal(err)
			}
			surface := &settingsRuntimeSurface{
				digestKey: []byte("test installation key"), mcpAuthStore: store,
				mcpAuthManager: manager, mcpAuthGeneration: generation,
			}
			cfg, err := surface.mcpAuthServerConfig(t.Context(), target, definition)
			if err != nil {
				t.Fatal(err)
			}
			fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
			if err != nil {
				t.Fatal(err)
			}
			token := mcpauth.TokenRecord{
				Target: target, DefinitionFingerprint: fingerprint, Issuer: cfg.IssuerURL, ClientID: cfg.ClientID,
				AccessToken: access, RefreshToken: refresh, TokenType: "Bearer",
			}
			if err := store.SaveMCPAuthToken(t.Context(), token); err != nil {
				t.Fatal(err)
			}
			for _, check := range []struct {
				name       string
				code       int
				state      settingspkg.MCPServerRuntimeState
				reason     toolspkg.ReasonCode
				diagnostic string
				auth       mcpauth.StatusValue
			}{
				{"Should report a redacted JSON-RPC rejection", http.StatusBadRequest, settingspkg.MCPServerRuntimeStateRuntimeUnavailable,
					toolspkg.ReasonMCPUnreachable, "JSON-RPC error -32047: upstream fixture refused discovery", mcpauth.StatusAuthenticated},
				{"Should report the upstream HTTP 503", http.StatusServiceUnavailable, settingspkg.MCPServerRuntimeStateRuntimeUnavailable,
					toolspkg.ReasonMCPUnreachable, "upstream HTTP 503", mcpauth.StatusAuthenticated},
				{"Should require sign-in after a non-refreshable token is rejected", http.StatusUnauthorized, settingspkg.MCPServerRuntimeStateAuthRequired,
					toolspkg.ReasonMCPAuthRequired, "rejected the stored token (HTTP 401)", mcpauth.StatusNeedsLogin},
			} {
				t.Run(check.name, func(t *testing.T) {
					if check.code == http.StatusUnauthorized {
						token.RefreshToken = ""
						if err := store.SaveMCPAuthToken(t.Context(), token); err != nil {
							t.Fatal(err)
						}
					}
					httpStatus.Store(int32(check.code))
					status, err := surface.CheckMCPServerRuntime(t.Context(), target, definition)
					if err != nil || status.State != check.state || status.Reason != string(check.reason) ||
						!strings.Contains(status.Diagnostic, check.diagnostic) {
						t.Fatalf("HTTP %d, status=%+v, err=%v", check.code, status, err)
					}
					if strings.Contains(status.Diagnostic, access) || strings.Contains(status.Diagnostic, refresh) {
						t.Fatal("runtime diagnostic exposed a fixture token")
					}
					authStatus, err := surface.MCPAuthStatus(t.Context(), target, definition)
					if err != nil || authStatus.Status != check.auth {
						t.Fatalf("HTTP %d, auth status=%+v, err=%v", check.code, authStatus, err)
					}
				})
			}
			if _, err := store.GetMCPAuthToken(t.Context(), target); err != nil {
				t.Fatalf("rejection discarded stored credentials: %v", err)
			}
		},
	)

	// Invariant: an unreadable credential affects only its own Settings item; replaced definitions remain probeable.
	// Owner: daemon Settings composition; canonical suite: TestSettingsRuntimeSurfaceMCPServerRuntimeStatus.
	t.Run("Should list healthy remotes alongside invalid implicit credentials", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		home := testHomePaths(t)
		if err := os.WriteFile(filepath.Join(home.HomeDir, compozyconfig.MCPJSONName), []byte(`{"mcpServers":{
			"unreadable":{"url":"https://mcp.example.test"},
			"stale":{"url":"https://mcp.example.test"},
			"open":{"url":"https://mcp.example.test"}
		}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		store := openDaemonTestGlobalDB(t)
		manager, err := newSettingsMCPAuthManagerWithConfig(store, store)
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{
			digestKey: []byte("test installation key"), mcpAuthStore: store, mcpAuthManager: manager,
		}
		for _, name := range []string{"unreadable", "stale"} {
			target := globalMCPTestTarget(name)
			cfg, err := surface.mcpAuthServerConfig(ctx, target, compozyconfig.MCPServer{
				Name: name, Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://previous.example.test",
			})
			if err != nil {
				t.Fatal(err)
			}
			fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target: target, DefinitionFingerprint: fingerprint, Issuer: "https://issuer.example.test",
				ClientID: "fixture-client", AccessToken: "fixture-access", TokenType: "Bearer",
			}); err != nil {
				t.Fatal(err)
			}
		}
		prefix, err := vault.MCPSecretOwnerPrefix(globalMCPTestTarget("unreadable").VaultTarget())
		if err != nil {
			t.Fatal(err)
		}
		if err := store.DeleteVaultSecret(ctx, prefix+"oauth/access-token"); err != nil {
			t.Fatal(err)
		}
		profiles, err := profilepkg.NewManager(profilepkg.WithStore(store), profilepkg.WithHomePaths(home))
		if err != nil {
			t.Fatal(err)
		}
		service, err := settingspkg.NewService(home, settingspkg.Dependencies{
			ProfileResolver: profiles, AttentionWorkspaceMutes: store, MCPAuth: surface, MCPRuntime: surface,
		})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := service.ListCollection(ctx, settingspkg.CollectionRequest{
			Collection: settingspkg.CollectionMCPServers, CachedRuntimeStatus: true,
		})
		if err != nil || len(listing.MCPServers) != 3 {
			t.Fatalf("MCP list returned %d items, %v", len(listing.MCPServers), err)
		}
		for _, item := range listing.MCPServers {
			if item.Name != "unreadable" {
				if item.AuthStatus == nil || item.AuthStatus.Status != mcpauth.StatusUnconfigured {
					t.Fatalf("%s remote lost its unconfigured auth status: %+v", item.Name, item.AuthStatus)
				}
				continue
			}
			if item.AuthStatus == nil || item.AuthStatus.Status != mcpauth.StatusInvalid ||
				item.RuntimeStatus == nil || item.RuntimeStatus.State != settingspkg.MCPServerRuntimeStateAuthInvalid {
				t.Fatalf("%s did not report per-item invalid auth", item.Name)
			}
		}
	})

	t.Run(
		"Should refuse to present sign-in for a plugin header rejection without a resource challenge",
		func(t *testing.T) {
			t.Parallel()
			endpoint := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(http.StatusUnauthorized)
			}))
			t.Cleanup(endpoint.Close)
			target := globalMCPTestTarget("fixture")
			target.Owner = "extension:fixture"
			server := compozyconfig.MCPServer{
				AgentPlugin: true,
				Name:        target.ServerName, Owner: target.Owner, Transport: compozyconfig.MCPServerTransportHTTP,
				URL: endpoint.URL, Headers: map[string]string{"DD_API_KEY": "${DD_API_KEY:-}"},
				InputValues: map[string]compozyconfig.MCPInputValue{"DD_API_KEY": {}},
			}
			surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
			status, err := surface.MCPServerRuntimeStatus(t.Context(), target, server)
			if err != nil || status.State != settingspkg.MCPServerRuntimeStatePermissionDenied {
				t.Fatalf("runtime state = %q, err = %v, want connection failure", status.State, err)
			}
		},
	)

	// Invariant: passive MCP status never probes and only reuses fresh observations of the same identity.
	// Owner: daemon Settings runtime; canonical suite: MCPServerRuntimeStatus.
	t.Run("Should share a background probe after the first reader disconnects", func(t *testing.T) {
		t.Parallel()
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
		surface.mcpStatusCache.start(t.Context())
		target := globalMCPTestTarget("docs")
		definition := compozyconfig.MCPServer{
			Name: "docs", Transport: compozyconfig.MCPServerTransportHTTP, URL: "https://example.com/mcp",
		}
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		done := make(chan error, 2)
		var calls atomic.Int64
		probe := func(ctx context.Context) {
			calls.Add(1)
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
			done <- ctx.Err()
		}
		first, cancel := context.WithCancel(t.Context())
		defer cancel()
		for index, reader := range []context.Context{first, t.Context()} {
			status, err := surface.MCPServerRefreshingRuntimeStatus(reader, target, definition, probe)
			if err != nil || !status.Checking || status.ObservedAt != nil {
				t.Fatalf("reader %d = %+v, %v", index, status, err)
			}
			if index == 0 {
				<-entered
				cancel()
			}
		}
		close(release)
		if err := <-done; err != nil || calls.Load() != 1 {
			t.Fatalf("probes = %d, error = %v", calls.Load(), err)
		}
	})

	t.Run("Should bound background discovery and discard queued work after an identity change", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			surface := &settingsRuntimeSurface{
				digestKey:         []byte("test installation key"),
				mcpAuthGeneration: mcpauth.NewMutationGeneration(),
			}
			workers := daemonRuntimeWorkers{mcpStatusRefresh: surface.mcpStatusCache.start(t.Context())}
			const limit = settingspkg.MaxConcurrentMCPRuntimeProbes
			started := make(chan string, limit+2)
			schedule := func(name string) {
				t.Helper()
				target := globalMCPTestTarget(name)
				definition := compozyconfig.MCPServer{Name: name, Command: "fixture"}
				status, err := surface.MCPServerRefreshingRuntimeStatus(
					t.Context(),
					target,
					definition,
					func(probe context.Context) {
						started <- name
						<-probe.Done()
					},
				)
				if err != nil || !status.Checking {
					t.Fatalf("schedule %s = %+v, %v", name, status, err)
				}
				synctest.Wait()
			}
			for i := range limit {
				schedule(fmt.Sprintf("docs-%d", i))
			}
			schedule("old-auth")
			schedule("next")
			if got := len(started); got != limit {
				t.Fatalf("concurrent probes = %d, want %d", got, limit)
			}
			for range limit {
				<-started
			}
			if _, err := surface.mcpAuthGeneration.Advance(globalMCPTestTarget("old-auth")); err != nil {
				t.Fatal(err)
			}
			surface.InvalidateMCPServerRuntimeStatus(globalMCPTestTarget("docs-0"))
			synctest.Wait()
			if len(started) != 1 || <-started != "next" {
				t.Fatal("a queued probe used old credentials or the next probe did not start")
			}
			schedule("pending-shutdown")
			drain := workerShutdown{ctx: t.Context()}
			workers.stop(&drain)
			var errs []error
			drain.wait(&errs)
			if len(errs) > 0 || len(started) != 0 || len(surface.mcpStatusCache.refreshing) != 0 {
				t.Fatalf("shutdown started queued work or retained active probes: %v", errs)
			}
			scheduleAfterStop, err := surface.MCPServerRefreshingRuntimeStatus(
				t.Context(),
				globalMCPTestTarget("stopped"),
				compozyconfig.MCPServer{Name: "stopped", Command: "fixture"},
				func(context.Context) { t.Error("probe started after shutdown") },
			)
			if err != nil || scheduleAfterStop.Checking {
				t.Fatalf("after shutdown = %+v, %v", scheduleAfterStop, err)
			}
		})
	})

	t.Run("Should discard old observations after two intervals or a server switch", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
			cache := &surface.mcpStatusCache
			cache.start(t.Context())
			target := globalMCPTestTarget("docs")
			server := compozyconfig.MCPServer{Name: "docs", Command: "fixture"}
			key, err := surface.mcpStatusKey(t.Context(), target, server)
			if err != nil {
				t.Fatal(err)
			}
			observed := time.Now()
			cache.entries = map[settingsMCPStatusKey]settingsMCPStatusEntry{
				key: {status: readyMCPRuntimeStatus(2, "test"), observedAt: observed},
			}
			probe := func(ctx context.Context) { <-ctx.Done() }
			now := observed.Add(defaultSettingsMCPStatusMaxAge)
			surface.now = func() time.Time { return now }
			status, err := surface.MCPServerRefreshingRuntimeStatus(t.Context(), target, server, probe)
			if err != nil || !status.Checking || status.ObservedAt == nil || !status.ObservedAt.Equal(observed) ||
				status.State != settingspkg.MCPServerRuntimeStateReady {
				t.Fatalf("first stale interval = %+v, %v", status, err)
			}
			synctest.Wait()
			now = observed.Add(2 * defaultSettingsMCPStatusMaxAge)
			status, err = surface.MCPServerRefreshingRuntimeStatus(t.Context(), target, server, probe)
			if err != nil || !status.Checking || status.ObservedAt != nil ||
				status.State != settingspkg.MCPServerRuntimeStateUnknown {
				t.Fatalf("expired observation = %+v, %v", status, err)
			}
			surface.InvalidateMCPServerRuntimeStatus(target)
			synctest.Wait()
			now = observed
			status, err = surface.MCPServerCachedRuntimeStatus(t.Context(), target, server)
			if err != nil || status.State != settingspkg.MCPServerRuntimeStateUnknown ||
				status.Reason != "not_observed" {
				t.Fatalf("after switch = %+v, %v", status, err)
			}
		})
	})

	for _, tc := range []struct {
		name       string
		invalidate string
		want       settingspkg.MCPServerRuntimeState
	}{
		{"Should reject an in-flight live observation after invalidation of the same server", "docs", settingspkg.MCPServerRuntimeStateUnknown},
		{"Should retain an in-flight live observation after invalidation of another server", "other", settingspkg.MCPServerRuntimeStateReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			started, resume := make(chan struct{}), make(chan struct{})
			pause := sync.OnceFunc(func() {
				close(started)
				<-resume
			})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			handler := mcp.NewStreamableHTTPHandler(
				func(*http.Request) *mcp.Server { return newSettingsMCPTestServer() },
				&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
			)
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				pause()
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(endpoint.Close)
			target := globalMCPTestTarget("docs")
			definition := compozyconfig.MCPServer{
				Name:      "docs",
				Transport: compozyconfig.MCPServerTransportHTTP,
				URL:       endpoint.URL,
			}
			surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
			type result struct {
				status settingspkg.MCPServerRuntimeStatus
				err    error
			}
			done := make(chan result, 1)
			go func() {
				status, err := surface.CheckMCPServerRuntime(t.Context(), target, definition)
				done <- result{status, err}
			}()
			select {
			case <-started:
			case early := <-done:
				t.Fatalf("live probe ended before discovery: %+v", early)
			}
			surface.InvalidateMCPServerRuntimeStatus(globalMCPTestTarget(tc.invalidate))
			release()
			if live := <-done; live.err != nil || live.status.State != settingspkg.MCPServerRuntimeStateReady {
				t.Fatalf("live probe = %+v", live)
			}
			cached, err := surface.MCPServerCachedRuntimeStatus(t.Context(), target, definition)
			if err != nil || cached.State != tc.want {
				t.Fatalf("cached status = %+v, error = %v, want %s", cached, err, tc.want)
			}
			if _, err := surface.MCPServerRuntimeStatus(t.Context(), target, definition); err != nil {
				t.Fatal(err)
			}
			cached, err = surface.MCPServerCachedRuntimeStatus(t.Context(), target, definition)
			if err != nil || cached.State != settingspkg.MCPServerRuntimeStateReady || cached.ObservedAt == nil {
				t.Fatalf("new observation = %+v, error = %v", cached, err)
			}
		})
	}
	t.Run("Should reuse bounded observations without network and invalidate changed identities", func(t *testing.T) {
		t.Parallel()
		var requests atomic.Int64
		handler := mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return newSettingsMCPTestServer() },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
		)
		server := httptest.NewServer(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); handler.ServeHTTP(w, r) }),
		)
		t.Cleanup(server.Close)
		now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
		health := mcppkg.NewRuntimeHealthRegistry()
		runtime := mcppkg.RuntimeHealthKey{InstanceName: "docs", BundleGeneration: "one", ServerName: "docs"}
		surface := &settingsRuntimeSurface{
			digestKey:         []byte("test installation key"),
			now:               func() time.Time { return now },
			mcpStatusMaxAge:   2 * defaultSettingsMCPStatusMaxAge,
			mcpAuthGeneration: mcpauth.NewMutationGeneration(),
			mcpHealthRegistry: health,
			mcpHealthKey: func(context.Context, mcpauth.Target) (mcppkg.RuntimeHealthKey, error) {
				return health.ResolveKey(runtime), nil
			},
		}
		target := globalMCPTestTarget("docs")
		definition := compozyconfig.MCPServer{
			Name:      "docs",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       server.URL,
		}
		passive := func(want settingspkg.MCPServerRuntimeState) {
			t.Helper()
			before := requests.Load()
			status, err := surface.MCPServerCachedRuntimeStatus(t.Context(), target, definition)
			if err != nil || status.State != want || requests.Load() != before {
				t.Fatalf("passive status=%+v, %v, requests=%d -> %d", status, err, before, requests.Load())
			}
		}
		passive(settingspkg.MCPServerRuntimeStateUnknown)
		status, err := surface.MCPServerRuntimeStatus(t.Context(), target, definition)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateReady || requests.Load() == 0 {
			t.Fatalf("explicit status=%+v, %v", status, err)
		}
		passive(settingspkg.MCPServerRuntimeStateReady)
		cached, err := surface.MCPServerRefreshingRuntimeStatus(t.Context(), target, definition, func(context.Context) {
			t.Error("a fresh observation must not start a probe")
		})
		if err != nil || cached.Checking || cached.ObservedAt == nil || !cached.ObservedAt.Equal(now) {
			t.Fatalf("cached observation = %+v, %v", cached, err)
		}
		observation := health.Begin(health.ResolveKey(runtime))
		health.RecordFailure(observation, errors.New("live discovery failed"))
		passive(settingspkg.MCPServerRuntimeStateRuntimeUnavailable)
		health.RecordFailure(health.Begin(health.ResolveKey(runtime)), toolspkg.NewValidationError(
			"tools", toolspkg.ReasonSchemaInvalid, "invalid tool",
		))
		live, err := surface.MCPServerCachedRuntimeStatus(t.Context(), target, definition)
		if err != nil || live.FailureClass != "schema" || live.Reason != "mcp_unreachable" {
			t.Fatalf("live status=%+v, %v", live, err)
		}
		health.RecordSuccess(health.Begin(health.ResolveKey(runtime)))
		passive(settingspkg.MCPServerRuntimeStateReady)
		now = now.Add(defaultSettingsMCPStatusMaxAge)
		passive(settingspkg.MCPServerRuntimeStateReady)
		now = now.Add(defaultSettingsMCPStatusMaxAge)
		passive(settingspkg.MCPServerRuntimeStateUnknown)
		if _, err := surface.MCPServerRuntimeStatus(t.Context(), target, definition); err != nil {
			t.Fatal(err)
		}
		passive(settingspkg.MCPServerRuntimeStateReady)
		original := definition.URL
		definition.URL += "/changed"
		passive(settingspkg.MCPServerRuntimeStateUnknown)
		definition.URL = original
		if _, err := surface.mcpAuthGeneration.Advance(target); err != nil {
			t.Fatal(err)
		}
		passive(settingspkg.MCPServerRuntimeStateUnknown)
		if _, err := surface.MCPServerRuntimeStatus(t.Context(), target, definition); err != nil {
			t.Fatal(err)
		}
		runtime.BundleGeneration = "two"
		passive(settingspkg.MCPServerRuntimeStateUnknown)
		runtime.BundleGeneration = "one"
		target.Owner = "extension:other"
		passive(settingspkg.MCPServerRuntimeStateUnknown)
	})

	t.Run("Should discard skipped approval states after consent is granted", func(t *testing.T) {
		t.Parallel()
		state, req := newMCPConsentFixture(t)
		surface := &settingsRuntimeSurface{state: state, digestKey: testMCPDigestKey(t, state)}
		target := mcpauth.Target{
			Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: req.Server.Name,
		}
		waiting, err := surface.MCPServerRuntimeStatus(t.Context(), target, req.Server)
		if err != nil || waiting.State != mcpWaitingApproval {
			t.Fatalf("waiting=%+v, %v", waiting, err)
		}
		digest, err := state.mcpDefinitionDigest(req.Server)
		if err != nil {
			t.Fatal(err)
		}
		consent := settingsMCPConsent{state: state}
		if _, err := consent.ApproveMCP(t.Context(), req, digest, false); err != nil {
			t.Fatal(err)
		}
		status, err := surface.MCPServerCachedRuntimeStatus(t.Context(), target, req.Server)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateUnknown {
			t.Fatalf("approved passive status=%+v, %v", status, err)
		}
		key, err := surface.mcpStatusKey(t.Context(), target, req.Server)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := consent.ApproveMCP(t.Context(), req, "", true); err != nil {
			t.Fatal(err)
		}
		// A queued refresh can receive a worker slot only after approval has changed.
		surface.mcpStatusCache.start(t.Context())
		surface.mcpStatusCache.workers = make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(surface.mcpStatusCache.lifetime)
		defer cancel()
		surface.refreshMCPStatus(ctx, key, req.Server, func(context.Context) {
			t.Fatal("refresh ran after approval was revoked")
		}, &settingsMCPStatusRefresh{cancel: cancel})
		status, err = surface.MCPServerCachedRuntimeStatus(t.Context(), target, req.Server)
		if err != nil || status.State != mcpWaitingApproval {
			t.Fatalf("revoked=%+v, %v", status, err)
		}
	})

	t.Run("Should discard an observation superseded while its probe runs", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		started, release := make(chan struct{}), make(chan struct{})
		releaseProbe := sync.OnceFunc(func() { close(release) })
		var first atomic.Bool
		handler := mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return newSettingsMCPTestServer() },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if first.CompareAndSwap(false, true) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		surface := &settingsRuntimeSurface{
			digestKey:         []byte("test installation key"),
			mcpAuthGeneration: mcpauth.NewMutationGeneration(),
		}
		target := globalMCPTestTarget("docs")
		definition := compozyconfig.MCPServer{
			Name:      "docs",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       server.URL,
		}
		done := make(chan error, 1)
		joined := make(chan struct{})
		go func() {
			defer close(joined)
			_, err := surface.MCPServerRuntimeStatus(ctx, target, definition)
			done <- err
		}()
		t.Cleanup(func() {
			cancel()
			releaseProbe()
			<-joined
		})
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("probe completed before request started: %v", err)
		case <-ctx.Done():
			t.Fatalf("probe did not start: %v", ctx.Err())
		}
		_, err := surface.mcpAuthGeneration.Advance(target)
		releaseProbe()
		if err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		status, err := surface.MCPServerCachedRuntimeStatus(t.Context(), target, definition)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateUnknown {
			t.Fatalf("superseded status=%+v, %v", status, err)
		}
	})
	t.Run("Should isolate workspace failures by the resolved profile", func(t *testing.T) {
		t.Parallel()
		state, req := newMCPConsentFixture(t)
		profile, err := state.profiles.Create(t.Context(), profilepkg.CreateInput{Name: "work"})
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{state: state}
		target := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: "docs"}
		ctx := mcpauth.WithConsentScope(t.Context(), mcpauth.ConsentScope{ProfileName: "work"})
		key, tracked, err := surface.settingsMCPDeadEntityKey(ctx, target, "docs")
		if err != nil || !tracked || key.ProfileID != profile.ID || key.WorkspaceID != req.WorkspaceID {
			t.Fatalf("key=%+v tracked=%v err=%v", key, tracked, err)
		}
		defaultKey, tracked, err := surface.settingsMCPDeadEntityKey(t.Context(), target, "docs")
		if err != nil || !tracked || defaultKey.ProfileID != store.DefaultProfileID || defaultKey == key {
			t.Fatalf("default key=%+v tracked=%v err=%v", defaultKey, tracked, err)
		}
	})

	t.Run("Should retry a published dead server and clear its durable and catalog failures", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		var recovered atomic.Bool
		handler := mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return newSettingsMCPTestServer() },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
		)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !recovered.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		db := openDaemonTestGlobalDB(t)
		now := time.Date(2026, 7, 15, 18, 30, 0, 0, time.UTC)
		if err := db.InsertWorkspace(
			ctx,
			workspacepkg.Workspace{ID: "ws-retry", Name: "retry", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now},
		); err != nil {
			t.Fatal(err)
		}
		auth, err := newSettingsMCPAuthManagerWithConfig(db, db)
		if err != nil {
			t.Fatal(err)
		}
		definition := compozyconfig.MCPServer{
			Name:      "docs",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       server.URL,
		}
		catalog := newResourceCatalog(cloneDaemonMCPServer)
		catalog.Replace(1, []resources.Record[compozyconfig.MCPServer]{{
			ID: "docs", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-retry"},
			Spec: definition,
		}})
		state := &bootState{
			registry: db, mcpDigestKeys: vault.NewMCPDigestKeyProvider(t.TempDir()), mcpServerCatalog: catalog,
			deadEntities:        deadentity.New(db, deadentity.WithPermanentFailureThreshold(1)),
			toolProjectionEpoch: mcppkg.NewProjectionEpoch(),
		}
		state.cfg.Tools.Policy.ExternalDefault = compozyconfig.ToolsExternalDefaultEnabled
		provider, executor, err := (&Daemon{}).newDaemonMCPToolProvider(state)
		if err != nil {
			t.Fatal(err)
		}
		state.mcpToolProvider, state.mcpAuthStatus = provider, executor
		surface := &settingsRuntimeSurface{
			state:          state,
			digestKey:      testMCPDigestKey(t, state),
			mcpAuthStore:   db,
			mcpAuthManager: auth,
			deadEntities:   state.deadEntities,
		}
		target := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "ws-retry", ServerName: "docs"}
		key, tracked, err := surface.settingsMCPDeadEntityKey(ctx, target, "docs")
		if err != nil {
			t.Fatal(err)
		}
		if !tracked {
			t.Fatal("untracked server")
		}
		if err := surface.deadEntities.RecordFailure(ctx, key, deadentity.FailurePermanent, "offline"); err != nil {
			t.Fatal(err)
		}
		suppressed, err := surface.MCPServerRuntimeStatus(ctx, target, definition)
		if err != nil || suppressed.State != settingspkg.MCPServerRuntimeStateDead {
			t.Fatalf("suppressed = %+v, %v", suppressed, err)
		}
		failed, err := surface.CheckMCPServerRuntime(ctx, target, definition)
		if err != nil || failed.State != settingspkg.MCPServerRuntimeStateDead {
			t.Fatalf("failed retry = %+v, %v", failed, err)
		}
		if failed.FailureClass != mcpFailureTransport {
			t.Errorf("failed retry class = %q, want transport", failed.FailureClass)
		}
		cached, err := surface.MCPServerCachedRuntimeStatus(ctx, target, definition)
		if err != nil || cached.State != settingspkg.MCPServerRuntimeStateDead ||
			cached.FailureClass != mcpFailureTransport {
			t.Errorf("cached retry status = %+v, %v", cached, err)
		}
		suppressed, err = surface.MCPServerRuntimeStatus(ctx, target, definition)
		if err != nil || suppressed.State != settingspkg.MCPServerRuntimeStateDead ||
			suppressed.FailureClass != mcpFailureTransport {
			t.Errorf("suppressed retry status = %+v, %v", suppressed, err)
		}
		scope := toolspkg.Scope{ProfileID: store.DefaultProfileID, WorkspaceID: target.WorkspaceID}
		if code, reason := provider.CatalogDiscoveryStatus(
			ctx,
			scope,
			definition.Name,
		); code != toolspkg.ReasonMCPUnreachable || reason != "Server unavailable during tool discovery" {
			t.Fatalf("failed retry catalog status = (%q, %q)", code, reason)
		}
		recovered.Store(true)
		status, err := surface.CheckMCPServerRuntime(ctx, target, definition)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateReady || status.ToolCount != 1 {
			t.Fatalf("retry = %+v, %v", status, err)
		}
		tools, err := provider.List(toolspkg.WithCachedMCPProjection(ctx), scope)
		if err != nil || len(tools) != 1 || tools[0].ID != "mcp__docs__lookup" {
			t.Fatalf("catalog after retry = %+v, %v", tools, err)
		}
		marks, err := db.ListDeadEntities(ctx, store.ReadScope{AllProfiles: true}, "ws-retry")
		if err != nil || len(marks) != 0 {
			t.Fatalf("marks = %+v, %v", marks, err)
		}
	})

	// Invariant: an explicit Settings probe reports a rejected catalog listing as a failed probe.
	// Owner: daemon Settings and real MCP discovery; canonical suite: Settings runtime.
	t.Run("Should report the catalog diagnostic when a listed tool has an invalid schema", func(t *testing.T) {
		t.Parallel()
		fixture := mcp.NewServer(&mcp.Implementation{Name: "invalid-schema", Version: "1.0.0"}, nil)
		fixture.AddTool(&mcp.Tool{
			Name: "lookup", InputSchema: json.RawMessage(`{"type":"object","properties":{"query":1}}`),
		}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
		upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(
			func(*http.Request) *mcp.Server { return fixture },
			&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true},
		))
		t.Cleanup(upstream.Close)
		state, _ := newMCPConsentFixture(t)
		server := compozyconfig.MCPServer{
			Name: "docs", Transport: compozyconfig.MCPServerTransportHTTP, URL: upstream.URL,
			Headers: map[string]string{"X-Fixture": "check"},
		}
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{{
			ID: "docs", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: server,
		}})
		provider, executor, err := (&Daemon{}).newDaemonMCPToolProvider(state)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx := context.WithoutCancel(t.Context())
			if err := executor.(*mcppkg.CallExecutor).CloseCatalogConnections(ctx); err != nil {
				t.Error(err)
			}
		})
		state.mcpToolProvider, state.mcpAuthStatus = provider, executor
		surface := &settingsRuntimeSurface{state: state, digestKey: testMCPDigestKey(t, state)}
		status, err := surface.CheckMCPServerRuntime(t.Context(), globalMCPTestTarget(server.Name), server)
		if err != nil || status.State != settingspkg.MCPServerRuntimeStateRuntimeUnavailable ||
			status.Probe != settingspkg.MCPServerProbeFailed || status.Reason != string(toolspkg.ReasonSchemaInvalid) ||
			status.FailureClass != "schema" ||
			!strings.Contains(status.Diagnostic, "properties: query") {
			t.Fatalf("catalog rejection status = %+v, err = %v", status, err)
		}
	})

	// Invariant: a Settings check can publish only its matching current declaration and active profile.
	// Owner: daemon scope and definition selection; canonical suite: Settings runtime.
	t.Run("Should select only the published definition that matches the Settings check", func(t *testing.T) {
		t.Parallel()
		state, req := newMCPConsentFixture(t)
		work := req.Server
		user := compozyconfig.MCPServer{Name: work.Name, Command: "personal"}
		edited := work
		edited.Command = "unpublished"
		ext := compozyconfig.MCPServer{
			Name: work.Name, RuntimeName: "fixture.sentry", Transport: compozyconfig.MCPServerTransportHTTP,
			URL: "https://mcp.example.test",
		}
		profile, err := state.profiles.Create(t.Context(), profilepkg.CreateInput{Name: "work"})
		if err != nil {
			t.Fatal(err)
		}
		state.extensionEnvBindings = state.registry.(extensionpkg.EnvBindingStore)
		ref := vault.ExtensionProfileSecretRef("fixture", profile.ID, "", "profile-key")
		if err := state.extensionEnvBindings.PutEnvBinding(t.Context(), extensionpkg.EnvBinding{
			ExtensionName: "fixture", ProfileID: profile.ID, EnvName: "FIXTURE_KEY", SecretRef: ref,
			MCPServer: ext.Name, HeaderName: "X-Fixture-Key", Kind: extensionpkg.ExtensionEnvBindingKind,
		}); err != nil {
			t.Fatal(err)
		}
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{
			{ID: "user", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser}, Spec: user},
			{ID: "extension", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Owner: *extensionOwner("fixture"), Spec: ext},
			{
				ID:    "workspace",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: req.WorkspaceID},
				Spec:  work,
			},
		})
		surface := &settingsRuntimeSurface{state: state, digestKey: testMCPDigestKey(t, state)}
		workspaceTarget := mcpauth.Target{
			Scope:       mcpauth.ScopeWorkspace,
			WorkspaceID: req.WorkspaceID,
			ServerName:  work.Name,
		}
		userTarget := globalMCPTestTarget(user.Name)
		extensionTarget := userTarget
		extensionTarget.Owner = "extension:fixture"
		for _, tc := range []struct {
			name   string
			target mcpauth.Target
			server compozyconfig.MCPServer
			want   string
		}{
			{"Should match the workspace declaration", workspaceTarget, work, "workspace"},
			{"Should match the user declaration", userTarget, user, "user"},
			{"Should match the extension declaration", extensionTarget, ext, "extension"},
			{"Should isolate a same-named extension from a manual check", userTarget, ext, ""},
			{"Should isolate a same-named user declaration from a workspace check", workspaceTarget, user, ""},
			{"Should leave an unpublished edit out of the session catalog", workspaceTarget, edited, ""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				source, found := surface.publishedMCPCheckSource(t.Context(), tc.target, tc.server)
				if found != (tc.want != "") || source.ResourceID != tc.want {
					t.Fatalf("published source = %+v, found=%v, want resource %q", source, found, tc.want)
				}
			})
		}
		t.Run("Should keep the active profile for a check of an installed extension", func(t *testing.T) {
			t.Parallel()
			ctx := mcpauth.WithConsentScope(t.Context(), mcpauth.ConsentScope{ProfileName: profile.Name})
			source, found := surface.publishedMCPCheckSource(ctx, extensionTarget, ext)
			if !found || source.ResourceID != "extension" || source.ProfileID != profile.ID {
				t.Fatalf("extension check source = %+v, found=%v", source, found)
			}
			resolved, err := resolveDaemonMCPServer(ctx, state, source, extensionTarget.Owner)
			if err != nil || resolved.Server.SecretHeaders["X-Fixture-Key"] != ref {
				t.Fatalf("extension runtime did not select the active profile binding: %v", err)
			}
		})
	})

	t.Run("Should classify permission failures by error identity", func(t *testing.T) {
		t.Parallel()

		permissionStatus := runtimeStatusFromMCPProbeError(fmt.Errorf("launch MCP process: %w", os.ErrPermission))
		if got, want := permissionStatus.State, settingspkg.MCPServerRuntimeStatePermissionDenied; got != want {
			t.Fatalf("typed permission state = %q, want %q", got, want)
		}

		messageOnlyStatus := runtimeStatusFromMCPProbeError(errors.New("permission denied"))
		if got, want := messageOnlyStatus.State, settingspkg.MCPServerRuntimeStateRuntimeUnavailable; got != want {
			t.Fatalf("message-only permission state = %q, want %q", got, want)
		}
	})

	t.Run("Should probe a reachable MCP server independent of observability agent probe timeout", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		server := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
			return newSettingsMCPTestServer()
		}, &mcp.StreamableHTTPOptions{
			Stateless:                  true,
			JSONResponse:               true,
			DisableLocalhostProtection: true,
		}))
		t.Cleanup(server.Close)

		store := openDaemonTestGlobalDB(t)
		manager, err := newSettingsMCPAuthManagerWithConfig(store, store)
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{
			digestKey:      []byte("test installation key"),
			mcpAuthStore:   store,
			mcpAuthManager: manager,
			config: compozyconfig.Config{
				Observability: compozyconfig.ObservabilityConfig{
					AgentProbeTimeout: time.Nanosecond,
				},
			},
		}
		// Invariant: allocated extension names remain probeable through the real MCP HTTP transport.
		// Owner: daemon Settings runtime; canonical suite: settings_test.go.
		for _, owner := range []string{"manual", "extension:docs"} {
			target := globalMCPTestTarget("docs")
			target.Owner = owner
			runtimeName := "docs"
			if owner != "manual" {
				runtimeName = "docs.docs"
			}
			status, err := surface.MCPServerRuntimeStatus(ctx, target, compozyconfig.MCPServer{
				Name:  "docs",
				Owner: owner, RuntimeName: runtimeName,
				Transport: compozyconfig.MCPServerTransportHTTP,
				URL:       server.URL,
			})
			if err != nil {
				t.Fatalf("MCPServerRuntimeStatus() error = %v", err)
			}
			if got, want := status.State, settingspkg.MCPServerRuntimeStateReady; got != want {
				t.Fatalf("MCPServerRuntimeStatus().State = %q, want %q", got, want)
			}
			if got, want := status.Probe, settingspkg.MCPServerProbeSucceeded; got != want {
				t.Fatalf("MCPServerRuntimeStatus().Probe = %q, want %q", got, want)
			}
			if !status.Initialized || status.ToolCount != 1 {
				t.Fatalf("MCPServerRuntimeStatus() = %#v, want initialized with one tool", status)
			}
			if got, want := status.ProtocolVersion, mcpfixture.ModernProtocolVersion; got != want {
				t.Fatalf("MCPServerRuntimeStatus().ProtocolVersion = %q, want %q", got, want)
			}
		}
	})

	t.Run("Should bound runtime diagnostics independently of the operational MCP call timeout", func(t *testing.T) {
		t.Parallel()

		blockingServer := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
			select {
			case <-request.Context().Done():
			case <-time.After(time.Second):
			}
		}))
		t.Cleanup(blockingServer.Close)
		surface := &settingsRuntimeSurface{
			digestKey:        []byte("test installation key"),
			mcpStatusTimeout: 20 * time.Millisecond,
		}

		startedAt := time.Now()
		status, err := surface.MCPServerRuntimeStatus(
			t.Context(),
			globalMCPTestTarget("slow"),
			compozyconfig.MCPServer{
				Name:      "slow",
				Transport: compozyconfig.MCPServerTransportHTTP,
				URL:       blockingServer.URL,
			},
		)
		elapsed := time.Since(startedAt)

		if err != nil {
			t.Fatalf("MCPServerRuntimeStatus(slow) error = %v", err)
		}
		if elapsed >= 250*time.Millisecond {
			t.Fatalf("MCPServerRuntimeStatus(slow) elapsed = %s, want a bounded diagnostic", elapsed)
		}
		if got, want := status.State, settingspkg.MCPServerRuntimeStateRuntimeUnavailable; got != want {
			t.Fatalf("MCPServerRuntimeStatus(slow).State = %q, want %q", got, want)
		}
		if got, want := status.Probe, settingspkg.MCPServerProbeFailed; got != want {
			t.Fatalf("MCPServerRuntimeStatus(slow).Probe = %q, want %q", got, want)
		}
		if status.FailureClass != "timeout" {
			t.Errorf("timeout class = %q", status.FailureClass)
		}
		if got, want := status.Reason, string(toolspkg.ReasonCallTimedOut); got != want {
			t.Fatalf("MCPServerRuntimeStatus(slow).Reason = %q, want %q", got, want)
		}
	})

	t.Run("Should surface the stdio server stderr tail when its probe fails", func(t *testing.T) {
		t.Parallel()

		pool, err := mcppkg.NewStdioSessionPool(mcppkg.StdioPoolConfig{Root: t.TempDir()})
		if err != nil {
			t.Fatalf("NewStdioSessionPool() error = %v", err)
		}
		t.Cleanup(func() {
			if err := pool.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		surface := &settingsRuntimeSurface{
			digestKey:        []byte("test installation key"),
			mcpStdioPool:     pool,
			mcpStatusTimeout: 5 * time.Second,
		}
		status, err := surface.MCPServerRuntimeStatus(
			t.Context(),
			globalMCPTestTarget("crashing"),
			compozyconfig.MCPServer{
				Name:      "crashing",
				Transport: compozyconfig.MCPServerTransportStdio,
				Command:   os.Args[0],
				Args:      []string{"-test.run=^TestSettingsMCPStdioCrashHelperProcess$"},
				Env:       map[string]string{settingsMCPStdioCrashHelperEnv: "1"},
			},
		)
		if err != nil {
			t.Fatalf("MCPServerRuntimeStatus(crashing) error = %v", err)
		}
		if got, want := status.State, settingspkg.MCPServerRuntimeStateRuntimeUnavailable; got != want {
			t.Fatalf("MCPServerRuntimeStatus(crashing).State = %q, want %q", got, want)
		}
		// The tail must be the server's own stderr: harness output before it means the helper ran TestMain.
		if want := "stderr: settings fixture failed to load its config"; !strings.HasSuffix(
			strings.TrimSpace(status.Diagnostic), want,
		) {
			t.Fatalf("MCPServerRuntimeStatus(crashing).Diagnostic = %q, want suffix %q", status.Diagnostic, want)
		}
	})

	t.Run("Should skip probing when remote MCP auth needs login", func(t *testing.T) {
		t.Parallel()

		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
		status, err := surface.MCPServerRuntimeStatus(
			t.Context(),
			globalMCPTestTarget("linear"),
			compozyconfig.MCPServer{
				Name:      "linear",
				Transport: compozyconfig.MCPServerTransportHTTP,
				URL:       "https://mcp.linear.example/mcp",
				Auth: compozyconfig.MCPAuthConfig{
					Registration: compozyconfig.MCPAuthRegistrationPreRegistered,
					IssuerURL:    "https://auth.linear.example",
					ClientID:     "compozy-desktop",
				},
			},
		)
		if err != nil {
			t.Fatalf("MCPServerRuntimeStatus(auth) error = %v", err)
		}
		if got, want := status.State, settingspkg.MCPServerRuntimeStateAuthRequired; got != want {
			t.Fatalf("MCPServerRuntimeStatus(auth).State = %q, want %q", got, want)
		}
		if got, want := status.Probe, settingspkg.MCPServerProbeSkipped; got != want {
			t.Fatalf("MCPServerRuntimeStatus(auth).Probe = %q, want %q", got, want)
		}
		if status.Initialized || status.ToolCount != 0 {
			t.Fatalf("MCPServerRuntimeStatus(auth) = %#v, want no initialization or tools", status)
		}
	})

	t.Run("Should report config errors without fabricating a probe", func(t *testing.T) {
		t.Parallel()

		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key")}
		status, err := surface.MCPServerRuntimeStatus(
			t.Context(),
			globalMCPTestTarget("broken"),
			compozyconfig.MCPServer{
				Name:      "broken",
				Transport: compozyconfig.MCPServerTransportHTTP,
			},
		)
		if err != nil {
			t.Fatalf("MCPServerRuntimeStatus(config error) error = %v", err)
		}
		if got, want := status.State, settingspkg.MCPServerRuntimeStateConfigError; got != want {
			t.Fatalf("MCPServerRuntimeStatus(config error).State = %q, want %q", got, want)
		}
		if got, want := status.Probe, settingspkg.MCPServerProbeSkipped; got != want {
			t.Fatalf("MCPServerRuntimeStatus(config error).Probe = %q, want %q", got, want)
		}
		if status.Diagnostic == "" {
			t.Fatal("MCPServerRuntimeStatus(config error).Diagnostic is empty")
		}
	})

	t.Run("Should preserve the cause of a dead MCP server across reload and recovery", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openDaemonTestGlobalDB(t)
		now := time.Now().UTC()
		if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID: "ws-dead", Name: "dead", RootDir: t.TempDir(), CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key"), deadEntities: deadentity.New(db)}
		target := mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: "ws-dead", ServerName: "remote"}
		server := compozyconfig.MCPServer{
			Name:      target.ServerName,
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       "https://example.invalid/mcp",
		}
		key, tracked, err := surface.settingsMCPDeadEntityKey(ctx, target, server.Name)
		if err != nil || !tracked {
			t.Fatalf("tracked = %t, %v", tracked, err)
		}
		failure := settingspkg.MCPServerRuntimeStatus{
			Reason: string(toolspkg.ReasonMCPUnreachable), Diagnostic: "login required",
		}
		var status settingspkg.MCPServerRuntimeStatus
		for range deadentity.DefaultPermanentFailureThreshold {
			status, err = surface.recordMCPProbeFailure(
				ctx,
				key,
				true,
				server.EffectiveTransport(),
				deadentity.FailurePermanent,
				failure,
			)
			if err != nil {
				t.Fatal(err)
			}
		}
		if status.State != settingspkg.MCPServerRuntimeStateDead || status.FailureClass != mcpFailureTransport {
			t.Fatalf("threshold = %+v", status)
		}
		surface.deadEntities = deadentity.New(db)
		cached, err := surface.MCPServerCachedRuntimeStatus(ctx, target, server)
		if err != nil || cached.State != status.State || cached.FailureClass != status.FailureClass {
			t.Errorf("cached status = %+v, %v", cached, err)
		}
		stdio := compozyconfig.MCPServer{Name: server.Name, Transport: compozyconfig.MCPServerTransportStdio}
		timeout := settingspkg.MCPServerRuntimeStatus{
			Reason: string(toolspkg.ReasonCallTimedOut), FailureClass: mcpFailureTimeout,
		}
		retried, err := surface.recordMCPProbeFailure(
			ctx,
			key,
			true,
			stdio.EffectiveTransport(),
			deadentity.FailureTransient,
			timeout,
		)
		if err != nil {
			t.Fatal(err)
		}
		cold, err := surface.MCPServerCachedRuntimeStatus(ctx, target, stdio)
		if err != nil || cold.FailureClass != mcpFailureCommand || retried.FailureClass != cold.FailureClass {
			t.Errorf("stored stdio failure after retry = %+v, cached = %+v, %v", retried, cold, err)
		}
		if err := clearMCPAuthDeadEntity(ctx, surface.deadEntities, key); err != nil {
			t.Fatal(err)
		}
		dead, err := surface.deadEntities.Status(ctx, key)
		if err != nil || !dead.Dead {
			t.Fatalf("auth recovery cleared a transport failure = %+v, %v", dead, err)
		}
		suppressed, err := surface.MCPServerRuntimeStatus(ctx, target, server)
		if err != nil || suppressed.State != status.State || suppressed.FailureClass != status.FailureClass {
			t.Errorf("suppressed status = %+v, %v", suppressed, err)
		}
		if err := surface.deadEntities.RecordSuccess(ctx, key); err != nil {
			t.Fatal(err)
		}
		cached, err = surface.MCPServerCachedRuntimeStatus(ctx, target, server)
		if err != nil || cached.State == status.State || cached.FailureClass == status.FailureClass {
			t.Fatalf("recovered status = %+v, %v", cached, err)
		}
	})

	t.Run("Should project a workspace MCP server as dead after five permanent failures", func(t *testing.T) {
		t.Parallel()

		ctx := context.Background()
		globalDB, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), store.GlobalDatabaseName))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := globalDB.Close(ctx); err != nil {
				t.Errorf("GlobalDB.Close() error = %v", err)
			}
		})
		workspaceID := "ws-dead-settings"
		now := time.Date(2026, 7, 15, 18, 30, 0, 0, time.UTC)
		if err := globalDB.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID:        workspaceID,
			Name:      "dead-settings",
			RootDir:   t.TempDir(),
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		surface := &settingsRuntimeSurface{
			digestKey:    []byte("test installation key"),
			deadEntities: deadentity.New(globalDB),
		}
		target := mcpauth.Target{
			Scope:       mcpauth.ScopeWorkspace,
			WorkspaceID: workspaceID,
			ServerName:  "dead-docs",
		}
		invalidServer := compozyconfig.MCPServer{Name: "dead-docs", Transport: "bogus"}

		for attempt := 1; attempt < deadentity.DefaultPermanentFailureThreshold; attempt++ {
			status, err := surface.MCPServerRuntimeStatus(ctx, target, invalidServer)
			if err != nil {
				t.Fatalf("MCPServerRuntimeStatus(attempt %d) error = %v", attempt, err)
			}
			if status.State != settingspkg.MCPServerRuntimeStateConfigError {
				t.Fatalf("MCPServerRuntimeStatus(attempt %d).State = %q, want config_error", attempt, status.State)
			}
		}
		status, err := surface.MCPServerRuntimeStatus(ctx, target, invalidServer)
		if err != nil {
			t.Fatalf("MCPServerRuntimeStatus(threshold) error = %v", err)
		}
		if status.State != settingspkg.MCPServerRuntimeStateDead ||
			status.Probe != settingspkg.MCPServerProbeSkipped ||
			status.Reason != "backend_dead" {
			t.Fatalf("MCPServerRuntimeStatus(threshold) = %#v, want dead/skipped/backend_dead", status)
		}
		listed, err := globalDB.ListDeadEntities(ctx, store.ReadScope{AllProfiles: true}, workspaceID)
		if err != nil {
			t.Fatalf("ListDeadEntities() error = %v", err)
		}
		if len(listed) != 1 || listed[0].EntityID != "dead-docs" {
			t.Fatalf("ListDeadEntities() = %#v, want one dead-docs mark", listed)
		}
	})
}

const settingsMCPStdioCrashHelperEnv = "COMPOZY_SETTINGS_MCP_STDIO_CRASH_HELPER"

func TestSettingsMCPStdioCrashHelperProcess(_ *testing.T) {
	if os.Getenv(settingsMCPStdioCrashHelperEnv) != "1" {
		return
	}
	if _, err := fmt.Fprintln(os.Stderr, "settings fixture failed to load its config"); err != nil {
		os.Exit(3)
	}
	os.Exit(9)
}

func globalMCPTestTarget(serverName string) mcpauth.Target {
	return mcpauth.Target{Scope: mcpauth.ScopeUser, ServerName: serverName}
}

func newSettingsMCPTestServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "settings-test", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	inputSchema := json.RawMessage(`{
		"type":"object",
		"properties":{"query":{"type":"string"}},
		"required":["query"],
		"additionalProperties":false
	}`)
	server.AddTool(&mcp.Tool{
		Name:         "lookup",
		Description:  "Lookup documentation",
		InputSchema:  inputSchema,
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"answer":{"type":"string"}}}`),
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
	})
	return server
}

type stubSettingsUpdateManager struct {
	refreshFn  func(context.Context) (compozyupdate.MultiState, error)
	snapshotFn func(context.Context) (compozyupdate.MultiState, error)
	checkAllFn func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error)
	planFn     func(context.Context, compozyupdate.Actor, []compozyupdate.Target, compozyupdate.Holder) (compozyupdate.OperationRequest, error)
	acquireFn  func(context.Context, compozyupdate.OperationRequest) (*compozyupdate.Operation, error)
	store      *compozyupdate.OperationStore
}

type settingsUpdateRoundTripFunc func(*http.Request) (*http.Response, error)

func (f settingsUpdateRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func (s stubSettingsUpdateManager) Refresh(ctx context.Context) (compozyupdate.MultiState, error) {
	if s.refreshFn != nil {
		return s.refreshFn(ctx)
	}
	return compozyupdate.MultiState{}, errors.New("unexpected Refresh call")
}

func (s stubSettingsUpdateManager) Snapshot(ctx context.Context) (compozyupdate.MultiState, error) {
	if s.snapshotFn != nil {
		return s.snapshotFn(ctx)
	}
	return compozyupdate.MultiState{}, errors.New("unexpected Snapshot call")
}

func (s stubSettingsUpdateManager) CheckAll(
	ctx context.Context,
	opts compozyupdate.CheckOptions,
) (compozyupdate.MultiState, *compozyupdate.Release, error) {
	if s.checkAllFn != nil {
		return s.checkAllFn(ctx, opts)
	}
	return compozyupdate.MultiState{}, nil, errors.New("unexpected CheckAll call")
}

func (s stubSettingsUpdateManager) PlanOperation(
	ctx context.Context,
	actor compozyupdate.Actor,
	targets []compozyupdate.Target,
	holder compozyupdate.Holder,
) (compozyupdate.OperationRequest, error) {
	if s.planFn != nil {
		return s.planFn(ctx, actor, targets, holder)
	}
	return compozyupdate.OperationRequest{}, errors.New("unexpected PlanOperation call")
}

func (s stubSettingsUpdateManager) AcquireOperation(
	ctx context.Context,
	request compozyupdate.OperationRequest,
) (*compozyupdate.Operation, error) {
	if s.acquireFn != nil {
		return s.acquireFn(ctx, request)
	}
	if s.store != nil {
		return s.store.Acquire(ctx, request)
	}
	return nil, errors.New("unexpected AcquireOperation call")
}

func (s stubSettingsUpdateManager) OperationStore() *compozyupdate.OperationStore { return s.store }

func daemonSettingsUpdateStateFixture() compozyupdate.MultiState {
	return compozyupdate.MultiState{
		Aggregate: compozyupdate.StatusAvailable,
		Runtime: compozyupdate.RuntimeTrackState{
			Status:         compozyupdate.StatusAvailable,
			InstallMethod:  string(compozyupdate.InstallMethodDirectBinary),
			CurrentVersion: "v1.0.0", LatestVersion: "v1.1.0",
			Recommendation: "Run compozy update.",
			ReleaseURL:     "https://github.com/compozy/compozy/releases/tag/v1.1.0",
			LastError:      "cached upstream failure",
		},
	}
}

func TestSettingsUpdateControllerGetUpdate(t *testing.T) {
	t.Run("Should route a manual check through the manager refresh", func(t *testing.T) {
		t.Parallel()
		checkedAt := time.Date(2026, 10, 18, 14, 18, 0, 0, time.UTC)
		controller := settingsUpdateController{manager: stubSettingsUpdateManager{
			refreshFn: func(context.Context) (compozyupdate.MultiState, error) {
				return compozyupdate.MultiState{Runtime: compozyupdate.RuntimeTrackState{
					LatestVersion: "v1.2.0", CheckedAt: &checkedAt,
				}}, nil
			},
		}}
		got, err := controller.CheckUpdate(t.Context())
		if err != nil || got.Runtime.LatestVersion != "v1.2.0" || got.Runtime.CheckedAt == nil ||
			!got.Runtime.CheckedAt.Equal(checkedAt) {
			t.Fatalf("CheckUpdate = %#v, %v", got, err)
		}
	})
	t.Run("Should expose desktop provenance through the settings HTTP handler", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}
		binDir := filepath.Join(homePaths.HomeDir, "bin")
		if err := os.MkdirAll(binDir, 0o700); err != nil {
			t.Fatalf("MkdirAll(bin) error = %v", err)
		}
		binaryPath := filepath.Join(binDir, "compozy")
		binary := []byte("desktop-managed-runtime")
		if err := os.WriteFile(binaryPath, binary, 0o700); err != nil {
			t.Fatalf("WriteFile(runtime binary) error = %v", err)
		}
		if err := compozyupdate.WriteDesktopProvenance(
			homePaths,
			binaryPath,
			compozyupdate.DesktopProvenanceMetadata{
				AppVersion: "1.0.0", Channel: "beta", RuntimeVersion: "1.0.0",
			},
		); err != nil {
			t.Fatalf("WriteDesktopProvenance() error = %v", err)
		}
		releasePayload := `{
			"tag_name":"v1.1.0",
			"html_url":"https://example.com/v1.1.0",
			"published_at":"2026-08-10T03:00:00Z",
			"assets":[
				{"name":"compozy_linux_x86_64.tar.gz","browser_download_url":"https://example.com/archive"},
				{"name":"checksums.txt","browser_download_url":"https://example.com/checksums"},
				{"name":"checksums.txt.sigstore.json","browser_download_url":"https://example.com/bundle"}
			]
		}`

		releaseTransport := settingsUpdateRoundTripFunc(
			func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(releasePayload)),
				}, nil
			},
		)
		releaseClient := &http.Client{Transport: releaseTransport}
		manager, err := compozyupdate.NewManager(&compozyupdate.Config{
			HomePaths:       homePaths,
			CurrentVersion:  "v1.0.0",
			ExecutablePath:  func() (string, error) { return binaryPath, nil },
			ResolveSymlinks: func(path string) (string, error) { return path, nil },
			Getenv:          func(string) string { return "" },
			RuntimeOS:       "linux",
			RuntimeArch:     "amd64",
			HTTPClient:      releaseClient,
		})
		if err != nil {
			t.Fatalf("update.NewManager() error = %v", err)
		}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:  "api-core-http",
			SettingsUpdate: settingsUpdateController{manager: manager},
			HomePaths:      homePaths,
			Logger:         testutil.DiscardLogger(),
		})
		engine := gin.New()
		engine.GET("/api/settings/update", handlers.GetSettingsUpdate)
		response := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/settings/update",
			http.NoBody,
		)
		engine.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("GET /api/settings/update status = %d body=%s", response.Code, response.Body.String())
		}
		var payload contract.SettingsUpdateResponse
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("Unmarshal(settings update response) error = %v", err)
		}
		if payload.Runtime.InstallMethod != contract.SettingsUpdateInstallDesktopApp ||
			payload.Runtime.Managed ||
			payload.Runtime.Recommendation != "Run `compozy update`." {
			t.Fatalf("settings update response = %#v, want self-applying desktop runtime", payload)
		}
	})

	t.Run("Should translate the cached update snapshot from the shared manager", func(t *testing.T) {
		t.Parallel()

		want := daemonSettingsUpdateStateFixture()
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{
				snapshotFn: func(context.Context) (compozyupdate.MultiState, error) {
					return daemonSettingsUpdateStateFixture(), nil
				},
			},
		}

		got, err := controller.GetUpdate(t.Context())
		if err != nil {
			t.Fatalf("GetUpdate() error = %v", err)
		}

		if got != want {
			t.Fatalf("GetUpdate() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should reject a missing settings update manager", func(t *testing.T) {
		t.Parallel()

		_, err := (settingsUpdateController{}).GetUpdate(t.Context())
		if err == nil {
			t.Fatal("GetUpdate() error = nil, want missing manager error")
		}
	})

	t.Run("Should surface raw manager errors when no state message is available", func(t *testing.T) {
		t.Parallel()

		wantErr := errors.New("upstream unavailable")
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{
				snapshotFn: func(context.Context) (compozyupdate.MultiState, error) {
					return compozyupdate.MultiState{}, wantErr
				},
			},
		}

		_, err := controller.GetUpdate(t.Context())
		if !errors.Is(err, wantErr) {
			t.Fatalf("GetUpdate() error = %v, want %v", err, wantErr)
		}
	})
}

func TestSettingsUpdateControllerMutations(t *testing.T) {
	// A journal owner excludes manual restart until the owning coordinator requests it.
	t.Run("Should reserve an active update restart for its executor", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		homePaths := testHomePaths(t)
		d := newTestDaemon(t, homePaths, testConfigPtr(t, homePaths))
		d.startedAt = time.Now().UTC()
		d.pid = func() int { return 4242 }
		d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
			return restartProcessStub{pid: 9001}, nil
		}
		signals := 0
		d.signalProcess = func(int, syscall.Signal) error {
			signals++
			return nil
		}
		store, err := compozyupdate.NewOperationStore(homePaths, nil)
		if err != nil {
			t.Fatal(err)
		}
		targets := []compozyupdate.Target{compozyupdate.TargetRuntime}
		holder := daemonSettingsHolder(t)
		operation, err := store.Acquire(ctx, daemonSettingsOperationRequest(holder, targets))
		if err != nil {
			t.Fatal(err)
		}
		controller := newSettingsUpdateController(d, stubSettingsUpdateManager{
			store: store,
			snapshotFn: func(context.Context) (compozyupdate.MultiState, error) {
				return compozyupdate.MultiState{Runtime: compozyupdate.RuntimeTrackState{LatestVersion: "1.2.3"}}, nil
			},
		})
		controller.restartStatus = func(context.Context) *contract.RuntimeRestartPayload {
			return &contract.RuntimeRestartPayload{ReplacementAvailable: true, InstalledVersion: "1.2.3"}
		}
		// Model an update acquisition after the shortcut's snapshot.
		result, err := controller.ApplyUpdate(ctx, targets)
		if err != nil || result.Status != compozyupdate.ApplyStatusBlocked || result.OperationID != operation.ID {
			t.Fatalf("ApplyUpdate() = %#v, %v, want blocked by %q", result, err, operation.ID)
		}
		restart := settingsRestartController{daemon: d}
		if _, err := restart.RequestRestart(ctx); core.StatusForSettingsError(err) != http.StatusConflict ||
			!strings.Contains(err.Error(), "wait for the active update to complete before restarting the daemon") {
			t.Fatalf("manual restart error = %v, want actionable conflict", err)
		}
		coordinatorCtx := compozyupdate.WithRestartExecutor(ctx, holder.ExecutorGeneration)
		if _, err := d.RequestRestart(coordinatorCtx); !errors.Is(err, compozyupdate.ErrExecutorFenced) {
			t.Fatalf("premature coordinator restart error = %v, want executor fenced", err)
		}
		for _, phase := range []compozyupdate.OperationPhase{
			compozyupdate.PhaseDownloading, compozyupdate.PhaseVerifying,
			compozyupdate.PhaseSwapping, compozyupdate.PhaseRestarting,
		} {
			transition := compozyupdate.Transition{
				Kind: compozyupdate.TransitionPhase, Actor: holder.Surface, Target: compozyupdate.TargetRuntime,
				Phase: phase, Percent: -1,
			}
			if phase == compozyupdate.PhaseSwapping {
				transition.BackupPath = filepath.Join(homePaths.HomeDir, "runtime-backup")
			}
			if phase == compozyupdate.PhaseRestarting {
				transition.RestartFrom = compozyupdate.DaemonIdentity{PID: d.pid(), StartedAt: d.startedAt}
			}
			operation, err = store.Transition(
				ctx,
				operation.ID,
				holder.ExecutorGeneration,
				operation.Revision,
				transition,
			)
			if err != nil {
				t.Fatalf("Transition(%s): %v", phase, err)
			}
		}
		if _, err := d.RequestRestart(
			compozyupdate.WithRestartExecutor(ctx, "replaced-executor"),
		); !errors.Is(
			err,
			compozyupdate.ErrExecutorFenced,
		) {
			t.Fatalf("stale coordinator restart error = %v, want executor fenced", err)
		}
		if op, err := restart.RequestRestart(coordinatorCtx); err != nil || op.Status != "stopping" || signals != 1 {
			t.Fatalf("coordinator restart = %#v, %v, signals=%d, want stopping and one signal", op, err, signals)
		}
	})

	// An accepted manual restart excludes journal acquisition until it signals shutdown.
	t.Run("Should hold off update acquisition through the shutdown signal", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		d := newTestDaemon(t, homePaths, testConfigPtr(t, homePaths))
		d.startedAt = time.Now().UTC()
		d.pid = func() int { return 4242 }
		d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
			return restartProcessStub{pid: 9001}, nil
		}
		store, err := compozyupdate.NewOperationStore(homePaths, nil)
		if err != nil {
			t.Fatal(err)
		}
		request := daemonSettingsOperationRequest(
			daemonSettingsHolder(t),
			[]compozyupdate.Target{compozyupdate.TargetRuntime},
		)
		d.signalProcess = func(int, syscall.Signal) error {
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			if op, acquireErr := store.Acquire(
				ctx,
				request,
			); !errors.Is(acquireErr, context.DeadlineExceeded) ||
				op != nil {
				t.Fatalf("Acquire() during restart signal = %#v, %v, want lock wait deadline", op, acquireErr)
			}
			return nil
		}
		if op, err := d.RequestRestart(t.Context()); err != nil || op.Status != RestartStatusStopping {
			t.Fatalf("RequestRestart() = %#v, %v, want stopping", op, err)
		}
		if _, err := store.Acquire(t.Context(), request); err != nil {
			t.Fatalf("Acquire() after the signal: %v", err)
		}
	})

	t.Run("Should defer recovery guidance while an update owns the restart", func(t *testing.T) {
		t.Parallel()
		store := newDaemonSettingsOperationStore(t)
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{store: store},
			restartStatus: func(context.Context) *contract.RuntimeRestartPayload {
				return &contract.RuntimeRestartPayload{ReplacementAvailable: true, InstalledVersion: "1.2.3"}
			},
		}
		ctx := t.Context()
		op, err := store.Acquire(ctx, daemonSettingsOperationRequest(
			daemonSettingsHolder(t), []compozyupdate.Target{compozyupdate.TargetRuntime},
		))
		if err != nil {
			t.Fatal(err)
		}
		if got := controller.RuntimeRestartStatus(ctx); got != nil {
			t.Fatalf("restart status while the coordinator owns the update = %#v, want nil", got)
		}
		_, err = store.Transition(ctx, op.ID, op.Holder.ExecutorGeneration, op.Revision, compozyupdate.Transition{
			Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorDaemon, Target: compozyupdate.TargetRuntime,
			Phase: compozyupdate.PhaseFailed, Percent: -1, Outcome: string(compozyupdate.StatusFailed),
			LastError: "update failed",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := controller.RuntimeRestartStatus(ctx); got == nil || got.InstalledVersion != "1.2.3" {
			t.Fatalf("restart status after update failure = %#v, want installed version 1.2.3", got)
		}
	})

	t.Run("Should restart the installed target without planning or launching an update", func(t *testing.T) {
		t.Parallel()
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{
				snapshotFn: func(context.Context) (compozyupdate.MultiState, error) {
					return compozyupdate.MultiState{
						Runtime: compozyupdate.RuntimeTrackState{LatestVersion: "v1.2.3"},
					}, nil
				},
			},
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) {
				t.Fatal("update should not acquire an executor")
				return compozyupdate.Holder{}, nil
			},
			spawn: func(context.Context, *compozyupdate.Operation) error {
				t.Fatal("update should not spawn a coordinator")
				return nil
			},
			restartStatus: func(context.Context) *contract.RuntimeRestartPayload {
				return &contract.RuntimeRestartPayload{ReplacementAvailable: true, InstalledVersion: "1.2.3"}
			},
			restart: func(context.Context) (RestartOperation, error) {
				return RestartOperation{OperationID: "restart-installed"}, nil
			},
		}
		result, err := controller.ApplyUpdate(t.Context(), []compozyupdate.Target{
			compozyupdate.TargetRuntime, compozyupdate.TargetApp,
		})
		if err != nil || result.Status != compozyupdate.ApplyStatusAccepted || result.OperationID != "" ||
			result.RestartOperationID != "restart-installed" ||
			!slices.Equal(result.Targets, []compozyupdate.Target{compozyupdate.TargetRuntime}) {
			t.Fatalf("ApplyUpdate() = %#v, %v, want accepted runtime restart", result, err)
		}
	})

	t.Run("Should start the coordinator from the installed path when the backup is gone", func(t *testing.T) {
		t.Parallel()
		installPath := filepath.Join(t.TempDir(), "compozy")
		backupPath := filepath.Join(filepath.Dir(installPath), ".compozy.compozy-backup-123")
		launches := 0
		homePaths := testHomePaths(t)
		d := &Daemon{
			homePaths:  homePaths,
			executable: func() (string, error) { return backupPath, nil },
			startDetached: func(_ context.Context, req detachedStartRequest) (restartProcess, error) {
				launches++
				if req.binary != installPath || !slices.Contains(req.args, "update-coordinator") ||
					req.logPath != homePaths.DaemonStdioLogFile {
					t.Fatalf("detached launch = %#v, want coordinator from %q", req, installPath)
				}
				return restartProcessStub{pid: 9001}, nil
			},
		}
		if err := spawnDetachedUpdateCoordinator(t.Context(), d, &compozyupdate.Operation{
			ID: "op-update", Holder: &compozyupdate.Holder{ExecutorGeneration: "gen-update"},
		}); err != nil {
			t.Fatal(err)
		}
		if launches != 1 {
			t.Fatalf("coordinator launches = %d, want 1", launches)
		}
	})

	t.Run("Should preserve timestamp identity when kernel identity is unavailable at creation", func(t *testing.T) {
		t.Parallel()
		startedAt := time.Now().UTC()
		daemon := &Daemon{
			pid:              func() int { return 42 },
			processStartedAt: func(int) (time.Time, error) { return startedAt, nil },
			processToken:     func(int) (string, error) { return "", os.ErrPermission },
			now:              func() time.Time { return startedAt },
		}
		holder, err := newDaemonUpdateHolder(daemon, compozyupdate.ActorDaemon)
		if err != nil || holder.ProcessToken != "" || holder.PID != 42 || !holder.PIDStartTime.Equal(startedAt) {
			t.Fatalf("holder = %#v, %v", holder, err)
		}
	})
	t.Run("Should derive holder identity from daemon composition seams", func(t *testing.T) {
		t.Parallel()

		const pid = 4242
		startedAt := time.Date(2026, time.August, 16, 10, 0, 0, 0, time.UTC)
		now := startedAt.Add(time.Hour)
		daemon := &Daemon{
			pid:          func() int { return pid },
			processToken: func(int) (string, error) { return "boot:123", nil },
			processStartedAt: func(gotPID int) (time.Time, error) {
				if gotPID != pid {
					t.Fatalf("processStartedAt PID = %d, want %d", gotPID, pid)
				}
				return startedAt, nil
			},
			now: func() time.Time { return now },
		}

		holder, err := newDaemonUpdateHolder(daemon, compozyupdate.ActorDaemon)
		if err != nil {
			t.Fatalf("newDaemonUpdateHolder() error = %v", err)
		}
		if holder.PID != pid || !holder.PIDStartTime.Equal(startedAt) ||
			holder.Surface != compozyupdate.ActorDaemon || holder.ExecutorGeneration == "" ||
			!holder.LeaseExpiresAt.Equal(now.Add(2*time.Minute)) {
			t.Fatalf("newDaemonUpdateHolder() = %#v, want injected identity and lease", holder)
		}
	})

	t.Run("Should persist before spawning and report acceptance", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		spawned := false
		manager := stubSettingsUpdateManager{
			store: store,
			planFn: func(
				_ context.Context,
				actor compozyupdate.Actor,
				targets []compozyupdate.Target,
				holder compozyupdate.Holder,
			) (compozyupdate.OperationRequest, error) {
				if actor != compozyupdate.ActorWeb ||
					!slices.Equal(targets, []compozyupdate.Target{
						compozyupdate.TargetRuntime,
						compozyupdate.TargetApp,
					}) {
					t.Fatalf("PlanOperation() actor/targets = %q/%v", actor, targets)
				}
				return daemonSettingsOperationRequest(holder, targets), nil
			},
		}
		controller := settingsUpdateController{
			manager: manager,
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) {
				return daemonSettingsHolder(t), nil
			},
			spawn: func(ctx context.Context, operation *compozyupdate.Operation) error {
				persisted, err := store.Read(ctx)
				if err != nil {
					return err
				}
				if persisted == nil || persisted.ID != operation.ID {
					return errors.New("operation was not persisted before spawn")
				}
				spawned = true
				return nil
			},
		}

		requestCtx, cancelRequest := context.WithCancel(t.Context())
		defer cancelRequest()
		controller.spawn = func(ctx context.Context, operation *compozyupdate.Operation) error {
			cancelRequest()
			if ctx.Err() != nil {
				return errors.New("spawn inherited request cancellation")
			}
			persisted, err := store.Read(ctx)
			if err != nil {
				return err
			}
			if persisted == nil || persisted.ID != operation.ID {
				return errors.New("operation was not persisted before spawn")
			}
			spawned = true
			return nil
		}
		result, err := controller.ApplyUpdate(requestCtx, []compozyupdate.Target{
			compozyupdate.TargetRuntime,
			compozyupdate.TargetApp,
		})
		if err != nil {
			t.Fatalf("ApplyUpdate() error = %v", err)
		}
		if result.Status != compozyupdate.ApplyStatusAccepted || result.OperationID == "" || !spawned ||
			!slices.Equal(result.Targets, []compozyupdate.Target{
				compozyupdate.TargetRuntime,
				compozyupdate.TargetApp,
			}) {
			t.Fatalf("ApplyUpdate() = %#v spawned=%t, want durable acceptance", result, spawned)
		}
	})

	t.Run("Should report only the planned targets when the runtime waits for the app", func(t *testing.T) {
		t.Parallel()

		planned := []compozyupdate.Target{compozyupdate.TargetApp}
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{
				store: newDaemonSettingsOperationStore(t),
				planFn: func(
					_ context.Context, _ compozyupdate.Actor, _ []compozyupdate.Target, holder compozyupdate.Holder,
				) (compozyupdate.OperationRequest, error) {
					return daemonSettingsOperationRequest(holder, planned), nil
				},
			},
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) { return daemonSettingsHolder(t), nil },
			spawn:  func(context.Context, *compozyupdate.Operation) error { return nil },
		}
		result, err := controller.ApplyUpdate(t.Context(), []compozyupdate.Target{
			compozyupdate.TargetRuntime, compozyupdate.TargetApp,
		})
		if err != nil || result.Status != compozyupdate.ApplyStatusAccepted || !slices.Equal(result.Targets, planned) {
			t.Fatalf("ApplyUpdate() = %#v, %v, want accepted targets %v", result, err, planned)
		}
	})

	t.Run("Should keep accepted truth when detached launch failure is journaled", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		manager := stubSettingsUpdateManager{
			store: store,
			planFn: func(
				_ context.Context,
				_ compozyupdate.Actor,
				targets []compozyupdate.Target,
				holder compozyupdate.Holder,
			) (compozyupdate.OperationRequest, error) {
				return daemonSettingsOperationRequest(holder, targets), nil
			},
		}
		controller := settingsUpdateController{
			manager: manager,
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) {
				return daemonSettingsHolder(t), nil
			},
			spawn: func(context.Context, *compozyupdate.Operation) error {
				return errors.New("detached launch failed")
			},
		}
		result, err := controller.ApplyUpdate(t.Context(), []compozyupdate.Target{compozyupdate.TargetRuntime})
		if err != nil {
			t.Fatalf("ApplyUpdate() error = %v", err)
		}
		if result.Status != compozyupdate.ApplyStatusAccepted || result.OperationID == "" {
			t.Fatalf("ApplyUpdate() = %#v, want accepted durable operation", result)
		}
		archived, err := store.ReadArchived(t.Context(), result.OperationID)
		if err != nil {
			t.Fatalf("ReadArchived() error = %v", err)
		}
		if archived == nil || archived.Runtime == nil || archived.Runtime.Phase != compozyupdate.PhaseFailed ||
			!strings.Contains(archived.LastError, "detached launch failed") {
			t.Fatalf("archived operation = %#v, want journaled launch failure", archived)
		}
	})

	t.Run("Should stage an accepted app update regardless of shell state", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		manager := stubSettingsUpdateManager{
			store: store,
			planFn: func(
				_ context.Context,
				actor compozyupdate.Actor,
				targets []compozyupdate.Target,
				holder compozyupdate.Holder,
			) (compozyupdate.OperationRequest, error) {
				if actor != compozyupdate.ActorWeb ||
					!slices.Equal(targets, []compozyupdate.Target{compozyupdate.TargetApp}) {
					t.Fatalf("PlanOperation() actor/targets = %q/%v", actor, targets)
				}
				return daemonSettingsOperationRequest(holder, targets), nil
			},
		}
		controller := settingsUpdateController{
			manager: manager,
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) {
				return daemonSettingsHolder(t), nil
			},
			spawn: func(ctx context.Context, operation *compozyupdate.Operation) error {
				staged, err := store.Transition(
					ctx,
					operation.ID,
					operation.Holder.ExecutorGeneration,
					operation.Revision,
					compozyupdate.Transition{
						Kind: compozyupdate.TransitionPhase, Actor: compozyupdate.ActorDaemon,
						Target: compozyupdate.TargetApp, Phase: compozyupdate.PhaseStaged, Percent: 100,
					},
				)
				if err != nil {
					return err
				}
				_, err = store.Transition(ctx, staged.ID, staged.Holder.ExecutorGeneration, staged.Revision,
					compozyupdate.Transition{
						Kind: compozyupdate.TransitionWaitForApp, Actor: compozyupdate.ActorDaemon,
						Target: compozyupdate.TargetApp, Percent: -1,
					})
				return err
			},
		}

		result, err := controller.ApplyUpdate(t.Context(), []compozyupdate.Target{compozyupdate.TargetApp})
		if err != nil {
			t.Fatalf("ApplyUpdate() error = %v", err)
		}
		if result.Status != compozyupdate.ApplyStatusAccepted || result.OperationID == "" {
			t.Fatalf("ApplyUpdate() = %#v, want accepted app operation", result)
		}

		operation, err := store.Read(t.Context())
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
		for _, shellRunning := range []bool{false, true} {
			app := &compozyupdate.AppTrackState{Running: shellRunning, Status: compozyupdate.StatusAvailable}
			projection := compozyupdate.ProjectMultiState(compozyupdate.State{}, app, operation)
			if operation == nil || operation.App == nil || operation.App.Phase != compozyupdate.PhaseStaged ||
				operation.Waiting != compozyupdate.WaitingForApp || projection.App.Status != compozyupdate.StatusStaged {
				t.Fatalf("operation/projection = %#v/%#v, want dormant staged app", operation, projection.App)
			}
		}
	})

	t.Run("Should return the existing holder when acquisition is blocked", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		request := daemonSettingsOperationRequest(
			daemonSettingsHolder(t),
			[]compozyupdate.Target{compozyupdate.TargetRuntime},
		)
		active, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire(seed) error = %v", err)
		}
		controller := settingsUpdateController{
			manager: stubSettingsUpdateManager{
				store: store,
				planFn: func(context.Context, compozyupdate.Actor, []compozyupdate.Target, compozyupdate.Holder) (compozyupdate.OperationRequest, error) {
					second := request
					second.Holder.ExecutorGeneration = "generation-2"
					return second, nil
				},
			},
			holder: func(compozyupdate.Actor) (compozyupdate.Holder, error) {
				return daemonSettingsHolder(t), nil
			},
			spawn: func(context.Context, *compozyupdate.Operation) error {
				t.Fatal("spawn called for blocked operation")
				return nil
			},
		}

		result, err := controller.ApplyUpdate(t.Context(), []compozyupdate.Target{compozyupdate.TargetRuntime})
		if err != nil {
			t.Fatalf("ApplyUpdate() error = %v", err)
		}
		if result.Status != compozyupdate.ApplyStatusBlocked || result.OperationID != active.ID ||
			result.Holder == nil {
			t.Fatalf("ApplyUpdate() = %#v, want blocked holder", result)
		}
	})
}

func TestBackgroundUpdateRuntimeHonorsDaemonOwnedAppConfig(t *testing.T) {
	t.Run("Should leave a live Linux holder with a drifted wall timestamp untouched", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" {
			t.Skip("Linux kernel identity")
		}
		store := newDaemonSettingsOperationStore(t)
		holder := daemonSettingsHolder(t)
		token, err := procutil.ProcessToken(holder.PID)
		if err != nil {
			t.Fatal(err)
		}
		holder.ProcessToken = token
		holder.PIDStartTime = holder.PIDStartTime.Add(-time.Hour)
		operation, err := store.Acquire(
			t.Context(),
			daemonSettingsOperationRequest(holder, []compozyupdate.Target{compozyupdate.TargetRuntime}),
		)
		if err != nil {
			t.Fatal(err)
		}
		if err := recoverDaemonUpdateOperation(
			t.Context(),
			&Daemon{},
			stubSettingsUpdateManager{store: store},
		); err != nil {
			t.Fatal(err)
		}
		observed, err := store.Read(t.Context())
		if err != nil || observed == nil || observed.Revision != operation.Revision ||
			observed.Holder.ExecutorGeneration != holder.ExecutorGeneration {
			t.Fatalf("boot recovery changed live holder: %#v, %v", observed, err)
		}
	})

	t.Run("Should discover new releases on the default cadence without restarting", func(t *testing.T) {
		t.Parallel()
		checks := make(chan struct{}, 4)
		config := compozyconfig.DefaultWithHome(compozyconfig.HomePaths{}).App
		runtime, err := newBackgroundUpdateRuntime(stubSettingsUpdateManager{
			checkAllFn: func(_ context.Context, opts compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
				if !opts.ForceRefresh || opts.MinimumRefreshInterval < time.Minute {
					t.Errorf("background options = %#v", opts)
				}
				checks <- struct{}{}
				return compozyupdate.MultiState{}, nil, nil
			},
		}, config, testutil.DiscardLogger(), func(context.Context) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if runtime.checkInterval != 15*time.Minute {
			t.Fatalf("check interval = %s, want 15m", runtime.checkInterval)
		}
		runtime.checkInterval = 10 * time.Millisecond
		if err := runtime.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		})
		for range 2 {
			select {
			case <-checks:
			case <-time.After(time.Second):
				t.Fatal("daemon did not repeat its scheduled check")
			}
		}
	})
	t.Run("Should disable both-track checks while keeping recovery active", func(t *testing.T) {
		t.Parallel()

		var checkCalls atomic.Int32
		recovered := make(chan struct{}, 1)
		runtime, err := newBackgroundUpdateRuntime(
			stubSettingsUpdateManager{
				checkAllFn: func(context.Context, compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
					checkCalls.Add(1)
					return compozyupdate.MultiState{}, nil, nil
				},
			},
			compozyconfig.AppConfig{UpdateCheck: false, UpdateCheckInterval: 15 * time.Minute},
			testutil.DiscardLogger(),
			func(context.Context) error {
				recovered <- struct{}{}
				return nil
			},
		)
		if err != nil {
			t.Fatalf("newBackgroundUpdateRuntime() error = %v", err)
		}
		if err := runtime.Start(t.Context()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		select {
		case <-recovered:
		case <-time.After(time.Second):
			t.Fatal("background recovery did not run")
		}
		if got := checkCalls.Load(); got != 0 {
			t.Fatalf("CheckAll() calls = %d, want zero when update_check=false", got)
		}
	})

	t.Run("Should perform one shared runtime and app check on startup", func(t *testing.T) {
		t.Parallel()

		checked := make(chan struct{}, 1)
		runtime, err := newBackgroundUpdateRuntime(
			stubSettingsUpdateManager{
				checkAllFn: func(_ context.Context, opts compozyupdate.CheckOptions) (compozyupdate.MultiState, *compozyupdate.Release, error) {
					if !opts.ForceRefresh || !opts.AllowCachedOnFailure {
						t.Fatalf("background CheckOptions = %#v", opts)
					}
					checked <- struct{}{}
					return compozyupdate.MultiState{}, nil, nil
				},
			},
			compozyconfig.AppConfig{UpdateCheck: true, UpdateCheckInterval: 15 * time.Minute},
			testutil.DiscardLogger(),
			func(context.Context) error { return nil },
		)
		if err != nil {
			t.Fatalf("newBackgroundUpdateRuntime() error = %v", err)
		}
		if err := runtime.Start(t.Context()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			if err := runtime.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown() error = %v", err)
			}
		})
		select {
		case <-checked:
		case <-time.After(time.Second):
			t.Fatal("background check did not run")
		}
	})

	t.Run("Should fail an expired pre-swap operation without relaunching it", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		executor := daemonSettingsHolder(t)
		holder := daemonSettingsHolder(t)
		holder.PID = 99_999_999
		holder.LeaseExpiresAt = time.Now().UTC().Add(-time.Minute)
		request := daemonSettingsOperationRequest(holder, []compozyupdate.Target{compozyupdate.TargetRuntime})
		request.Deadline = time.Now().UTC().Add(-time.Minute)
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		daemon := &Daemon{
			now:              func() time.Time { return time.Now().UTC() },
			pid:              func() int { return executor.PID },
			processStartedAt: func(int) (time.Time, error) { return executor.PIDStartTime, nil },
			processToken:     procutil.ProcessToken,
			executable:       func() (string, error) { return "/bin/false", nil },
			startDetached: func(context.Context, detachedStartRequest) (restartProcess, error) {
				t.Fatal("expired pre-swap operation launched a coordinator")
				return nil, nil
			},
		}
		manager := stubSettingsUpdateManager{store: store}
		if err := recoverDaemonUpdateOperation(t.Context(), daemon, manager); err != nil {
			t.Fatalf("recoverDaemonUpdateOperation() error = %v", err)
		}
		archived, err := store.ReadArchived(t.Context(), operation.ID)
		if err != nil {
			t.Fatalf("ReadArchived() error = %v", err)
		}
		if archived == nil || archived.Runtime == nil || archived.Runtime.Phase != compozyupdate.PhaseFailed ||
			!strings.Contains(archived.LastError, "deadline expired") {
			t.Fatalf("archived operation = %#v, want deadline failure", archived)
		}
	})

	t.Run("Should relaunch a pending app coordinator after its holder dies", func(t *testing.T) {
		t.Parallel()

		store := newDaemonSettingsOperationStore(t)
		executor := daemonSettingsHolder(t)
		holder := daemonSettingsHolder(t)
		holder.PID = 99_999_999
		holder.LeaseExpiresAt = time.Now().UTC().Add(-time.Minute)
		operation, err := store.Acquire(
			t.Context(),
			daemonSettingsOperationRequest(holder, []compozyupdate.Target{compozyupdate.TargetApp}),
		)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		launched := make(chan detachedStartRequest, 1)
		daemon := &Daemon{
			now:              func() time.Time { return time.Now().UTC() },
			pid:              func() int { return executor.PID },
			processStartedAt: func(int) (time.Time, error) { return executor.PIDStartTime, nil },
			processToken:     procutil.ProcessToken,
			executable:       func() (string, error) { return "/bin/compozy", nil },
			startDetached: func(_ context.Context, request detachedStartRequest) (restartProcess, error) {
				launched <- request
				return restartProcessStub{pid: 4242}, nil
			},
		}
		manager := stubSettingsUpdateManager{store: store}
		if err := recoverDaemonUpdateOperation(t.Context(), daemon, manager); err != nil {
			t.Fatalf("recoverDaemonUpdateOperation() error = %v", err)
		}
		select {
		case request := <-launched:
			if request.binary != "/bin/compozy" || !slices.Contains(request.args, operation.ID) {
				t.Fatalf("detached coordinator request = %#v, want recovered app operation", request)
			}
		case <-time.After(time.Second):
			t.Fatal("pending app coordinator was not relaunched")
		}
		recovered, err := store.Read(t.Context())
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
		if recovered == nil || recovered.App == nil || recovered.App.Phase != compozyupdate.PhasePending ||
			recovered.Holder == nil || recovered.Holder.ExecutorGeneration == operation.Holder.ExecutorGeneration {
			t.Fatalf("recovered operation = %#v, want pending app with a new holder", recovered)
		}
	})
}

func newDaemonSettingsOperationStore(t *testing.T) *compozyupdate.OperationStore {
	t.Helper()
	store, err := compozyupdate.NewOperationStore(compozyconfig.HomePaths{HomeDir: t.TempDir()}, nil)
	if err != nil {
		t.Fatalf("NewOperationStore() error = %v", err)
	}
	return store
}

func daemonSettingsHolder(t *testing.T) compozyupdate.Holder {
	t.Helper()
	now := time.Now().UTC()
	startedAt, err := procutil.StartedAt(os.Getpid())
	if err != nil {
		t.Fatalf("procutil.StartedAt() error = %v", err)
	}
	return compozyupdate.Holder{
		PID: os.Getpid(), PIDStartTime: startedAt, Surface: compozyupdate.ActorDaemon,
		ExecutorGeneration: "generation-1", LeaseExpiresAt: now.Add(time.Hour),
	}
}

func daemonSettingsOperationRequest(
	holder compozyupdate.Holder,
	targets []compozyupdate.Target,
) compozyupdate.OperationRequest {
	now := time.Now().UTC()
	request := compozyupdate.OperationRequest{
		RequestedBy: compozyupdate.ActorWeb, Targets: targets, Holder: holder, Deadline: now.Add(time.Hour),
	}
	if slices.Contains(targets, compozyupdate.TargetRuntime) {
		request.Runtime = &compozyupdate.RuntimeOperationState{
			FromVersion: "v1.0.0", ToVersion: "v1.1.0", ReleaseTag: "v1.1.0",
			Asset: "runtime.tar.gz", Digest: "sha256:runtime",
			InstallMethod: compozyupdate.InstallMethodDirectBinary, Phase: compozyupdate.PhasePending,
		}
	}
	if slices.Contains(targets, compozyupdate.TargetApp) {
		request.App = &compozyupdate.AppOperationState{
			FromVersion: "v1.0.0", ToVersion: "v1.1.0", ReleaseTag: "v1.1.0",
			Asset: "desktop-app.zip", Digest: "sha256:app",
			AttemptID: "attempt-1", Phase: compozyupdate.PhasePending,
		}
	}
	return request
}

func TestSettingsMCPSecretURLStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should retain URL secrets only in private auth requests", func(t *testing.T) {
		t.Parallel()
		db, err := openDaemonTestGlobalDBAtPath(t.Context(), filepath.Join(t.TempDir(), store.GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		manager, err := newSettingsMCPAuthManagerWithConfig(db, db)
		if err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{digestKey: []byte("test installation key"),
			mcpAuthManager: manager,
			secretResolver: func(context.Context, string) (string, error) { return "private-api-key", nil },
		}
		target := globalMCPTestTarget("secret-url")
		server := compozyconfig.MCPServer{
			Name:      target.ServerName,
			Owner:     "extension:client",
			Transport: compozyconfig.MCPServerTransportHTTP,
			URL:       "https://example.com/mcp?key=${API_KEY}",
			InputValues: map[string]compozyconfig.MCPInputValue{
				"API_KEY": {SecretRef: "vault:extensions/global/client/env/API_KEY"},
			},
		}
		cfg, err := surface.mcpAuthServerConfig(t.Context(), target, server)
		if err != nil || cfg.RemoteURL != "https://example.com/mcp?key=private-api-key" {
			t.Fatal("private auth URL was not rendered", err)
		}
		for _, available := range []bool{true, false} {
			if !available {
				surface.mcpAuthManager = nil
			}
			status, err := surface.MCPAuthStatus(t.Context(), target, server)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(status)
			if err != nil {
				t.Fatal(err)
			}
			if status.RemoteURL != server.URL || strings.Contains(string(encoded), "private-api-key") {
				t.Fatal("public auth status exposed a secret")
			}
		}
	})
}

func TestDaemonMCPCloneInputs(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve isolated input values through runtime rendering", func(t *testing.T) {
		t.Parallel()
		original := compozyconfig.MCPServer{
			Headers:     map[string]string{"X-Tenant": "${TENANT}"},
			InputValues: map[string]compozyconfig.MCPInputValue{"TENANT": {Value: "tenant-a"}},
		}
		cloned := cloneDaemonMCPServer(original)
		original.InputValues["TENANT"] = compozyconfig.MCPInputValue{Value: "tenant-b"}
		rendered, _, err := cloned.RenderInputs(nil)
		if err != nil || rendered.Headers["X-Tenant"] != "tenant-a" {
			t.Fatalf("clone rendering failed: %v", err)
		}
	})
}

// Invariant: off servers retain consent and contribute no tools or network traffic.
// Owner: daemon Settings and discovery boundary; canonical suite: settings.
func TestSettingsMCPDisabled(t *testing.T) {
	t.Parallel()
	t.Run("Should keep approval and never contact the off server through discovery or check", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		state, consentRequest := newMCPConsentFixtureForHome(t, home)
		var requests atomic.Int64
		handler := mcpfixture.MustNew(mcpfixture.ProfileModern2026).StreamableHTTPHandler()
		fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			handler.ServeHTTP(w, r)
		}))
		t.Cleanup(fixture.Close)
		server := compozyconfig.MCPServer{
			Name: consentRequest.Server.Name, DefinitionSource: consentRequest.Server.DefinitionSource,
			Transport: compozyconfig.MCPServerTransportHTTP, URL: fixture.URL,
		}
		publish := func(version int64, disabled bool) {
			t.Helper()
			server.Disabled = new(disabled)
			payload, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
				server.Name: map[string]any{"url": server.URL, "transport": "http", "disabled": disabled},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(server.DefinitionSource, payload, 0o600); err != nil {
				t.Fatal(err)
			}
			state.mcpServerCatalog.Replace(version, []resources.Record[compozyconfig.MCPServer]{
				{
					ID:      "workspace-server",
					Version: version,
					Spec:    server,
					Scope: resources.ResourceScope{
						Kind: resources.ResourceScopeKindWorkspace,
						ID:   consentRequest.WorkspaceID,
					},
				},
			})
		}
		publish(2, false)
		consentRequest.Server = server
		consent := settingsMCPConsent{state: state}
		decision, err := consent.MCPConsent(t.Context(), consentRequest)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := consent.ApproveMCP(t.Context(), consentRequest, decision.DefinitionDigest, false); err != nil {
			t.Fatal(err)
		}
		provider, _, err := (&Daemon{}).newDaemonMCPToolProvider(state)
		if err != nil {
			t.Fatal(err)
		}
		scope := toolspkg.Scope{WorkspaceID: consentRequest.WorkspaceID, ProfileID: store.DefaultProfileID}
		if tools, err := provider.List(t.Context(), scope); err != nil || len(tools) == 0 || requests.Load() == 0 {
			t.Fatalf("enabled discovery: descriptors=%d requests=%d err=%v", len(tools), requests.Load(), err)
		}
		publish(3, true)
		before := requests.Load()
		if tools, err := provider.List(t.Context(), scope); err != nil || len(tools) != 0 {
			t.Fatalf("off discovery: descriptors=%d err=%v", len(tools), err)
		}
		if err := provider.CheckMCPServer(t.Context(), scope, server.Name); err != nil {
			t.Fatal(err)
		}
		surface := &settingsRuntimeSurface{state: state, digestKey: testMCPDigestKey(t, state)}
		service, err := settingspkg.NewService(home, settingspkg.Dependencies{
			WorkspaceResolver: state.workspaceResolver, ProfileResolver: state.profiles,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPRuntime:              surface, MCPConsent: consent,
		})
		if err != nil {
			t.Fatal(err)
		}
		checker := service.(core.MCPSettingsChecker)
		item, err := checker.CheckMCPServer(t.Context(), settingspkg.MCPAuthTargetRequest{
			Scope: settingspkg.ScopeWorkspace, WorkspaceID: scope.WorkspaceID, Name: server.Name,
		})
		if err != nil || !item.Disabled || item.CallableInSessions || item.Approval.State != "allowed" ||
			item.RuntimeStatus == nil || *item.RuntimeStatus != settingspkg.OffMCPServerRuntimeStatus() {
			t.Fatalf("off check: %+v, %v", item, err)
		}
		if requests.Load() != before {
			t.Fatalf("off server received %d requests", requests.Load()-before)
		}
		publish(4, false)
		if tools, err := provider.List(t.Context(), scope); err != nil || len(tools) == 0 {
			t.Fatalf("re-enabled discovery: descriptors=%d err=%v", len(tools), err)
		}
	})
	t.Run("Should write only the selected default-profile sidecar", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		state, req := newMCPConsentFixtureForHome(t, home)
		parentPath := req.Server.DefinitionSource
		profilePath := filepath.Join(filepath.Dir(parentPath), "profiles", "default", compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(t, parentPath, `{"mcpServers":{"sentry":{"command":"project"}}}`)
		writeMCPDeclarationFile(t, profilePath, `{"mcpServers":{"sentry":{"command":"profile"}}}`)
		db := state.registry.(settingspkg.ApplyRecordDBSource)
		svc, err := settingspkg.NewService(home, settingspkg.Dependencies{
			WorkspaceResolver:       state.workspaceResolver,
			ProfileResolver:         state.profiles,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPConsent:              settingsMCPConsent{state: state},
			ApplyRecords: settingspkg.NewConfigApplyRecordRepository(
				db.DB(),
				time.Now,
				settingspkg.WithConfigApplyReadDB(db.ReadDB()),
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		writer := svc.(interface {
			SetMCPServerEnabled(context.Context, settingspkg.MCPAuthTargetRequest, bool) (settingspkg.MCPServerItem, error)
		})
		target := settingspkg.MCPAuthTargetRequest{
			Scope:            settingspkg.ScopeProfile,
			ProfileName:      "default",
			WorkspaceID:      req.WorkspaceID,
			Name:             req.Server.Name,
			DefinitionSource: profilePath,
		}
		item, err := writer.SetMCPServerEnabled(t.Context(), target, false)
		if err != nil || !item.Disabled || item.Command != "profile" || item.DefinitionSource != profilePath {
			t.Fatalf("disable workspace profile: %+v, %v", item, err)
		}
		servers, err := compozyconfig.LoadMCPServersJSONFile(parentPath)
		if err != nil || len(servers) != 1 || servers[0].Command != "project" || servers[0].Disabled != nil {
			t.Fatalf("workspace declaration changed: %+v, %v", servers, err)
		}
	})
	t.Run("Should persist a published switch across declaration revisions", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		state, req := newMCPConsentFixtureForHome(t, home)
		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: req.WorkspaceID}
		record := resources.Record[compozyconfig.MCPServer]{
			ID: "agent-resource-revision-1", Scope: scope, Spec: req.Server, Source: agentSkillSyncActor().Source,
		}
		record.Spec.DefinitionSource = filepath.Join(filepath.Dir(req.Server.DefinitionSource), "agents", "agent.md")
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{record})
		svc, err := settingspkg.NewService(home, settingspkg.Dependencies{
			WorkspaceResolver: state.workspaceResolver, ProfileResolver: state.profiles,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPConsent:              settingsMCPConsent{state: state},
		})
		if err != nil {
			t.Fatal(err)
		}
		enabled := svc.(interface {
			SetMCPServerEnabled(context.Context, settingspkg.MCPAuthTargetRequest, bool) (settingspkg.MCPServerItem, error)
		})
		target := settingspkg.MCPAuthTargetRequest{
			Scope: settingspkg.ScopeWorkspace, WorkspaceID: req.WorkspaceID, Name: req.Server.Name,
			DefinitionSource: record.Spec.DefinitionSource,
		}
		for _, want := range []bool{false, true} {
			item, err := enabled.SetMCPServerEnabled(t.Context(), target, want)
			if err != nil || item.Disabled == want || item.Command != record.Spec.Command {
				t.Fatalf("set enabled=%t: %+v, %v", want, item, err)
			}
			record.ID += "-new"
			state.mcpServerCatalog.Replace(
				state.mcpServerCatalog.Revision()+1,
				[]resources.Record[compozyconfig.MCPServer]{record},
			)
			source := toolspkg.SourceRef{ResourceID: record.ID, WorkspaceID: req.WorkspaceID}
			projected, err := resolveDaemonMCPResource(t.Context(), state, source, req.Server.Name, "manual")
			if err != nil || projected.Server.IsDisabled() == want {
				t.Fatalf("republished enabled=%t: %+v, %v", want, projected.Server, err)
			}
		}
	})
	// Invariant: management selects the same published definition as Settings and direct session launch.
	// Owner: daemon publication and enablement; canonical suite: Settings MCP.
	t.Run("Should share a global server preference with its default-profile publication", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		state, req := newMCPConsentFixtureForHome(t, home)
		server := req.Server
		server.Disabled = new(true)
		record := resources.Record[compozyconfig.MCPServer]{
			ID: "global-agent", Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Spec: server, Source: agentSkillSyncActor().Source,
		}
		alias := record
		alias.ID = "default-profile-agent"
		alias.Scope = resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: store.DefaultProfileID}
		inherited := record
		inherited.ID = "workspace-profile-inherited"
		inherited.Scope = resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspaceProfile, ID: req.WorkspaceID + "@pf:default",
		}
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{record, alias, inherited})
		consent := settingsMCPConsent{state: state}
		definitions, err := consent.PublishedMCPDefinitions(t.Context(), settingspkg.MCPAuthTargetRequest{
			Scope: settingspkg.ScopeWorkspace, WorkspaceID: req.WorkspaceID,
		})
		if err != nil || len(definitions) != 1 ||
			definitions[0].ManagementTarget.Scope != mcpauth.ScopeWorkspaceProfile ||
			definitions[0].Target.Scope != mcpauth.ScopeWorkspace {
			t.Fatalf("workspace projection of the shared file: %+v, %v", definitions, err)
		}
		svc, err := settingspkg.NewService(home, settingspkg.Dependencies{
			ProfileResolver: state.profiles, MCPConsent: consent,
			WorkspaceResolver:       state.workspaceResolver,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPRuntime:              &settingsRuntimeSurface{state: state},
		})
		if err != nil {
			t.Fatal(err)
		}
		target := settingspkg.MCPAuthTargetRequest{Scope: settingspkg.ScopeUser, Name: server.Name}
		item, err := svc.(core.MCPSettingsChecker).CheckMCPServer(t.Context(), target)
		if err != nil || !item.Disabled {
			t.Fatalf("check the off declaration shared by projections: %+v, %v", item, err)
		}
		target.DefinitionSource = server.DefinitionSource
		definition, found, err := consent.SetPublishedMCPEnabled(t.Context(), target, true)
		if err != nil || !found || definition.Server.IsDisabled() {
			t.Fatalf("enable the shared definition: found=%t, err=%v", found, err)
		}
		for _, resourceID := range []string{record.ID, alias.ID, inherited.ID} {
			source := toolspkg.SourceRef{ResourceID: resourceID, ProfileID: store.DefaultProfileID}
			resolved, err := resolveDaemonMCPResource(t.Context(), state, source, server.Name, "manual")
			if err != nil || resolved.Server.IsDisabled() {
				t.Fatalf("enabled publication %q: %v", resourceID, err)
			}
		}
		servers, err := sessionMCPConsentFilter(
			state,
		)(
			t.Context(),
			store.DefaultProfileID,
			"",
			[]compozyconfig.MCPServer{server},
		)
		if err != nil || len(servers) != 1 || servers[0].IsDisabled() {
			t.Fatalf("direct launch retained the authored off flag: %+v, %v", servers, err)
		}
	})

	// Invariant: the scoped check uses the same narrower declaration as runtime discovery.
	// Owner: daemon Settings MCP; canonical suite: MCP enablement.
	t.Run("Should check an off workspace publication ahead of a same-name global config", func(t *testing.T) {
		t.Parallel()
		home := testHomePaths(t)
		state, req := newMCPConsentFixtureForHome(t, home)
		globalSource := filepath.Join(home.HomeDir, compozyconfig.MCPJSONName)
		writeMCPDeclarationFile(
			t,
			globalSource,
			`{"mcpServers":{"sentry":{"command":"global-fixture","disabled":true}}}`,
		)
		server := req.Server
		server.Disabled = new(true)
		server.DefinitionSource = filepath.Join(filepath.Dir(req.Server.DefinitionSource), "agents", "agent.md")
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{
			{ID: "workspace-agent", Spec: server, Source: agentSkillSyncActor().Source,
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: req.WorkspaceID}},
		})
		svc, err := settingspkg.NewService(home, settingspkg.Dependencies{
			WorkspaceResolver:       state.workspaceResolver,
			ProfileResolver:         state.profiles,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPConsent: settingsMCPConsent{
				state: state,
			},
			MCPRuntime: &settingsRuntimeSurface{state: state},
		})
		if err != nil {
			t.Fatal(err)
		}
		checker := svc.(core.MCPSettingsChecker)
		target := settingspkg.MCPAuthTargetRequest{
			Scope: settingspkg.ScopeWorkspace, WorkspaceID: req.WorkspaceID, Name: server.Name,
		}
		item, err := checker.CheckMCPServer(t.Context(), target)
		if err != nil || !item.Disabled || item.DefinitionSource != server.DefinitionSource ||
			item.RuntimeStatus == nil || item.RuntimeStatus.State != settingspkg.MCPServerRuntimeStateOff {
			t.Fatalf("check the workspace publication: %+v, %v", item, err)
		}
		target.DefinitionSource = globalSource
		item, err = checker.CheckMCPServer(t.Context(), target)
		if err != nil || item.DefinitionSource != globalSource || item.Command != "global-fixture" || !item.Disabled {
			t.Fatalf("check the explicitly selected global declaration: %+v, %v", item, err)
		}
		target.DefinitionSource = filepath.Join(home.HomeDir, "missing.json")
		if _, err := checker.CheckMCPServer(t.Context(), target); !errors.Is(err, settingspkg.ErrNotFound) {
			t.Fatalf("check the missing declaration: %v", err)
		}
	})

	t.Run("Should use the workspace-profile selector for a static extension server", func(t *testing.T) {
		t.Parallel()
		state, req := newMCPConsentFixture(t)
		record := resources.Record[compozyconfig.MCPServer]{
			ID: "extension/test/agent/default/mcp_server/sentry",
			Scope: resources.ResourceScope{
				Kind: resources.ResourceScopeKindWorkspaceProfile,
				ID:   req.WorkspaceID + "@pf:default",
			},
			Spec:   req.Server,
			Owner:  *extensionOwner("test"),
			Source: agentSkillSyncActor().Source,
		}
		state.mcpServerCatalog.Replace(2, []resources.Record[compozyconfig.MCPServer]{record})
		definitions, err := (settingsMCPExtensionDefinitions{state: state}).ListMCPExtensionDefinitions(t.Context(),
			settingspkg.MCPAuthTargetRequest{Scope: settingspkg.ScopeWorkspace, WorkspaceID: req.WorkspaceID})
		if err != nil || len(definitions) != 1 || definitions[0].Target.Scope != mcpauth.ScopeWorkspace ||
			definitions[0].ManagementTarget.Scope != mcpauth.ScopeWorkspaceProfile {
			t.Fatalf("workspace static extension definitions: %+v, %v", definitions, err)
		}
		definition, found, err := (settingsMCPConsent{state: state}).SetPublishedMCPEnabled(t.Context(),
			settingspkg.MCPAuthTargetRequest{Scope: settingspkg.ScopeProfile, WorkspaceID: req.WorkspaceID,
				ProfileName: "default", Owner: "extension:test", Name: record.Spec.Name,
				DefinitionSource: definitions[0].Server.DefinitionSource}, false)
		if err != nil || !found || !definition.Server.IsDisabled() {
			t.Fatalf("disable the selected static extension definition: found=%t, err=%v", found, err)
		}
	})
}

// Invariant (UT-110/037): no OAuth/probe network call precedes digest-bound consent;
// passive status remains readable. Owner: daemon Settings auth boundary; canonical suite: settings.
func TestSettingsMCPApprovalBeforeNetwork(t *testing.T) {
	t.Parallel()
	state, req := newMCPConsentFixture(t)
	var requests atomic.Int64
	var unapproved atomic.Bool
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		decision, err := (settingsMCPConsent{state: state}).MCPConsent(r.Context(), req)
		if err != nil || !decision.Admitted {
			unapproved.Store(true)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer listener.Close()
	req.Server.Command = ""
	req.Server.Transport = "http"
	req.Server.URL = listener.URL + "/mcp"
	req.Server.Auth = compozyconfig.MCPAuthConfig{Registration: compozyconfig.MCPAuthRegistrationAuto}
	encoded, err := json.Marshal(
		map[string]any{
			"mcpServers": map[string]any{
				"sentry": map[string]any{
					"transport": "http",
					"url":       req.Server.URL,
					"auth":      map[string]any{"registration": "auto"},
				},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(req.Server.DefinitionSource, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	// Use the canonical parser's normalized definition in both publisher and Settings.
	servers, err := compozyconfig.LoadMCPServersJSONFile(req.Server.DefinitionSource)
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers=%+v %v", servers, err)
	}
	req.Server = servers[0]
	state.mcpServerCatalog.Replace(
		2,
		[]resources.Record[compozyconfig.MCPServer]{
			{
				ID:    "workspace-server",
				Scope: resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: req.WorkspaceID},
				Spec:  req.Server,
			},
		},
	)
	tokens := state.registry.(mcpauth.TokenStore)
	manager, err := newSettingsMCPAuthManagerWithAuthorization(
		tokens,
		nil,
		nil,
		nil,
		compozyconfig.MCPOAuthConfig{},
		func(ctx context.Context, cfg mcpauth.ServerConfig) error {
			return authorizeMCPAuthNetwork(ctx, state, cfg)
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	surface := &settingsRuntimeSurface{
		digestKey:      testMCPDigestKey(t, state),
		state:          state,
		mcpAuthManager: manager,
		mcpAuthStore:   tokens,
	}
	service, err := settingspkg.NewService(
		testHomePaths(t),
		settingspkg.Dependencies{
			WorkspaceResolver:       state.workspaceResolver,
			ProfileResolver:         state.profiles,
			AttentionWorkspaceMutes: state.registry.(settingspkg.AttentionWorkspaceMuteStore),
			MCPConsent:              settingsMCPConsent{state: state},
			MCPAuth:                 surface,
			MCPRuntime:              surface,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	target := settingspkg.MCPAuthTargetRequest{
		Scope:       settingspkg.ScopeWorkspace,
		WorkspaceID: req.WorkspaceID,
		Name:        "sentry",
	}
	if _, err = service.GetMCPAuthStatus(t.Context(), target); err != nil {
		t.Fatalf("passive status blocked: %v", err)
	}
	if status, err := surface.MCPServerRuntimeStatus(
		t.Context(),
		mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: "sentry"},
		req.Server,
	); err != nil ||
		status.Probe != settingspkg.MCPServerProbeSkipped {
		t.Fatalf("waiting probe=%+v %v", status, err)
	}

	collection, err := service.ListCollection(t.Context(), settingspkg.CollectionRequest{
		Collection: settingspkg.CollectionMCPServers, Scope: settingspkg.ScopeWorkspace, WorkspaceID: req.WorkspaceID,
		SkipRuntimeStatus: true,
	})
	if err != nil || len(collection.MCPServers) != 1 {
		t.Fatalf("listing=%+v %v", collection.MCPServers, err)
	}
	digest := collection.MCPServers[0].Approval.DefinitionDigest
	cfgBeforeLogin, err := surface.mcpAuthServerConfig(t.Context(), mcpauth.Target{
		Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: "sentry",
	}, req.Server)
	if err != nil || cfgBeforeLogin.DefinitionDigest != digest {
		t.Fatalf("list and sign-in digests differ: %v", err)
	}

	for _, tc := range []struct{ digest, code string }{{"", "mcp_server_waiting_approval"}, {"stale", "mcp_approval_definition_changed"}} {
		_, err := service.BeginMCPAuth(
			t.Context(),
			settingspkg.MCPAuthBeginRequest{
				MCPAuthTargetRequest: target,
				DefinitionDigest:     tc.digest,
				CallbackURL:          "http://127.0.0.1:7777/callback",
			},
		)
		approvalErr, ok := errors.AsType[*settingspkg.MCPApprovalError](err)
		if !ok || approvalErr.Code != tc.code || requests.Load() != 0 {
			t.Fatalf("begin digest=%q error=%v requests=%d", tc.digest, err, requests.Load())
		}
	}
	_, _ = service.BeginMCPAuth(
		t.Context(),
		settingspkg.MCPAuthBeginRequest{
			MCPAuthTargetRequest: target,
			DefinitionDigest:     digest,
			CallbackURL:          "http://127.0.0.1:7777/callback",
		},
	)
	if requests.Load() == 0 || unapproved.Load() {
		t.Fatalf("requests=%d unapproved=%t", requests.Load(), unapproved.Load())
	}
	if _, err = (settingsMCPConsent{state: state}).ApproveMCP(t.Context(), req, "", true); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	cfg, err := surface.mcpAuthServerConfig(
		t.Context(),
		mcpauth.Target{Scope: mcpauth.ScopeWorkspace, WorkspaceID: req.WorkspaceID, ServerName: "sentry"},
		req.Server,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizeMCPAuthNetwork(t.Context(), state, cfg); err == nil || requests.Load() != before {
		t.Fatalf("continued auth escaped revoke: %v", err)
	}
	status, err := surface.MCPServerCachedRuntimeStatus(t.Context(), cfg.Target, req.Server)
	if err != nil || status.State != mcpWaitingApproval || requests.Load() != before {
		t.Fatalf("revoked passive status=%+v, %v", status, err)
	}
	// Invariant: signing out while waiting for consent deletes local credentials without server I/O; owner: Settings auth.
	fingerprint, err := mcpauth.ServerDefinitionFingerprint(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.SaveMCPAuthToken(
		t.Context(),
		mcpauth.TokenRecord{
			Target:                cfg.Target,
			DefinitionFingerprint: fingerprint,
			ClientID:              "test-client",
			Issuer:                req.Server.URL,
			AccessToken:           "local-test-token",
			TokenType:             "Bearer",
		},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := service.LogoutMCPAuth(t.Context(), target); err != nil {
		t.Fatalf("waiting sign-out: %v", err)
	}
	if _, err := tokens.GetMCPAuthToken(t.Context(), cfg.Target); !errors.Is(err, mcpauth.ErrTokenNotFound) {
		t.Fatalf("credential retained: %v", err)
	}
	if requests.Load() != before {
		t.Fatal("sign-out contacted the server")
	}
}

// Invariant: OAuth credential ownership does not select the approval profile.
// Owner: daemon auth consent boundary; canonical Settings auth suite.
func TestMCPAuthNetworkUsesActiveConsentProfile(t *testing.T) {
	t.Parallel()
	state, req := newMCPConsentFixture(t)
	work, err := state.profiles.Create(t.Context(), profilepkg.CreateInput{Name: "work"})
	if err != nil {
		t.Fatal(err)
	}
	consent := settingsMCPConsent{state: state}
	digest, err := state.mcpDefinitionDigest(req.Server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consent.ApproveMCP(t.Context(), req, digest, false); err != nil {
		t.Fatal(err)
	}
	cfg := mcpauth.ServerConfig{
		Target: mcpauth.Target{
			Scope:       mcpauth.ScopeWorkspace,
			WorkspaceID: req.WorkspaceID,
			ServerName:  req.Server.Name,
		},
		DefinitionDigest: digest,
		ConsentScope:     mcpauth.ConsentScope{ProfileID: work.ID, WorkspaceID: req.WorkspaceID},
	}
	if err := authorizeMCPAuthNetwork(t.Context(), state, cfg); err == nil {
		t.Fatal("default profile consent leaked to work")
	}
	req.ProfileName = "work"
	if _, err := consent.ApproveMCP(t.Context(), req, digest, false); err != nil {
		t.Fatal(err)
	}
	if err := authorizeMCPAuthNetwork(t.Context(), state, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := consent.ApproveMCP(t.Context(), req, "", true); err != nil {
		t.Fatal(err)
	}
	if err := authorizeMCPAuthNetwork(t.Context(), state, cfg); err == nil {
		t.Fatal("work OAuth remained authorized after revoke")
	}
}
