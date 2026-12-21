package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
)

const (
	hostedEndpointPath            = "/hosted-mcp/"
	hostedEndpointBodyLimit       = 4 << 20
	hostedEndpointShutdownTimeout = 5 * time.Second
)

type HostedEndpointSource struct {
	SessionID        string
	LaunchGeneration int64
	ServerName       string
}

// HostedEndpoint carries the transient credential for one ACP launch request.
type HostedEndpoint struct {
	ID    string
	URL   string
	token string
}

func (e HostedEndpoint) AuthorizationHeader() string { return "Bearer " + e.token }

var _ fmt.Stringer = HostedEndpoint{}
var _ fmt.GoStringer = HostedEndpoint{}

func (e HostedEndpoint) String() string   { return e.URL }
func (e HostedEndpoint) GoString() string { return e.URL }

type hostedEndpointRoute struct {
	source  HostedEndpointSource
	hash    [sha256.Size]byte
	handler http.Handler
}

// HostedEndpointListener starts on the first registration. The daemon owns its lifetime.
type HostedEndpointListener struct {
	mu        sync.RWMutex
	server    *http.Server
	baseURL   string
	routes    map[string]*hostedEndpointRoute
	closed    bool
	serveDone chan struct{}
	serveErr  error
	closeOnce sync.Once
	closeErr  error
}

var _ io.Closer = (*HostedEndpointListener)(nil)

// Register gives the handler the authenticated binding in Request.PathValue("endpoint_id").
func (l *HostedEndpointListener) Register(
	ctx context.Context, source HostedEndpointSource, handler http.Handler,
) (HostedEndpoint, error) {
	if source.SessionID == "" || source.ServerName == "" || source.LaunchGeneration <= 0 || handler == nil {
		return HostedEndpoint{}, errors.New("mcp: invalid hosted endpoint registration")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return HostedEndpoint{}, net.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return HostedEndpoint{}, err
	}
	for _, route := range l.routes {
		if route.source == source {
			return HostedEndpoint{}, errors.New("mcp: the hosted source already has an endpoint")
		}
	}
	var id [16]byte
	var secret [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return HostedEndpoint{}, fmt.Errorf("mcp: generate the hosted endpoint ID: %w", err)
	}
	if _, err := rand.Read(secret[:]); err != nil {
		return HostedEndpoint{}, fmt.Errorf("mcp: generate the hosted endpoint credential: %w", err)
	}
	endpoint := HostedEndpoint{
		ID:    base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(id[:]),
		token: base64.RawURLEncoding.EncodeToString(secret[:]),
	}
	if l.server == nil {
		if err := l.listen(ctx); err != nil {
			return HostedEndpoint{}, err
		}
	}
	endpoint.URL = l.baseURL + endpoint.ID
	l.routes[endpoint.ID] = &hostedEndpointRoute{
		source: source, hash: sha256.Sum256([]byte(endpoint.token)), handler: handler,
	}
	return endpoint, nil
}

func (l *HostedEndpointListener) listen(ctx context.Context) error {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("mcp: start the hosted listener: %w", err)
	}
	l.baseURL = "http://" + listener.Addr().String() + hostedEndpointPath
	l.routes = make(map[string]*hostedEndpointRoute)
	l.serveDone = make(chan struct{})
	l.server = &http.Server{
		Handler:           http.HandlerFunc(l.serve),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
		// The default HTTP logger can include raw request data.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() {
		defer close(l.serveDone)
		err := l.server.Serve(listener)
		l.mu.Lock()
		defer l.mu.Unlock()
		if !errors.Is(err, http.ErrServerClosed) {
			l.serveErr = err
		}
		l.closed = true
		clear(l.routes)
	}()
	return nil
}

func (l *HostedEndpointListener) Unregister(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.routes, id)
}

func (l *HostedEndpointListener) Revoke(sessionID string, generation int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, route := range l.routes {
		if route.source.SessionID == sessionID && route.source.LaunchGeneration == generation {
			delete(l.routes, id)
		}
	}
}

func (l *HostedEndpointListener) serve(w http.ResponseWriter, r *http.Request) {
	id, matched := strings.CutPrefix(r.URL.EscapedPath(), hostedEndpointPath)
	if !matched || id == "" || strings.Contains(id, "/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	route := l.authenticate(id, r.Header.Values("Authorization"))
	r.Header.Del("Authorization")
	if route == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !readHostedEndpointBody(w, r) {
		return
	}
	// A slow upload can span a generation change.
	l.mu.RLock()
	active := l.routes[id] == route
	l.mu.RUnlock()
	if !active {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	r.SetPathValue("endpoint_id", id)
	route.handler.ServeHTTP(w, r)
}

func (l *HostedEndpointListener) authenticate(id string, headers []string) *hostedEndpointRoute {
	if len(headers) != 1 {
		return nil
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return nil
	}
	got := sha256.Sum256([]byte(token))
	l.mu.RLock()
	route := l.routes[id]
	l.mu.RUnlock()
	var want [sha256.Size]byte
	if route != nil {
		want = route.hash
	}
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return nil
	}
	return route
}

func readHostedEndpointBody(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > hostedEndpointBodyLimit {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, hostedEndpointBodyLimit))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	return true
}

// ResolveCall checks the authenticated binding before it consults the current projection.
func (l *HostedEndpointListener) ResolveCall(
	binding, wire string, set toolmeta.HostedServerSet, hasList func(int64, string) bool,
) (string, error) {
	l.mu.RLock()
	route := l.routes[binding]
	l.mu.RUnlock()
	if route == nil {
		return "", ErrHostedBindNotFound
	}
	if hasList == nil || !hasList(route.source.LaunchGeneration, binding) {
		err := tools.NewToolError(
			tools.ErrorCodeUnavailable, "", "List the hosted tools before you call a tool.",
			tools.ErrToolUnavailable, "hosted_list_required",
		)
		err.Retryable = true
		return "", err
	}
	id, ok := set.ResolveWire(route.source.ServerName, wire)
	if !ok {
		return "", tools.NewToolError(
			tools.ErrorCodeNotFound, "", "The hosted tool is not available.", tools.ErrToolNotFound,
		)
	}
	return id, nil
}

// Listing applies the per-source limit to visible tools in pinned catalog order.
func (s HostedEndpointSource) Listing(ordered []tools.ToolView, operatorPlanned bool) ([]tools.ToolView, int) {
	const limit = 2048
	const router = "compozy__tool_call"
	for i := range ordered {
		if ordered[i].Descriptor.ID != router {
			continue
		}
		if s.ServerName != HostedServerName || (!operatorPlanned && len(ordered)-1 <= limit) {
			ordered = append(ordered[:i:i], ordered[i+1:]...)
		}
		break
	}
	n := min(len(ordered), limit)
	return ordered[:n:n], len(ordered) - n
}

func (l *HostedEndpointListener) Close() error {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.closed = true
		clear(l.routes)
		server := l.server
		l.mu.Unlock()
		if server == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostedEndpointShutdownTimeout)
		defer cancel()
		err := server.Shutdown(ctx)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		<-l.serveDone
		l.closeErr = errors.Join(err, l.serveErr)
	})
	return l.closeErr
}
