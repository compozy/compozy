package cli

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func renderSessionExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	if badge, ok := errors.AsType[*session.InvalidBadgeFilterError](err); ok && badge.Error() == err.Error() {
		return humanLabel(humanErrorPrefix) + fmt.Sprintf(
			humanLabel("unknown session badge %q (valid: %s)"), badge.Badge, badge.Valid,
		), true
	}
	if label, ok := errors.AsType[*store.LabelError](err); ok && label.Error() == err.Error() {
		return humanLabel(humanErrorPrefix) + label.Code + ": " + humanLabel(label.Message), true
	}
	if state, ok := errors.AsType[*session.InvalidWaitStateError](err); ok && state.Error() == err.Error() {
		return humanLabel(humanErrorPrefix) + fmt.Sprintf(
			humanLabel("unknown session state %q (valid: %s)"), state.State, state.Valid,
		), true
	}
	api, ok := errors.AsType[*daemonAPIError](err)
	if !ok || api.Error() != err.Error() {
		return "", false
	}
	code := api.payload.Code
	if strings.HasPrefix(code, sessionLabelCodePrefix) {
		return humanLabel(humanErrorPrefix) + code + ": " + humanLabel(api.payload.Error), true
	}
	switch code {
	case "session_branch_unavailable", "forge_unavailable":
		message := OutputHuman.domainLabel("session_pr.", api.payload.Error)
		if message == api.payload.Error {
			return "", false
		}
		return humanLabel(humanErrorPrefix) + message, true
	case "session_not_side", "session_side_family_changed", "checkpoint_cursor_stale", "session_archived",
		"session_moved", "session_not_found", "invalid_cursor", "remote_scope_required":
	default:
		if !strings.HasPrefix(code, "rewind_") {
			return "", false
		}
	}
	message, found := portugueseOutput()[api.payload.Error]
	if !found {
		return "", false
	}
	if code == "rewind_recovery_incomplete" || code == "rewind_plan_changed" {
		message += checkpointRecoveryHint(
			api.payload.Details["recovery_checkout_root"], api.payload.Details["recovery_token"], OutputHuman,
		)
	}
	return humanLabel(humanErrorPrefix) + message, true
}

func sessionBundle(info *SessionRecord, now func() time.Time) outputBundle {
	return outputBundle{
		jsonValue: info,
		human:     func() (string, error) { return renderSessionHuman(info, now) },
		toon:      func() (string, error) { return renderSessionToon(info) },
	}
}

func renderSessionHuman(info *SessionRecord, now func() time.Time) (string, error) {
	items := []keyValue{
		{Label: "ID", Value: stringOrDash(info.ID)},
		{Label: sessionNameValue, Value: stringOrDash(info.Name)},
		{Label: sessionAgentValue, Value: stringOrDash(info.AgentName)},
		{Label: sessionProviderValue, Value: stringOrDash(sessionRuntimeProvider(info))},
		{Label: "Speed", Value: stringOrDash(humanLabel(sessionRuntimeSpeed(info)))},
		{Label: "Speed Outcome", Value: sessionSpeedOutcome(info, OutputHuman)},
		{Label: sessionWorkspaceValue, Value: stringOrDash(displaySessionWorkspace(info))},
	}
	items = append(items, sessionDerivationLines(info)...)
	base := renderHumanSection(sessionSessionValue, append(items, []keyValue{
		{Label: sessionStateValue, Value: stringOrDash(humanSessionState(string(info.State)))},
		{Label: sessionBadgeValue, Value: stringOrDash(humanSessionState(string(info.Badge)))},
		{Label: "Attached To", Value: stringOrDash(info.AttachedTo)},
		{Label: "Attach Expires", Value: stringOrDash(humanTimePtr(info.AttachExpiresAt))},
		{Label: sessionStopReason, Value: stringOrDash(humanLabel(string(info.StopReason)))},
		{Label: "Stop Detail", Value: stringOrDash(info.StopDetail)},
		{Label: "Failure Kind", Value: stringOrDash(humanLabel(sessionFailureKind(info)))},
		{Label: "Failure Summary", Value: stringOrDash(sessionFailureSummary(info))},
		{Label: "Crash Bundle", Value: stringOrDash(sessionCrashBundlePath(info))},
		{Label: "ACP Session", Value: stringOrDash(info.Runtime.ACPSessionID)},
		{Label: sessionCreatedValue, Value: stringOrDash(humanTime(info.CreatedAt))},
		{Label: sessionUpdatedValue, Value: stringOrDash(humanTime(info.UpdatedAt))},
		{Label: "Age", Value: stringOrDash(formatAge(now, info.CreatedAt))},
	}...))
	blocks := []string{base}
	if move := info.ComputerMove; move != nil && move.Role == "source" &&
		(move.Phase == movePhaseMoved || move.Phase == "committed") {
		blocks = append(blocks, fmt.Sprintf(humanLabel("Moved to %s (%s) on %s"),
			cmp.Or(move.Target.ComputerName, move.Target.ComputerID), move.Target.SessionID,
			move.UpdatedAt.Local().Format(humanLabel("2006-01-02 15:04"))))
	}
	blocks = append(blocks, sessionReplyWatchesHuman(info.ReplyWatches))
	blocks = appendSessionCapsBlock(blocks, info)
	return renderHumanBlocks(blocks...), nil
}

