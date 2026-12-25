package diagnostics

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os/exec"
	"syscall"
)

// FailureReason identifies a cause without rendering error text from a remote
// host, a browser page, a file path or a credential store.
func FailureReason(err error) string {
	if err == nil {
		return ""
	}
	if reason := standardFailureReason(err); reason != "" {
		return reason
	}
	if code, ok := ItemFromError(err); ok {
		return code.Code
	}
	if reason, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Sprintf("exit_%d", reason.ExitCode())
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "invalid_json"
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "dns"
	}
	if network, ok := errors.AsType[net.Error](err); ok && network.Timeout() {
		return "network_timeout"
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return fmt.Sprintf("errno_%d", errno)
	}
	// Type names carry no message data. Ignore generic formatting wrappers.
	for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(err) {
		err = cause
	}
	return fmt.Sprintf("%T", err)
}

func standardFailureReason(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, fs.ErrNotExist):
		return "not_found"
	case errors.Is(err, fs.ErrExist):
		return "already_exists"
	case errors.Is(err, fs.ErrClosed), errors.Is(err, net.ErrClosed), errors.Is(err, io.ErrClosedPipe):
		return "closed"
	case errors.Is(err, fs.ErrInvalid):
		return "invalid"
	case errors.Is(err, io.EOF):
		return "eof"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	case errors.Is(err, sql.ErrNoRows):
		return "no_rows"
	case errors.Is(err, sql.ErrTxDone):
		return "transaction_closed"
	case errors.Is(err, syscall.ENOSPC):
		return "no_space"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection_reset"
	}
	return ""
}
