package core

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/nativeapps"
)

const desktopProbeID = "runtime.native_apps"

func precheckDiagnosticItem(count int) contract.DiagnosticItem {
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "runtime.automation_prechecks",
		Code:          contract.CodeAutomationPrecheckFailed,
		Category:      contract.CategoryTask,
		Title:         "Automation precheck failed",
		Message:       "Review the source and the last error in automation history.",
		Severity:      contract.SeverityWarn,
		DataFreshness: contract.FreshnessLive,
	}, diagnostics.WithEvidence(map[string]any{"failing_prechecks": count}),
		diagnostics.WithSuggestedCommand("compozy automation runs"))
}

func (h *BaseHandlers) registerAlwaysOnDoctorProbes(registry *doctor.Registry, operator bool) error {
	if h.AgentInstances != nil {
		if store, ok := h.AgentInstances.Store.(doctorMoveStore); ok {
			if err := registry.Register(unfinishedMoveProbe(store, operator)); err != nil {
				return err
			}
		}
	}
	if h.NativeApps == nil {
		return nil
	}
	return registry.Register(&doctor.ProbeFunc{
		ProbeID: desktopProbeID, ProbeCategory: contract.CategoryDaemon,
		RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			// The machine report excludes the operator's app list and active sessions.
			status := h.NativeApps.Status(ctx, nativeapps.Scope{})
			return []contract.DiagnosticItem{desktopPermissionItem(&status)}, nil
		},
	})
}

func desktopPermissionItem(status *nativeapps.Status) contract.DiagnosticItem {
	facts := map[string]any{stateKey: status.State, "enabled": status.Enabled, "platform": status.Platform}
	for _, p := range status.Permissions {
		switch p.Name {
		case "accessibility", "screen_recording", "input_monitoring":
			facts[p.Name] = p.Granted
		}
	}
	severity, message := desktopPermissionText(status.State)
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID: desktopProbeID, Code: contract.CodeNativeAppPermission, Category: contract.CategoryDaemon,
		Title: "Desktop app permissions", Message: message, Severity: severity, DataFreshness: contract.FreshnessLive,
	}, diagnostics.WithEvidence(facts), diagnostics.WithSuggestedCommand("compozy native-apps status"))
}

func desktopPermissionText(state string) (string, string) {
	switch state {
	case nativeapps.StateOff:
		return contract.SeverityOK, "Desktop app access is off. You can enable it in Settings."
	case nativeapps.StateReady:
		return contract.SeverityOK, "The desktop app has the required permissions."
	case nativeapps.Active:
		return contract.SeverityOK, "The person is using the computer. Wait before the next action."
	case "permission_missing":
		return contract.SeverityWarn, "Check Accessibility, Screen Recording and Input Monitoring in System Settings."
	case "desktop_app_required":
		return contract.SeverityWarn, "Open the CompozyOS desktop app on this computer."
	case "desktop_app_update_required":
		return contract.SeverityWarn, "Update the CompozyOS desktop app on this computer."
	case "unsupported_platform":
		return contract.SeverityWarn, "Use macOS, Windows or Linux with X11 for desktop apps."
	case "remote_session":
		return contract.SeverityWarn, "Check desktop app permissions in a local session."
	default:
		return contract.SeverityWarn, "The desktop driver stopped. Restart the CompozyOS desktop app."
	}
}

const (
	moveProbeID     = "runtime.agent_moves"
	doctorMoveIDKey = "move_id"
)

// Use the local journal even if the computer cannot connect to the move coordinator.
type doctorMoveStore interface {
	OpenMoves(context.Context) ([]string, error)
	ReadMove(context.Context, string) (*instancemove.Journal, error)
}

func unfinishedMoveProbe(store doctorMoveStore, operator bool) *doctor.ProbeFunc {
	return &doctor.ProbeFunc{
		ProbeID: moveProbeID, ProbeCategory: contract.CategoryDaemon,
		RunFunc: func(ctx context.Context, env *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			if !operator {
				return nil, nil
			}
			ids, err := store.OpenMoves(ctx)
			if err != nil {
				return moveHistoryFailure(), nil
			}
			now := env.Now()
			var items []contract.DiagnosticItem
			for _, id := range ids {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				journal, err := store.ReadMove(ctx, id)
				if errors.Is(err, instancemove.ErrMissing) {
					continue
				}
				// A decode error can contain private fields of the journal.
				if err != nil {
					return moveHistoryFailure(), nil
				}
				if overdueMove(journal, now) {
					items = append(items, unfinishedMoveItem(id, journal.Phase))
				}
			}
			return items, nil
		},
	}
}

func moveHistoryFailure() []contract.DiagnosticItem {
	return []contract.DiagnosticItem{diagnostics.NewItem(diagnostics.ItemSpec{
		ID: moveProbeID, Code: contract.CodeProbeFailed, Category: contract.CategoryDaemon,
		Title: "Cannot read the agent move history.", Message: "Check the daemon logs and run doctor again.",
		Severity: contract.SeverityError, DataFreshness: contract.FreshnessLive,
	})}
}

func overdueMove(j *instancemove.Journal, now time.Time) bool {
	if !now.After(j.Deadline) {
		return false
	}
	// Recovery can finish between OpenMoves and ReadMove.
	switch j.Phase {
	case instancemove.Completed, instancemove.Failed, instancemove.Canceled, instancemove.Superseded:
		return j.CleanupPending
	default:
		return true
	}
}

// The peer supplies the ID on the receiving computer. Only safe IDs belong in a shell command.
var moveCommandID = regexp.MustCompile(`^im_[a-zA-Z0-9_-]{1,125}$`)

func unfinishedMoveItem(id, phase string) contract.DiagnosticItem {
	command := "compozy agent instance move-to-computer status"
	if moveCommandID.MatchString(id) {
		command += " " + id
	} else {
		command += " --help"
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID: moveProbeID + "." + id, Code: contract.CodeAgentMoveUnfinished, Category: contract.CategoryDaemon,
		Title: "Unfinished agent move", Message: "Reconnect both computers and check the move status.",
		Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
	}, diagnostics.WithEvidence(map[string]any{doctorMoveIDKey: id, "phase": phase}),
		diagnostics.WithSuggestedCommand(command))
}
