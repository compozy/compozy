// Package agybridge runs a local loopback Google GenAI bridge for native Antigravity (agy)
// processes routed through a provider proxy (ADR-007).
package agybridge

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
)

const (
	// MaxRequestBodyBytes caps bridged Google GenAI request payloads at 128 MiB.
	MaxRequestBodyBytes int64 = 128 << 20

	modelsListPath       = "/v1beta/models"
	modelsActionPrefix   = "/v1beta/models/"
	readHeaderTimeout    = 15 * time.Second
	shutdownGraceTimeout = 5 * time.Second
	streamCopyBufferSize = 32 << 10
)

var (
	// ErrRouteUnavailable reports that the provider proxy route for agy is not currently active.
	ErrRouteUnavailable = errors.New("agybridge: provider proxy route is unavailable")
	// ErrNoModels reports that the provider proxy advertises no usable Antigravity models.
	ErrNoModels = errors.New("agybridge: provider proxy has no Antigravity models")
)

// Upstream carries the proxy target, route identity, and dynamic Antigravity model list.
type Upstream struct {
	RouteID   string
	BaseURL   string
	ClientKey string
	Models    []string
}

func (u Upstream) Format(w fmt.State, _ rune) { _, _ = fmt.Fprint(w, u.BaseURL) }
func (u Upstream) LogValue() slog.Value       { return slog.StringValue(u.BaseURL) }

func (u Upstream) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		RouteID string `json:"route_id,omitempty"`
		BaseURL string `json:"base_url"`
	}{
		RouteID: u.RouteID,
		BaseURL: u.BaseURL,
	})
}

type tokenBinding struct {
	routeID   string
	baseURL   string
	clientKey string
	models    []string
}

// Options configures a Bridge instance.
type Options struct {
	HomeDir      string
	Upstream     func(context.Context) (Upstream, error)
	Models       func(ctx context.Context, routeID string) ([]string, bool)
	Logger       *slog.Logger
	MaxBodyBytes int64
	Transport    http.RoundTripper
}

// Bridge serves local loopback Google GenAI requests from routed agy subprocesses and forwards
// them to the process's launch-bound provider proxy route with its client key. It opens its
// loopback listener lazily when the first routed agy subprocess launches.
type Bridge struct {
	homeDir      string
	upstream     func(context.Context) (Upstream, error)
	models       func(ctx context.Context, routeID string) ([]string, bool)
	logger       *slog.Logger
	maxBodyBytes int64
	transport    http.RoundTripper

	mu       sync.Mutex
	listener net.Listener
	server   *http.Server
	baseURL  string
	closed   bool
	tokens   map[string]*tokenBinding
	serveWG  sync.WaitGroup
}

// New constructs a lazy Antigravity loopback bridge. No port is bound until PrepareLaunch or
// EnsureStarted runs.
func New(opt Options) *Bridge {
	logger := opt.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxBody := opt.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = MaxRequestBodyBytes
	}
	transport := opt.Transport
	if transport == nil {
		transport = &http.Transport{
			MaxResponseHeaderBytes: 64 << 10,
			IdleConnTimeout:        30 * time.Second,
		}
	}
	return &Bridge{
		homeDir:      strings.TrimSpace(opt.HomeDir),
		upstream:     opt.Upstream,
		models:       opt.Models,
		logger:       logger,
		maxBodyBytes: maxBody,
		transport:    transport,
		tokens:       make(map[string]*tokenBinding),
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
func (b *Bridge) EnsureStarted() (string, error) {
	if b == nil {
		return "", errors.New("agybridge: bridge is nil")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return "", errors.New("agybridge: bridge is closed")
	}
	if b.server != nil {
		return b.baseURL, nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("agybridge: listen loopback: %w", err)
	}
	srv := &http.Server{
		Handler:           b,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	b.listener = listener
	b.server = srv
	b.baseURL = "http://" + listener.Addr().String()
	b.serveWG.Add(1)
	go func() {
		defer b.serveWG.Done()
		if serveErr := srv.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			b.logger.Warn("agybridge: loopback server stopped", "error", serveErr)
		}
	}()
	return b.baseURL, nil
}

func (b *Bridge) issueBoundToken(up Upstream) (string, func(), error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("agybridge: generate token: %w", err)
	}
	token := hex.EncodeToString(raw)
	binding := &tokenBinding{
		routeID:   strings.TrimSpace(up.RouteID),
		baseURL:   strings.TrimSpace(up.BaseURL),
		clientKey: strings.TrimSpace(up.ClientKey),
		models:    slices.Clone(up.Models),
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return "", nil, errors.New("agybridge: bridge is closed")
	}
	b.tokens[token] = binding
	b.mu.Unlock()
	release := sync.OnceFunc(func() {
		b.mu.Lock()
		if existing, ok := b.tokens[token]; ok {
			existing.clientKey = ""
			delete(b.tokens, token)
		}
		b.mu.Unlock()
	})
	return token, release, nil
}

