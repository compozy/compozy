package mobilebridge

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/remoteclient"
)

// Error is the error type of every Client call and every StreamSink.OnError code.
// Error() returns "<code>: <message>", so native code reads the stable code before the first ": ".
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Bridge error codes. Remote-host and cloud codes pass through unchanged, for example
// device_revoked, access_unconfirmed, or computer_update_required.
const (
	CodeNotConnected     = "not_connected"
	CodeInvalidRequest   = "invalid_request"
	CodeInvalidOrigin    = "invalid_origin"
	CodeSignerInvalid    = "signer_invalid"
	CodeGrantUnavailable = "grant_unavailable"
	CodeForgotten        = "forgotten"
	CodeSuspended        = "suspended"
	CodeResponseTooLarge = "response_too_large"
	CodeStreamClosed     = "stream_closed"
	CodeResponseTimeout  = "computer_response_timeout"
	CodeRequestFailed    = "computer_request_failed"
	CodeStreamEnded      = "stream_interrupted"
)

var errorCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func failure(code, message string) *Error { return &Error{Code: code, Message: message} }

func errForgotten() *Error { return failure(CodeForgotten, "The phone forgot its computers.") }

func errSuspended() *Error { return failure(CodeSuspended, "The app moved to the background.") }

func errNotConnected() *Error { return failure(CodeNotConnected, "Connect to this computer first.") }

// classify maps transport failures to bridge errors. Unknown failures count as offline.
func classify(err error) *Error {
	if bridge, ok := errors.AsType[*Error](err); ok {
		return bridge
	}
	if remote, ok := errors.AsType[*remoteclient.Failure](err); ok {
		return failure(remote.Code, remote.Message)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(CodeResponseTimeout, "The computer did not respond in time.")
	}
	return failure(remoteclient.ErrOffline.Code, remoteclient.ErrOffline.Message)
}

// grantFailure reads "<code>: <message>" from a native GrantSource error.
func grantFailure(err error) *Error {
	text := err.Error()
	code, message, found := strings.Cut(text, ": ")
	if !found {
		code, message = text, text
	}
	if !errorCodePattern.MatchString(code) {
		return failure(CodeGrantUnavailable, text)
	}
	return failure(code, message)
}

// transient reports whether a stream may retry after the failure.
func transient(code string) bool {
	switch code {
	case remoteclient.ErrOffline.Code, remoteclient.ErrHostedTLS.Code, remoteclient.CodeSessionExpired,
		CodeResponseTimeout, CodeRequestFailed, CodeGrantUnavailable, CodeStreamEnded, CodeSuspended,
		"access_unconfirmed", "security_snapshot_pending", "hosted_route_unavailable",
		"remote_entitlement_unavailable", "remote_operation_failed", "cloud_unreachable", "rate_limited":
		return true
	default:
		return false
	}
}
