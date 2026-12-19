package cli

import (
	"fmt"
	"strconv"
	"strings"
)

func agentHeartbeatBundle(record *AgentHeartbeatRecord) outputBundle {
	if record == nil {
		record = new(AgentHeartbeatRecord{})
	}
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			summary := renderHumanSection("Agent Heartbeat", []keyValue{
				{Label: authoredContextAgentValue, Value: stringOrDash(record.AgentName)},
				{Label: authoredContextEnabledValue, Value: humanBool(record.Enabled)},
				{Label: authoredContextPresentValue, Value: humanBool(record.Present)},
				{Label: authoredContextActiveValue, Value: humanBool(record.Active)},
				{Label: authoredContextValidValue, Value: humanBool(record.Valid)},
				{Label: "Validation", Value: stringOrDash(humanLabel(string(record.ValidationStatus)))},
				{Label: authoredContextDigestValue, Value: stringOrDash(record.Digest)},
				{Label: authoredContextConfigDigestValue, Value: stringOrDash(record.ConfigDigest)},
				{Label: authoredContextSnapshotValue, Value: stringOrDash(record.SnapshotID)},
				{Label: authoredContextSourceValue, Value: stringOrDash(record.SourcePath)},
				{Label: authoredContextSummaryValue, Value: stringOrDash(record.Summary)},
			})
			return renderHumanBlocks(summary, diagnosticsTable(record.Diagnostics)), nil
		},
		toon: func() (string, error) {
			return renderToonObject("agent_heartbeat", []string{
				agentAgentKey,
				automationEnabledKey,
				providerAuthStatePresent,
				authoredContextActiveKey,
				configValidKey,
				"validation_status",
				authoredContextDigestKey,
				authoredContextConfigDigestKey,
			}, []string{
				record.AgentName,
				boolString(record.Enabled),
				boolString(record.Present),
				boolString(record.Active),
				boolString(record.Valid),
				string(record.ValidationStatus),
				record.Digest,
				record.ConfigDigest,
			}), nil
		},
	}
}

func agentHeartbeatMutationBundle(record *AgentHeartbeatMutationRecord) outputBundle {
	if record == nil {
		record = new(AgentHeartbeatMutationRecord{})
	}
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			revision := renderHumanSection("Heartbeat Revision", []keyValue{
				{Label: "ID", Value: stringOrDash(record.Revision.ID)},
				{
					Label: authoredContextOperationValue,
					Value: stringOrDash(humanLabel(string(record.Revision.Operation))),
				},
				{Label: authoredContextPreviousDigestValue, Value: stringOrDash(record.Revision.PreviousDigest)},
				{Label: authoredContextNewDigestValue, Value: stringOrDash(record.Revision.NewDigest)},
				{Label: authoredContextSnapshotValue, Value: stringOrDash(record.Revision.NewSnapshotID)},
				{Label: authoredContextCreatedValue, Value: stringOrDash(humanTime(record.Revision.CreatedAt))},
			})
			heartbeat, err := agentHeartbeatBundle(&record.Heartbeat).human()
			if err != nil {
				return "", err
			}
			return renderHumanBlocks(heartbeat, revision), nil
		},
		toon: func() (string, error) {
			return renderToonObject("agent_heartbeat_revision", []string{
				"id",
				authoredContextOperationKey,
				authoredContextPreviousDigestKey,
				authoredContextNewDigestKey,
				cliSnapshotKey,
				automationCreatedAtKey,
			}, []string{
				record.Revision.ID,
				string(record.Revision.Operation),
				record.Revision.PreviousDigest,
				record.Revision.NewDigest,
				record.Revision.NewSnapshotID,
				formatTime(record.Revision.CreatedAt),
			}), nil
		},
	}
}

