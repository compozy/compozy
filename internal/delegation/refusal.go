package delegation

import (
	"errors"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

const (
	missingRecord  = "delegation_not_found"
	invalidRequest = "invalid_request"
	notReady       = "computer_not_ready"
)

type Refusal struct{ Code, Name string }

func (r *Refusal) Error() string { return r.Code }

// Refusals are peer-visible. Storage and transport errors can contain private paths.
func refusal(err error) Answer {
	if r, ok := errors.AsType[*Refusal](err); ok {
		switch r.Code {
		case "agent_unavailable",
			"provider_unavailable",
			"model_unavailable",
			"skill_unavailable",
			"mcp_server_unavailable",
			"project_not_found",
			"not_permitted",
			"local_execution_disabled",
			"setup_requires_full_access":
			return Answer{Refusal: r.Code, Name: r.Name}
		}
	}
	if f, ok := errors.AsType[*worktree.FileError](err); ok {
		switch f.Code {
		case "files_too_large", "file_not_allowed", "file_transfer_failed":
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
		return Answer{Refusal: "not_permitted"}
	case errors.Is(err, errInvalid), errors.Is(err, worktree.ErrRefInvalid):
		return Answer{Refusal: invalidRequest}
	case errors.Is(err, errMissing):
		return Answer{Refusal: "missing_part"}
	case errors.Is(err, errCanceled):
		return Answer{Refusal: "canceled"}
	}
	return Answer{}
}
