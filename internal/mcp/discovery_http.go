package mcp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"

	"github.com/compozy/compozy/internal/mcp/securehttp"
)

type mcpDiscoveryHTTPStatusKey struct{}

// The SDK can replace transport errors with plain text. Keep the cause on
// this discovery request before the SDK reads the body.
type discoveryHTTPObservation struct {
	status   atomic.Int32
	tooLarge atomic.Bool
}

// Each client attempt owns a distinct observation. A borrowed client's body
// can report its result after a replacement has started initialization.
func withDiscoveryHTTPObservation(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpDiscoveryHTTPStatusKey{}, new(discoveryHTTPObservation))
}

func mcpDiscoveryHTTPStatus(ctx context.Context) *discoveryHTTPObservation {
	observation, ok := ctx.Value(mcpDiscoveryHTTPStatusKey{}).(*discoveryHTTPObservation)
	if !ok {
		return nil
	}
	return observation
}

func (o *discoveryHTTPObservation) observe(response *http.Response, err error) {
	o.status.Store(0)
	if err != nil || response == nil {
		return
	}
	if response.StatusCode >= 300 && response.StatusCode <= 999 {
		o.status.Store(int32(response.StatusCode))
	}
	if response.Body != nil && response.StatusCode == http.StatusOK {
		response.Body = &discoveryResponseBody{ReadCloser: response.Body, observation: o}
	}
}

type discoveryResponseBody struct {
	io.ReadCloser
	observation *discoveryHTTPObservation
}

func (b *discoveryResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if errors.Is(err, securehttp.ErrResponseBodyTooLarge) {
		b.observation.tooLarge.Store(true)
	}
	return n, err
}
