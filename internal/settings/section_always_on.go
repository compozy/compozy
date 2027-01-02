package settings

import (
	"context"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

type AlwaysOnSection struct {
	Push     compozyconfig.RemotePushConfig
	Config   compozyconfig.AlwaysOnConfig
	Terminal compozyconfig.ToolsTerminalConfig
}

type AlwaysOnPatch struct {
	Notices        *bool
	ReminderDelays *[]string
	QuietHours     *string
	Config         compozyconfig.AlwaysOnOverlay
	Inspection     []compozyconfig.InspectionPattern
}

const inspectionPath = "tools.terminal.inspection"

func alwaysOnValues(c compozyconfig.AlwaysOnConfig) map[string]any {
	return map[string]any{
		"delivery_check":           c.DeliveryCheck,
		"routine_suggestions":      c.RoutineSuggestions,
		"memory_tidy":              c.MemoryTidy,
		"notices_per_day":          c.NoticesPerDay,
		"auto_accept_per_day":      c.AutoAcceptPerDay,
		"check_in_tools":           c.CheckInTools,
		"check_in_max_tool_calls":  c.CheckInMaxToolCalls,
		"check_in_max_write_calls": c.CheckInMaxWriteCalls,
		"check_in_audit_retention": c.CheckInAuditRetention.String(),
		"unattended_turn_limit":    c.UnattendedTurnLimit,
		"rotation_threshold":       c.RotationThreshold,
		"monthly_token_limit":      c.MonthlyTokenLimit,
		"monthly_usd_limit":        c.MonthlyUSDLimit,
		"hold_timeout":             c.HoldTimeout.String(),
		"approval_timeout":         c.ApprovalTimeout.String(),
		"max_proposals":            c.MaxProposals,
		"triage_timeout":           c.TriageTimeout.String(),
		"max_active_instances":     c.MaxActiveInstances,
		"move.max_payload_bytes":   c.Move.MaxPayloadBytes,
		"move.phase_timeout":       c.Move.PhaseTimeout.String(),
		"swarm.enabled":            c.Swarm.Enabled,
		"swarm.max_live_members":   c.Swarm.MaxLiveMembers,
		"repeat_limit":             c.RepeatLimit,
	}
}

func alwaysOnChanges(cfg *compozyconfig.Config, patch *AlwaysOnPatch) (AlwaysOnSection, []string) {
	desired := AlwaysOnSection{Config: cfg.Agents.AlwaysOn, Terminal: cfg.Tools.Terminal, Push: cfg.Remote.Push}
	patch.Config.Apply(&desired.Config)
	var changed []string
	before := alwaysOnValues(cfg.Agents.AlwaysOn)
	for key, v := range alwaysOnValues(desired.Config) {
		if before[key] != v {
			changed = append(changed, "agents.always_on."+key)
		}
	}
	if patch.Inspection != nil && !slices.EqualFunc(cfg.Tools.Terminal.Inspection, patch.Inspection,
		func(a, b compozyconfig.InspectionPattern) bool { return slices.Equal(a.Argv, b.Argv) }) {
		desired.Terminal.Inspection = patch.Inspection
		changed = append(changed, inspectionPath)
	}
	if patch.ReminderDelays != nil && !slices.Equal(*patch.ReminderDelays, desired.Push.ReminderDelays) {
		desired.Push.ReminderDelays = slices.Clone(*patch.ReminderDelays)
		changed = append(changed, "remote.push.reminder_delays")
	}
	if patch.Notices != nil && *patch.Notices != desired.Push.Notices {
		desired.Push.Notices = *patch.Notices
		changed = append(changed, "remote.push.notices")
	}
	if patch.QuietHours != nil && *patch.QuietHours != desired.Push.QuietHours {
		desired.Push.QuietHours = *patch.QuietHours
		changed = append(changed, "remote.push.quiet_hours")
	}
	slices.Sort(changed)
	return desired, changed
}

func (s *service) updateAlwaysOnSection(ctx context.Context, req SectionUpdateRequest) (MutationResult, error) {
	cfg, target, err := s.loadGlobalSectionUpdate(ctx, req.Section, req.Scope, req.WorkspaceID)
	if err != nil {
		return MutationResult{}, err
	}
	if req.AlwaysOn == nil {
		return MutationResult{}, fmt.Errorf("%w: %s", ErrValidation, "Specify the always-on settings.")
	}
	desired, changed := alwaysOnChanges(&cfg, req.AlwaysOn)
	cfg.Agents.AlwaysOn = desired.Config
	if err := cfg.Agents.Validate(); err != nil {
		return MutationResult{}, validationError(err)
	}
	if err := desired.Push.Validate(); err != nil {
		return MutationResult{}, validationError(err)
	}
	if err := desired.Terminal.Validate(); err != nil {
		return MutationResult{}, validationError(err)
	}
	return s.updateConfigSection(ctx, req.Section, changed, target, func(editor *compozyconfig.OverlayEditor) error {
		values := alwaysOnValues(desired.Config)
		values["remote.push.reminder_delays"] = desired.Push.ReminderDelays
		values["remote.push.notices"] = desired.Push.Notices
		values["remote.push.quiet_hours"] = desired.Push.QuietHours
		for _, field := range changed {
			if field == inspectionPath {
				rows := make([]map[string]any, len(desired.Terminal.Inspection))
				for i, p := range desired.Terminal.Inspection {
					rows[i] = map[string]any{"argv": p.Argv}
				}
				if err := editor.SetTable(
					[]string{"tools", "terminal"},
					map[string]any{"inspection": rows},
				); err != nil {
					return err
				}
				continue
			}
			if err := editor.SetValue(
				strings.Split(field, "."),
				values[strings.TrimPrefix(field, "agents.always_on.")],
			); err != nil {
				return err
			}
		}
		return nil
	})
}
