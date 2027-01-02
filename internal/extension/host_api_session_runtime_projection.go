package extensionpkg

import (
	"strings"
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

const maxHostAPIRuntimeDiagnosticBytes = 2048

func hostAPISessionRuntimePayloadFromInfo(info *session.Info) apicontract.SessionRuntimePayload {
	if info == nil {
		return apicontract.SessionRuntimePayload{}
	}

	payload := apicontract.SessionRuntimePayload{
		Status:            info.RuntimeStatus,
		Transition:        info.RuntimeTransition,
		Failure:           diagnostics.RedactAndBound(info.RuntimeFailure, maxHostAPIRuntimeDiagnosticBytes),
		Selected:          apicontract.PromptRuntimeSelectionPayloadFromSelection(info.SelectedRuntime),
		SelectionRevision: info.RuntimeSelectionRevision,
		ACPSessionID:      strings.TrimSpace(info.ACPSessionID),
	}
	if strings.TrimSpace(info.Provider) != "" {
		requested := info.RequestedRuntime()
		payload.Requested = apicontract.PromptRuntimeSelectionPayloadFromSelection(&requested)
	}
	if hostAPIRuntimeHasEffectiveSelection(info) {
		runtime := info.EffectiveRuntime()
		payload.Effective = &apicontract.RuntimeSelectionPayload{
			Provider:        strings.TrimSpace(runtime.Provider),
			Model:           strings.TrimSpace(runtime.Model),
			ReasoningEffort: apicontract.ReasoningEffort(strings.TrimSpace(runtime.ReasoningEffort)),
			Speed:           runtime.Speed,
			SpeedResolution: speedpkg.CloneResolution(info.SpeedResolution),
		}
	}
	payload.ACPCaps = apicontract.ACPCapsPayloadFromACP(info.ACPCaps, info.ACPCapsKnown)
	return payload
}

func hostAPIRuntimeHasEffectiveSelection(info *session.Info) bool {
	if info == nil || strings.TrimSpace(info.Provider) == "" {
		return false
	}
	switch info.RuntimeStatus {
	case session.RuntimeStatusReady, session.RuntimeStatusReconfiguring, session.RuntimeStatusFailed:
		return true
	case session.RuntimeStatusUnbound:
		return info.RuntimeTransition != session.RuntimeTransitionNone
	default:
		return false
	}
}

func hostAPISessionStatusFromInfo(info *session.Info) hostAPISessionStatus {
	if info == nil {
		return hostAPISessionStatus{}
	}
	return hostAPISessionStatus{
		SessionID:   info.ID,
		Restart:     info.Restart.WithoutPath(),
		Name:        info.Name,
		Agent:       info.AgentName,
		Runtime:     hostAPISessionRuntimePayloadFromInfo(info),
		WorkspaceID: info.WorkspaceID,
		Workspace:   info.Workspace,
		State:       info.State,
		ArchivedAt:  cloneHostAPITime(info.ArchivedAt),
		StopReason:  info.StopReason,
		StopDetail:  info.StopDetail,
		CreatedAt:   info.CreatedAt,
		UpdatedAt:   info.UpdatedAt,
	}
}

// addHostAPISessionRecordStatus copies the fields that explain why a session stopped from its record. It does
// not copy the computer move, because the payload of a move lists the command lines of open processes.
func addHostAPISessionRecordStatus(response *apicontract.SessionStatusResponse, info *session.Info) {
	response.StopReason = info.StopReason
	response.Restart = info.Restart.WithoutPath()
	response.StopDetail = diagnostics.RedactAndBound(info.StopDetail, maxHostAPIRuntimeDiagnosticBytes)
	if info.Failure != nil {
		if failure := info.Failure.Normalize(); !failure.IsZero() {
			response.Failure = &apicontract.SessionFailurePayload{
				Kind:            failure.Kind,
				ReasonCode:      failure.ReasonCode,
				Summary:         diagnostics.RedactAndBound(failure.Summary, maxHostAPIRuntimeDiagnosticBytes),
				CrashBundlePath: diagnostics.RedactAndBound(failure.CrashBundlePath, maxHostAPIRuntimeDiagnosticBytes),
			}
		}
	}
	response.Runtime = new(hostAPISessionRuntimePayloadFromInfo(info))
	response.Supervision = session.CloneSupervisionState(info.Supervision)
	response.CreatedAt = new(info.CreatedAt)
}

func cloneHostAPITime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	return new(value.UTC())
}