func appendSessionCapsBlock(blocks []string, info *SessionRecord) []string {
	if info.Runtime.ACPCaps == nil {
		return blocks
	}
	return append(blocks, renderHumanSection("Capabilities", []keyValue{
		{Label: "Supports Load", Value: humanBool(info.Runtime.ACPCaps.SupportsLoadSession)},
		{Label: "Modes", Value: stringOrDash(strings.Join(info.Runtime.ACPCaps.SupportedModes, ", "))},
	}))
}

func renderSessionToon(info *SessionRecord) (string, error) {
	return renderToonObject(sessionSessionKey, []string{
		"id",
		sessionNameKey,
		sessionAgentNameKey,
		sessionProviderKey,
		agentSpeedField,
		"speed_outcome",
		workspaceSkillSource,
		sessionStateKey,
		sessionBadgeKey,
		"attached_to",
		"attach_expires_at",
		cliStopReasonKey,
		cliFailureKindKey,
		"failure_summary",
		"crash_bundle_path",
		"acp_session_id",
		sessionCreatedAtKey,
		sessionUpdatedAtKey,
	}, []string{
		info.ID,
		info.Name,
		info.AgentName,
		sessionRuntimeProvider(info),
		sessionRuntimeSpeed(info),
		sessionSpeedOutcome(info, OutputToon),
		displaySessionWorkspace(info),
		string(info.State),
		string(info.Badge),
		info.AttachedTo,
		formatTimePtr(info.AttachExpiresAt),
		string(info.StopReason),
		sessionFailureKind(info),
		sessionFailureSummary(info),
		sessionCrashBundlePath(info),
		info.Runtime.ACPSessionID,
		formatTime(info.CreatedAt),
		formatTime(info.UpdatedAt),
	}), nil
}

func sessionSpeedOutcome(info *SessionRecord, format OutputFormat) string {
	effective := info.Runtime.Effective
	if effective == nil || effective.SpeedResolution == nil {
		return ""
	}
	outcome := format.label(string(effective.SpeedResolution.Status))
	if effective.SpeedResolution.Reason == "" {
		return outcome
	}
	return outcome + ":" + format.label(string(effective.SpeedResolution.Reason))
}

func sessionRuntimeProvider(info *SessionRecord) string {
	if info.Runtime.Effective == nil {
		return ""
	}
	return info.Runtime.Effective.Provider
}

func sessionRuntimeSpeed(info *SessionRecord) string {
	if info.Runtime.Effective == nil {
		return ""
	}
	return string(info.Runtime.Effective.Speed)
}

func sessionResumeEmptyBundle() outputBundle {
	payload := struct {
		Resumed *SessionRecord `json:"resumed"`
		Reason  string         `json:"reason"`
	}{
		Reason: "no_eligible_sessions",
	}
	return outputBundle{
		jsonValue: payload,
		human: func() (string, error) {
			return humanLabel("No resumable sessions; start a new one with 'compozy session new'."), nil
		},
		toon: func() (string, error) {
			return renderToonObject("resume", []string{"resumed", cliReasonKey}, []string{"", payload.Reason}), nil
		},
	}
}

func sessionRecapBundle(record *SessionRecapRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			blocks := []string{
				renderHumanSection("Session Recap", []keyValue{
					{Label: sessionSessionValue, Value: stringOrDash(record.Session.ID)},
					{Label: sessionBadgeValue, Value: stringOrDash(humanSessionState(string(record.Session.Badge)))},
					{Label: "Markers", Value: OutputHuman.count(len(record.RecentMarkers))},
					{Label: "Messages", Value: OutputHuman.count(len(record.RecentMessages))},
					{Label: "Event Cursor", Value: strconv.FormatInt(record.Snapshot.EventCursor, 10)},
					{Label: "Consistency", Value: stringOrDash(humanLabel(record.Snapshot.Consistency))},
				}),
			}
			if len(record.RecentMarkers) > 0 {
				items := make([]keyValue, 0, len(record.RecentMarkers))
				for _, marker := range record.RecentMarkers {
					items = append(items, keyValue{
						Label: stringOrDash(marker.Kind),
						Value: stringOrDash(marker.Summary),
					})
				}
				blocks = append(blocks, renderHumanSection("Recent Markers", items))
			}
			return renderHumanBlocks(blocks...), nil
		},
		toon: func() (string, error) {
			return renderToonObject("recap", []string{
				sessionSessionIDKey,
				sessionBadgeKey,
				"markers",
				sessionMessagesKey,
				"event_cursor",
				"consistency",
			}, []string{
				record.Session.ID,
				string(record.Session.Badge),
				strconv.Itoa(len(record.RecentMarkers)),
				strconv.Itoa(len(record.RecentMessages)),
				strconv.FormatInt(record.Snapshot.EventCursor, 10),
				record.Snapshot.Consistency,
			}), nil
		},
	}
}

