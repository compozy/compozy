package providerproxy

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerproxy/proxytest"
)

type rotatableProxy struct {
	*httptest.Server
	t             *testing.T
	mu            sync.RWMutex
	clientKey     string
	managementKey string
	modelsBody    string
	credsBody     string
	hits          map[string]int
}

func newRotatableProxy(t *testing.T, clientKey, managementKey string) *rotatableProxy {
	t.Helper()
	p := &rotatableProxy{
		t:             t,
		clientKey:     clientKey,
		managementKey: managementKey,
		modelsBody:    `{"data":[{"id":"m","owned_by":"openai"}]}`,
		credsBody:     `{"files":[{"provider":"codex","auth_index":"a"}]}`,
		hits:          map[string]int{},
	}
	p.Server = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.Close)
	return p
}

func (p *rotatableProxy) setKeys(clientKey, managementKey string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clientKey = clientKey
	p.managementKey = managementKey
}

func (p *rotatableProxy) setModelsBody(body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.modelsBody = body
}

func (p *rotatableProxy) setCredentialsBody(body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.credsBody = body
}

func (p *rotatableProxy) hitCount(path string) int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.hits[path]
}

func (p *rotatableProxy) serve(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.hits[r.URL.Path]++
	clientKey := p.clientKey
	managementKey := p.managementKey
	modelsBody := p.modelsBody
	credsBody := p.credsBody
	p.mu.Unlock()

	if strings.HasPrefix(r.URL.Path, management) {
		if managementKey == "" || r.Header.Get(headerAuthorization) != "Bearer "+managementKey {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("X-CPA-VERSION", "8.1.36")
		w.WriteHeader(http.StatusOK)
		if _, err := io.WriteString(w, credsBody); err != nil && r.Context().Err() == nil {
			p.t.Errorf("write credentials fixture body: %v", err)
		}
		return
	}
	if r.Header.Get(headerAuthorization) != "Bearer "+clientKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	w.Header().Set("X-CPA-VERSION", "8.1.36")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, modelsBody); err != nil && r.Context().Err() == nil {
		p.t.Errorf("write models fixture body: %v", err)
	}
}

type connectHarness struct {
	svc        *Service
	vault      map[string]string
	resolved   []string
	saveCalls  int
	lastWrites map[string]string
	lastCfg    config.ProviderProxyConfig
	resolveErr map[string]error
}

func newConnectHarness(initial map[string]string) *connectHarness {
	h := &connectHarness{
		vault:      map[string]string{},
		resolveErr: map[string]error{},
	}
	maps.Copy(h.vault, initial)
	h.svc = New(Options{
		Config: config.DefaultProviderProxyConfig(),
		Resolve: func(_ context.Context, ref string) (string, error) {
			h.resolved = append(h.resolved, ref)
			if err := h.resolveErr[ref]; err != nil {
				return "", err
			}
			return h.vault[ref], nil
		},
		Save: func(_ context.Context, cfg config.ProviderProxyConfig, writes map[string]string) error {
			h.saveCalls++
			h.lastCfg = cfg
			if writes == nil {
				h.lastWrites = nil
			} else {
				h.lastWrites = maps.Clone(writes)
			}
			for ref, value := range writes {
				if value == "" {
					delete(h.vault, ref)
				} else {
					h.vault[ref] = value
				}
			}
			return nil
		},
	})
	return h
}

func (h *connectHarness) resetLog() {
	h.resolved = nil
}

