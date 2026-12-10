package computers

import (
	"context"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/remoteproto"
)

const claimHeader = "X-Compozy-Claim-Token"

func CarriesClaimToken(req *http.Request) bool {
	_, declared := req.Trailer[claimHeader]
	return declared || len(req.Header.Values(claimHeader)) != 0
}

var localHeaders = []string{
	"Cookie", "Authorization", "DPoP", claimHeader,
	agentidentity.HeaderSessionID, agentidentity.HeaderAgent,
	"X-Compozy-Client-Token", "X-Compozy-Client-Workspace",
	"X-Compozy-Gateway-Session", "X-Compozy-Gateway-Device",
}

func (r *Registry) RoundTrip(
	ctx context.Context, id remoteproto.ComputerID, req *http.Request,
) (*http.Response, error) {
	if CarriesClaimToken(req) {
		return nil, ErrClaimToken
	}
	s, err := r.current()
	if err != nil {
		return nil, err
	}
	link, err := s.connection(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := link.bridgeRequest(ctx, req, r)
	if err != nil {
		return nil, err
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	response, err := link.transportFor(out).RoundTrip(out)
	if err != nil {
		return nil, ErrOffline
	}
	response.Header.Del("Set-Cookie")
	for _, header := range localHeaders {
		response.Header.Del(header)
		response.Trailer.Del(header)
	}
	return response, nil
}

func (s *registryScope) connection(ctx context.Context, id remoteproto.ComputerID) (*connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, err := s.entry(ctx, id)
	if err != nil {
		return nil, err
	}
	if !entry.view.Enabled {
		return nil, ErrDisabled
	}
	if entry.link == nil || entry.link.mux.IsClosed() {
		if entry.fault != nil {
			return nil, entry.fault
		}
		return nil, ErrOffline
	}
	return entry.link, nil
}

func (c *connection) bridgeRequest(ctx context.Context, req *http.Request, r *Registry) (*http.Request, error) {
	if !bridgePath(req.URL.Path) {
		return nil, ErrRouteNotRemote
	}
	now := r.clock.Now()
	out := req.Clone(ctx)
	out.RequestURI = ""
	out.URL.Scheme, out.URL.Host, out.Host = routeHTTPScheme, remoteproto.TunnelHost, remoteproto.TunnelHost
	out.URL.User, out.URL.Opaque = nil, ""
	for _, header := range localHeaders {
		out.Header.Del(header)
		out.Trailer.Del(header)
	}
	out.Header.Del("Origin")
	out.Header.Del("Referer")
	if err := c.authenticate(out, now); err != nil {
		return nil, err
	}
	return out, nil
}

// voiceTranscriptionPath mirrors contract.VoiceTranscriptionPath: this package may not import
// the API layer, so a test in internal/api/core keeps the two equal.
const voiceTranscriptionPath = "/api/voice/transcriptions"

// WaitsForWork reports whether a bridged route answers only after slow work on the remote
// computer. Every other route answers within the bridge's usual header timeout.
func WaitsForWork(method, path string) bool {
	return method == http.MethodPost && path == voiceTranscriptionPath
}

func bridgePath(path string) bool {
	if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/c/") {
		return false
	}
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func movePeerCanWaitForHeaders(req *http.Request) bool {
	if req.Method != http.MethodPost {
		return false
	}
	peer, ok := strings.CutPrefix(req.URL.Path, "/api/session-moves/peer/")
	if !ok {
		return false
	}
	switch peer {
	case "check-target", "inspect", "add-project":
		return true
	}
	_, operation, ok := strings.Cut(peer, "/")
	if !ok {
		return false
	}
	switch operation {
	case "admit", "export", "prepare", "decide", "activate", "abort", "complete":
		return true
	default:
		return false
	}
}
