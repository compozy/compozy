package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func sessionHealthBundle(record SessionHealthRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return sessionHealthSection("Session Health", record), nil
		},
		toon: func() (string, error) {
			return renderToonObject("session_health", []string{
				sessionSessionKey,
				workspaceSkillSource,
				agentAgentKey,
				stateKey,
				authoredContextHealthKey,
				"eligible_for_wake",
				cliReasonKey,
			}, []string{
				record.SessionID,
				record.WorkspaceID,
				record.AgentName,
				string(record.State),
				string(record.Health),
				boolString(record.EligibleForWake),
				string(record.IneligibilityReason),
			}), nil
		},
	}
}

func sessionStatusBundle(record SessionStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			status := renderHumanSection("Session Status", append([]keyValue{
				{Label: authoredContextSessionValue, Value: stringOrDash(record.SessionID)},
				{Label: authoredContextWorkspaceValue, Value: stringOrDash(record.WorkspaceID)},
				{Label: authoredContextAgentValue, Value: stringOrDash(record.AgentName)},
				{Label: authoredContextStateValue, Value: stringOrDash(humanSessionState(string(record.State)))},
				{Label: sessionBadgeValue, Value: stringOrDash(humanSessionState(string(record.Badge)))},
				{Label: "Lifecycle", Value: stringOrDash(humanSessionState(string(record.LifecycleState)))},
				{Label: "Verified", Value: humanLabel(formatOptionalBool(record.Verified))},
				{Label: "Escalated", Value: humanLabel(formatOptionalBool(record.Escalated))},
				{Label: "Attention", Value: stringOrDash(humanLabel(record.Attention))},
				{Label: authoredContextHealthValue, Value: stringOrDash(humanSessionState(string(record.Health)))},
				{Label: "Active Prompt", Value: humanBool(record.ActivePrompt)},
				{Label: "Attachable", Value: humanBool(record.Attachable)},
				{Label: "Eligible For Wake", Value: humanBool(record.EligibleForWake)},
				{
					Label: "Ineligibility Reason",
					Value: stringOrDash(humanCheckReason(string(record.IneligibilityReason))),
				},
				{Label: authoredContextUpdatedValue, Value: stringOrDash(humanTime(record.UpdatedAt))},
			}, append(sessionStopLines(&record), derivationLines(record.Lineage, record.Derivation)...)...))
			status = renderHumanBlocks(status, limitFallbackText(record.LimitFallback))
			status = renderHumanBlocks(status, sessionReplyWatchesHuman(record.ReplyWatches))
			for _, item := range record.Diagnostics {
				status = renderHumanBlocks(status, item.Code+": "+authoredDiagnosticText(item.Code, item.Message))
			}
			if record.WakeState == nil {
				return status, nil
			}
			return renderHumanBlocks(status, wakeStateSection("Wake State", *record.WakeState)), nil
		},
		toon: func() (string, error) {
			blocks := []string{sessionStatusToon(&record), sessionReplyWatchesToon(record.ReplyWatches)}
			if change := record.LimitFallback; change != nil {
				until := ""
				if change.Until != nil {
					until = change.Until.UTC().Format(time.RFC3339)
				}
				blocks = append(blocks, renderToonObject(
					"limit_fallback",
					[]string{"from_provider", "from_model", "to_provider", "to_model", "reason", "until"},
					[]string{
						change.From.Provider,
						change.From.Model,
						change.To.Provider,
						change.To.Model,
						change.Reason,
						until,
					},
				))
			}
			for _, item := range record.Diagnostics {
				blocks = append(
					blocks,
					renderToonObject("diagnostic", []string{"code", "message"}, []string{item.Code, item.Message}),
				)
			}
			return renderHumanBlocks(blocks...), nil
		},
	}
}

func sessionStatusToon(record *SessionStatusRecord) string {
	failure := sessionStatusFailure(record)
	return renderToonObject("session_status", []string{
		sessionSessionKey,
		workspaceSkillSource,
		agentAgentKey,
		stateKey,
		sessionBadgeKey,
		"lifecycle_state", "verified", "escalated", "attention",
		authoredContextHealthKey,
		"eligible_for_wake",
		cliReasonKey,
		cliStopReasonKey, "stop_detail", cliFailureKindKey, "failure_summary",
	}, []string{
		record.SessionID,
		record.WorkspaceID,
		record.AgentName,
		string(record.State),
		string(record.Badge),
		string(record.LifecycleState),
		formatOptionalBool(record.Verified),
		formatOptionalBool(record.Escalated),
		record.Attention,
		string(record.Health),
		boolString(record.EligibleForWake),
		string(record.IneligibilityReason),
		string(record.StopReason), record.StopDetail, string(failure.Kind), failure.Summary,
	})
}