func TestConnectInitial(t *testing.T) {
	t.Parallel()
	t.Run("Should save client and management keys on initial connect", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v1",
			ManagementKey: "mgmt-v1",
		})
		if err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || !st.HasManagementKey {
			t.Fatalf("unexpected status: %+v", st)
		}
		if h.lastWrites[ClientRef] != "client-v1" || h.lastWrites[ManagementRef] != "mgmt-v1" ||
			len(h.lastWrites) != 2 {
			t.Fatalf("unexpected writes: %+v", h.lastWrites)
		}
		if len(h.resolved) != 0 {
			t.Fatalf("unexpected Resolve calls on initial connect: %v", h.resolved)
		}
	})

	t.Run("Should connect without management key and clear prior management ref when keys_from_vault is false",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			h := newConnectHarness(map[string]string{ClientRef: "old-client", ManagementRef: "old-mgmt"})
			st, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:   srv.URL,
				ClientKey: "client-v1",
			})
			if err != nil {
				t.Fatalf("Connect() error = %v", err)
			}
			if st.State != StateConnected || !st.HasClientKey || st.HasManagementKey {
				t.Fatalf("unexpected status: %+v", st)
			}
			if v, ok := h.lastWrites[ManagementRef]; !ok || v != "" {
				t.Fatalf("expected explicit empty ManagementRef write, got %+v", h.lastWrites)
			}
			if _, exists := h.vault[ManagementRef]; exists {
				t.Fatalf("expected ManagementRef to be cleared from Vault, got %+v", h.vault)
			}
			if srv.hitCount(credentialsPath) != 0 {
				t.Fatalf("management endpoint hit without management key: %d", srv.hitCount(credentialsPath))
			}
		},
	)
}

func TestConnectPartialVaultReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should replace only client key while keeping saved management key", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		if _, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: "client-v1", ManagementKey: "mgmt-v1",
		}); err != nil {
			t.Fatalf("initial Connect() error = %v", err)
		}
		srv.setKeys("client-v2", "mgmt-v1")
		h.resetLog()
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v2",
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("partial client replacement error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || !st.HasManagementKey {
			t.Fatalf("unexpected status: %+v", st)
		}
		if !slices.Equal(h.resolved, []string{ManagementRef, ManagementRef}) {
			t.Fatalf("resolved = %v, want [%s %s]", h.resolved, ManagementRef, ManagementRef)
		}
		if len(h.lastWrites) != 1 || h.lastWrites[ClientRef] != "client-v2" {
			t.Fatalf("writes = %+v, want only ClientRef", h.lastWrites)
		}
		if _, wroteMgmt := h.lastWrites[ManagementRef]; wroteMgmt {
			t.Fatalf("ManagementRef must not be written: %+v", h.lastWrites)
		}
		if h.vault[ClientRef] != "client-v2" || h.vault[ManagementRef] != "mgmt-v1" {
			t.Fatalf("vault = %+v", h.vault)
		}
		if checkSt, err := h.svc.Check(t.Context()); err != nil || checkSt.State != StateConnected {
			t.Fatalf("post-replace Check() status=%+v err=%v", checkSt, err)
		}
	})

	t.Run("Should replace only management key while keeping saved client key", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		if _, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: "client-v1", ManagementKey: "mgmt-v1",
		}); err != nil {
			t.Fatalf("initial Connect() error = %v", err)
		}
		srv.setKeys("client-v1", "mgmt-v2")
		h.resetLog()
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ManagementKey: "mgmt-v2",
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("partial management replacement error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || !st.HasManagementKey {
			t.Fatalf("unexpected status: %+v", st)
		}
		if !slices.Equal(h.resolved, []string{ClientRef, ClientRef}) {
			t.Fatalf("resolved = %v, want [%s %s]", h.resolved, ClientRef, ClientRef)
		}
		if len(h.lastWrites) != 1 || h.lastWrites[ManagementRef] != "mgmt-v2" {
			t.Fatalf("writes = %+v, want only ManagementRef", h.lastWrites)
		}
		if _, wroteClient := h.lastWrites[ClientRef]; wroteClient {
			t.Fatalf("ClientRef must not be written: %+v", h.lastWrites)
		}
		if h.vault[ClientRef] != "client-v1" || h.vault[ManagementRef] != "mgmt-v2" {
			t.Fatalf("vault = %+v", h.vault)
		}
		if checkSt, err := h.svc.Check(t.Context()); err != nil || checkSt.State != StateConnected {
			t.Fatalf("post-replace Check() status=%+v err=%v", checkSt, err)
		}
	})

	t.Run("Should add management key while keeping saved client key when none was saved", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		if st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL: srv.URL, ClientKey: "client-v1",
		}); err != nil || st.HasManagementKey {
			t.Fatalf("initial client-only Connect() status=%+v err=%v", st, err)
		}
		h.resetLog()
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ManagementKey: "mgmt-v1",
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("adding management key error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || !st.HasManagementKey {
			t.Fatalf("unexpected status: %+v", st)
		}
		if len(h.lastWrites) != 1 || h.lastWrites[ManagementRef] != "mgmt-v1" {
			t.Fatalf("writes = %+v, want only ManagementRef", h.lastWrites)
		}
		if h.vault[ClientRef] != "client-v1" || h.vault[ManagementRef] != "mgmt-v1" {
			t.Fatalf("vault = %+v", h.vault)
		}
	})

	t.Run(
		"Should refuse invalid single-key replacement without writing to Vault or altering status",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			h := newConnectHarness(nil)
			if _, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL: srv.URL, ClientKey: "client-v1", ManagementKey: "mgmt-v1",
			}); err != nil {
				t.Fatalf("initial Connect() error = %v", err)
			}
			savesBefore := h.saveCalls

			_, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL: srv.URL, ClientKey: "wrong-client", KeysFromVault: true,
			})
			assertProblemCode(t, err, ProblemCodeClientKeyRefused)
			if h.saveCalls != savesBefore {
				t.Fatalf("Save called on refused client replacement: %d vs %d", h.saveCalls, savesBefore)
			}

			_, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL: srv.URL, ManagementKey: "wrong-mgmt", KeysFromVault: true,
			})
			assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
			if h.saveCalls != savesBefore {
				t.Fatalf("Save called on refused management replacement: %d vs %d", h.saveCalls, savesBefore)
			}

			if h.vault[ClientRef] != "client-v1" || h.vault[ManagementRef] != "mgmt-v1" {
				t.Fatalf("Vault mutated after refused replacements: %+v", h.vault)
			}
			if st := h.svc.Status(); st.State != StateConnected || st.Error != nil || !st.HasManagementKey {
				t.Fatalf("status altered after refused replacements: %+v", st)
			}
		},
	)
}

func TestConnectVaultReuseAndAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should reuse both saved keys without writing when neither key is supplied", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(map[string]string{ClientRef: "client-v1", ManagementRef: "mgmt-v1"})
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("Connect(KeysFromVault) error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || !st.HasManagementKey {
			t.Fatalf("unexpected status: %+v", st)
		}
		if h.lastWrites != nil {
			t.Fatalf("expected nil writes when reusing both Vault keys, got %+v", h.lastWrites)
		}
		if !slices.Equal(h.resolved, []string{ClientRef, ManagementRef, ClientRef, ManagementRef}) {
			t.Fatalf(
				"resolved = %v, want [%s %s %s %s]",
				h.resolved,
				ClientRef,
				ManagementRef,
				ClientRef,
				ManagementRef,
			)
		}
	})

	t.Run("Should succeed with saved client key and no saved management value", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(map[string]string{ClientRef: "client-v1"})
		st, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("Connect(KeysFromVault without mgmt) error = %v", err)
		}
		if st.State != StateConnected || !st.HasClientKey || st.HasManagementKey || st.Recheck.Available {
			t.Fatalf("unexpected status: %+v", st)
		}
		if h.lastWrites != nil || h.lastCfg.ManagementKeyRef != "" {
			t.Fatalf("expected nil writes and empty ManagementKeyRef, writes=%+v cfg=%+v", h.lastWrites, h.lastCfg)
		}
		if srv.hitCount(credentialsPath) != 0 {
			t.Fatalf("management endpoint hit when no management key exists: %d", srv.hitCount(credentialsPath))
		}
		// Replacing only client key while management stays absent must not touch ManagementRef.
		srv.setKeys("client-v2", "mgmt-v1")
		st, err = h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v2",
			KeysFromVault: true,
		})
		if err != nil {
			t.Fatalf("partial client replace without saved mgmt error = %v", err)
		}
		if st.State != StateConnected || st.HasManagementKey || len(h.lastWrites) != 1 ||
			h.lastWrites[ClientRef] != "client-v2" {
			t.Fatalf("unexpected status=%+v writes=%+v", st, h.lastWrites)
		}
	})

	t.Run("Should reject missing saved client key and surface resolver cancellation", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		_, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ManagementKey: "mgmt-v1",
			KeysFromVault: true,
		})
		assertProblemCode(t, err, ProblemCodeClientKeyRefused)
		if h.saveCalls != 0 || srv.hitCount("/v1/models") != 0 {
			t.Fatalf("unexpected side effects on missing client key: saves=%d hits=%d",
				h.saveCalls, srv.hitCount("/v1/models"))
		}

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		h.resolveErr[ManagementRef] = context.Canceled
		_, err = h.svc.Connect(ctx, ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v1",
			KeysFromVault: true,
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("Should enforce operator-only access when Save is nil", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		resolveCalls := 0
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Resolve: func(_ context.Context, _ string) (string, error) {
				resolveCalls++
				return "client-v1", nil
			},
		})
		for _, req := range []ConnectRequest{
			{BaseURL: srv.URL, ClientKey: "client-v1", ManagementKey: "mgmt-v1"},
			{BaseURL: srv.URL, ClientKey: "client-v2", KeysFromVault: true},
			{BaseURL: srv.URL, KeysFromVault: true},
		} {
			_, err := s.Connect(t.Context(), req)
			assertProblemCode(t, err, ProblemCodeOperatorOnly)
		}
		if resolveCalls != 0 || srv.hitCount("/v1/models") != 0 || srv.hitCount(credentialsPath) != 0 {
			t.Fatalf("operator-only refusal leaked side effects: resolve=%d models=%d mgmt=%d",
				resolveCalls, srv.hitCount("/v1/models"), srv.hitCount(credentialsPath))
		}
	})
}

