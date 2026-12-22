package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const (
	maxAssignment      = 120
	codeAddInterrupted = "add_interrupted"
)

// shortenAssignment keeps the label usable. A rejected label costs the caller a second copy of the brief.
func shortenAssignment(title string) (string, []string) {
	title = strings.TrimSpace(title)
	runes := []rune(title)
	if len(runes) <= maxAssignment {
		return title, nil
	}
	return strings.TrimSpace(string(runes[:maxAssignment])),
		[]string{fmt.Sprintf("Assignment was shortened to %d characters. The brief is complete.", maxAssignment)}
}

// interruptedAdd names the recovery for an add that can continue. The journal keeps
// the brief and the progress under the original request ID.
func interruptedAdd(ctx context.Context, name string, err error) error {
	code, _ := hostError(err)
	var cause string
	switch {
	case daemonUnavailable(code):
		cause = "The daemon does not accept work yet."
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		code, cause = "add_timeout", fmt.Sprintf("CompozyOS did not finish the add in %s.", addTimeout)
	default:
		return err
	}
	return errors.Join(failure(code, fmt.Sprintf("%s Check ext__swarm__status for %s. "+
		"If it is adding or absent, call ext__swarm__add again with the same request_id. "+
		"If it is add_failed, use a new name and a new request_id.", cause, name), details{fieldName: name}), err)
}
