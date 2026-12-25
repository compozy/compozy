package cdp

import (
	"errors"
	"fmt"
	"os"
)

const (
	sessionNotFound = -32001
	methodNotFound  = -32601
	invalidParams   = -32602
)

// ErrTargetDetached means that one target went away. The connection to the browser stays open.
var ErrTargetDetached = fmt.Errorf("browser target detached: %w", os.ErrClosed)

// ErrTargetCrashed means that the renderer of a target stopped. A new navigation starts another renderer.
var ErrTargetCrashed = errors.New("browser renderer crashed")

// CommandError excludes Chromium's message because it may contain page data.
type CommandError struct {
	method           string
	code             int
	interceptionGone bool
	inactivePage     bool
}

// ErrInactivePage identifies a refusal before Chromium executes a page command.
var ErrInactivePage = errors.New("the browser page is not active")

func commandFailure(r *request, code int, message string) error {
	if code == sessionNotFound && r.session != "" {
		return ErrTargetDetached
	}
	return &CommandError{
		method: r.method, code: code,
		interceptionGone: code == invalidParams && message == "Invalid InterceptionId.",
		inactivePage:     code == -32000 && message == "Not attached to an active page",
	}
}

func (e *CommandError) Is(target error) bool {
	return target == ErrInactivePage && e.inactivePage
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("CDP %s failed with code %d", e.method, e.code)
}

// IsInvalidParams matches the command and protocol code without reading page data.
func IsInvalidParams(err error, method string) bool {
	cmd, ok := errors.AsType[*CommandError](err)
	return ok && cmd.method == method && cmd.code == invalidParams
}

// IsMethodNotFound reports whether the target does not offer the command.
func IsMethodNotFound(err error) bool {
	cmd, ok := errors.AsType[*CommandError](err)
	return ok && cmd.code == methodNotFound
}

// IsCanceledFetchReply reports whether Chromium discarded the request before the reply.
func IsCanceledFetchReply(err error) bool {
	cmd, ok := errors.AsType[*CommandError](err)
	return ok && (cmd.method == "Fetch.continueRequest" || cmd.method == "Fetch.failRequest") && cmd.interceptionGone
}
