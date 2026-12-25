// Package download gives an HTTP client for large files. The timeout of http.Client includes the body, so a limit
// that fits a small API call stops a large file on a slow connection. This client stops only when no data arrives.
package download

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/retry"
)

const (
	defaultHeaderLimit = 30 * time.Second
	defaultStallLimit  = 30 * time.Second
	defaultTotalLimit  = 30 * time.Minute

	maxResumeAttempts = 3
	resumeDelay       = time.Second
)

// Limits bounds one download. A zero field selects its default.
type Limits struct {
	// Header bounds the wait for a response header, which includes the connection. The default is 30 seconds.
	Header time.Duration
	// Stall bounds the wait for the next bytes of the body. The default is 30 seconds.
	Stall time.Duration
	// Total bounds the complete download. The default is 30 minutes.
	Total time.Duration
}

// NewClient copies base and replaces its timeout with limits for a large file. The copy keeps the transport, the
// redirect policy and the cookie jar of base. After an interruption, it continues from the last received byte when a
// strong ETag proves that the server still has the same file.
func NewClient(base *http.Client, limits Limits) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	inner := client.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	client.Timeout = cmp.Or(limits.Total, defaultTotalLimit)
	client.Transport = &transport{
		base:   inner,
		header: cmp.Or(limits.Header, defaultHeaderLimit),
		stall:  cmp.Or(limits.Stall, defaultStallLimit),
	}
	return &client
}

// StallError reports a server that sent no data for the complete limit.
type StallError struct {
	Limit time.Duration
}

func (e *StallError) Error() string { return fmt.Sprintf("no data arrived for %s", e.Limit) }

func (e *StallError) Unwrap() error { return context.DeadlineExceeded }

// InterruptedError reports a body that ended before the end of the file.
type InterruptedError struct {
	Received int64
	// Expected is the announced file size, or -1 when the server did not announce one.
	Expected int64
	Elapsed  time.Duration
	Cause    error
}

func (e *InterruptedError) Error() string {
	size := ""
	if e.Expected >= 0 {
		size = fmt.Sprintf(" of %d", e.Expected)
	}
	return fmt.Sprintf(
		"download stopped after %d%s bytes in %s: %v",
		e.Received, size, e.Elapsed.Round(time.Millisecond), e.Cause,
	)
}

func (e *InterruptedError) Unwrap() error { return e.Cause }

type transport struct {
	base   http.RoundTripper
	header time.Duration
	stall  time.Duration
}

var _ http.RoundTripper = (*transport)(nil)

func (t *transport) RoundTrip(request *http.Request) (*http.Response, error) {
	lifetime, stop := context.WithCancel(request.Context())
	request = request.WithContext(lifetime)
	started := time.Now()
	response, first, err := t.send(request)
	if err != nil || response.Body == nil {
		stop()
		return response, err
	}
	response.Body = &body{
		transport: t,
		request:   request,
		stop:      stop,
		started:   started,
		etag:      resumableETag(request, response),
		expected:  response.ContentLength,
		source:    response.Body,
		exchange:  first,
	}
	return response, nil
}

func (t *transport) CloseIdleConnections() {
	if closer, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func (t *transport) send(request *http.Request) (*http.Response, *exchange, error) {
	current := newExchange(request.Context())
	timer := current.arm(t.header)
	response, err := t.base.RoundTrip(request.WithContext(current.ctx))
	timer.Stop()
	if err != nil {
		err = current.explain(err)
		current.cancel(nil)
		return nil, nil, err
	}
	return response, current, nil
}

// exchange cancels one request when the server sends no data.
type exchange struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
}

func newExchange(parent context.Context) *exchange {
	ctx, cancel := context.WithCancelCause(parent)
	return &exchange{ctx: ctx, cancel: cancel}
}

func (e *exchange) arm(limit time.Duration) *time.Timer {
	return time.AfterFunc(limit, func() { e.cancel(&StallError{Limit: limit}) })
}

// explain replaces the cancellation error of a stalled request with its reason.
func (e *exchange) explain(err error) error {
	if stalled, ok := errors.AsType[*StallError](context.Cause(e.ctx)); ok {
		return stalled
	}
	return err
}

type body struct {
	transport *transport
	request   *http.Request
	stop      context.CancelFunc
	started   time.Time
	etag      string
	expected  int64
	received  int64
	attempts  int
	failure   error

	// mu lets Close run at the same time as a Read that replaces the connection.
	mu       sync.Mutex
	source   io.ReadCloser
	exchange *exchange
	closed   bool
}

var _ io.ReadCloser = (*body)(nil)

func (b *body) Read(buffer []byte) (int, error) {
	for b.failure == nil {
		timer := b.exchange.arm(b.transport.stall)
		read, err := b.source.Read(buffer)
		timer.Stop()
		b.received += int64(read)
		if read > 0 {
			b.attempts = 0
		}
		if err == nil || errors.Is(err, io.EOF) {
			return read, err
		}
		if cause := b.resume(b.exchange.explain(err)); cause != nil {
			b.failure = &InterruptedError{
				Received: b.received, Expected: b.expected, Elapsed: time.Since(b.started), Cause: cause,
			}
		}
		if read > 0 {
			return read, nil
		}
	}
	return 0, b.failure
}

func (b *body) Close() error {
	b.mu.Lock()
	b.closed = true
	source := b.source
	b.mu.Unlock()
	defer b.stop()
	return source.Close()
}

// resume opens a new connection after the last received byte. It returns the cause when the file cannot continue.
func (b *body) resume(cause error) error {
	ctx := b.request.Context()
	if b.etag == "" || ctx.Err() != nil {
		return cause
	}
	cause = errors.Join(cause, b.source.Close())
	for b.attempts < maxResumeAttempts {
		delay := resumeDelay << b.attempts
		b.attempts++
		if err := retry.Wait(ctx, delay); err != nil {
			return errors.Join(cause, err)
		}
		request := b.request.Clone(ctx)
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", b.received))
		request.Header.Set("If-Range", b.etag)
		response, next, err := b.transport.send(request)
		if err != nil {
			continue
		}
		if b.continuesWith(response) && b.replace(response.Body, next) {
			return nil
		}
		cause = errors.Join(cause, response.Body.Close())
		next.cancel(nil)
		if response.StatusCode < http.StatusInternalServerError {
			return cause
		}
	}
	return cause
}

func (b *body) continuesWith(response *http.Response) bool {
	rest := fmt.Sprintf("bytes %d-%d/%d", b.received, b.expected-1, b.expected)
	return response.StatusCode == http.StatusPartialContent && response.Header.Get("ETag") == b.etag &&
		response.Header.Get("Content-Range") == rest
}

func (b *body) replace(source io.ReadCloser, next *exchange) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.source, b.exchange = source, next
	return true
}

// resumableETag identifies a file that can continue on a new connection. It is empty for all other responses.
func resumableETag(request *http.Request, response *http.Response) string {
	etag := response.Header.Get("ETag")
	if request.Method != http.MethodGet || request.Header.Get("Range") != "" ||
		response.StatusCode != http.StatusOK || response.Uncompressed || response.ContentLength <= 0 ||
		response.Header.Get("Accept-Ranges") != "bytes" || !strings.HasPrefix(etag, `"`) {
		return ""
	}
	return etag
}
