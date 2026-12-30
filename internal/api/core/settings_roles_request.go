package core

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/gin-gonic/gin"
)

func parseUpdateSettingsRolesRequest(c *gin.Context) (settingspkg.SectionUpdateRequest, error) {
	var body struct {
		Config           *contract.SettingsRolesConfigPayload `json:"config"`
		ExpectedRevision string                               `json:"expected_revision"`
	}
	if err := decodeStrictJSONBody(c, &body); err != nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			fmt.Errorf("decode roles settings request: %w", err),
		)
	}
	if body.Config == nil {
		return settingspkg.SectionUpdateRequest{}, NewSettingsValidationError(
			errSettingsRolesConfigRequired,
		)
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionRoles)
	if err != nil {
		return settingspkg.SectionUpdateRequest{}, err
	}
	return settingspkg.SectionUpdateRequest{
		SectionRequest:   req,
		ExpectedRevision: strings.TrimSpace(body.ExpectedRevision),
		Roles: &settingspkg.RolesUpdate{
			AutoTitle:    roleConfigFromSettingsPayload(body.Config.AutoTitle),
			ActionReview: backgroundRoleFromPayload(body.Config.ActionReview),
			Background:   backgroundRoleFromPayload(body.Config.Background),
		},
	}, nil
}
