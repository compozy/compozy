// Package agybridge runs the shared local loopback bridge for provider-proxy-routed Claude Code,
// Codex, and native Antigravity (agy) processes (ADR-003, ADR-007).
package agybridge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// MaxRequestBodyBytes caps bridged request payloads at 128 MiB.
	MaxRequestBodyBytes int64 = 128 << 20

	// FamilyClaude identifies Claude Code Anthropic-wire bindings on the shared bridge.
	FamilyClaude = "claude"
	// FamilyCodex identifies Codex OpenAI-wire bindings on the shared bridge.
	FamilyCodex = "codex"
	// FamilyAgy identifies native Google Antigravity GenAI-wire bindings on the shared bridge.
	FamilyAgy = "agy"

	modelsListPath                = "/v1beta/models"
	modelsActionPrefix            = "/v1beta/models/"
	readHeaderTimeout             = 15 * time.Second
	defaultBodyReadTimeout        = 30 * time.Second
	defaultMaxConcurrentBodyReads = 8
	shutdownGraceTimeout          = 5 * time.Second
	defaultDialTimeout            = 10 * time.Second
	defaultTLSHandshakeTimeout    = 10 * time.Second
	// Set above the 10-minute default non-streaming timeout of the Anthropic/Claude Code SDK (600s),
	// OpenAI/Codex SDK (600s), and Antigravity GenAI client so the bridge never terminates a valid
	// non-streaming wait early while still bounding hung upstreams.
	defaultResponseHeaderTimeout = 15 * time.Minute
	streamCopyBufferSize         = 32 << 10
)

var (
	// ErrRouteUnavailable reports that the provider proxy route is not currently active or valid.
	ErrRouteUnavailable = errors.New("agybridge: provider proxy route is unavailable")
	// ErrNoModels reports that the provider proxy advertises no usable Antigravity models.
	ErrNoModels = errors.New("agybridge: provider proxy has no Antigravity models")
	// ErrUnsupportedFamily reports that a requested provider family is not served by the bridge.
	ErrUnsupportedFamily = errors.New("agybridge: unsupported provider family")

	errBridgeNil    = errors.New("agybridge: bridge is nil")
	errBridgeClosed = errors.New("agybridge: bridge is closed")
)

// Upstream carries the immutable proxy target, stable route identity, and optional model list.
type Upstream struct {
	RouteID   string
	BaseURL   string
	ClientKey string
	Models    []string
}

func (u Upstream) Format(w fmt.State, _ rune) {
	// fmt.Formatter.Format cannot return a write error.
	_, _ = fmt.Fprint(w, u.BaseURL)
}

func (u Upstream) LogValue() slog.Value { return slog.StringValue(u.BaseURL) }

func (u Upstream) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		RouteID string `json:"route_id,omitempty"`
		BaseURL string `json:"base_url"`
	}{
		RouteID: u.RouteID,
		BaseURL: u.BaseURL,
	})
}

// RouteBinding holds one per-process loopback bridge binding for a provider family.
type RouteBinding struct {
	URL     string
	Token   string
	Release func()
}

func (r RouteBinding) Format(w fmt.State, _ rune) {
	// fmt.Formatter.Format cannot return a write error.
	_, _ = fmt.Fprint(w, r.URL)
}

func (r RouteBinding) LogValue() slog.Value { return slog.StringValue(r.URL) }

func (r RouteBinding) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		URL string `json:"url"`
	}{
		URL: r.URL,
	})
}

type tokenBinding struct {
	family    string
	routeID   string
	baseURL   string
	origin    upstreamOrigin
	clientKey string
	models    []string
	ctx       context.Context
	cancel    context.CancelFunc
}

// Options configures a Bridge instance.
type Options struct {
	HomeDir                string
	Upstream               func(context.Context) (Upstream, error)
	Models                 func(ctx context.Context, routeID string) ([]string, bool)
	Logger                 *slog.Logger
	MaxBodyBytes           int64
	BodyReadTimeout        time.Duration
	MaxConcurrentBodyReads int
	Transport              http.RoundTripper
	DialTimeout            time.Duration
	TLSHandshakeTimeout    time.Duration
	ResponseHeaderTimeout  time.Duration
}