// PrepareLaunch resolves the active upstream route, binds it to a per-process ephemeral token,
// opens the loopback listener on first use, prepares CompozyOS's isolated --gemini-dir, and
// returns the scrubbed subprocess args and environment.
func (b *Bridge) PrepareLaunch(
	ctx context.Context,
	args []string,
	baseEnv []string,
) (LaunchConfig, error) {
	if b == nil {
		return LaunchConfig{}, errors.New("agybridge: bridge is nil")
	}
	if b.upstream == nil {
		return LaunchConfig{}, ErrRouteUnavailable
	}
	up, err := b.upstream(ctx)
	if err != nil {
		return LaunchConfig{}, err
	}
	return b.PrepareLaunchForUpstream(up, args, baseEnv)
}

// PrepareLaunchForUpstream binds a resolved upstream route to a per-process ephemeral token for
// the lifetime of the subprocess, opens the loopback listener on first use, prepares CompozyOS's
// isolated --gemini-dir, and returns the scrubbed subprocess args and environment.
func (b *Bridge) PrepareLaunchForUpstream(
	up Upstream,
	args []string,
	baseEnv []string,
) (LaunchConfig, error) {
	if b == nil {
		return LaunchConfig{}, errors.New("agybridge: bridge is nil")
	}
	if _, ok := config.ProviderProxyOrigin(up.BaseURL); !ok || strings.TrimSpace(up.ClientKey) == "" {
		return LaunchConfig{}, ErrRouteUnavailable
	}
	advertised := AdvertisedModels(up.Models)
	if len(advertised) == 0 {
		return LaunchConfig{}, ErrNoModels
	}
	geminiDir, err := EnsureManagedGeminiDir(b.homeDir)
	if err != nil {
		return LaunchConfig{}, err
	}
	bridgeURL, err := b.EnsureStarted()
	if err != nil {
		return LaunchConfig{}, err
	}
	token, release, err := b.issueBoundToken(up)
	if err != nil {
		return LaunchConfig{}, err
	}
	return LaunchConfig{
		Args:      InjectGeminiDirArg(args, geminiDir),
		Env:       BuildLaunchEnv(baseEnv, bridgeURL, token, advertised),
		Token:     token,
		GeminiDir: geminiDir,
		Release:   release,
	}, nil
}

// Close revokes all active tokens and shuts down the loopback listener if it was started.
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
	b.server = nil
	b.listener = nil
	b.baseURL = ""
	b.mu.Unlock()
	if srv == nil {
		return nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), shutdownGraceTimeout)
		defer cancel()
	}
	err := srv.Shutdown(ctx)
	b.serveWG.Wait()
	return err
}

// ServeHTTP handles allowlisted Google GenAI requests from authenticated local agy processes.
func (b *Bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	binding, ok := b.authenticateRequest(r)
	if !ok {
		writeGenAIError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid bridge token.")
		return
	}
	if r.URL.Path == modelsListPath {
		if r.Method != http.MethodGet {
			writeGenAIError(w, http.StatusNotFound, "NOT_FOUND", "Not found.")
			return
		}
		b.handleListModels(w, r, binding)
		return
	}
	model, action, ok := parseModelActionPath(r.URL.Path)
	if !ok || r.Method != http.MethodPost {
		writeGenAIError(w, http.StatusNotFound, "NOT_FOUND", "Not found.")
		return
	}
	b.handleModelAction(w, r, binding, model, action)
}

func (b *Bridge) authenticateRequest(r *http.Request) (tokenBinding, bool) {
	presented := extractRequestToken(r)
	if presented == "" {
		return tokenBinding{}, false
	}
	presentedBytes := []byte(presented)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.tokens) == 0 {
		return tokenBinding{}, false
	}
	var matched *tokenBinding
	for active, binding := range b.tokens {
		if len(active) == len(presentedBytes) && subtle.ConstantTimeCompare([]byte(active), presentedBytes) == 1 {
			matched = binding
		}
	}
	if matched == nil {
		return tokenBinding{}, false
	}
	return tokenBinding{
		routeID:   matched.routeID,
		baseURL:   matched.baseURL,
		clientKey: matched.clientKey,
		models:    slices.Clone(matched.models),
	}, true
}