func TestConnectRoutePreservation(t *testing.T) {
	t.Parallel()
	t.Run("Should keep automatic route when last account disappears across Edit and repeat CLI connect [UT-010]",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			h := newConnectHarness(nil)
			// Initial client-only connect discovers codex via /v1/models.
			st, err := h.svc.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, ClientKey: "client-v1"})
			if err != nil || st.Providers[1].Route != RouteAutomatic {
				t.Fatalf("initial Connect() status=%+v err=%v", st, err)
			}
			// All codex accounts disappear before Settings Edit adds the management key.
			srv.setCredentialsBody(`{"files":[]}`)
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ManagementKey: "mgmt-v1",
				KeysFromVault: true,
				Providers: map[string]string{
					ProviderClaude: RouteDirect,
					ProviderCodex:  RouteAutomatic,
					ProviderAgy:    RouteDirect,
				},
			})
			if err != nil {
				t.Fatalf("Edit adding management key error = %v", err)
			}
			if st.Providers[1].Route != RouteAutomatic || st.Providers[1].ActiveRoute != ActiveRouteProxy ||
				st.Providers[1].Pool.Status != NoAccount {
				t.Fatalf("EC-6 violated on Edit: codex=%+v", st.Providers[1])
			}
			// Repeat CLI connection to the same server with omitted Providers must keep codex routed.
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
			})
			if err != nil {
				t.Fatalf("repeat CLI connect error = %v", err)
			}
			if st.Providers[1].Route != RouteAutomatic || st.Providers[1].ActiveRoute != ActiveRouteProxy ||
				st.Providers[1].Pool.Status != NoAccount {
				t.Fatalf("EC-6 violated on repeat CLI connect: codex=%+v", st.Providers[1])
			}
		},
	)

	t.Run("Should preserve direct exceptions when accounts appear and honor explicit operator changes [UT-010]",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			srv.setCredentialsBody(`{"files":[{"provider":"codex","auth_index":"a"}]}`)
			h := newConnectHarness(nil)
			st, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ClientKey:     "client-v1",
				ManagementKey: "mgmt-v1",
				Providers:     map[string]string{ProviderCodex: RouteDirect},
			})
			if err != nil {
				t.Fatalf("initial Connect(--except codex) error = %v", err)
			}
			if st.Providers[0].Route != RouteDirect || st.Providers[1].Route != RouteDirect {
				t.Fatalf("expected direct routes on initial connect, got %+v", st.Providers)
			}
			// New claude accounts appear later while codex already has accounts.
			srv.setCredentialsBody(
				`{"files":[{"provider":"claude","auth_index":"c"},{"provider":"codex","auth_index":"a"}]}`,
			)
			// Repeat CLI connect to the same server with omitted Providers keeps both direct.
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
			})
			if err != nil {
				t.Fatalf("repeat CLI connect error = %v", err)
			}
			if st.Providers[0].Route != RouteDirect || st.Providers[1].Route != RouteDirect {
				t.Fatalf("EC-5 violated on repeat CLI connect: providers=%+v", st.Providers)
			}
			// Explicit operator change enables claude while leaving codex direct.
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
				Providers:     map[string]string{ProviderClaude: RouteAutomatic},
			})
			if err != nil {
				t.Fatalf("explicit enable claude error = %v", err)
			}
			if st.Providers[0].Route != RouteAutomatic || st.Providers[0].ActiveRoute != ActiveRouteProxy ||
				st.Providers[1].Route != RouteDirect {
				t.Fatalf("explicit enable did not apply cleanly: providers=%+v", st.Providers)
			}
			// Explicit operator exception switches claude back to direct.
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
				Providers:     map[string]string{ProviderClaude: RouteDirect},
			})
			if err != nil {
				t.Fatalf("explicit disable claude error = %v", err)
			}
			if st.Providers[0].Route != RouteDirect || st.Providers[0].ActiveRoute != RouteDirect {
				t.Fatalf("explicit disable did not apply cleanly: providers=%+v", st.Providers)
			}
		},
	)

	t.Run("Should keep first-connect discovery and preserve bound-secret and Antigravity eligibility [UT-010]",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			srv.setCredentialsBody(
				`{"files":[{"provider":"claude","auth_index":"c"},` +
					`{"provider":"codex","auth_index":"a"},` +
					`{"provider":"antigravity","auth_index":"g"}]}`,
			)
			h := newConnectHarness(nil)
			boundCfg := config.Config{
				Providers: map[string]config.ProviderConfig{
					ProviderCodex: {AuthMode: config.ProviderAuthModeBoundSecret},
				},
			}
			if err := h.svc.Apply(t.Context(), &boundCfg, false); err != nil {
				t.Fatalf("Apply(boundCfg) error = %v", err)
			}

			// First connection discovers claude and agy, while keeping bound-secret codex direct.
			st, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ClientKey:     "client-v1",
				ManagementKey: "mgmt-v1",
			})
			if err != nil {
				t.Fatalf("first Connect() error = %v", err)
			}
			if st.Providers[0].Route != RouteAutomatic || st.Providers[0].ActiveRoute != ActiveRouteProxy {
				t.Fatalf("first connect did not discover claude: %+v", st.Providers[0])
			}
			if st.Providers[1].Route != RouteDirect || st.Providers[1].ActiveRoute != RouteDirect {
				t.Fatalf("bound-secret codex must stay direct: %+v", st.Providers[1])
			}
			if st.Providers[2].Route != RouteDirect || st.Providers[2].ActiveRoute != RouteDirect ||
				!slices.Contains(st.Warnings, WarningAgyNoModels) {
				t.Fatalf("agy without Antigravity models must save direct with agy_no_models warning: status=%+v", st)
			}
			// Explicit automatic request cannot override bound-secret codex; agy custom command stays custom_command.
			customAgy := config.Config{
				Providers: map[string]config.ProviderConfig{
					ProviderCodex: {AuthMode: config.ProviderAuthModeBoundSecret},
					ProviderAgy:   {Command: "custom-agy"},
				},
			}
			if err := h.svc.Apply(t.Context(), &customAgy, false); err != nil {
				t.Fatalf("Apply(customAgy) error = %v", err)
			}
			st, err = h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				KeysFromVault: true,
				Providers: map[string]string{
					ProviderCodex: RouteAutomatic,
					ProviderAgy:   RouteAutomatic,
				},
			})
			if err != nil {
				t.Fatalf("repeat Connect() with bound codex error = %v", err)
			}
			if st.Providers[1].Route != RouteDirect || st.Providers[1].ActiveRoute != RouteDirect {
				t.Fatalf("explicit request overrode bound-secret codex: %+v", st.Providers[1])
			}
			if st.Providers[2].ActiveRoute != ActiveRouteCustomCommand || !st.Providers[2].CommandOverride {
				t.Fatalf("agy custom command eligibility lost: %+v", st.Providers[2])
			}
		},
	)

	t.Run("Should activate built-in Antigravity bridge when proxy advertises an Antigravity-owned model [UT-010]",
		func(t *testing.T) {
			t.Parallel()
			srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
			srv.setModelsBody(`{"data":[{"id":"gemini-3-pro","owned_by":"antigravity"}]}`)
			srv.setCredentialsBody(`{"files":[{"provider":"antigravity","auth_index":"g"}]}`)
			h := newConnectHarness(nil)

			st, err := h.svc.Connect(t.Context(), ConnectRequest{
				BaseURL:       srv.URL,
				ClientKey:     "client-v1",
				ManagementKey: "mgmt-v1",
			})
			if err != nil {
				t.Fatalf("Connect() with Antigravity model error = %v", err)
			}
			if st.Providers[2].Route != RouteAutomatic || st.Providers[2].ActiveRoute != ActiveRouteProxy ||
				slices.Contains(st.Warnings, WarningAgyNoModels) {
				t.Fatalf("expected active Antigravity bridge route without warning, got status=%+v", st)
			}
			route, err := h.svc.Route(t.Context(), ProviderAgy)
			if err != nil || route == nil || !route.Bridge {
				t.Fatalf("Route(agy) = (%+v, %v), want active bridge route", route, err)
			}
		},
	)

	t.Run("Should reject Connect when reused Vault credentials change before the save lock", func(t *testing.T) {
		t.Parallel()
		srv := proxytest.New(t)
		srv.Set("/v1/models", proxytest.Response{
			Status: 200,
			Body:   `{"data":[{"id":"gpt-5","owned_by":"openai"}]}`,
		})
		srv.Set(credentialsPath, proxytest.Response{
			Status: 200,
			Body:   `{"files":[{"provider":"codex","auth_index":"a"}]}`,
		})
		var vaultMu sync.Mutex
		vault := map[string]string{ClientRef: srv.ClientKey, ManagementRef: srv.ManagementKey}
		saveCalls := 0
		s := New(Options{
			Config: config.DefaultProviderProxyConfig(),
			Resolve: func(_ context.Context, ref string) (string, error) {
				vaultMu.Lock()
				defer vaultMu.Unlock()
				return vault[ref], nil
			},
			Save: func(_ context.Context, _ config.ProviderProxyConfig, writes map[string]string) error {
				vaultMu.Lock()
				defer vaultMu.Unlock()
				saveCalls++
				for ref, val := range writes {
					if val == "" {
						delete(vault, ref)
					} else {
						vault[ref] = val
					}
				}
				return nil
			},
		})
		if _, err := s.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     srv.ClientKey,
			ManagementKey: srv.ManagementKey,
		}); err != nil {
			t.Fatalf("initial Connect() error = %v", err)
		}

		// Simulate concurrent Disconnect deleting Vault keys while cl.Check() runs.
		disconnected := false
		srv.SetHandler("/v1/models", func(_ *http.Request) proxytest.Response {
			if !disconnected {
				disconnected = true
				if _, err := s.Disconnect(t.Context()); err != nil {
					t.Errorf("concurrent Disconnect() error = %v", err)
				}
			}
			return proxytest.Response{Status: 200, Body: `{"data":[{"id":"gpt-5","owned_by":"openai"}]}`}
		})
		beforeSaves := saveCalls
		_, err := s.Connect(t.Context(), ConnectRequest{BaseURL: srv.URL, KeysFromVault: true})
		assertProblemCode(t, err, ProblemCodeClientKeyRefused)
		if saveCalls != beforeSaves+1 {
			t.Fatalf("stale Connect saved after Disconnect: saveCalls=%d want %d (Disconnect only)",
				saveCalls, beforeSaves+1)
		}
		if st := s.Status(); st.Enabled || st.State != StateOff {
			t.Fatalf("service state after rejected stale Connect = %+v, want off", st)
		}

		// Simulate concurrent Vault management-key rotation while reusing ManagementRef.
		vaultMu.Lock()
		vault[ClientRef] = srv.ClientKey
		vault[ManagementRef] = srv.ManagementKey
		vaultMu.Unlock()
		rotated := false
		srv.SetHandler("/v1/models", func(_ *http.Request) proxytest.Response {
			if !rotated {
				rotated = true
				vaultMu.Lock()
				vault[ManagementRef] = "mgmt-rotated"
				vaultMu.Unlock()
			}
			return proxytest.Response{Status: 200, Body: `{"data":[{"id":"gpt-5","owned_by":"openai"}]}`}
		})
		beforeRotateSaves := saveCalls
		_, err = s.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     srv.ClientKey,
			KeysFromVault: true,
		})
		assertProblemCode(t, err, ProblemCodeManagementKeyRefused)
		if saveCalls != beforeRotateSaves {
			t.Fatalf("Connect saved stale reused management key: saveCalls=%d want %d",
				saveCalls, beforeRotateSaves)
		}
	})
}

