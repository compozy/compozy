package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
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

func (h *BaseHandlers) registerAlwaysOnDoctorProbes(registry *doctor.Registry) error {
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
