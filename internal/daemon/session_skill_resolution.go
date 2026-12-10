package daemon

import (
	"errors"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type sessionAgentProjection[T any] struct {
	agent                 compozyconfig.AgentDef
	hasConcreteDefinition bool
	workspace             *workspacepkg.ResolvedWorkspace
	agentResolver         func() session.AgentResolver
	byName                func(string) (T, error)
	byDefinition          func(compozyconfig.AgentDef) (T, error)
}

// sessionAgentLookup reports how the daemon agent catalog answered for one session agent.
type sessionAgentLookup int

const (
	// sessionAgentCatalogPending means the lazy agent catalog is not available yet.
	sessionAgentCatalogPending sessionAgentLookup = iota
	// sessionAgentUnpublished means the catalog is available and no longer publishes the agent.
	sessionAgentUnpublished
	// sessionAgentPublished means the catalog returned a current agent definition.
	sessionAgentPublished
)

func (request sessionAgentProjection[T]) resolve() (T, error) {
	if request.hasConcreteDefinition && strings.TrimSpace(request.agent.SourcePath) == "" {
		return request.byDefinition(request.agent)
	}

	projection, err := request.byName(request.agent.Name)
	if err == nil {
		return projection, nil
	}
	if !errors.Is(err, skillspkg.ErrAgentNotFound) {
		return projection, err
	}

	resolved, lookup, resolveErr := resolveSessionAgentDefinition(
		request.agent.Name,
		request.workspace,
		request.agentResolver,
	)
	if resolveErr != nil {
		return projection, resolveErr
	}
	switch lookup {
	case sessionAgentPublished:
		return request.byDefinition(resolved)
	case sessionAgentUnpublished:
		// A live session keeps the definition it started with after its extension or authored
		// file stops publishing the agent. Project from that snapshot so the session stays usable.
		if request.hasConcreteDefinition {
			return request.byDefinition(request.agent)
		}
		return projection, err
	default:
		return projection, err
	}
}

func resolveSessionAgentDefinition(
	agentName string,
	workspace *workspacepkg.ResolvedWorkspace,
	agentResolver func() session.AgentResolver,
) (compozyconfig.AgentDef, sessionAgentLookup, error) {
	if agentResolver == nil || strings.TrimSpace(agentName) == "" {
		return compozyconfig.AgentDef{}, sessionAgentCatalogPending, nil
	}
	resolver := agentResolver()
	if resolver == nil {
		return compozyconfig.AgentDef{}, sessionAgentCatalogPending, nil
	}
	resolved, err := resolver.ResolveAgent(agentName, workspace)
	if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		return compozyconfig.AgentDef{}, sessionAgentUnpublished, nil
	}
	if err != nil {
		return compozyconfig.AgentDef{}, sessionAgentCatalogPending, fmt.Errorf(
			"daemon: resolve session agent %q: %w", agentName, err,
		)
	}
	return resolved, sessionAgentPublished, nil
}
