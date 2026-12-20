package cli

import (
	"fmt"
	"strconv"
	"strings"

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
			}, derivationLines(record.Lineage, record.Derivation)...))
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
			base := renderToonObject("session_status", []string{
				sessionSessionKey,
				workspaceSkillSource,
				agentAgentKey,
				stateKey,
				sessionBadgeKey,
				"lifecycle_state", "verified", "escalated", "attention",
				authoredContextHealthKey,
				"eligible_for_wake",
				cliReasonKey,
			}, []string{
				record.SessionID,
				record.WorkspaceID,
				record.AgentName,
				string(record.State),
				string(record.Badge),
				string(
					record.LifecycleState,
				),
				formatOptionalBool(record.Verified),
				formatOptionalBool(record.Escalated),
				record.Attention,
				string(record.Health),
				boolString(record.EligibleForWake),
				string(record.IneligibilityReason),
			})
			blocks := []string{base, sessionReplyWatchesToon(record.ReplyWatches)}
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