// Bridge serves local loopback requests from routed Claude Code, Codex, and agy subprocesses and
// forwards them to each process's bound provider proxy route with its client key. It opens its
// single loopback listener lazily on first use.
type Bridge struct {
	homeDir           string
	upstream          func(context.Context) (Upstream, error)
	models            func(ctx context.Context, routeID string) ([]string, bool)
	logger            *slog.Logger
	maxBodyBytes      int64
	bodyReadTimeout   time.Duration
	bodyReadSem       chan struct{}
	onBodyReadBlocked func()
	transport         http.RoundTripper

	mu         sync.Mutex
	listener   net.Listener
	server     *http.Server
	baseCtx    context.Context
	cancelBase context.CancelFunc
	baseURL    string
	closed     bool
	tokens     map[string]*tokenBinding
	serveWG    sync.WaitGroup
	activeWG   sync.WaitGroup
}

// New constructs a lazy shared loopback bridge. No port is bound until BindRoute, PrepareLaunch,
// PrepareLaunchForUpstream, or EnsureStarted runs.
func New(opt Options) *Bridge {
	logger := opt.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxBody := opt.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = MaxRequestBodyBytes
	}
	bodyReadTimeout := opt.BodyReadTimeout
	if bodyReadTimeout <= 0 {
		bodyReadTimeout = defaultBodyReadTimeout
	}
	maxConcurrentBodyReads := opt.MaxConcurrentBodyReads
	if maxConcurrentBodyReads <= 0 {
		maxConcurrentBodyReads = defaultMaxConcurrentBodyReads
	}
	transport := opt.Transport
	if transport == nil {
		transport = newDefaultTransport(opt)
	}
	return &Bridge{
		homeDir:         strings.TrimSpace(opt.HomeDir),
		upstream:        opt.Upstream,
		models:          opt.Models,
		logger:          logger,
		maxBodyBytes:    maxBody,
		bodyReadTimeout: bodyReadTimeout,
		bodyReadSem:     make(chan struct{}, maxConcurrentBodyReads),
		transport:       transport,
		tokens:          make(map[string]*tokenBinding),
	}
}

func newDefaultTransport(opt Options) *http.Transport {
	dialTimeout := opt.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	tlsTimeout := opt.TLSHandshakeTimeout
	if tlsTimeout <= 0 {
		tlsTimeout = defaultTLSHandshakeTimeout
	}
	respHeaderTimeout := opt.ResponseHeaderTimeout
	if respHeaderTimeout <= 0 {
		respHeaderTimeout = defaultResponseHeaderTimeout
	}
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		DialContext:            dialer.DialContext,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  respHeaderTimeout,
		MaxResponseHeaderBytes: 64 << 10,
		IdleConnTimeout:        30 * time.Second,
		// Let the bridge own Accept-Encoding and stream-decode gzip responses before redaction.
		DisableCompression: true,
	}
}

// Running reports whether the loopback listener is currently open.
func (b *Bridge) Running() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.server != nil && !b.closed
}

// URL returns the active loopback base URL, or empty when the bridge has not started.
func (b *Bridge) URL() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.baseURL
}

// EnsureStarted opens the single loopback listener on 127.0.0.1:0 if it is not yet running.
// Caller context cancels only the listener setup; the listener lifetime is owned by Bridge.Close.
func (b *Bridge) EnsureStarted(ctx context.Context) (string, error) {
	return b.ensureStarted(ctx)
}

func (b *Bridge) ensureStarted(ctx context.Context) (string, error) {
	if b == nil {
		return "", errBridgeNil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return "", errBridgeClosed
	}
	if b.server != nil {
		return b.baseURL, nil
	}
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("agybridge: listen loopback: %w", err)
	}
	// Listener lifetime is independent of any single process-start deadline.
	baseCtx, cancelBase := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           b,
		ReadHeaderTimeout: readHeaderTimeout,
		BaseContext: func(net.Listener) context.Context {
			return baseCtx
		},
	}
	b.listener = listener
	b.server = srv
	b.baseCtx = baseCtx
	b.cancelBase = cancelBase
	b.baseURL = "http://" + listener.Addr().String()
	b.serveWG.Go(func() {
		if serveErr := srv.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			b.logger.Warn("agybridge: loopback server stopped", logKeyError, serveErr)
		}
	})
	return b.baseURL, nil
}

func normalizeFamily(family string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(family)) {
	case FamilyClaude:
		return FamilyClaude, true
	case FamilyCodex:
		return FamilyCodex, true
	case FamilyAgy:
		return FamilyAgy, true
	default:
		return "", false
	}
}

