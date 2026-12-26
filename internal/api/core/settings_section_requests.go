package core

import (
	"errors"
	"fmt"

	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"

	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/vault"
	"github.com/gin-gonic/gin"
)

func parseSettingsSectionRequest(
	c *gin.Context,
	section settingspkg.SectionName,
) (settingspkg.SectionRequest, error) {
	scope, workspaceID, profileName, err := parseSettingsOwner(c, false)
	if err != nil {
		return settingspkg.SectionRequest{}, err
	}
	agentName := strings.TrimSpace(c.Query("agent_name"))
	if agentName != "" {
		if section != settingspkg.SectionSkills {
			return settingspkg.SectionRequest{}, NewSettingsValidationError(
				errors.New("agent_name is only supported for skills"),
			)
		}
		if err := compozyconfig.ValidateAgentName(agentName); err != nil {
			return settingspkg.SectionRequest{}, NewSettingsValidationError(err)
		}
	}
	return settingspkg.SectionRequest{
		Section:     section,
		Scope:       scope,
		WorkspaceID: workspaceID,
		ProfileName: profileName,
		AgentName:   agentName,
		ClientID:    strings.TrimSpace(c.Query("client_id")),
	}, nil
}

func parseSettingsCollectionRequest(
	c *gin.Context,
	collection settingspkg.CollectionName,
) (settingspkg.CollectionRequest, error) {
	scope, workspaceID, profileName, err := parseSettingsOwner(c, collection == settingspkg.CollectionMCPServers)
	if err != nil {
		return settingspkg.CollectionRequest{}, err
	}
	owner := ""
	cached := false
	if collection == settingspkg.CollectionMCPServers {
		switch c.DefaultQuery("status", "live") {
		case "cached":
			cached = true
		case "live":
		default:
			return settingspkg.CollectionRequest{}, NewSettingsValidationError(
				errors.New("use status=cached or status=live"),
			)
		}
		owner = strings.TrimSpace(c.Query("owner"))
		if err := vault.ValidateMCPOwner(owner); err != nil {
			return settingspkg.CollectionRequest{}, NewSettingsValidationError(err)
		}
	}
	return settingspkg.CollectionRequest{
		Collection:           collection,
		CachedRuntimeStatus:  cached,
		RefreshRuntimeStatus: cached,
		Owner:                owner,
		Scope:                scope,
		WorkspaceID:          workspaceID,
		ProfileName:          profileName,
	}, nil
}

func parseConfigApplyRecordFilter(c *gin.Context) (settingspkg.ApplyRecordFilter, error) {
	limit := 0
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			return settingspkg.ApplyRecordFilter{}, NewSettingsValidationError(
				fmt.Errorf("settings.apply.limit must be a positive integer: %w", err),
			)
		}
		if parsed <= 0 {
			return settingspkg.ApplyRecordFilter{}, NewSettingsValidationError(
				fmt.Errorf("settings.apply.limit must be positive: %d", parsed),
			)
		}
		limit = parsed
	}
	filter := settingspkg.ApplyRecordFilter{
		Actor: strings.TrimSpace(c.Query("actor")),
		Limit: limit,
	}
	rawStatus := strings.TrimSpace(c.Query("status"))
	if rawStatus != "" {
		switch rawStatus {
		case string(lifecycle.StatusPendingApply),
			string(lifecycle.StatusApplied),
			string(lifecycle.StatusBlocked),
			string(lifecycle.StatusFailed):
			filter.Status = lifecycle.Status(rawStatus)
		default:
			return settingspkg.ApplyRecordFilter{}, NewSettingsValidationError(
				fmt.Errorf("settings.apply.status must be one of %q, %q, %q, %q",
					lifecycle.StatusPendingApply,
					lifecycle.StatusApplied,
					lifecycle.StatusBlocked,
					lifecycle.StatusFailed,
				),
			)
		}
	}
	return filter, nil
}

func parseDeleteSettingsCollectionRequest(
	c *gin.Context,
	collection settingspkg.CollectionName,
) (settingspkg.CollectionItemDeleteRequest, error) {
	req, err := parseSettingsCollectionRequest(c, collection)
	if err != nil {
		return settingspkg.CollectionItemDeleteRequest{}, err
	}
	name, err := requiredSettingsPathValue(c.Param("name"), "name")
	if err != nil {
		return settingspkg.CollectionItemDeleteRequest{}, err
	}
	target, err := parseSettingsTarget(c.Query("target"))
	if err != nil {
		return settingspkg.CollectionItemDeleteRequest{}, err
	}
	return settingspkg.CollectionItemDeleteRequest{
		CollectionRequest: req,
		Name:              name,
		Target:            target,
	}, nil
}

func parseUpdateSettingsGeneralRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *settingsGeneralUpdateConfigPayload `json:"config"`
		ExpectedRevision string                              `json:"expected_revision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode general settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(errors.New("general.config is required"))
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionGeneral)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	payload, terminalProvided, err := body.Config.validatedPayload()
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := generalSettingsFromPayload(payload, terminalProvided)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		General:          &config,
	}, nil
}

func parseUpdateSettingsPersonaRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsDefaultsPayload `json:"config"`
		ExpectedRevision string                            `json:"expected_revision"`
	}
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode persona settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(errors.New("persona.config is required"))
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionPersona)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := defaultsConfigFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		Persona:          &config,
	}, nil
}

func parseUpdateSettingsSkillsRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionSkills)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	payload, override, expectedRevision, err := decodeSettingsSkillsUpdate(c.Request.Body, req.Scope)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(err)
	}
	if override != nil {
		return settingspkg.SectionUpdateRequest{
			SectionRequest:       req,
			ExpectedRevision:     expectedRevision,
			SkillSourcesOverride: override,
		}, nil
	}
	if payload == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(errors.New("skills.config is required"))
	}
	config, err := skillsConfigFromPayload(*payload)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	writeScope := compozyconfig.WriteScopeUser
	if req.Scope == settingspkg.ScopeProfile {
		writeScope = compozyconfig.WriteScopeProfile
	}
	if err := config.ValidateForScope(writeScope); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(err)
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: expectedRevision,
		Skills:           &config,
	}, nil
}

func parseUpdateSettingsAutomationRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsAutomationConfigPayload `json:"config"`
		ExpectedRevision string                                    `json:"expected_revision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode automation settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("automation.config is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionAutomation)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := automationSettingsFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		Automation:       &config,
	}, nil
}

// parseUpdateSettingsWindowManagerRequest decodes the scope and preserves the opt-in shortcut merge policy.
func parseUpdateSettingsWindowManagerRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body contract.UpdateSettingsWindowManagerRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode window-manager settings request: %w", err),
		)
	}
	if body.Config == nil && body.Shortcuts == nil && body.GlobalShortcuts == nil && body.Aliases == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("window-manager config, shortcuts, or aliases are required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionWindowManager)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	var config *compozyconfig.WindowManagerConfig
	if body.Config != nil {
		parsed, parseErr := windowManagerConfigFromPayload(*body.Config)
		if parseErr != nil {
			return settingspkg.SectionUpdateRequest{}, parseErr
		}
		config = &parsed
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:                 req,
		ExpectedRevision:               strings.TrimSpace(body.ExpectedRevision),
		WindowManager:                  config,
		WindowManagerPreserveShortcuts: body.PreserveShortcuts,
		WindowManagerPlainShortcuts:    c.GetHeader("Accept") != layoutShortcutMediaType,
		WindowManagerShortcuts:         body.Shortcuts,
		WindowManagerGlobalShortcuts:   body.GlobalShortcuts,
		WindowManagerAliases:           body.Aliases,
		Overwrite:                      body.Overwrite,
	}, nil
}

func parseUpdateSettingsCmdPaletteRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body contract.UpdateSettingsCmdPaletteRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode cmd-palette settings request: %w", err),
		)
	}
	if body.FallbackAgentEnabled == nil && body.Personalization == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("cmd-palette fallback_agent_enabled or personalization is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionCmdPalette)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		CmdPalette: &settingspkg.CmdPaletteUpdate{
			FallbackAgentEnabled: body.FallbackAgentEnabled,
			Personalization:      body.Personalization,
		},
	}, nil
}

func parseUpdateSettingsAttentionRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.UpdateSettingsAttentionPayload `json:"config"`
		ExpectedRevision string                                   `json:"expected_revision"`
	}
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode attention settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("attention.config is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionAttention)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := attentionConfigFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:                 req,
		ExpectedRevision:               strings.TrimSpace(body.ExpectedRevision),
		Attention:                      &config,
		ReplaceAttentionWorkspaceMutes: body.Config.MutedWorkspaces != nil,
	}, nil
}

func parseUpdateSettingsShellRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsShellPayload `json:"config"`
		ExpectedRevision string                         `json:"expected_revision"`
	}
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode shell settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("shell.config is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionShell)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := shellConfigFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		Shell:            &config,
	}, nil
}

func parseUpdateSettingsObservabilityRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsObservabilityConfigPayload `json:"config"`
		ExpectedRevision string                                       `json:"expected_revision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode observability settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("observability.config is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionObservability)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := observabilityConfigFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		Observability:    &config,
	}, nil
}

func parseUpdateSettingsHooksExtensionsRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsExtensionsConfigPayload `json:"config"`
		ExpectedRevision string                                    `json:"expected_revision"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode hooks-extensions settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("hooks-extensions.config is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionHooksExtensions)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	config, err := extensionsConfigFromPayload(*body.Config)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		HooksExtensions:  &config,
	}, nil
}