func agentHeartbeatHistoryBundle(record AgentHeartbeatHistoryRecord) outputBundle {
	return listBundle(
		record,
		record.Revisions,
		"Heartbeat Revisions",
		[]string{
			"ID",
			authoredContextAgentValue,
			authoredContextOperationValue,
			authoredContextPreviousDigestValue,
			authoredContextNewDigestValue,
			authoredContextCreatedValue,
		},
		"agent_heartbeat_revisions",
		[]string{
			"id",
			agentAgentKey,
			authoredContextOperationKey,
			authoredContextPreviousDigestKey,
			authoredContextNewDigestKey,
			automationCreatedAtKey,
		},
		func(item AgentHeartbeatRevisionRecord) []string {
			return []string{
				stringOrDash(item.ID),
				stringOrDash(item.AgentName),
				stringOrDash(humanLabel(string(item.Operation))),
				stringOrDash(item.PreviousDigest),
				stringOrDash(item.NewDigest),
				stringOrDash(humanTime(item.CreatedAt)),
			}
		},
		func(item AgentHeartbeatRevisionRecord) []string {
			return []string{
				item.ID,
				item.AgentName,
				string(item.Operation),
				item.PreviousDigest,
				item.NewDigest,
				formatTime(item.CreatedAt),
			}
		},
	)
}

func agentHeartbeatStatusBundle(record AgentHeartbeatStatusRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			summary := renderHumanSection("Heartbeat Status", []keyValue{
				{Label: authoredContextAgentValue, Value: stringOrDash(record.AgentName)},
				{Label: authoredContextEnabledValue, Value: humanBool(record.Enabled)},
				{Label: authoredContextPresentValue, Value: humanBool(record.Present)},
				{Label: authoredContextActiveValue, Value: humanBool(record.Active)},
				{Label: authoredContextValidValue, Value: humanBool(record.Valid)},
				{Label: authoredContextDigestValue, Value: stringOrDash(record.Digest)},
				{Label: authoredContextConfigDigestValue, Value: stringOrDash(record.ConfigDigest)},
				{Label: authoredContextSummaryValue, Value: stringOrDash(record.Summary)},
			})
			blocks := []string{summary, diagnosticsTable(record.Diagnostics)}
			if record.WakeState != nil {
				blocks = append(blocks, wakeStateSection("Wake State", *record.WakeState))
			}
			if record.SessionHealth != nil {
				blocks = append(blocks, sessionHealthSection("Session Health", *record.SessionHealth))
			}
			if len(record.WakeEvents) > 0 {
				blocks = append(blocks, wakeEventsTable(record.WakeEvents))
			}
			return renderHumanBlocks(blocks...), nil
		},
		toon: func() (string, error) {
			return renderToonObject("agent_heartbeat_status", []string{
				agentAgentKey,
				automationEnabledKey,
				providerAuthStatePresent,
				authoredContextActiveKey,
				configValidKey,
				authoredContextDigestKey,
				authoredContextConfigDigestKey,
			}, []string{
				record.AgentName,
				boolString(record.Enabled),
				boolString(record.Present),
				boolString(record.Active),
				boolString(record.Valid),
				record.Digest,
				record.ConfigDigest,
			}), nil
		},
	}
}

