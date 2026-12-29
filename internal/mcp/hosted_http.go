package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/version"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// StartHostedHTTP accepts only the launch that the daemon issued for this session.
func (s *HostedService) StartHostedHTTP(
	ctx context.Context, sessionID string, server compozyconfig.MCPServer,
) (*mcpbridge.Bridge, error) {
	if s == nil || s.proxyClient == nil || server.Name != HostedServerName || server.Command != s.expectedBinary ||
		len(server.Args) < 6 || !slices.Equal(server.Args[:5], []string{
		"tool", hostedMCPKey, "--session", sessionID, toolmeta.HostedBindNonceFlag,
	}) {
		return nil, nil
	}
	// Claude needs stdio list_changed for the optional deferred tool budget.
	catalog := slices.Equal(server.Args[6:], []string{toolmeta.HostedCatalogFlag})
	if !catalog && len(server.Args) != 6 {
		return nil, nil
	}
	nonce := server.Args[5]
	// Keep the nonce inside the daemon. Only the separate loopback bearer goes to the adapter.
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	handler := &hostedHTTPServer{
		service: s, sessionID: sessionID, nonce: nonce, catalog: catalog,
		ctx: lifetime, cancel: cancel,
	}
	s.mu.Lock()
	launch := s.launches[sessionID]
	if launch == nil || !launch.armed || launch.everBound || launch.direct != nil ||
		!constantHashEqual(launch.nonceHash, tokenHash(nonce)) {
		s.mu.Unlock()
		cancel()
		return nil, ErrHostedNonceInvalid
	}
	launch.direct = handler
	s.mu.Unlock()
	bridge, err := mcpbridge.StartDirect(ctx, HostedServerName, handler, s.logger)
	if err != nil && ctx.Err() == nil {
		// No credentials have left the daemon. The original stdio launch is still valid.
		if s.logger != nil {
			s.logger.Warn("mcp: use stdio because the loopback endpoint is unavailable", "session_id", sessionID)
		}
		return nil, nil
	}
	if err == nil && handler.ctx.Err() != nil {
		return nil, errors.Join(ErrHostedNonceInvalid, bridge.Close())
	}
	return bridge, err
}

// A replacement revokes pending requests even if the old ACP process still owns its listener.
func (l *hostedLaunchRecord) revoke() {
	if l.direct != nil {
		l.direct.stop()
	}
	l.readiness.notify(nil)
}

// HostedSessionCounts counts a ready launch once, regardless of how many clients use it.
func (s *HostedService) HostedSessionCounts() (direct, stdio int64) {
	if s == nil {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, launch := range s.launches {
		if !launch.established || launch.readyBindID != launch.bindID || s.binds[launch.readyBindID] == nil {
			continue
		}
		if launch.direct != nil {
			direct++
		} else {
			stdio++
		}
	}
	return direct, stdio
}

type hostedHTTPServer struct {
	service   *HostedService
	sessionID string
	nonce     string
	catalog   bool
	ctx       context.Context
	cancel    context.CancelFunc
	once      sync.Once
	server    *sdkmcp.Server
	handler   http.Handler
	bindID    string
	mu        sync.Mutex
	closed    bool
	inflight  sync.WaitGroup
}

var _ mcpbridge.DirectServer = (*hostedHTTPServer)(nil)

// Bind only when the adapter connects. A skipped or conflicting provider configuration must fail the readiness gate.
func (h *hostedHTTPServer) connect() {
	client := h.service.proxyClient
	bind, err := bindHostedMCPWithDialRetry(h.ctx, client, HostedBindRequest{SessionID: h.sessionID, Nonce: h.nonce})
	h.nonce = ""
	if err != nil {
		return
	}
	h.bindID = bind.BindID
	server, catalog := newHostedServer(
		client,
		HostedProxyOptions{Catalog: h.catalog},
		bind,
		version.Current().Version,
		true,
	)
	h.server = server
	bind.Tools, bind.Catalog = nil, tools.AdvertisedCatalog{}
	h.handler = sdkmcp.NewStreamableHTTPHandler(
		func(*http.Request) *sdkmcp.Server { return server },
		&sdkmcp.StreamableHTTPOptions{Stateless: true, PropagateRequestCancellation: true},
	)
	h.inflight.Go(func() {
		streamHostedProjectionCatalog(h.ctx, client, server, bind, catalog)
	})
}

func (h *hostedHTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	if h.ctx.Err() != nil {
		http.Error(w, http.StatusText(http.StatusGone), http.StatusGone)
		return
	}
	// A partial body cannot bind. The listener owns its read timeout and closes it on exit.
	request, err := hostedHTTPRequest(w, r)
	if err != nil {
		status := http.StatusBadRequest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, http.StatusText(status), status)
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		http.Error(w, http.StatusText(http.StatusGone), http.StatusGone)
		return
	}
	h.inflight.Add(1)
	h.mu.Unlock()
	defer h.inflight.Done()
	requestCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(h.ctx, cancel)
	defer stop()
	r = r.WithContext(requestCtx)
	request.request = requestCtx
	h.once.Do(h.connect)
	if h.handler == nil {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	// A replacement launch revokes the prior listener even before its ACP process exits.
	h.service.mu.Lock()
	bind := h.service.binds[h.bindID]
	valid := bind != nil && bind.sessionID == h.sessionID
	h.service.mu.Unlock()
	if !valid || h.ctx.Err() != nil {
		http.Error(w, http.StatusText(http.StatusGone), http.StatusGone)
		return
	}
	r.Header.Del(hostedListRequestHeader)
	h.handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hostedHTTPKey{}, request)))
}