func sessionRepairBundle(record SessionRepairRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderHumanSection("Session Repair", []keyValue{
				{Label: sessionSessionValue, Value: stringOrDash(record.SessionID)},
				{Label: "Persisted", Value: humanBool(record.Persisted)},
				{Label: cliIssuesValue, Value: stringOrDash(sessionRepairIssueSummary(record.Issues))},
				{Label: "Actions", Value: stringOrDash(sessionRepairActionSummary(record.Actions))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("repair", []string{
				sessionSessionIDKey,
				"persisted",
				cliIssuesKey,
				"actions",
			}, []string{
				record.SessionID,
				strconv.FormatBool(record.Persisted),
				sessionRepairIssueSummary(record.Issues),
				sessionRepairActionSummary(record.Actions),
			}), nil
		},
	}
}

func sessionApprovalBundle(sessionID string, record SessionApprovalRecord) outputBundle {
	payload := struct {
		SessionID        string `json:"session_id"`
		Outcome          string `json:"outcome"`
		InteractionID    string `json:"interaction_id,omitempty"`
		RequestID        string `json:"request_id"`
		Decision         string `json:"decision"`
		ResolvedDecision string `json:"resolved_decision,omitempty"`
	}{
		SessionID:        strings.TrimSpace(sessionID),
		Outcome:          strings.TrimSpace(record.Outcome),
		InteractionID:    strings.TrimSpace(record.InteractionID),
		RequestID:        strings.TrimSpace(record.RequestID),
		Decision:         strings.TrimSpace(record.Decision),
		ResolvedDecision: strings.TrimSpace(record.ResolvedDecision),
	}
	return outputBundle{
		jsonValue: payload,
		human: func() (string, error) {
			return renderHumanSection("Session Approval", []keyValue{
				{Label: sessionSessionValue, Value: stringOrDash(payload.SessionID)},
				{Label: cliOutcomeValue, Value: stringOrDash(humanLabel(payload.Outcome))},
				{Label: "Request", Value: stringOrDash(payload.RequestID)},
				{Label: "Decision", Value: stringOrDash(humanLabel(payload.Decision))},
				{Label: "Resolved Decision", Value: stringOrDash(humanLabel(payload.ResolvedDecision))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"session_approval",
				[]string{
					sessionSessionIDKey,
					cliOutcomeKey,
					"interaction_id",
					sessionRequestIDKey,
					loopDecisionKey,
					"resolved_decision",
				},
				[]string{
					payload.SessionID,
					payload.Outcome,
					payload.InteractionID,
					payload.RequestID,
					payload.Decision,
					payload.ResolvedDecision,
				},
			), nil
		},
	}
}

func sessionRepairIssueSummary(items []SessionRepairIssueRecord) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, repairSummaryPart(item.Code, item.TurnID, item.EventID))
	}
	return strings.Join(parts, ", ")
}

func sessionRepairActionSummary(items []SessionRepairActionRecord) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		ref := cmp.Or(item.EventID, item.ToolCallID)
		parts = append(parts, repairSummaryPart(item.Code, item.TurnID, ref))
	}
	return strings.Join(parts, ", ")
}

func repairSummaryPart(code string, turnID string, ref string) string {
	value := strings.TrimSpace(code)
	if trimmedTurn := strings.TrimSpace(turnID); trimmedTurn != "" {
		value += ":" + trimmedTurn
	}
	if trimmedRef := strings.TrimSpace(ref); trimmedRef != "" {
		value += ":" + trimmedRef
	}
	return value
}

func sessionFailureKind(info *SessionRecord) string {
	if info.Failure == nil {
		return ""
	}
	return strings.TrimSpace(string(info.Failure.Kind))
}

func sessionFailureSummary(info *SessionRecord) string {
	if info.Failure == nil {
		return ""
	}
	return strings.TrimSpace(info.Failure.Summary)
}

func sessionCrashBundlePath(info *SessionRecord) string {
	if info.Failure == nil {
		return ""
	}
	return strings.TrimSpace(info.Failure.CrashBundlePath)
}
