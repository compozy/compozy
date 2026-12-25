package mobilebridge

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteclient"
)

const (
	// requestTimeout bounds one request with its upload. An image upload on a slow uplink needs minutes.
	// headerTimeout bounds the wait after the upload, and the tunnel keepalive finds a dead link sooner.
	requestTimeout  = 5 * time.Minute
	maxResponseBody = 32 << 20
	maxFailureBody  = 64 << 10
)

// bridgeRequest is the Request input: {"method","path","headers","body"}; body is base64.
type bridgeRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

// bridgeResponse is the Request result: {"status","headers","body"}; body is base64.
type bridgeResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"body"`
}

// droppedHeaders never cross the bridge: the bridge owns authentication and encoding, and the computer
// must not receive local controller or agent identity headers from the phone.
var droppedHeaders = map[string]bool{
	"Authorization": true, "Dpop": true, "Cookie": true, "Set-Cookie": true, "Host": true,
	"Origin": true, "Referer": true, "Content-Length": true, "Connection": true, "Keep-Alive": true,
	"Transfer-Encoding": true, "Te": true, "Trailer": true, "Upgrade": true,
	"Proxy-Authorization": true, "Proxy-Connection": true,
	"X-Compozy-Claim-Token": true, "X-Compozy-Session-Id": true, "X-Compozy-Agent": true,
	"X-Compozy-Client-Token": true, "X-Compozy-Client-Workspace": true,
	"X-Compozy-Gateway-Session": true, "X-Compozy-Gateway-Device": true,
	// The transport negotiates compression. A value from the phone would turn its decoding off.
	"Accept-Encoding": true,
}

var allowedMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true,
	http.MethodPut: true, http.MethodPatch: true, http.MethodDelete: true,
}

// Request sends one HTTP request to the computer through its tunnel.
// requestJSON = {"method","path","headers","body"}; result = {"status","headers","body"}.
// The path starts with /api/. A non-2xx status from the computer is a result, not an error.
// An expired credential re-mints once through GrantSource and the request is sent once more.
func (c *Client) Request(computerID string, requestJSON []byte) ([]byte, error) {
	var in bridgeRequest
	if err := json.Unmarshal(requestJSON, &in); err != nil {
		return nil, failure(CodeInvalidRequest, "The request is not valid JSON.")
	}
	target, err := requestTarget(in.Path)
	if err != nil {
		return nil, err
	}
	method := strings.ToUpper(in.Method)
	if !allowedMethods[method] {
		return nil, failure(CodeInvalidRequest, "The request method is not supported.")
	}
	in.Method = method
	result, err := c.roundTrip(computerID, target, in)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, failure(CodeRequestFailed, err.Error())
	}
	return data, nil
}

// requestTarget validates a phone path and returns the inner request URL.
func requestTarget(path string) (string, error) {
	parsed, err := url.ParseRequestURI(path)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/api/") {
		return "", failure(CodeInvalidRequest, "The path must start with /api/.")
	}
	for segment := range strings.SplitSeq(parsed.Path, "/") {
		if segment == "." || segment == ".." {
			return "", failure(CodeInvalidRequest, "The path must not contain dot segments.")
		}
	}
	target := remoteclient.TunnelHTTPOrigin + parsed.EscapedPath()
	if parsed.RawQuery != "" {
		target += "?" + parsed.RawQuery
	}
	return target, nil
}

func (c *Client) roundTrip(computerID, target string, in bridgeRequest) (bridgeResponse, error) {
	staleCredential := ""
	idempotent := in.Method == http.MethodGet || in.Method == http.MethodHead
	call, err := c.enter(computerID, !idempotent)
	if err != nil {
		return bridgeResponse{}, err
	}
	defer c.leave(call)
	for attempt := 0; ; attempt++ {
		current, err := c.ensure(call, staleCredential)
		if err != nil {
			return bridgeResponse{}, err
		}
		result, failed := c.send(current, target, in)
		if c.forgotten(current.gen) {
			return bridgeResponse{}, errForgotten()
		}
		if failed != nil {
			if stopped := c.interrupted(current.scope); stopped != nil {
				return bridgeResponse{}, stopped
			}
			// The tunnel closed before the reply. A read is safe to send once more on a new tunnel.
			if attempt == 0 && idempotent && current.tunnel.IsClosed() {
				continue
			}
			return bridgeResponse{}, failed
		}
		if attempt == 0 && expiredCredential(result.Status, result.Body) {
			staleCredential = current.credential
			continue
		}
		return result, nil
	}
}

func (c *Client) send(current lease, target string, in bridgeRequest) (bridgeResponse, *Error) {
	ctx, cancel := context.WithTimeout(current.ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, in.Method, target, bytes.NewReader(in.Body))
	if err != nil {
		return bridgeResponse{}, failure(CodeInvalidRequest, err.Error())
	}
	copyHeaders(req.Header, in.Headers)
	response, err := current.tunnel.Do(ctx, req, current.credential, current.signer)
	if err != nil {
		return bridgeResponse{}, transportFailure(current.tunnel, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBody+1))
	if err != nil {
		return bridgeResponse{}, transportFailure(current.tunnel, err)
	}
	if len(body) > maxResponseBody {
		return bridgeResponse{}, failure(CodeResponseTooLarge, "The computer response is too large.")
	}
	return bridgeResponse{Status: response.StatusCode, Headers: flattenHeaders(response.Header), Body: body}, nil
}

func copyHeaders(dst http.Header, src map[string]string) {
	for name, value := range src {
		canonical := http.CanonicalHeaderKey(name)
		if droppedHeaders[canonical] || strings.HasPrefix(canonical, "Proxy-") {
			continue
		}
		dst.Set(canonical, value)
	}
}

func flattenHeaders(src http.Header) map[string]string {
	headers := make(map[string]string, len(src))
	for name, values := range src {
		if droppedHeaders[name] {
			continue
		}
		headers[name] = strings.Join(values, ", ")
	}
	return headers
}

// transportFailure tells why a request failed. Only a closed tunnel means the computer is offline.
func transportFailure(tunnel *remoteclient.Tunnel, err error) *Error {
	if bridge, ok := errors.AsType[*Error](err); ok {
		return bridge
	}
	if tunnel.IsClosed() {
		return failure(remoteclient.ErrOffline.Code, remoteclient.ErrOffline.Message)
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return failure(CodeResponseTimeout, "The computer did not respond in time.")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(CodeResponseTimeout, "The computer did not respond in time.")
	}
	return failure(CodeRequestFailed, "The computer did not complete the request.")
}

// expiredCredential reports a 401 whose body says the remote credential is no longer valid.
func expiredCredential(status int, body []byte) bool {
	if status != http.StatusUnauthorized {
		return false
	}
	var payload struct {
		Code string `json:"code"`
	}
	if len(body) > maxFailureBody || json.Unmarshal(body, &payload) != nil {
		return false
	}
	return payload.Code == remoteclient.CodeSessionExpired || payload.Code == "remote_session_invalid"
}
