package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) GetSettingsProviderAdapters(c *gin.Context) {
	h.getSettingsSection(c, settingspkg.SectionProviderAdapters)
}

func (h *BaseHandlers) UpdateSettingsProviderAdapters(c *gin.Context) {
	req, err := parseUpdateSettingsProviderAdaptersRequest(c)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	h.updateSettingsSection(c, req)
}

func settingsProviderAdaptersSectionResponse(envelope settingspkg.SectionEnvelope) (any, error) {
	if envelope.ProviderAdapters == nil {
		return nil, errors.New("settings provider-adapters section is required")
	}
	return contract.SettingsProviderAdaptersResponse{
		SettingsUserSectionResponseMetaPayload: settingsUserSectionMetaPayload(envelope),
		Config: contract.SettingsProviderAdaptersPayload{
			AutoUpdate: envelope.ProviderAdapters.Config.AutoUpdate,
		},
	}, nil
}

func parseUpdateSettingsProviderAdaptersRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config *struct {
			AutoUpdate *bool `json:"auto_update"`
		} `json:"config"`
		ExpectedRevision string `json:"expected_revision"`
	}
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode provider-adapters settings request: %w", err),
		)
	}
	if body.Config == nil || body.Config.AutoUpdate == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errors.New("provider-adapters.config.auto_update is required"),
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionProviderAdapters)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		ProviderAdapters: &compozyconfig.ProviderAdaptersConfig{AutoUpdate: *body.Config.AutoUpdate},
	}, nil
}
