// SPDX-License-Identifier: FSL-1.1-MIT

package api

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
)

func (r *Router) Observe(metrics *observe.Metrics, reporter *observe.Sentry) {
	r.metrics, r.reporter = metrics, reporter
}

// observedResponse counts one request when its status is known, so a stream counts when it starts.
type observedResponse struct {
	http.ResponseWriter
	router   *Router
	request  *http.Request
	started  time.Time
	final    bool
	panicked bool
}

var (
	_ http.ResponseWriter = (*observedResponse)(nil)
	_ http.Hijacker       = (*observedResponse)(nil)
)

func (w *observedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *observedResponse) Write(data []byte) (int, error) {
	w.observe(http.StatusOK)
	return w.ResponseWriter.Write(data)
}

func (w *observedResponse) WriteHeader(status int) {
	w.ResponseWriter.WriteHeader(status)
	if status >= http.StatusOK {
		w.observe(status)
	}
}

// Hijack counts a WebSocket when it opens. Its handler returns only when the connection ends.
func (w *observedResponse) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	connection, buffer, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.observe(http.StatusSwitchingProtocols)
	}
	return connection, buffer, err
}

func (w *observedResponse) observe(status int) {
	if w.final {
		return
	}
	w.final = true
	// The mux writes the pattern into the request, so the label has one value for each registered route.
	metrics, route := w.router.metrics, w.request.Pattern
	metrics.Count("cloud_http_requests_total", observe.Labels{
		"route": route, "status_class": strconv.Itoa(status/100) + "xx",
	})
	metrics.Duration("cloud_http_response_seconds", time.Since(w.started))
	if status == http.StatusTooManyRequests {
		metrics.Count("cloud_rate_limited_total", observe.Labels{"route": route})
	}
	if status < 500 {
		return
	}
	operation := "http_request"
	switch route {
	case "POST /v1/billing/stripe-webhook":
		operation = "stripe_webhook"
		metrics.Count("cloud_stripe_webhook_failures_total", nil)
	case "POST /v1/billing/revenuecat-webhook":
		operation = "revenuecat_webhook"
	case "GET /healthz":
		operation = "readiness"
	}
	if w.panicked {
		operation = requestPanic
	}
	w.capture(operation)
}

func (w *observedResponse) capture(operation string) {
	w.router.reporter.Capture(w.request.Context(), operation, observe.Client{
		Version: w.request.Header.Get("X-Compozy-Version"), Platform: w.request.Header.Get("X-Compozy-Platform"),
	})
}

const requestPanic = "request_panic"

// finish runs deferred after each handler. It turns a panic into one failed response with a log line, and it counts a
// handler that wrote no status.
func (w *observedResponse) finish() {
	value := recover()
	if value == nil {
		w.observe(http.StatusOK)
		return
	}
	if err, ok := value.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(value)
	}
	w.panicked = true
	slog.ErrorContext(w.request.Context(), "Cloud request handler panicked",
		"route", w.request.Pattern, "cause", panicCause(value), "stack", string(debug.Stack()))
	w.router.metrics.Count("cloud_request_panics_total", nil)
	if w.final {
		w.capture(requestPanic)
		// The client already has the status. Only a broken connection tells it that the body is not complete.
		panic(http.ErrAbortHandler)
	}
	WriteError(w, http.StatusInternalServerError, "internal_error", "The request could not be completed.")
}

// panicCause keeps the text of a runtime error. Any other value can contain request data, so only its type is named.
func panicCause(value any) string {
	if failure, ok := value.(runtime.Error); ok {
		return failure.Error()
	}
	return fmt.Sprintf("%T", value)
}
