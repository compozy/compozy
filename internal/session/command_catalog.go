package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	commandpkg "github.com/compozy/compozy/internal/command"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// CommandCatalog returns the authoritative slash command projection for a session.
func (m *Manager) CommandCatalog(ctx context.Context, id string) (commandpkg.Catalog, error) {
	if m == nil {
		return commandpkg.Catalog{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return commandpkg.Catalog{}, errors.New("session: command catalog context is required")
	}
	info, agent, prompting, err := m.commandCatalogTarget(ctx, id)
	if err != nil {
		return commandpkg.Catalog{}, err
	}
	if m.commandService != nil {
		catalog, err := m.commandService.Catalog(ctx, info, agent)
		if err != nil {
			return commandpkg.Catalog{}, fmt.Errorf("session: build command catalog for %q: %w", info.ID, err)
		}
		return applySideCommandAvailability(
			applyWorktreeCommandAvailability(catalog, info, prompting),
			info,
		), nil
	}
	catalog, err := commandCatalogWithoutSkills(info)
	if err != nil {
		return commandpkg.Catalog{}, err
	}
	return applySideCommandAvailability(
		applyWorktreeCommandAvailability(catalog, info, prompting),
		info,
	), nil
}

// commandCatalogTarget gathers only the session fields needed for command projection,
// avoiding full Status overlays (pins, annotations, moves, MCP authority, ACPCaps clones).
func (m *Manager) commandCatalogTarget(
	ctx context.Context, id string,
) (*Info, compozyconfig.AgentDef, bool, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, compozyconfig.AgentDef{}, false, errors.New("session: session id is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, compozyconfig.AgentDef{}, false, fmt.Errorf("session: status canceled: %w", err)
	}
	if s, ok := m.Get(target); ok && s != nil {
		s.mu.RLock()
		info := &Info{
			ID:                 s.ID,
			ProfileID:          s.ProfileID,
			AgentName:          s.AgentName,
			WorkspaceID:        s.WorkspaceID,
			Workspace:          s.Workspace,
			Type:               normalizeSessionType(s.Type),
			Lineage:            store.NormalizeSessionLineage(s.ID, s.Lineage),
			State:              s.State,
			AdvertisedCommands: store.CloneSessionAdvertisedCommands(s.AdvertisedCommands),
		}
		agent := compozyconfig.CloneAgentDef(s.agentDef)
		if agent.Name == "" {
			agent.Name = s.AgentName
		}
		prompting := s.isPromptingLocked()
		s.mu.RUnlock()
		m.projectPendingSessionStart(info)
		return info, agent, prompting, nil
	}
	info, err := m.StoredStatus(ctx, target)
	if err != nil {
		return nil, compozyconfig.AgentDef{}, false, err
	}
	return info, compozyconfig.AgentDef{}, false, nil
}

// SessionCommandStateFingerprint returns a fast, allocation-free token covering live
// session fields that can affect CommandCatalog (state, prompting, advertised commands).
func (m *Manager) SessionCommandStateFingerprint(id string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	target := strings.TrimSpace(id)
	if target == "" {
		return 0, false
	}
	s, ok := m.Get(target)
	if !ok || s == nil {
		return 0, false
	}
	s.mu.RLock()
	gen := s.advertisedCommandsGen
	state := s.State
	prompting := s.isPromptingLocked()
	cmdLen := uint64(len(s.AdvertisedCommands))
	s.mu.RUnlock()
	if run := m.sessionStartRun(target); run != nil &&
		(state == StateActive || (state == StateStopped && !run.activationCommitted.Load())) {
		state = StateStarting
	}
	var stateCode uint64
	switch state {
	case StateActive:
		stateCode = 1
	case StateStarting:
		stateCode = 2
	case StateStopping:
		stateCode = 3
	case StateStopped:
		stateCode = 4
	}
	var promptBit uint64
	if prompting {
		promptBit = 1
	}
	return (gen << 16) ^ (cmdLen << 4) ^ (stateCode << 1) ^ promptBit ^ 1, true
}

func applyWorktreeCommandAvailability(
	catalog commandpkg.Catalog,
	info *Info,
	prompting bool,
) commandpkg.Catalog {
	switch {
	case info == nil || info.State != StateActive:
		return commandpkg.SetBuiltinAvailability(
			catalog,
			"worktree",
			false,
			"Start or resume the session before forking it.",
		)
	case prompting:
		return commandpkg.SetBuiltinAvailability(
			catalog,
			"worktree",
			false,
			"Wait for the current turn to finish.",
		)
	default:
		return commandpkg.SetBuiltinAvailability(catalog, "worktree", true, "")
	}
}

func commandCatalogWithoutSkills(info *Info) (commandpkg.Catalog, error) {
	agents := make([]commandpkg.AgentSpec, 0)
	if info != nil {
		agents = make([]commandpkg.AgentSpec, 0, len(info.AdvertisedCommands))
		for _, advertised := range info.AdvertisedCommands {
			hint := ""
			if advertised.Input != nil {
				hint = strings.TrimSpace(advertised.Input.Hint)
			}
			agents = append(agents, commandpkg.AgentSpec{
				Name:        advertised.Name,
				Description: advertised.Description,
				InputHint:   hint,
				SourceID:    info.AgentName,
			})
		}
	}
	return commandpkg.BuildCatalog(commandpkg.DefaultBuiltins(), agents, nil)
}

func (m *Manager) expandPromptSkillInvocations(
	ctx context.Context,
	session *Session,
	message string,
) (string, error) {
	if m.commandService == nil || session == nil {
		return message, nil
	}
	invocations := session.CurrentSkillInvocations()
	if len(invocations) == 0 {
		return message, nil
	}
	info := session.Info()
	agent := session.AgentDefinition()
	expanded, err := m.commandService.Expand(ctx, info, agent, invocations, message)
	if err != nil {
		return "", fmt.Errorf("session: expand invoked skills: %w", err)
	}
	return expanded, nil
}
