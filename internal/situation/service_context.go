package situation

import (
	"context"

	"errors"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/session"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ContextForStartup assembles the bounded context available before the agent driver starts.
func (s *Service) ContextForStartup(
	ctx context.Context,
	startup session.StartupPromptContext,
	agent compozyconfig.AgentDef,
	resolvedWorkspace *workspacepkg.ResolvedWorkspace,
) (contract.AgentContextPayload, error) {
	if s == nil {
		return contract.AgentContextPayload{}, nil
	}
	if err := checkContext(ctx); err != nil {
		return contract.AgentContextPayload{}, err
	}

	workspaceSnapshot, err := s.resolveWorkspace(
		ctx,
		startup.ProfileID,
		startup.WorkspaceID,
		startup.Workspace,
		resolvedWorkspace,
	)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	agentName := firstTrimmed(startup.AgentName, agent.Name)
	resolvedAgent, agentDef, err := s.resolveAgent(agentName, startup.Provider, agent, workspaceSnapshot)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	workspaceSection := workspacePayload(workspaceSnapshot, startup.WorkspaceID, startup.Workspace)
	capabilities, err := s.capabilitiesSection(ctx, workspaceSnapshot, agentDef)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}
	limits, err := s.limits(ctx, &session.Info{
		ID: strings.TrimSpace(startup.SessionID), Type: startup.SessionType, Lineage: startup.Lineage,
	}, workspaceSnapshot)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	payload := contract.AgentContextPayload{
		Self: contract.AgentIdentityPayload{
			SessionID: strings.TrimSpace(startup.SessionID),
			AgentName: agentName,
			Provider:  firstTrimmed(startup.Provider, resolvedAgent.Provider, agent.Provider),
			Model:     firstTrimmed(startup.Model, resolvedAgent.Model, agent.Model),
		},
		Workspace:    workspaceSection,
		Session:      startupSessionPayload(startup),
		Capabilities: capabilities,
		Limits:       limits,
		Provenance:   s.provenance(),
		Clock:        s.clock(),
	}

	if s.creator != nil && startup.StartedBy.Kind != "" {
		payload.Session.StartedBy = s.creator(
			ctx,
			&session.Info{
				ID:          startup.SessionID,
				ProfileID:   startup.ProfileID,
				WorkspaceID: startup.WorkspaceID,
				AgentName:   agentName,
				StartedBy:   startup.StartedBy,
			},
		)
	}
	normalized := contract.NormalizeAgentContextPayload(&payload)
	return normalized, nil
}

// ContextForSession assembles the bounded context for an active session.
func (s *Service) ContextForSession(
	ctx context.Context,
	info *session.Info,
) (contract.AgentContextPayload, error) {
	if s == nil {
		return contract.AgentContextPayload{}, nil
	}
	if info == nil {
		return contract.AgentContextPayload{}, errors.New("situation: session info is required")
	}
	if err := checkContext(ctx); err != nil {
		return contract.AgentContextPayload{}, err
	}

	workspaceSnapshot, err := s.resolveWorkspace(ctx, info.ProfileID, info.WorkspaceID, info.Workspace, nil)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}
	resolvedAgent, agentDef, err := s.resolveAgent(
		info.AgentName,
		info.Provider,
		compozyconfig.AgentDef{},
		workspaceSnapshot,
	)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	workspaceSection := workspacePayload(workspaceSnapshot, info.WorkspaceID, info.Workspace)
	soulSection, err := s.soulPayload(ctx, info)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}
	capabilities, err := s.capabilitiesSection(ctx, workspaceSnapshot, agentDef)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}
	limits, err := s.limits(ctx, info, workspaceSnapshot)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	payload := contract.AgentContextPayload{
		Self: contract.AgentIdentityPayload{
			SessionID: strings.TrimSpace(info.ID),
			AgentName: strings.TrimSpace(info.AgentName),
			Provider:  firstTrimmed(info.Provider, resolvedAgent.Provider, agentDef.Provider),
			Model:     firstTrimmed(info.Model, resolvedAgent.Model, agentDef.Model),
		},
		Workspace:    workspaceSection,
		Session:      sessionPayload(info, s.spawnMaxChildren),
		Soul:         soulSection,
		Capabilities: capabilities,
		Limits:       limits,
		Provenance:   s.provenance(),
		Clock:        s.clock(),
	}

	payload.LoopExecution, payload.ActiveExecutionLeases, err = s.loopExecutionContext(
		ctx, info.ProfileID, info.ID,
	)
	if err != nil {
		return contract.AgentContextPayload{}, err
	}

	if s.creator != nil && info.StartedBy.Kind != "" {
		payload.Session.StartedBy = s.creator(ctx, info)
	}
	normalized := contract.NormalizeAgentContextPayload(&payload)
	return normalized, nil
}

