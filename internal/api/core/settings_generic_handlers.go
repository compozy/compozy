package core

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/remotehost"

	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/gin-gonic/gin"
)

const settingsExpectedRevisionDeprecationWarning = `299 compozy ` +
	`"omitting expected_revision on settings updates is deprecated and will be removed in v0.10.0; ` +
	`pass revision from GET as expected_revision"`

func (h *BaseHandlers) getSettingsSection(c *gin.Context, section settingspkg.SectionName) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return
	}

	req, err := parseSettingsSectionRequest(c, section)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	if !h.resolveSettingsClientProfile(c, &req) {
		return
	}
	envelope, err := h.Settings.GetSection(c.Request.Context(), req)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	payload, err := SettingsSectionResponseFromEnvelope(envelope)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}

	if settings, ok := payload.(contract.SettingsAlwaysOnResponse); ok {
		// Personal command arguments can contain local data. The phone only edits delivery.
		if principal, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote && principal.Mobile() {
			settings.Config.Inspection = []contract.SettingsInspectionPattern{}
			payload = settings
		}
	}
	if manager, ok := payload.(contract.SettingsWindowManagerResponse); ok {
		projectWindowManagerShortcuts(c, &manager)
		payload = manager
	}
	c.JSON(http.StatusOK, payload)
}

func (h *BaseHandlers) updateSettingsSection(c *gin.Context, req settingspkg.SectionUpdateRequest) {
	result, ok := h.applySettingsSection(c, req, nil)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, SettingsApplyResponseFromResult(&result))
}

func (h *BaseHandlers) applySettingsSection(
	c *gin.Context,
	req settingspkg.SectionUpdateRequest,
	respondTypedError func(*gin.Context, error) bool,
) (settingspkg.ApplyResult, bool) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return settingspkg.ApplyResult{}, false
	}
	result, err := h.Settings.ApplySection(
		h.settingsMutationContext(c),
		req,
	)
	if err != nil {
		if stale, ok := errors.AsType[*settingspkg.StaleRevisionError](err); ok {
			c.JSON(http.StatusConflict, contract.ErrorPayload{
				Code: contract.SettingsErrorCodeStale,
				Error: "Settings changed since you last loaded this section. " +
					"Reload the latest values or reapply your changes.",
				CurrentRevision: stale.CurrentRevision,
			})
			return settingspkg.ApplyResult{}, false
		}
		if respondTypedError != nil && respondTypedError(c, err) {
			return settingspkg.ApplyResult{}, false
		}
		h.respondError(c, StatusForSettingsError(err), err)
		return settingspkg.ApplyResult{}, false
	}
	if strings.TrimSpace(req.ExpectedRevision) == "" {
		c.Writer.Header().Add("Warning", settingsExpectedRevisionDeprecationWarning)
	}
	return result, true
}

func (h *BaseHandlers) updateSettingsSectionEcho(
	c *gin.Context,
	req settingspkg.SectionUpdateRequest,
	respondTypedError func(*gin.Context, error) bool,
) {
	result, ok := h.applySettingsSection(c, req, respondTypedError)
	if !ok {
		return
	}
	envelope, err := h.settingsResultEnvelope(c, req.SectionRequest, &result)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	payload, err := SettingsSectionResponseFromEnvelope(envelope)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (h *BaseHandlers) settingsResultEnvelope(
	c *gin.Context,
	req settingspkg.SectionRequest,
	result *settingspkg.ApplyResult,
) (settingspkg.SectionEnvelope, error) {
	if result.Envelope != nil {
		return *result.Envelope, nil
	}
	return h.Settings.GetSection(c.Request.Context(), req)
}

func (h *BaseHandlers) listSettingsCollection(c *gin.Context, collection settingspkg.CollectionName) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return
	}

	req, err := parseSettingsCollectionRequest(c, collection)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	envelope, err := h.Settings.ListCollection(c.Request.Context(), req)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	payload, err := SettingsCollectionResponseFromEnvelope(envelope)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}

	c.JSON(http.StatusOK, payload)
}

func (h *BaseHandlers) getSettingsCollectionItem(c *gin.Context, collection settingspkg.CollectionName) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return
	}

	req, err := parseSettingsCollectionRequest(c, collection)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	name, err := requiredSettingsPathValue(c.Param("name"), "name")
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	envelope, err := h.Settings.ListCollection(c.Request.Context(), req)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	switch collection {
	case settingspkg.CollectionProviders:
		item, found := findSettingsProvider(envelope.Providers, name)
		if !found {
			notFound := NewSettingsNotFoundError(fmt.Errorf("provider %q not found", name))
			h.respondError(c, StatusForSettingsError(notFound), notFound)
			return
		}
		c.JSON(http.StatusOK, contract.SettingsProviderResponse{Provider: settingsProviderItemPayload(&item)})
	default:
		h.respondError(
			c,
			http.StatusInternalServerError,
			fmt.Errorf("settings item lookup unsupported for %q", collection),
		)
	}
}

func (h *BaseHandlers) putSettingsCollectionItem(c *gin.Context, req settingspkg.CollectionItemPutRequest) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return
	}

	result, err := h.Settings.ApplyCollectionItem(
		h.settingsMutationContext(c),
		req,
	)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	c.JSON(http.StatusOK, SettingsApplyResponseFromResult(&result))
}

func (h *BaseHandlers) deleteSettingsCollectionItem(c *gin.Context, req settingspkg.CollectionItemDeleteRequest) {
	if h.Settings == nil {
		h.respondError(c, http.StatusServiceUnavailable, errSettingsServiceUnavailable)
		return
	}

	result, err := h.Settings.ApplyCollectionDelete(
		h.settingsMutationContext(c),
		req,
	)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}

	c.JSON(http.StatusOK, SettingsApplyResponseFromResult(&result))
}

func (h *BaseHandlers) resolveSettingsClientProfile(c *gin.Context, req *settingspkg.SectionRequest) bool {
	if req.Section != settingspkg.SectionWindowManager {
		return true
	}
	resolved, err := h.resolveProfileReadSelectionWithSelector(c, req.WorkspaceID, c.Query("client_profile"))
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return false
	}
	if resolved.Scope.AllProfiles {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("client_profile must select one profile"))
		return false
	}
	req.ClientProfile = cmdpalette.ScopedProfileLens(
		cmdpalette.ProfileLensID(resolved.Scope.ProfileID), resolved.ProfileName,
	)
	return true
}
