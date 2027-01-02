package core

import (
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

func allowAlwaysOnSettings(c *gin.Context) bool {
	if projectOperator(c) {
		return true
	}
	c.JSON(http.StatusForbidden, contract.ErrorPayload{
		Code: personOnlyErrorCode, Error: "Only the operator can access always-on settings.",
	})
	return false
}

func (h *BaseHandlers) GetSettingsAlwaysOn(c *gin.Context) {
	if allowAlwaysOnSettings(c) {
		h.getSettingsSection(c, settingspkg.SectionAlwaysOn)
	}
}

func (h *BaseHandlers) UpdateSettingsAlwaysOn(c *gin.Context) {
	if !allowAlwaysOnSettings(c) {
		return
	}
	var body contract.UpdateSettingsAlwaysOnRequest
	if err := decodeStrictJSONBody(c, &body); err != nil {
		h.respondError(c, http.StatusBadRequest, NewSettingsValidationError(err))
		return
	}
	req, err := parseSettingsSectionRequest(c, settingspkg.SectionAlwaysOn)
	if err != nil {
		h.respondError(c, StatusForSettingsError(err), err)
		return
	}
	patch, err := alwaysOnPatch(body.Config)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	h.updateSettingsSection(c, settingspkg.SectionUpdateRequest{
		SectionRequest: req, ExpectedRevision: strings.TrimSpace(body.ExpectedRevision), AlwaysOn: patch,
	})
}

func alwaysOnPatch(p contract.SettingsAlwaysOnPatch) (*settingspkg.AlwaysOnPatch, error) {
	if p == (contract.SettingsAlwaysOnPatch{}) {
		return nil, NewSettingsValidationError(responseMessageError("Specify at least one always-on setting."))
	}
	patch := &settingspkg.AlwaysOnPatch{Config: compozyconfig.AlwaysOnOverlay{
		MonthlyTokenLimit:    p.MonthlyTokenLimit,
		MonthlyUSDLimit:      p.MonthlyUSDLimit,
		DeliveryCheck:        p.DeliveryCheck,
		RoutineSuggestions:   p.RoutineSuggestions,
		MemoryTidy:           p.MemoryTidy,
		NoticesPerDay:        p.NoticesPerDay,
		AutoAcceptPerDay:     p.AutoAcceptPerDay,
		CheckInTools:         p.CheckInTools,
		CheckInMaxToolCalls:  p.CheckInMaxToolCalls,
		CheckInMaxWriteCalls: p.CheckInMaxWriteCalls,
		UnattendedTurnLimit:  p.UnattendedTurnLimit,
		RotationThreshold:    p.RotationThreshold,
		MaxProposals:         p.MaxProposals,
		MaxActiveInstances:   p.MaxActiveInstances,
		RepeatLimit:          p.RepeatLimit,
		Move:                 compozyconfig.AlwaysOnMoveOverlay{MaxPayloadBytes: p.MoveMaxPayloadBytes},
		Swarm: compozyconfig.AlwaysOnSwarmOverlay{
			Enabled:        p.SwarmEnabled,
			MaxLiveMembers: p.SwarmMaxLiveMembers,
		},
	}}
	for _, field := range []struct {
		raw  *string
		path string
		dst  **time.Duration
	}{
		{p.CheckInAuditRetention, "agents.always_on.check_in_audit_retention", &patch.Config.CheckInAuditRetention},
		{p.MovePhaseTimeout, "agents.always_on.move.phase_timeout", &patch.Config.Move.PhaseTimeout},
		{p.HoldTimeout, "agents.always_on.hold_timeout", &patch.Config.HoldTimeout},
		{p.ApprovalTimeout, "agents.always_on.approval_timeout", &patch.Config.ApprovalTimeout},
		{p.TriageTimeout, "agents.always_on.triage_timeout", &patch.Config.TriageTimeout},
	} {
		if field.raw == nil {
			continue
		}
		value, err := parseOptionalDuration(*field.raw, field.path)
		if err != nil {
			return nil, err
		}
		*field.dst = &value
	}
	patch.Notices = p.Notices
	patch.ReminderDelays, patch.QuietHours = p.ReminderDelays, p.QuietHours
	if p.Inspection != nil {
		patch.Inspection = make([]compozyconfig.InspectionPattern, len(*p.Inspection))
		for i, item := range *p.Inspection {
			patch.Inspection[i] = compozyconfig.InspectionPattern{Argv: item.Argv}
		}
	}
	return patch, nil
}

func settingsAlwaysOnResponse(envelope settingspkg.SectionEnvelope) (any, error) {
	if envelope.AlwaysOn == nil {
		return nil, responseMessageError("The always-on settings section is missing.")
	}
	c := envelope.AlwaysOn.Config
	patterns := make([]contract.SettingsInspectionPattern, len(envelope.AlwaysOn.Terminal.Inspection))
	for i, item := range envelope.AlwaysOn.Terminal.Inspection {
		patterns[i] = contract.SettingsInspectionPattern{Argv: item.Argv}
	}
	return contract.SettingsAlwaysOnResponse{
		SettingsUserSectionResponseMetaPayload: settingsUserSectionMetaPayload(envelope),
		Config: contract.SettingsAlwaysOnConfigPayload{
			Notices:               envelope.AlwaysOn.Push.Notices,
			PushEnabled:           envelope.AlwaysOn.Push.Enabled,
			ReminderDelays:        append([]string{}, envelope.AlwaysOn.Push.ReminderDelays...),
			QuietHours:            envelope.AlwaysOn.Push.QuietHours,
			InspectionBuiltins:    terminal.InspectionBuiltins(),
			MonthlyTokenLimit:     c.MonthlyTokenLimit,
			MonthlyUSDLimit:       c.MonthlyUSDLimit,
			DeliveryCheck:         c.DeliveryCheck,
			RoutineSuggestions:    c.RoutineSuggestions,
			MemoryTidy:            c.MemoryTidy,
			NoticesPerDay:         c.NoticesPerDay,
			AutoAcceptPerDay:      c.AutoAcceptPerDay,
			CheckInTools:          c.CheckInTools,
			CheckInMaxToolCalls:   c.CheckInMaxToolCalls,
			CheckInMaxWriteCalls:  c.CheckInMaxWriteCalls,
			CheckInAuditRetention: c.CheckInAuditRetention.String(),
			UnattendedTurnLimit:   c.UnattendedTurnLimit,
			RotationThreshold:     c.RotationThreshold,
			HoldTimeout:           c.HoldTimeout.String(),
			ApprovalTimeout:       c.ApprovalTimeout.String(),
			MaxProposals:          c.MaxProposals,
			TriageTimeout:         c.TriageTimeout.String(),
			MaxActiveInstances:    c.MaxActiveInstances,
			RepeatLimit:           c.RepeatLimit,
			MoveMaxPayloadBytes:   c.Move.MaxPayloadBytes,
			MovePhaseTimeout:      c.Move.PhaseTimeout.String(),
			SwarmEnabled:          c.Swarm.Enabled, SwarmMaxLiveMembers: c.Swarm.MaxLiveMembers,
			Inspection: patterns,
		},
	}, nil
}
