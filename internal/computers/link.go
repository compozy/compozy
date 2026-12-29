package computers

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"sync"

	"github.com/compozy/compozy/internal/remoteclient"
	"github.com/compozy/compozy/internal/remoteproto"
)

type WaitClass string

const (
	WaitQuick   WaitClass = "quick"
	WaitPatient WaitClass = "patient"
	WaitLong    WaitClass = "long"
)

// Link pins requests to one tunnel. A replacement never inherits its capability.
type Link interface {
	ID() remoteproto.ComputerID
	Reach(context.Context) (remoteproto.AgentReach, error)
	RefreshReach(context.Context) (remoteproto.AgentReach, error)
	Current(context.Context) bool
	RoundTrip(*http.Request, WaitClass) (*http.Response, error)
}

type reachCache struct {
	mu    sync.Mutex
	value *remoteproto.AgentReach
}

type pinnedLink struct {
	registry *Registry
	scope    *registryScope
	conn     *connection
	id       remoteproto.ComputerID
}

func (r *Registry) Link(ctx context.Context, id remoteproto.ComputerID) (Link, error) {
	s, err := r.current()
	if err != nil {
		return nil, err
	}
	c, err := s.connection(ctx, id)
	if err != nil {
		return nil, err
	}
	return &pinnedLink{r, s, c, id}, nil
}

func (l *pinnedLink) ID() remoteproto.ComputerID { return l.id }
func (l *pinnedLink) Current(ctx context.Context) bool {
	s, err := l.registry.current()
	if err != nil || s != l.scope || s.ctx.Err() != nil {
		return false
	}
	c, err := s.connection(ctx, l.id)
	return err == nil && c == l.conn
}

func (l *pinnedLink) RoundTrip(req *http.Request, wait WaitClass) (*http.Response, error) {
	if CarriesClaimToken(req) {
		return nil, ErrClaimToken
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if !l.Current(req.Context()) {
		return nil, ErrOffline
	}
	out, err := l.conn.bridgeRequest(req.Context(), req, l.registry)
	if err != nil {
		return nil, err
	}
	transport := l.conn.transport
	switch wait {
	case WaitLong:
		transport = l.conn.wait
	case WaitPatient:
		transport = l.conn.patient
	case WaitQuick:
	default:
		return nil, ErrRequestFailed
	}
	response, err := transport.RoundTrip(out)
	if err != nil {
		return nil, bridgeFailure(l.conn, err)
	}
	return isolateResponse(response)
}

func (l *pinnedLink) Reach(ctx context.Context) (remoteproto.AgentReach, error) {
	if !l.Current(ctx) {
		return remoteproto.AgentReach{}, ErrOffline
	}
	cache := &l.conn.reach
	cache.mu.Lock()
	cached := cache.value
	cache.mu.Unlock()
	if cached != nil {
		return *cached, nil
	}
	return l.RefreshReach(ctx)
}

func (l *pinnedLink) RefreshReach(ctx context.Context) (remoteproto.AgentReach, error) {
	var value remoteproto.AgentReach
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/remote/agent-reach", http.NoBody)
	if err != nil {
		return value, err
	}
	resp, err := l.RoundTrip(req, WaitQuick)
	if err != nil {
		return value, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound: // Older targets support only the original read envelope.
	case http.StatusOK:
		if err := json.UnmarshalRead(
			io.LimitReader(resp.Body, maxTunnelResponse),
			&value,
		); err != nil || value.Protocol != remoteproto.AgentReachProtocol ||
			value.Nonce == "" {
			return remoteproto.AgentReach{}, ErrRequestFailed
		}
	default:
		return value, remoteclient.ResponseFailure(resp)
	}
	cache := &l.conn.reach
	cache.mu.Lock()
	cache.value = &value
	cache.mu.Unlock()
	return value, nil
}
