package core

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
)

const (
	requestTimeoutCode     = "request_timed_out"
	requestTimeoutGuidance = "The request took too long. Try again."
	// admissionRetryAfterSeconds is the wait for a daemon that starts or drains.
	admissionRetryAfterSeconds = "2"
	routeNotFoundGuidance      = "The API has no such route. Check the path and the method, " +
		"and use a client of the same version as the daemon."
)

// requestTimeoutError tells the client what to do after an expired deadline. It keeps the cause, so the error codes
// still see it. Its text names the cause only on a transport that shows internal errors.
type requestTimeoutError struct {
	cause     error
	hideCause bool
}

func (e *requestTimeoutError) Error() string {
	if e.hideCause {
		return requestTimeoutGuidance
	}
	return requestTimeoutGuidance + " (" + e.cause.Error() + ")"
}

func (e *requestTimeoutError) Unwrap() error { return e.cause }

// requestTimedOut is true for an expired deadline that no domain mapped to its own status.
func requestTimedOut(status int, err error) bool {
	return status >= http.StatusInternalServerError && status != http.StatusBadGateway &&
		!isAdmissionPause(err) && errors.Is(err, context.DeadlineExceeded)
}

// enrichRequestTimeoutError keeps the code or the diagnostic of a domain error that already explains the timeout.
func enrichRequestTimeoutError(payload *contract.ErrorPayload, err error) {
	if _, ok := errors.AsType[*requestTimeoutError](err); ok && payload.Code == "" && payload.Diagnostic == nil {
		payload.Code = requestTimeoutCode
	}
}

func isAdmissionPause(err error) bool {
	return errors.Is(err, admission.ErrDraining) || errors.Is(err, admission.ErrStarting)
}

// setAdmissionRetryAfter tells the client when to try again after a refusal of a daemon that starts or drains.
func setAdmissionRetryAfter(c *gin.Context, refusal normalizedErrorStatus) {
	if refusal.status == http.StatusServiceUnavailable && isAdmissionPause(refusal.err) {
		c.Header("Retry-After", admissionRetryAfterSeconds)
	}
}

// WriteDaemonStarting returns the admission refusal before the API router is ready.
func WriteDaemonStarting(w http.ResponseWriter) {
	w.Header().Set("Retry-After", admissionRetryAfterSeconds)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	if err := json.MarshalWrite(w, workAdmissionErrorPayload(admission.ErrStarting)); err != nil {
		slog.Debug("Could not write the daemon startup response", "error", err)
	}
}

// RespondRouteNotFound answers an API path or method that no route serves. A client can then tell a missing route
// from a missing item, because each domain error has its own code.
func RespondRouteNotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, contract.ErrorPayload{
		Error: routeNotFoundGuidance,
		Code:  deriveCodeRouteNotFound,
	})
}