// BindRoute starts the single shared loopback listener lazily and binds a per-process ephemeral
// token to the given provider family and immutable upstream snapshot.
func (b *Bridge) BindRoute(ctx context.Context, family string, up Upstream) (RouteBinding, error) {
	if b == nil {
		return RouteBinding{}, errBridgeNil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return RouteBinding{}, err
	}
	canonicalFamily, ok := normalizeFamily(family)
	if !ok {
		return RouteBinding{}, fmt.Errorf("%w: %q", ErrUnsupportedFamily, family)
	}
	origin, validOrigin := parseTrustedUpstreamOrigin(up.BaseURL)
	routeID := strings.TrimSpace(up.RouteID)
	clientKey := strings.TrimSpace(up.ClientKey)
	if !validOrigin || routeID == "" || clientKey == "" {
		return RouteBinding{}, ErrRouteUnavailable
	}
	bridgeURL, err := b.ensureStarted(ctx)
	if err != nil {
		return RouteBinding{}, err
	}
	token, release, err := b.issueBoundToken(canonicalFamily, Upstream{
		RouteID:   routeID,
		BaseURL:   strings.TrimSpace(up.BaseURL),
		ClientKey: clientKey,
		Models:    slices.Clone(up.Models),
	}, origin)
	if err != nil {
		return RouteBinding{}, err
	}
	return RouteBinding{
		URL:     bridgeURL,
		Token:   token,
		Release: release,
	}, nil
}

func (b *Bridge) issueBoundToken(family string, up Upstream, origin upstreamOrigin) (string, func(), error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("agybridge: generate token: %w", err)
	}
	token := hex.EncodeToString(raw)

	b.mu.Lock()
	if b.closed || b.baseCtx == nil {
		b.mu.Unlock()
		return "", nil, errBridgeClosed
	}
	bindingCtx, bindingCancel := context.WithCancel(b.baseCtx)
	binding := &tokenBinding{
		family:    family,
		routeID:   up.RouteID,
		baseURL:   up.BaseURL,
		origin:    origin,
		clientKey: up.ClientKey,
		models:    slices.Clone(up.Models),
		ctx:       bindingCtx,
		cancel:    bindingCancel,
	}
	b.tokens[token] = binding
	b.mu.Unlock()

	release := sync.OnceFunc(func() {
		b.mu.Lock()
		var cancel context.CancelFunc
		if existing, ok := b.tokens[token]; ok {
			existing.clientKey = ""
			cancel = existing.cancel
			delete(b.tokens, token)
		}
		b.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	})
	return token, release, nil
}

// Close revokes all active tokens and shuts down the loopback listener if it was started.
// When graceful shutdown does not complete before ctx expires, active forwarding work is
// canceled and the server is force-closed so no active handler outlives Close.
func (b *Bridge) Close(ctx context.Context) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	for _, binding := range b.tokens {
		binding.clientKey = ""
	}
	clear(b.tokens)
	srv := b.server
	cancelBase := b.cancelBase
	b.server = nil
	b.listener = nil
	b.baseCtx = nil
	b.cancelBase = nil
	b.baseURL = ""
	b.mu.Unlock()
	if srv == nil {
		if cancelBase != nil {
			cancelBase()
		}
		return nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), shutdownGraceTimeout)
		defer cancel()
	}
	err := srv.Shutdown(ctx)
	if err != nil {
		if cancelBase != nil {
			cancelBase()
		}
		if closeErr := srv.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	} else if cancelBase != nil {
		cancelBase()
	}
	b.serveWG.Wait()
	b.activeWG.Wait()
	return err
}

// ServeHTTP handles allowlisted requests from authenticated local Claude Code, Codex, and agy
// processes across the single shared listener.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, "Invalid bridge token.")
		return
	}
	b.activeWG.Add(1)
	b.mu.Unlock()
	defer b.activeWG.Done()

	binding, ok := b.authenticateRequest(r)
	if !ok {
		b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, "Invalid bridge token.")
		return
	}
	route := classifyBridgeRoute(r.Method, r.URL.Path)
	if route.kind == routeDisallowed {
		b.writeGenAIError(w, http.StatusNotFound, errCodeNotFound, "Not found.")
		return
	}
	if !route.allowsFamily(binding.family) {
		b.writeGenAIError(w, http.StatusUnauthorized, errCodeUnauthenticated, "Token is not valid for this provider.")
		return
	}
	switch route.kind {
	case routePassthrough:
		b.handlePassthrough(w, r, binding, route.canonicalPath)
	case routeAgyModels:
		b.handleListModels(w, r, binding)
	case routeAgyAction:
		b.handleModelAction(w, r, binding, route.model, route.action)
	}
}
