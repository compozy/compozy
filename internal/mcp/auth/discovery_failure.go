package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"syscall"

	"github.com/compozy/compozy/internal/mcp/securehttp"
)

// Bounded failure classes that RefreshFailure.Class and cause_class report when no OAuth code exists.
const (
	failureClassCanceled            = "canceled"
	failureClassTimeout             = "timeout"
	failureClassNetwork             = "network"
	failureClassDNS                 = "dns"
	failureClassTLS                 = "tls"
	failureClassMetadataUnavailable = "metadata_unavailable"
	failureClassInvalidMetadata     = "invalid_metadata"
)

// tlsRemoteAlertOp is the operation that crypto/tls reports when the server refuses the handshake.
const tlsRemoteAlertOp = "remote error"

// discoveryError says why sign-in metadata could not be read. It names the host only, because the
// address and the SDK error can carry private data.
type discoveryError struct {
	class string
	host  string
	// status is the HTTP answer; zero means that no answer arrived.
	status int
	// detail is one of the fixed texts of unreachableDetail.
	detail string
}

func (e *discoveryError) Error() string { return "mcp auth: " + e.reason() }

func (e *discoveryError) reason() string {
	switch {
	case e.class == failureClassInvalidMetadata:
		return e.host + " did not return valid sign-in metadata"
	case e.status == http.StatusNotFound:
		return e.host + " does not publish sign-in metadata"
	case e.status != 0:
		return fmt.Sprintf("%s answered HTTP %d to the request for sign-in metadata", e.host, e.status)
	default:
		return "could not reach " + e.host + ": " + e.detail
	}
}

// Is keeps a discovery timeout visible to callers that handle deadlines.
func (e *discoveryError) Is(target error) bool {
	return e.class == failureClassTimeout && target == context.DeadlineExceeded
}

// priority orders the failures of several candidate addresses. An outage explains more than the 404
// of a candidate that the server never published.
func (e *discoveryError) priority() int {
	switch {
	case e.class == failureClassInvalidMetadata:
		return 3
	case e.status == 0:
		return 5
	case e.status >= http.StatusInternalServerError, e.status == http.StatusTooManyRequests,
		e.status == http.StatusRequestTimeout:
		return 4
	case e.status == http.StatusNotFound:
		return 1
	case e.status < http.StatusBadRequest:
		return 0
	default:
		return 2
	}
}

// discoveryObserver remembers the most useful failure of one discovery. The SDK hides the status
// and the type of its errors, so only the transport can see them.
type discoveryObserver struct {
	base     http.RoundTripper
	mu       sync.Mutex
	observed *discoveryError
}

func (o *discoveryObserver) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := o.base.RoundTrip(request)
	switch {
	case err != nil:
		o.record(newUnreachableError(request.URL.Host, err))
	case response.StatusCode == http.StatusOK:
		// The failure is read only after the SDK refused every answer, so this document was not valid.
		o.record(&discoveryError{class: failureClassInvalidMetadata, host: request.URL.Host})
	default:
		o.record(&discoveryError{
			class: failureClassMetadataUnavailable, host: request.URL.Host, status: response.StatusCode,
		})
	}
	return response, err
}

func (o *discoveryObserver) record(failure *discoveryError) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.observed == nil || failure.priority() > o.observed.priority() {
		o.observed = failure
	}
}

// failure returns the observed cause, or fallback when no request left the process.
func (o *discoveryObserver) failure(ctx context.Context, fallback string) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return fmt.Errorf("%s: %w", fallback, context.Canceled)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.observed == nil {
		return errors.New(fallback)
	}
	return o.observed
}

func newUnreachableError(host string, err error) *discoveryError {
	class, detail := unreachableDetail(err)
	return &discoveryError{class: class, host: host, detail: detail}
}

// unreachableDetail maps a transport error to a class and a fixed text. It never returns the text of
// the error, which can contain an address.
func unreachableDetail(err error) (class string, detail string) {
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		if dns.IsNotFound {
			return failureClassDNS, "the host name was not found"
		}
		return failureClassDNS, "the host name lookup failed"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return failureClassTLS, "the TLS certificate is not valid"
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok || errors.Is(err, http.ErrSchemeMismatch) {
		return failureClassTLS, "the port does not use HTTPS"
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == tlsRemoteAlertOp {
		return failureClassTLS, "the TLS handshake failed"
	}
	if timeout, ok := errors.AsType[net.Error](err); (ok && timeout.Timeout()) ||
		errors.Is(err, context.DeadlineExceeded) {
		return failureClassTimeout, "no answer in time"
	}
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return failureClassNetwork, "connection refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return failureClassNetwork, "connection closed"
	case errors.Is(err, securehttp.ErrBlockedDestination), errors.Is(err, securehttp.ErrInsecureTransport),
		errors.Is(err, securehttp.ErrInvalidURL):
		return failureClassNetwork, "the address is not permitted"
	default:
		return failureClassNetwork, "the network request failed"
	}
}

// unreachableFailure reports a renewal that failed because no server gave a usable OAuth answer.
func unreachableFailure(err error) bool {
	if _, ok := errors.AsType[*discoveryError](err); ok {
		return true
	}
	switch refreshFailureClass(err) {
	case failureClassNetwork, failureClassTimeout:
		return true
	default:
		return false
	}
}

// observedDiscoveryClient returns the client of cfg with an observer below its authorization check.
func (s *Service) observedDiscoveryClient(cfg ServerConfig) (*http.Client, *discoveryObserver) {
	observed := *s.baseHTTPClient(cfg)
	observer := &discoveryObserver{base: observed.Transport}
	if observer.base == nil {
		observer.base = http.DefaultTransport
	}
	observed.Transport = observer
	return s.authorizedHTTPClient(cfg, &observed), observer
}
