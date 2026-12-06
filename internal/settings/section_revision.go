package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

type sectionRevisionInput struct {
	Section     SectionName `json:"section"`
	Scope       ScopeKind   `json:"scope"`
	WorkspaceID string      `json:"workspace_id,omitempty"`
	ProfileName string      `json:"profile,omitempty"`
	AgentName   string      `json:"agent_name,omitempty"`
	State       any         `json:"state"`
}

func sectionRevision(envelope SectionEnvelope) string {
	state := sectionRevisionState(envelope)
	payload, err := json.Marshal(sectionRevisionInput{
		Section:     envelope.Section,
		Scope:       envelope.Scope,
		WorkspaceID: strings.TrimSpace(envelope.WorkspaceID),
		ProfileName: strings.TrimSpace(envelope.ProfileName),
		AgentName:   strings.TrimSpace(envelope.AgentName),
		State:       state,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func sectionRevisionState(envelope SectionEnvelope) any {
	if state, ok := sectionRevisionCoreState(envelope); ok {
		return state
	}
	return sectionRevisionFeatureState(envelope)
}

func sectionRevisionCoreState(envelope SectionEnvelope) (any, bool) {
	switch envelope.Section {
	case SectionGeneral:
		if envelope.General != nil {
			return envelope.General.Settings, true
		}
		return nil, true
	case SectionPersona:
		if envelope.Persona != nil {
			// Persona owns agent/provider/model/reasoning_effort; defaults.timezone is
			// owned by General and must not invalidate an open Persona editor.
			return struct {
				Agent           string `json:"agent"`
				Provider        string `json:"provider"`
				Model           string `json:"model"`
				ReasoningEffort string `json:"reasoning_effort"`
			}{
				Agent:           envelope.Persona.Config.Agent,
				Provider:        envelope.Persona.Config.Provider,
				Model:           envelope.Persona.Config.Model,
				ReasoningEffort: envelope.Persona.Config.ReasoningEffort,
			}, true
		}
		return nil, true
	case SectionRoles:
		if envelope.Roles != nil {
			return envelope.Roles.Config, true
		}
		return nil, true
	case SectionSkills:
		if envelope.Skills != nil {
			return struct {
				Config   compozyconfig.SkillsConfig `json:"config"`
				Inherits *SkillSourceInheritance    `json:"inherits,omitempty"`
			}{
				Config:   envelope.Skills.Config,
				Inherits: envelope.Skills.Inherits,
			}, true
		}
		return nil, true
	case SectionAutomation:
		if envelope.Automation != nil {
			// Include defaults.timezone inheritance so changing General timezone
			// invalidates an open Automation editor before it can write a stale override.
			return struct {
				Config            AutomationSettings `json:"config"`
				InheritedTimezone string             `json:"inherited_timezone"`
			}{
				Config:            envelope.Automation.Config,
				InheritedTimezone: envelope.Automation.Runtime.InheritedTimezone,
			}, true
		}
		return nil, true
	case SectionWindowManager:
		if envelope.WindowManager != nil {
			return struct {
				Config  compozyconfig.WindowManagerConfig `json:"config"`
				Aliases map[string]string                 `json:"aliases,omitempty"`
			}{
				Config:  envelope.WindowManager.Config,
				Aliases: envelope.WindowManager.Aliases,
			}, true
		}
		return nil, true
	default:
		return nil, false
	}
}

func sectionRevisionFeatureState(envelope SectionEnvelope) any {
	switch envelope.Section {
	case SectionCmdPalette:
		if envelope.CmdPalette != nil {
			return struct {
				FallbackAgentEnabled bool              `json:"fallback_agent_enabled"`
				Personalization      bool              `json:"personalization"`
				Aliases              map[string]string `json:"aliases,omitempty"`
			}{
				FallbackAgentEnabled: envelope.CmdPalette.FallbackAgentEnabled,
				Personalization:      envelope.CmdPalette.Personalization,
				Aliases:              envelope.CmdPalette.Aliases,
			}
		}
	case SectionAttention:
		if envelope.Attention != nil {
			return normalizeAttentionSettings(envelope.Attention.Config)
		}
	case SectionProviderUsage:
		if envelope.ProviderUsage != nil {
			return envelope.ProviderUsage.Config
		}
	case SectionShell:
		if envelope.Shell != nil {
			return struct {
				Config        compozyconfig.ShellConfig `json:"config"`
				ScopeRevision uint64                    `json:"scope_revision"`
			}{
				Config:        envelope.Shell.Config,
				ScopeRevision: envelope.Shell.ScopeRevision,
			}
		}
	case SectionObservability:
		if envelope.Observability != nil {
			return envelope.Observability.Config
		}
	case SectionHooksExtensions:
		if envelope.HooksExtensions != nil {
			return envelope.HooksExtensions.Extensions
		}
	case SectionMarketplace:
		return envelope.Marketplace
	}
	return nil
}

func (s *service) verifySectionExpectedRevision(ctx context.Context, req SectionUpdateRequest) error {
	expected := strings.TrimSpace(req.ExpectedRevision)
	if expected == "" {
		return nil
	}
	current, err := s.GetSection(ctx, req.SectionRequest)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return &StaleRevisionError{
			Section:          req.Section,
			ExpectedRevision: expected,
			CurrentRevision:  current.Revision,
		}
	}
	return nil
}