// sessionStopLines explains why a session stopped. A session without a stop or a failure has no such line.
func sessionStopLines(record *SessionStatusRecord) []keyValue {
	failure := sessionStatusFailure(record)
	var lines []keyValue
	for _, line := range []keyValue{
		{Label: sessionStopReason, Value: humanLabel(string(record.StopReason))},
		{Label: "Stop Detail", Value: record.StopDetail},
		{Label: "Failure Kind", Value: humanLabel(string(failure.Kind))},
		{Label: "Failure Summary", Value: failure.Summary},
		{Label: "Crash Bundle", Value: failure.CrashBundlePath},
	} {
		if line.Value = strings.TrimSpace(line.Value); line.Value != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func sessionStatusFailure(record *SessionStatusRecord) contract.SessionFailurePayload {
	if record.Failure == nil {
		return contract.SessionFailurePayload{}
	}
	return *record.Failure
}

func sessionInspectBundle(record SessionInspectRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			blocks := []string{
				sessionHealthSection("Session Health", record.Health),
				renderHumanSection("Policy Correlation", []keyValue{
					{Label: "Policy Digest", Value: stringOrDash(record.PolicyDigest)},
					{Label: authoredContextConfigDigestValue, Value: stringOrDash(record.ConfigDigest)},
				}),
				diagnosticsTable(record.Diagnostics),
			}
			if record.WakeState != nil {
				blocks = append(blocks, wakeStateSection("Wake State", *record.WakeState))
			}
			if len(record.WakeEvents) > 0 {
				blocks = append(blocks, wakeEventsTable(record.WakeEvents))
			}
			return renderHumanBlocks(blocks...), nil
		},
		toon: func() (string, error) {
			return renderToonObject("session_inspect", []string{
				sessionSessionKey, "policy_digest", authoredContextConfigDigestKey, "wake_events",
			}, []string{
				record.SessionID,
				record.PolicyDigest,
				record.ConfigDigest,
				strconv.Itoa(len(record.WakeEvents)),
			}), nil
		},
	}
}

func sessionHealthSection(title string, record SessionHealthRecord) string {
	return renderHumanSection(title, []keyValue{
		{Label: authoredContextSessionValue, Value: stringOrDash(record.SessionID)},
		{Label: authoredContextWorkspaceValue, Value: stringOrDash(record.WorkspaceID)},
		{Label: authoredContextAgentValue, Value: stringOrDash(record.AgentName)},
		{Label: authoredContextStateValue, Value: stringOrDash(humanSessionState(string(record.State)))},
		{Label: authoredContextHealthValue, Value: stringOrDash(humanSessionState(string(record.Health)))},
		{Label: "Active Prompt", Value: humanBool(record.ActivePrompt)},
		{Label: "Attachable", Value: humanBool(record.Attachable)},
		{Label: "Eligible For Wake", Value: humanBool(record.EligibleForWake)},
		{Label: "Ineligibility Reason", Value: stringOrDash(humanCheckReason(string(record.IneligibilityReason)))},
		{Label: authoredContextLastActivityValue, Value: stringOrDash(humanTimePtr(record.LastActivityAt))},
		{Label: "Last Presence", Value: stringOrDash(humanTimePtr(record.LastPresenceAt))},
		{Label: authoredContextUpdatedValue, Value: stringOrDash(humanTime(record.UpdatedAt))},
	})
}

