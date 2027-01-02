package delegation

import (
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	missingRecord  = "delegation_not_found"
	invalidRequest = "invalid_request"
	notReady       = "computer_not_ready"
	notPermitted   = "not_permitted"
)

type Refusal struct {
	Code, Name      string
	Computer, State string
}

func NotReady(computer, state string) *Refusal {
	return &Refusal{Code: notReady, Computer: computer, State: state}
}

func CodeTooLargeMessage(detail *worktree.ErrCodeTooLarge) string {
	return commitSizeMessage("The commits", detail) + " Nothing was started."
}

func commitSizeMessage(subject string, detail *worktree.ErrCodeTooLarge) string {
	mb := func(bytes int64) int64 { return 1 + (bytes-1)/(1<<20) }
	return fmt.Sprintf(
		"%s need %d MB and the limit is %d MB (session.move.max_bundle_bytes).",
		subject, mb(detail.Size), mb(detail.Limit),
	)
}

func (r *Refusal) Error() string { return r.Code }

// Refusals are peer-visible. Storage and transport errors can contain private paths.
func refusal(err error) Answer {
	if r, ok := errors.AsType[*Refusal](err); ok {
		switch r.Code {
		case "agent_unavailable",
			"provider_unavailable",
			missingModel,
			"skill_unavailable",
			"mcp_server_unavailable",
			"project_not_found",
			notPermitted,
			"local_execution_disabled",
			"setup_requires_full_access":
			return Answer{Refusal: r.Code, Name: r.Name}
		}
	}
	if f, ok := errors.AsType[*worktree.FileError](err); ok {
		switch f.Code {
		case filesTooLarge, "file_not_allowed", transferFailed, pathConflict:
			return Answer{Refusal: f.Code}
		}
		return Answer{Refusal: invalidRequest}
	}
	switch {
	case errors.Is(err, store.ErrDelegationNotFound):
		return Answer{Refusal: missingRecord}
	case errors.Is(err, session.ErrAutomaticLimit):
		return Answer{Refusal: "automatic_limit_reached"}
	case errors.Is(err, errDenied):
		return Answer{Refusal: notPermitted}
	case errors.Is(err, errInvalid), errors.Is(err, worktree.ErrRefInvalid):
		return Answer{Refusal: invalidRequest}
	case errors.Is(err, errMissing):
		return Answer{Refusal: "missing_part"}
	case errors.Is(err, errCanceled):
		return Answer{Refusal: "canceled"}
	}
	return Answer{}
}
