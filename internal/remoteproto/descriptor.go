package remoteproto

import (
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/hostmodel"
)

const descriptorBodyLimit = 64 << 10

const HostedTLSFailureMessage = "Hosted route TLS handshake failed. Check the edge certificate."

var (
	ErrDescriptorUnavailable  = errors.New("computer descriptor is unavailable")
	ErrDescriptorPlanRequired = errors.New("computer descriptor requires Pro")
	ErrDescriptorTLS          = errors.New("computer descriptor TLS handshake failed")
	ErrDescriptorDNS          = errors.New("computer descriptor hostname has no DNS address")
)

// DescriptorRefusal reports a rate-limited or overloaded route and the wait that it asked for.
type DescriptorRefusal struct{ RetryAfter time.Duration }

func (*DescriptorRefusal) Error() string { return "computer descriptor route asked for a later retry" }

func (*DescriptorRefusal) Unwrap() error { return ErrDescriptorUnavailable }

// FetchDescriptor reads the public, unauthenticated preflight from the supplied origin.
// The client must refuse redirects to keep the request bound to that origin.
func FetchDescriptor(ctx context.Context, origin *url.URL, client *http.Client) (Descriptor, error) {
	var tlsFailed atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) { tlsFailed.Store(err != nil) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin.JoinPath(DescriptorPath).String(), http.NoBody)
	if err != nil {
		return Descriptor{}, ErrDescriptorUnavailable
	}
	req.Header.Set("Cache-Control", "no-cache")
	// #nosec G704 -- This preflight sends no credentials and is bound to the specified computer's origin.
	resp, err := client.Do(req)
	if err != nil {
		if tlsFailed.Load() {
			return Descriptor{}, ErrDescriptorTLS
		}
		if missingProbeAddress(err, origin.Hostname()) {
			return Descriptor{}, ErrDescriptorDNS
		}
		return Descriptor{}, ErrDescriptorUnavailable
	}
	defer resp.Body.Close()
	// A complete read of each answer lets the client reuse the connection for the next probe.
	body, err := io.ReadAll(io.LimitReader(resp.Body, descriptorBodyLimit))
	if err != nil {
		return Descriptor{}, ErrDescriptorUnavailable
	}
	if resp.StatusCode == http.StatusPaymentRequired {
		var failure struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Code == "plan_required" {
			return Descriptor{}, ErrDescriptorPlanRequired
		}
	}
	if wait := retryAfter(resp); wait > 0 {
		return Descriptor{}, &DescriptorRefusal{RetryAfter: wait}
	}
	var descriptor Descriptor
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &descriptor) != nil {
		return Descriptor{}, ErrDescriptorUnavailable
	}
	machine := hostmodel.Clean(descriptor.DeviceKind, descriptor.Model)
	descriptor.DeviceKind, descriptor.Model = machine.DeviceKind, machine.Name
	return descriptor, nil
}

// retryAfter reads the wait of a 429 or 503 answer. It returns zero when the answer names none.
func retryAfter(resp *http.Response) time.Duration {
	if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable {
		return 0
	}
	value := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return time.Until(at)
	}
	return 0
}