func (b *Bridge) resolveModelsForBinding(ctx context.Context, binding tokenBinding) []string {
	if b.models != nil && binding.routeID != "" {
		if models, ok := b.models(ctx, binding.routeID); ok && len(models) > 0 {
			return models
		}
		return binding.models
	}
	if b.models == nil && b.upstream != nil {
		if up, err := b.upstream(ctx); err == nil && sameBoundRoute(binding, up) && len(up.Models) > 0 {
			return up.Models
		}
	}
	return binding.models
}

func sameBoundRoute(binding tokenBinding, up Upstream) bool {
	if strings.TrimSpace(up.BaseURL) != binding.baseURL || strings.TrimSpace(up.ClientKey) != binding.clientKey {
		return false
	}
	if binding.routeID != "" && strings.TrimSpace(up.RouteID) != binding.routeID {
		return false
	}
	return true
}

func extractRequestToken(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		scheme, token, ok := strings.Cut(auth, " ")
		if ok && strings.EqualFold(strings.TrimSpace(scheme), "Bearer") {
			return strings.TrimSpace(token)
		}
	}
	return strings.TrimSpace(r.Header.Get("x-goog-api-key"))
}

func (b *Bridge) handleListModels(w http.ResponseWriter, r *http.Request, binding tokenBinding) {
	models := b.resolveModelsForBinding(r.Context(), binding)
	payload, err := genAIModelsPayload(AdvertisedModels(models))
	if err != nil {
		writeGenAIError(w, http.StatusInternalServerError, "INTERNAL", "Failed to encode model list.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (b *Bridge) handleModelAction(
	w http.ResponseWriter,
	r *http.Request,
	binding tokenBinding,
	requestedModel string,
	action string,
) {
	if r.ContentLength > b.maxBodyBytes {
		writeGenAIError(
			w,
			http.StatusRequestEntityTooLarge,
			"INVALID_ARGUMENT",
			"Request body exceeds the 128 MiB limit.",
		)
		return
	}
	limited := http.MaxBytesReader(w, r.Body, b.maxBodyBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeGenAIError(
				w,
				http.StatusRequestEntityTooLarge,
				"INVALID_ARGUMENT",
				"Request body exceeds the 128 MiB limit.",
			)
			return
		}
		writeGenAIError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "Failed to read request body.")
		return
	}
	if _, ok := config.ProviderProxyOrigin(binding.baseURL); !ok || binding.clientKey == "" {
		writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy route is unavailable.")
		return
	}

	thinkingLevel := ""
	if action != "countTokens" {
		thinkingLevel = extractThinkingLevel(body)
	}
	availableModels := b.resolveModelsForBinding(r.Context(), binding)
	targetModel, err := ResolveModel(requestedModel, thinkingLevel, availableModels)
	if err != nil {
		msg := fmt.Sprintf("Model %q is not available in the provider proxy.", requestedModel)
		if norm := normalizeThinkingLevel(thinkingLevel); norm != "" {
			msg = fmt.Sprintf(
				"Model %q with thinking level %q is not available in the provider proxy.",
				requestedModel,
				norm,
			)
		}
		writeGenAIError(w, http.StatusNotFound, "NOT_FOUND", msg)
		return
	}

	targetURL := buildUpstreamActionURL(binding.baseURL, targetModel, action, r.URL.Query())
	upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy address is invalid.")
		return
	}
	upReq.Header.Set("Authorization", "Bearer "+binding.clientKey)
	if contentType := strings.TrimSpace(r.Header.Get("Content-Type")); contentType != "" {
		upReq.Header.Set("Content-Type", contentType)
	} else {
		upReq.Header.Set("Content-Type", "application/json")
	}
	if accept := strings.TrimSpace(r.Header.Get("Accept")); accept != "" {
		upReq.Header.Set("Accept", accept)
	}

	// RoundTrip never follows Location redirects.
	resp, err := b.transport.RoundTrip(upReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy does not answer.")
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		writeGenAIError(w, http.StatusBadGateway, "UNAVAILABLE", "The provider proxy redirected the request.")
		return
	}
	copyRedactedResponseHeaders(w.Header(), resp.Header, binding.clientKey)
	w.WriteHeader(resp.StatusCode)
	streamRedactedResponseBody(w, resp.Body, binding.clientKey)
}