// CapabilitiesForSession resolves live capabilities without unrelated execution, soul, or spawn-budget reads.
func (s *Service) CapabilitiesForSession(
	ctx context.Context,
	info *session.Info,
) (contract.AgentCapabilitySectionPayload, error) {
	if s == nil {
		return contract.AgentCapabilitySectionPayload{}, nil
	}
	if info == nil {
		return contract.AgentCapabilitySectionPayload{}, errors.New("situation: session info is required")
	}
	if err := checkContext(ctx); err != nil {
		return contract.AgentCapabilitySectionPayload{}, err
	}
	workspaceSnapshot, err := s.resolveWorkspace(ctx, info.ProfileID, info.WorkspaceID, info.Workspace, nil)
	if err != nil {
		return contract.AgentCapabilitySectionPayload{}, err
	}
	_, agentDef, err := s.resolveAgent(info.AgentName, info.Provider, compozyconfig.AgentDef{}, workspaceSnapshot)
	if err != nil {
		return contract.AgentCapabilitySectionPayload{}, err
	}
	return s.capabilitiesSection(ctx, workspaceSnapshot, agentDef)
}

// PromptStartupSection renders the startup prompt section with full startup metadata.
func (s *Service) PromptStartupSection(
	ctx context.Context,
	startup session.StartupPromptContext,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	payload, err := s.ContextForStartup(ctx, startup, agent, workspace)
	if err != nil {
		return "", err
	}
	sections, err := renderSections(&payload)
	if err != nil {
		return "", err
	}
	sections, err = s.appendSubagentSection(ctx, sections, startup.WorkspaceID, startup.SessionID, startup.Lineage)
	if err != nil {
		return "", err
	}
	return renderPromptFromSections(sections)
}

// Augment prefixes a live prompt with fresh situation context.
func (s *Service) Augment(
	ctx context.Context,
	sess *session.Session,
	message string,
) (string, error) {
	if s == nil || sess == nil {
		return message, nil
	}
	info := sess.Info()
	payload, err := s.ContextForSession(ctx, info)
	if err != nil {
		return "", err
	}
	sections, err := renderSections(&payload)
	if err != nil {
		return "", err
	}
	var boundary int64
	if s.compactionBoundary != nil {
		cleared, err := s.compactionBoundary(ctx, info.ID)
		if err != nil {
			return "", err
		}
		if cleared != nil {
			boundary = *cleared
		}
	}
	var observation ContextObservation
	if s.contextUsage != nil {
		observation, err = s.contextUsage(ctx, info)
		if err != nil {
			return "", err
		}
	}
	var compacted, reminder bool
	sections, compacted, reminder = s.promptSections.compact(info, sections, boundary, observation)
	sections, err = s.appendSubagentSection(ctx, sections, info.WorkspaceID, info.ID, info.Lineage)
	if err != nil {
		return "", err
	}
	rendered, err := renderPromptFromSections(sections)
	if err != nil {
		return "", err
	}
	if reminder {
		rendered = "<compozy-context-reminder>Context is nearing capacity. " +
			"Preserve durable facts, current work, and the next concrete step in memory or files " +
			"before provider compaction.</compozy-context-reminder>\n\n" + rendered
	}
	if compacted {
		rendered = "<compozy-context-notice>Provider compaction completed. " +
			"Continue the current task using durable facts and the full situation sections below." +
			"</compozy-context-notice>\n\n" + rendered
	}
	if strings.TrimSpace(rendered) == "" {
		return message, nil
	}
	if strings.TrimSpace(message) == "" {
		return rendered, nil
	}
	return rendered + "\n\n" + message, nil
}