func agentHeartbeatWakeBundle(record AgentHeartbeatWakeDecisionRecord) outputBundle {
	return outputBundle{
		jsonValue: record,
		human: func() (string, error) {
			return renderHumanSection("Heartbeat Wake", []keyValue{
				{Label: authoredContextEventValue, Value: stringOrDash(record.WakeEventID)},
				{Label: authoredContextResultValue, Value: stringOrDash(humanCheckResult(string(record.Result)))},
				{Label: authoredContextReasonValue, Value: stringOrDash(humanCheckReason(string(record.Reason)))},
				{Label: "Policy Snapshot", Value: stringOrDash(record.PolicySnapshotID)},
				{Label: "Policy Digest", Value: stringOrDash(record.PolicyDigest)},
				{Label: authoredContextConfigDigestValue, Value: stringOrDash(record.ConfigDigest)},
				{Label: "Synthetic Prompt", Value: stringOrDash(record.SyntheticPromptID)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("agent_heartbeat_wake", []string{
				authoredContextEventKey,
				clientResultKey,
				cliReasonKey,
				"policy_digest",
				authoredContextConfigDigestKey,
			}, []string{
				record.WakeEventID,
				string(record.Result),
				string(record.Reason),
				record.PolicyDigest,
				record.ConfigDigest,
			}), nil
		},
	}
}

func heartbeatDiagnosticText(code, message string) string {
	switch code {
	case "heartbeat_oversized_body":
		return authoredLimitText(message, "HEARTBEAT.md body exceeds agents.heartbeat.max_body_bytes (%s)")
	case "heartbeat_oversized_frontmatter":
		return authoredLimitText(message, "HEARTBEAT.md frontmatter exceeds agents.heartbeat.max_body_bytes (%s)")
	case "heartbeat_invalid_field_type", "heartbeat_unsupported_field", "heartbeat_forbidden_field",
		"heartbeat_reserved_section", "heartbeat_reserved_body_field":
		return heartbeatFieldDiagnostic(message)
	case "heartbeat_preference_clamped":
		const prefix = "HEARTBEAT.md min_interval was clamped to agents.heartbeat.min_interval ("
		if value, ok := strings.CutPrefix(message, prefix); ok {
			return humanLabel(prefix) + humanDuration(value)
		}
	case "heartbeat_invalid_min_interval":
		if detail, ok := strings.CutPrefix(message, "parse min_interval: "); ok {
			return humanLabel("parse min_interval: ") + detail
		}
	case "heartbeat_invalid_timezone", "heartbeat_invalid_time_window":
		if text, ok := heartbeatQuotedDiagnostic(message,
			"time window timezone %q is not an IANA timezone",
			"time window start %q must use HH:MM",
			"time window end %q must use HH:MM",
		); ok {
			return text
		}
	case "heartbeat_source_limit_exceeded":
		if text, ok := heartbeatQuotedDiagnostic(message, "source %q: too many sources"); ok {
			return text
		}
	}
	if detail, ok := strings.CutPrefix(message, code+": "); ok {
		return code + ": " + heartbeatPolicyErrorText(code, detail)
	}
	return authoredDiagnosticText(code, message)
}

func heartbeatPolicyErrorText(code, detail string) string {
	switch code {
	case "invalid_active_days":
		for _, suffix := range []string{" requires at least one weekday", " accepts mon through sun"} {
			if field, ok := strings.CutSuffix(detail, suffix); ok {
				return field + humanLabel(suffix)
			}
		}
	case "heartbeat_check_ins_invalid":
		if selector, ok := strings.CutPrefix(detail, "invalid selector "); ok {
			return humanLabel("invalid selector ") + selector
		}
		const bound = "%s %d exceeds daemon limit %d"
		var key string
		var value, limit int
		_, err := fmt.Sscanf(detail, bound, &key, &value, &limit)
		if err == nil && fmt.Sprintf(bound, key, value, limit) == detail {
			return fmt.Sprintf(humanLabel(bound), key, value, limit)
		}
	case "heartbeat_source_ref_invalid", "heartbeat_source_invalid_id", "heartbeat_source_duplicate_id":
		if text, ok := heartbeatQuotedDiagnostic(detail,
			"source %q: invalid source declaration",
			"source %q: source id is declared twice",
			"source %q: invalid source id",
			"source %q: set exactly one valid kind or script",
			"source %q: with must be an object",
		); ok {
			return text
		}
	}
	return authoredDiagnosticText(code, detail)
}

func heartbeatQuotedDiagnostic(message string, patterns ...string) (string, bool) {
	for _, pattern := range patterns {
		var value string
		if _, err := fmt.Sscanf(message, pattern, &value); err == nil && fmt.Sprintf(pattern, value) == message {
			return fmt.Sprintf(humanLabel(pattern), value), true
		}
	}
	return "", false
}

// Keep quoted names and indexed paths intact, including unknown keys in nested preferences.
func heartbeatFieldDiagnostic(message string) string {
	for _, prefix := range []string{
		"HEARTBEAT.md frontmatter field ",
		"HEARTBEAT.md body field ",
		"HEARTBEAT.md section ",
	} {
		tail, ok := strings.CutPrefix(message, prefix)
		if !ok {
			continue
		}
		quoted, err := strconv.QuotedPrefix(tail)
		if err != nil {
			return message
		}
		path, suffix, ok := strings.Cut(tail[len(quoted):], " ")
		if !ok {
			return message
		}
		if owner, found := strings.CutPrefix(suffix, "belongs to "); found {
			label := humanState("authored_owner.", owner)
			return humanLabel(prefix) + quoted + path + humanLabel(" belongs to ") + label
		}
		if localized, found := portugueseOutput()["heartbeat_field."+suffix]; found {
			return humanLabel(prefix) + quoted + path + " " + localized
		}
	}
	return message
}
