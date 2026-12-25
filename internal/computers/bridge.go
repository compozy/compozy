package computers

import (
	"context"
	"errors"
	"fmt"
	"net"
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
		return nil, bridgeFailure(link, err)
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
	if entry.link == nil || entry.link.IsClosed() {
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

// bridgeFailure tells why a bridged request failed. Only a closed tunnel means the computer is offline.
// The supervisor closes the tunnel when the route stops passing health checks.
func bridgeFailure(link *connection, err error) error {
	failure := ErrRequestFailed
	if link.IsClosed() {
		failure = ErrOffline
	} else if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		failure = ErrResponseTimeout
	}
	return fmt.Errorf("%w: %w", failure, err)
}

// voiceTranscriptionPath mirrors contract.VoiceTranscriptionPath, which this package may not import.
const voiceTranscriptionPath = "/api/voice/transcriptions"

// WaitsForWork reports whether a bridged route answers only after slow work on the remote computer.
func WaitsForWork(method, path string) bool {
	return method == http.MethodPost && (path == voiceTranscriptionPath || sessionPromptPath(path))
}

// sessionPromptPath matches /api/workspaces/{workspace_id}/sessions/{session_id}/prompt.
// The remote daemon can start the agent runtime and reload its MCP tools before it answers a prompt.
func sessionPromptPath(path string) bool {
	parts := strings.Split(path, "/")
	return len(parts) == 7 && parts[0] == "" && parts[1] == "api" && parts[2] == "workspaces" &&
		parts[3] != "" && parts[4] == "sessions" && parts[5] != "" && parts[6] == "prompt"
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