func (h *hostedHTTPServer) stop() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.cancel()
}

func (h *hostedHTTPServer) Close() error {
	h.stop()
	h.inflight.Wait()
	if h.server != nil {
		hostedServerToolFingerprints.Delete(h.server)
	}
	if h.bindID != "" {
		h.service.ReleaseBind(h.bindID)
	}
	h.service.mu.Lock()
	if launch := h.service.launches[h.sessionID]; launch != nil && launch.direct == h {
		launch.direct = nil
	}
	h.service.mu.Unlock()
	return nil
}

func newHostedServer(
	client HostedProxyClient, opts HostedProxyOptions, bind HostedBindResponse, serverVersion string, direct bool,
) (*sdkmcp.Server, *hostedProxyCatalog) {
	options := hostedServerOptions(opts.Catalog, bind.Tools)
	if direct {
		// The HTTP SDK checks this list for each stateless request. Stdio uses the transport's allowlist.
		options.SupportedProtocolVersions = slices.DeleteFunc(sdkmcp.SupportedProtocolVersions(), func(v string) bool {
			return !supportedHostedProviderProtocolVersion(v)
		})
	}
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: HostedServerName, Version: serverVersion}, options)
	catalog := newHostedProxyCatalog(opts)
	if !direct {
		server.AddReceivingMiddleware(privateToolListCacheMiddleware())
	}
	server.AddReceivingMiddleware(catalog.middleware(client, bind.BindID))
	server.AddReceivingMiddleware(catalog.callMiddleware(server, client, bind.BindID))
	server.AddReceivingMiddleware(hostedProviderProtocolVersionMiddleware())
	if direct {
		server.AddReceivingMiddleware(hostedHTTPMiddleware)
	}
	catalog.apply(
		server,
		client,
		bind.BindID,
		HostedProjectionResponse{Tools: bind.Tools, Catalog: bind.Catalog, Digest: bind.Digest},
	)
	return server, catalog
}

type hostedHTTPKey struct{}
type hostedHTTPIdentity struct {
	id      string
	request context.Context
}

// The SDK echoes the wire ID. Independent HTTP clients can send that same ID in one turn.
func hostedHTTPRequest(w http.ResponseWriter, r *http.Request) (hostedHTTPIdentity, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, sdkmcp.DefaultMaxRequestBodyBytes))
	if err != nil {
		return hostedHTTPIdentity{}, err
	}
	var envelope struct {
		Version string         `json:"jsonrpc"`
		Method  string         `json:"method"`
		ID      jsontext.Value `json:"id"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return hostedHTTPIdentity{}, err
	}
	if envelope.Version != "2.0" || envelope.Method == "" ||
		envelope.Method == mcpToolsCallMethod && (len(envelope.ID) == 0 || bytes.Equal(envelope.ID, []byte("null"))) {
		return hostedHTTPIdentity{}, errors.New("mcp: expected a JSON-RPC request")
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return hostedHTTPIdentity{id: rand.Text()}, nil
}

func hostedHTTPMiddleware(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
	return func(ctx context.Context, method string, request sdkmcp.Request) (sdkmcp.Result, error) {
		identity, ok := ctx.Value(hostedHTTPKey{}).(hostedHTTPIdentity)
		if !ok {
			return nil, ErrHostedPeerInvalid
		}
		if call, ok := request.(*sdkmcp.CallToolRequest); ok && call.Params != nil {
			if call.Params.Meta == nil {
				call.Params.Meta = sdkmcp.Meta{}
			}
			call.Params.Meta[hostedRequestIDMeta] = identity.id
		}
		// Legacy MCP releases do not propagate cancellation from a disconnected POST.
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(identity.request, cancel)
		defer stop()
		return next(callCtx, method, request)
	}
}
