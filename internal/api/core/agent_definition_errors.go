package core

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const agentListGuidance = `Run "compozy agent list" to see the agents.`

// agentNotFoundError names an agent that no definition provides. Its text tells the client how to see the agents.
type agentNotFoundError struct {
	message string
	cause   error
}

func newAgentNotFoundError(name string) error {
	return &agentNotFoundError{
		message: fmt.Sprintf("Agent %q does not exist. %s", name, agentListGuidance),
		cause:   compozyconfig.ErrAgentDefinitionNotFound,
	}
}

func newWorkspaceAgentNotFoundError(name string, workspaceLabel string) error {
	return &agentNotFoundError{
		message: fmt.Sprintf(
			"Agent %q is not available in workspace %q. %s",
			name, workspaceLabel, agentListGuidance,
		),
		cause: workspacepkg.ErrAgentNotAvailable,
	}
}

func (e *agentNotFoundError) Error() string { return e.message }

func (e *agentNotFoundError) Unwrap() error { return e.cause }

func statusForAgentDefinitionError(err error) int {
	switch {
	case errors.Is(err, compozyconfig.ErrAgentKindImmutable):
		return http.StatusConflict
	case errors.Is(err, compozyconfig.ErrAgentNameReserved), errors.Is(err, compozyconfig.ErrAgentMCPRemoval):
		return http.StatusUnprocessableEntity
	case errors.Is(err, errAgentDefinitionInvalid),
		errors.Is(err, errCreateAgentRequestInvalid),
		errors.Is(err, compozyconfig.ErrInvalidAgentDefinition):
		return http.StatusBadRequest
	case errors.Is(err, errAgentDefinitionConflict),
		errors.Is(err, compozyconfig.ErrAgentDefinitionExists):
		return http.StatusConflict
	case errors.Is(err, compozyconfig.ErrAgentDefinitionNotFound),
		errors.Is(err, workspacepkg.ErrAgentNotAvailable),
		errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, errAgentDefinitionSyncUnavailable):
		return http.StatusServiceUnavailable
	default:
		return StatusForWorkspaceError(err)
	}
}