func TestConnectRouteIdentityChangeAndPrivateHTTP(t *testing.T) {
	t.Parallel()

	t.Run("Should notify subscribers when client key rotation changes active route identity", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		h := newConnectHarness(nil)
		if _, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v1",
			ManagementKey: "mgmt-v1",
		}); err != nil {
			t.Fatalf("initial Connect() error = %v", err)
		}
		beforeDurableID := h.svc.ActiveRouteID(ProviderCodex)
		beforeRuntimeID := h.svc.ActiveRuntimeRouteID(ProviderCodex)
		if beforeDurableID == "" || beforeRuntimeID == "" {
			t.Fatalf(
				"initial route IDs = (durable:%q runtime:%q), want non-empty",
				beforeDurableID,
				beforeRuntimeID,
			)
		}
		var mu sync.Mutex
		var notified []string
		unsub := h.svc.Subscribe(func(provider string) {
			mu.Lock()
			notified = append(notified, provider)
			mu.Unlock()
		})
		defer unsub()

		srv.setKeys("client-v2", "mgmt-v1")
		if _, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v2",
			KeysFromVault: true,
		}); err != nil {
			t.Fatalf("client key rotation Connect() error = %v", err)
		}
		afterDurableID := h.svc.ActiveRouteID(ProviderCodex)
		afterRuntimeID := h.svc.ActiveRuntimeRouteID(ProviderCodex)
		if afterDurableID != beforeDurableID {
			t.Fatalf(
				"ActiveRouteID(codex) after key rotation = %q, want unchanged %q",
				afterDurableID,
				beforeDurableID,
			)
		}
		if afterRuntimeID == "" || afterRuntimeID == beforeRuntimeID {
			t.Fatalf(
				"ActiveRuntimeRouteID(codex) after rotation = %q (before=%q), want changed",
				afterRuntimeID,
				beforeRuntimeID,
			)
		}
		mu.Lock()
		gotNotified := slices.Clone(notified)
		mu.Unlock()
		if !slices.Contains(gotNotified, ProviderCodex) {
			t.Fatalf("subscribers notified = %v, want %q on client key rotation", gotNotified, ProviderCodex)
		}
	})

	t.Run("Should keep runtime route identity stable across initial cold-boot Poll", func(t *testing.T) {
		t.Parallel()
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		cfg := config.ProviderProxyConfig{
			Enabled:          true,
			Kind:             "cliproxyapi",
			BaseURL:          srv.URL,
			ClientKeyRef:     ClientRef,
			ManagementKeyRef: ManagementRef,
			Providers:        map[string]string{ProviderCodex: RouteAutomatic},
		}
		svc := New(Options{
			Config: cfg,
			Resolve: func(_ context.Context, ref string) (string, error) {
				switch ref {
				case ClientRef:
					return "client-v1", nil
				case ManagementRef:
					return "mgmt-v1", nil
				default:
					return "", nil
				}
			},
			Save: func(context.Context, config.ProviderProxyConfig, map[string]string) error { return nil },
		})
		beforeDurable := svc.ActiveRouteID(ProviderCodex)
		beforeRuntime := svc.ActiveRuntimeRouteID(ProviderCodex)
		if _, err := svc.Poll(t.Context()); err != nil {
			t.Fatalf("initial cold-boot Poll() error = %v", err)
		}
		if got := svc.ActiveRouteID(ProviderCodex); got != beforeDurable {
			t.Fatalf("ActiveRouteID after cold-boot Poll = %q, want %q", got, beforeDurable)
		}
		if got := svc.ActiveRuntimeRouteID(ProviderCodex); got != beforeRuntime {
			t.Fatalf("ActiveRuntimeRouteID after cold-boot Poll = %q, want %q", got, beforeRuntime)
		}
	})

	t.Run("Should require private HTTP acknowledgement before vault resolution or transfer", func(t *testing.T) {
		t.Parallel()
		h := newConnectHarness(map[string]string{
			ClientRef:     "saved-client",
			ManagementRef: "saved-mgmt",
		})
		for _, req := range []ConnectRequest{
			{BaseURL: "http://192.168.1.20:8317", KeysFromVault: true},
			{BaseURL: "http://10.0.0.5:8317", ClientKey: "inline-client"},
		} {
			h.resetLog()
			_, err := h.svc.Connect(t.Context(), req)
			p, ok := errors.AsType[*Problem](err)
			if !ok || p.Code != ProblemCodePrivateHTTPAcknowledgementRequired {
				t.Fatalf(
					"Connect(%q) error = %v, want %s",
					req.BaseURL,
					err,
					ProblemCodePrivateHTTPAcknowledgementRequired,
				)
			}
			if len(h.resolved) != 0 {
				t.Fatalf("Connect(%q) resolved vault refs %v before acknowledgement", req.BaseURL, h.resolved)
			}
			if h.saveCalls != 0 {
				t.Fatalf("Connect(%q) saved config %d times before acknowledgement", req.BaseURL, h.saveCalls)
			}
		}
		// Setting AcknowledgePrivateHTTP advances past the private-HTTP guard to key validation.
		h.resetLog()
		_, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:                "http://192.168.1.20:8317",
			AcknowledgePrivateHTTP: true,
		})
		p, ok := errors.AsType[*Problem](err)
		if !ok || p.Code != ProblemCodeClientKeyRefused {
			t.Fatalf("acknowledged Connect without key error = %v, want %s", err, ProblemCodeClientKeyRefused)
		}
		// Loopback HTTP does not require AcknowledgePrivateHTTP.
		srv := newRotatableProxy(t, "client-v1", "mgmt-v1")
		if _, err := h.svc.Connect(t.Context(), ConnectRequest{
			BaseURL:       srv.URL,
			ClientKey:     "client-v1",
			ManagementKey: "mgmt-v1",
		}); err != nil {
			t.Fatalf("loopback Connect() error = %v", err)
		}
	})
}
