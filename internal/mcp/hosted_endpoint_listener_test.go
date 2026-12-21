package mcp

import (
	"bytes"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
)

func newEndpointListener(t *testing.T) *HostedEndpointListener {
	t.Helper()
	l := new(HostedEndpointListener)
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Errorf("close listener: %v", err)
		}
	})
	return l
}

func registerEndpoint(
	t *testing.T, l *HostedEndpointListener, source HostedEndpointSource, h http.HandlerFunc,
) HostedEndpoint {
	t.Helper()
	e, err := l.Register(t.Context(), source, h)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func endpointResponse(
	t *testing.T, method, target, auth string, body io.Reader, status int, want string,
) http.Header {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status || string(data) != want {
		t.Fatalf("%s returned %d, %q, want %d, %q", method, resp.StatusCode, data, status, want)
	}
	return resp.Header
}

func TestHostedEndpointListener(t *testing.T) {
	t.Parallel()
	source := HostedEndpointSource{SessionID: "session", LaunchGeneration: 1, ServerName: HostedServerName}
	t.Run("Should authenticate each source on one IPv4 loopback address and hide credentials", func(t *testing.T) {
		t.Parallel()
		l := newEndpointListener(t)
		var calls atomic.Int32
		handler := func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Header.Get("Authorization") != "" {
				t.Error("handler received a credential")
			}
			fmt.Fprint(w, r.PathValue("endpoint_id"))
		}
		first := registerEndpoint(t, l, source, handler)
		other := source
		other.ServerName = "heygen"
		second := registerEndpoint(t, l, other, handler)
		u, err := url.Parse(first.URL)
		if err != nil || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "/hosted-mcp/"+first.ID ||
			second.URL != "http://"+u.Host+"/hosted-mcp/"+second.ID ||
			first.ID == second.ID || first.token == second.token {
			t.Fatal("endpoints did not use unique credentials and a shared loopback port")
		}
		id, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(first.ID)
		if err != nil || len(id) != 16 {
			t.Fatal("invalid endpoint ID")
		}
		token, err := base64.RawURLEncoding.DecodeString(first.token)
		if err != nil || len(token) != 32 || strings.Contains(fmt.Sprintf("%v %#v", first, first), first.token) {
			t.Fatal("invalid or exposed credential")
		}
		endpointResponse(t, "GET", first.URL, first.AuthorizationHeader(), nil, 200, first.ID)
		endpointResponse(t, "POST", second.URL, second.AuthorizationHeader(), nil, 200, second.ID)
		endpointResponse(t, "POST", first.URL, "", nil, 401, "")
		endpointResponse(t, "POST", first.URL, "Basic "+first.token, nil, 401, "")
		wrong := endpointResponse(t, "GET", first.URL, second.AuthorizationHeader(), nil, 401, "")
		unknownURL := "http://" + u.Host + "/hosted-mcp/" + strings.Repeat("Z", len(first.ID))
		unknown := endpointResponse(t, "GET", unknownURL, first.AuthorizationHeader(), nil, 401, "")
		wrong.Del("Date")
		unknown.Del("Date")
		if !maps.EqualFunc(wrong, unknown, slices.Equal[[]string]) {
			t.Fatalf("authentication disclosed endpoint presence: %v, %v", wrong, unknown)
		}
		endpointResponse(t, "GET", "http://"+u.Host+"/other", first.AuthorizationHeader(), nil, 404, "")
		endpointResponse(t, "DELETE", first.URL, first.AuthorizationHeader(), nil, 405, "")
		if calls.Load() != 2 {
			t.Fatalf("calls = %d", calls.Load())
		}
	})
	t.Run("Should isolate revocation by source session and generation", func(t *testing.T) {
		t.Parallel()
		l := newEndpointListener(t)
		ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
		first := registerEndpoint(t, l, source, ok)
		_, err := l.Register(t.Context(), source, http.HandlerFunc(ok))
		if err == nil || strings.Contains(err.Error(), first.token) {
			t.Fatal("duplicate registration succeeded or exposed a credential")
		}
		other := source
		other.ServerName = "alpha"
		second := registerEndpoint(t, l, other, ok)
		other.LaunchGeneration++
		next := registerEndpoint(t, l, other, ok)
		other = source
		other.SessionID = "another"
		foreign := registerEndpoint(t, l, other, ok)
		l.Unregister(first.ID)
		endpointResponse(t, "POST", first.URL, first.AuthorizationHeader(), nil, 401, "")
		endpointResponse(t, "POST", second.URL, second.AuthorizationHeader(), nil, 204, "")
		l.Revoke("session", 1)
		endpointResponse(t, "GET", second.URL, second.AuthorizationHeader(), nil, 401, "")
		endpointResponse(t, "GET", next.URL, next.AuthorizationHeader(), nil, 204, "")
		endpointResponse(t, "GET", foreign.URL, foreign.AuthorizationHeader(), nil, 204, "")
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := l.Register(t.Context(), source, http.HandlerFunc(ok)); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("registration after close = %v", err)
		}
	})
	t.Run("Should reject fixed and chunked bodies above four MiB before dispatch", func(t *testing.T) {
		t.Parallel()
		l := newEndpointListener(t)
		var calls atomic.Int32
		e := registerEndpoint(t, l, source, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			n, err := io.Copy(io.Discard, r.Body)
			if err != nil || n != 4<<20 {
				t.Errorf("read %d bytes, error %v", n, err)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		body := make([]byte, 5<<20)
		endpointResponse(t, "POST", e.URL, e.AuthorizationHeader(), bytes.NewReader(body), 413, "")
		chunked := struct{ io.Reader }{bytes.NewReader(body)}
		endpointResponse(t, "POST", e.URL, e.AuthorizationHeader(), chunked, 413, "")
		endpointResponse(t, "POST", e.URL, e.AuthorizationHeader(), bytes.NewReader(body[:4<<20]), 204, "")
		if calls.Load() != 1 {
			t.Fatalf("calls = %d", calls.Load())
		}
	})
}

func TestHostedEndpointCalls(t *testing.T) {
	t.Parallel()
	t.Run("Should require a list before wire lookup and reject stale or foreign names", func(t *testing.T) {
		t.Parallel()
		l := newEndpointListener(t)
		source := HostedEndpointSource{SessionID: "one", ServerName: "heygen", LaunchGeneration: 4}
		set := toolmeta.NewHostedServerSet([]toolmeta.HostedServerRef{
			{ServerName: "heygen", WireMap: map[string]string{"list": "mcp__heygen__list"}},
			{
				ServerName: "branas_dashboard",
				WireMap:    map[string]string{"crm_list_deals": "mcp__branas_dashboard__crm_list_deals"},
			},
		})
		var dispatched atomic.Int32
		var listed atomic.Bool
		hasList := func(generation int64, binding string) bool {
			return generation == 4 && binding != "" && listed.Load()
		}
		e := registerEndpoint(t, l, source, func(w http.ResponseWriter, r *http.Request) {
			id, err := l.ResolveCall(r.PathValue("endpoint_id"), r.URL.Query().Get("wire"), set, hasList)
			if err != nil {
				failure, ok := errors.AsType[*tools.ToolError](err)
				if !ok {
					t.Errorf("unexpected error %v", err)
					return
				}
				if errors.Is(err, tools.ErrToolUnavailable) && failure.Retryable &&
					slices.Contains(failure.ReasonCodes, "hosted_list_required") {
					fmt.Fprint(w, "hosted_list_required")
					return
				}
				fmt.Fprint(w, failure.Code)
				return
			}
			dispatched.Add(1)
			fmt.Fprint(w, id)
		})
		call := func(wire, want string) {
			t.Helper()
			endpointResponse(t, "POST", e.URL+"?wire="+wire, e.AuthorizationHeader(), nil, 200, want)
		}
		call("list", "hosted_list_required")
		call("stale", "hosted_list_required")
		listed.Store(true)
		call("mcp__branas_dashboard__crm_list_deals", "tool_not_found")
		call("stale", "tool_not_found")
		call("list", "mcp__heygen__list")
		if dispatched.Load() != 1 {
			t.Fatalf("dispatches = %d", dispatched.Load())
		}
	})

	t.Run("Should preserve three endpoint identities across parallel calls and consecutive runs", func(t *testing.T) {
		t.Parallel()
		l := newEndpointListener(t)
		path := hostedTestExecutable(t, "compozy")
		registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView(tools.ToolIDTerminalOpen)}}
		service := newHostedTestService(t, path, registry, time.Now)
		peer := hostedTestPeer(path)
		bind := hostedTestBind(t, service, "session", peer)
		servers := []toolmeta.HostedServerRef{
			{
				ServerName: HostedServerName,
				WireMap:    map[string]string{"compozy__terminal_open": tools.ToolIDTerminalOpen.String()},
			},
			{ServerName: "a", WireMap: map[string]string{"list": "mcp__a__list"}},
			{ServerName: "b", WireMap: map[string]string{"list": "mcp__b__list"}},
		}
		set := toolmeta.NewHostedServerSet(servers)
		var endpoints []HostedEndpoint
		for _, server := range servers {
			source := HostedEndpointSource{SessionID: "session", LaunchGeneration: 5, ServerName: server.ServerName}
			e := registerEndpoint(t, l, source, func(w http.ResponseWriter, r *http.Request) {
				wire := r.URL.Query().Get("wire")
				hasList := func(g int64, _ string) bool { return g == 5 }
				id, err := l.ResolveCall(r.PathValue("endpoint_id"), wire, set, hasList)
				if err == nil {
					_, err = service.Call(r.Context(), HostedCallRequest{BindID: bind.BindID, ToolName: id}, peer)
				}
				if errors.Is(err, ErrHostedRunRequired) {
					fmt.Fprint(w, "run required")
					return
				}
				if err != nil {
					t.Errorf("call error: %v", err)
					return
				}
				fmt.Fprint(w, id)
			})
			endpoints = append(endpoints, e)
		}
		terminal := endpoints[0]
		for i, run := range []string{"first", "second"} {
			generation := int64(i + 1)
			if err := service.BindRun(t.Context(), "session", run, generation); err != nil {
				t.Fatal(err)
			}
			t.Run("Should route simultaneous calls during the "+run+" run", func(t *testing.T) {
				for j, e := range endpoints {
					t.Run("Should use the allocated source "+servers[j].ServerName, func(t *testing.T) {
						t.Parallel()
						for wire, want := range servers[j].WireMap {
							endpointResponse(t, "POST", e.URL+"?wire="+wire, e.AuthorizationHeader(), nil, 200, want)
						}
					})
				}
			})
			registry.mu.Lock()
			calls := slices.Clone(registry.calls)
			registry.mu.Unlock()
			if len(calls) != (i+1)*3 {
				t.Fatalf("registry calls = %d", len(calls))
			}
			for j := i * 3; j < len(calls); j++ {
				call := &calls[j]
				if call.RunID != run || call.Generation != generation {
					t.Fatalf("call identity = %q generation %d", call.RunID, call.Generation)
				}
			}
			service.ReleaseRun("session", run, generation)
			endpointResponse(t, "POST", terminal.URL+"?wire=compozy__terminal_open",
				terminal.AuthorizationHeader(), nil, 200, "run required")
			receipt := HostedServedRequest{BindID: bind.BindID, Digest: bind.Catalog.Digest}
			if err := service.ReportServedCatalog(t.Context(), receipt, peer); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestHostedEndpointListing(t *testing.T) {
	t.Parallel()
	t.Run("Should keep eager metadata on the five builtin tools only", func(t *testing.T) {
		t.Parallel()
		for _, id := range []tools.ToolID{
			tools.ToolIDToolList, tools.ToolIDToolInfo, tools.ToolIDToolSearch,
			tools.ToolIDTerminalExec, tools.ToolIDMonitorCreate,
		} {
			if hostedToolMeta(hostedToolView(id).Descriptor)["anthropic/alwaysLoad"] != true {
				t.Errorf("missing eager metadata for %s", id)
			}
		}
		for _, id := range []tools.ToolID{
			"compozy__tool_call", "mcp__alpha__list", "mcp__alpha__compozy_terminal_exec",
		} {
			if _, ok := hostedToolMeta(hostedToolView(id).Descriptor)["anthropic/alwaysLoad"]; ok {
				t.Errorf("unexpected eager metadata for %s", id)
			}
		}
	})
	for _, tc := range []struct {
		name                    string
		count                   int
		planned, hidden, router bool
		total, overflow         int
	}{
		{"Should reserve a router slot for a planned operator", 40, true, false, true, 41, 0},
		{"Should exclude the router from its own threshold", 2048, false, false, false, 2048, 0},
		{"Should pin the router when builtin tools exceed the cap", 2049, false, false, true, 2048, 2},
		{"Should leave the slot free when policy hides the router", 2049, true, true, false, 2048, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			source := HostedEndpointSource{ServerName: HostedServerName}
			ordered := make([]tools.ToolView, 0, tc.count+1)
			if !tc.hidden {
				ordered = append(ordered, hostedToolView("compozy__tool_call"))
			}
			for i := range tc.count {
				id := tools.ToolID(fmt.Sprintf("compozy__t%d", i))
				ordered = append(ordered, tools.ToolView{Descriptor: tools.Descriptor{ID: id}})
			}
			listed, overflow := source.Listing(ordered, tc.planned)
			if len(listed) != tc.total || overflow != tc.overflow ||
				(listed[0].Descriptor.ID == "compozy__tool_call") != tc.router {
				t.Fatalf("total = %d, overflow = %d, first = %s", len(listed), overflow, listed[0].Descriptor.ID)
			}
		})
	}
}