func wakeStateSection(title string, state contract.HeartbeatWakeStatePayload) string {
	return renderHumanSection(title, []keyValue{
		{Label: authoredContextSessionValue, Value: stringOrDash(state.SessionID)},
		{Label: authoredContextAgentValue, Value: stringOrDash(state.AgentName)},
		{Label: "Policy Snapshot", Value: stringOrDash(state.PolicySnapshotID)},
		{Label: "Last Wake", Value: stringOrDash(humanTimePtr(state.LastWakeAt))},
		{Label: "Next Allowed", Value: stringOrDash(humanTimePtr(state.NextAllowedAt))},
		{Label: "Coalesced", Value: OutputHuman.count(state.CoalescedCount)},
		{Label: "Last Result", Value: stringOrDash(humanCheckResult(string(state.LastResult)))},
		{Label: "Last Reason", Value: stringOrDash(humanCheckReason(string(state.LastReason)))},
		{Label: authoredContextUpdatedValue, Value: stringOrDash(humanTime(state.UpdatedAt))},
	})
}

func diagnosticsTable(items []contract.AuthoredContextDiagnosticPayload) string {
	if len(items) == 0 {
		return ""
	}
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		location := firstNonEmpty(item.Field, item.Section)
		rows = append(rows, []string{
			stringOrDash(humanLabel(string(item.Severity))),
			stringOrDash(item.Code),
			stringOrDash(location),
			stringOrDash(authoredDocumentDiagnostic(item)),
		})
	}
	return renderHumanTable(
		"Diagnostics",
		[]string{cliSeverityValue, cliCodeValue, "Location", authoredContextMessageValue},
		rows,
	)
}

func wakeEventsTable(items []contract.HeartbeatWakeEventPayload) string {
	rows := make([][]string, 0, len(items))
	for _, item := range items {
		rows = append(rows, []string{
			stringOrDash(item.ID),
			stringOrDash(item.SessionID),
			stringOrDash(humanState("wake_source.", string(item.Source))),
			stringOrDash(humanCheckResult(string(item.Result))),
			stringOrDash(humanCheckReason(string(item.Reason))),
			stringOrDash(humanTime(item.CreatedAt)),
		})
	}
	return renderHumanTable(
		"Wake Events",
		[]string{
			"ID",
			authoredContextSessionValue,
			authoredContextSourceValue,
			authoredContextResultValue,
			authoredContextReasonValue,
			authoredContextCreatedValue,
		},
		rows,
	)
}

func authoredDiagnosticText(code, message string) string {
	if usePortuguese() {
		if text, ok := portugueseOutput()[code+": "+message]; ok {
			return text
		}
	}
	return message
}

func authoredDocumentDiagnostic(item contract.AuthoredContextDiagnosticPayload) string {
	if !usePortuguese() {
		return item.Message
	}
	switch item.Code {
	case "oversized_body":
		return authoredLimitText(item.Message, "SOUL.md body exceeds agents.soul.max_body_bytes (%s)")
	case "oversized_frontmatter":
		return authoredLimitText(item.Message, "SOUL.md frontmatter exceeds agents.soul.max_body_bytes (%s)")
	case "invalid_field_type", "unsupported_field", "forbidden_field", "reserved_section":
		return soulFieldDiagnostic(item)
	}
	if strings.HasPrefix(item.Code, "heartbeat_") || strings.HasPrefix(item.Code, "source_") ||
		item.Code == "invalid_active_days" {
		return heartbeatDiagnosticText(item.Code, item.Message)
	}
	return authoredDiagnosticText(item.Code, item.Message)
}

// Match the full diagnostic before formatting its byte limit.
func authoredLimitText(message, pattern string) string {
	prefix, suffix, ok := strings.Cut(pattern, "%s")
	raw, start := strings.CutPrefix(message, prefix)
	raw, end := strings.CutSuffix(raw, suffix)
	if !ok || !start || !end {
		return message
	}
	limit, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return message
	}
	return fmt.Sprintf(humanLabel(pattern), humanNumber(limit))
}

func limitFallbackText(change *contract.LimitFallbackPayload) string {
	if change == nil {
		return ""
	}
	if change.Until == nil {
		return fmt.Sprintf(
			humanLabel("Model: %s (%s)\nReason: %s reached its limit. The first turn after recovery uses %s."),
			change.To.Model,
			change.To.Provider,
			change.From.Provider,
			change.From.Model,
		)
	}
	until := humanTime(*change.Until)
	return fmt.Sprintf(
		humanLabel("Model: %s (%s), until %s\nReason: %s reached its limit. The first turn after %s uses %s."),
		change.To.Model,
		change.To.Provider,
		until,
		change.From.Provider,
		until,
		change.From.Model,
	)
}
