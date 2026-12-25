package mcp

import (
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/mcp/securehttp"
)

// prepareToolHTTPClients builds the clients of tool calls once, so that calls reuse network connections.
// The context of a call carries its limit. These clients have no limit of their own, because a tool can
// send its response headers together with a result that takes minutes.
func (e *CallExecutor) prepareToolHTTPClients(custom *http.Client) {
	e.publicToolHTTPClient = securehttp.NewClient(
		securehttp.WithCallerDeadline(),
		securehttp.WithMaxResponseBodyBytes(mcpTransportResponseBodySize),
	).HTTPClient()
	if custom != nil {
		cloned := *custom
		cloned.Timeout = 0
		e.toolHTTPClient = &cloned
		return
	}
	e.toolHTTPClient = securehttp.NewClient(
		securehttp.WithAllowLoopback(true),
		securehttp.WithCallerDeadline(),
		securehttp.WithMaxResponseBodyBytes(mcpTransportResponseBodySize),
	).HTTPClient()
}

// httpClientForServer returns a client that the caller can configure for one MCP connection. Servers from
// the catalog reach public addresses only.
func (e *CallExecutor) httpClientForServer(resolved *ResolvedServer) *http.Client {
	public := strings.TrimSpace(resolved.Server.CatalogEntry) != ""
	switch {
	case resolved.toolCallLimit > 0 && public:
		cloned := *e.publicToolHTTPClient
		return &cloned
	case resolved.toolCallLimit > 0:
		cloned := *e.toolHTTPClient
		return &cloned
	case public:
		return securehttp.NewClient(
			securehttp.WithTimeout(e.timeout),
			securehttp.WithMaxResponseBodyBytes(mcpTransportResponseBodySize),
		).HTTPClient()
	}
	cloned := *e.httpClient
	if cloned.Timeout <= 0 || cloned.Timeout > e.timeout {
		cloned.Timeout = e.timeout
	}
	return &cloned
}
