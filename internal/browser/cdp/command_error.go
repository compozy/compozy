package cdp

import (
	"errors"
	"fmt"
)

const invalidParams = -32602

// CommandError excludes Chromium's message because it may contain page data.
type CommandError struct {
	method           string
	code             int
	interceptionGone bool
	inactivePage     bool
}

// ErrInactivePage identifies a refusal before Chromium executes a page command.
var ErrInactivePage = errors.New("the browser page is not active")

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

// IsCanceledFetchReply reports whether Chromium discarded the request before the reply.
func IsCanceledFetchReply(err error) bool {
	cmd, ok := errors.AsType[*CommandError](err)
	return ok && (cmd.method == "Fetch.continueRequest" || cmd.method == "Fetch.failRequest") && cmd.interceptionGone
}
