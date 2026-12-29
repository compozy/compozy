package cli

import (
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

func automationSuggestionBundle(item *SuggestionRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Automation Suggestion", []keyValue{
				{Label: "ID", Value: stringOrDash(item.ID)},
				{Label: automationNameValue, Value: stringOrDash(item.Payload.Name)},
				{Label: automationWorkspaceValue, Value: stringOrDash(item.WorkspaceID)},
				{Label: automationStatusValue, Value: stringOrDash(humanAutomationValue(string(item.Status)))},
				{Label: automationSourceValue, Value: stringOrDash(humanAutomationValue(string(item.Source)))},
				{Label: automationScheduleValue, Value: stringOrDash(humanAutomationSchedule(item.Payload.Schedule))},
				{Label: automationAgentValue, Value: stringOrDash(item.Payload.AgentName)},
				{Label: automationCreatedValue, Value: stringOrDash(humanTime(item.CreatedAt))},
				{Label: "Resolved", Value: stringOrDash(humanTimePtr(item.ResolvedAt))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("automation_suggestion", []string{
				"id", automationNameKey, automationWorkspaceIDKey, automationStatusKey,
				automationSourceKey, automationScheduleKey, automationAgentNameKey,
				automationCreatedAtKey, "resolved_at",
			}, []string{
				item.ID, item.Payload.Name, item.WorkspaceID, string(item.Status), string(item.Source),
				formatAutomationSchedule(item.Payload.Schedule), item.Payload.AgentName,
				formatTime(item.CreatedAt), formatOptionalTime(item.ResolvedAt),
			}), nil
		},
	}
}

func automationSuggestionListBundle(response AutomationSuggestionListRecord) outputBundle {
	return listBundle(
		response,
		response.Suggestions,
		"Automation Suggestions",
		[]string{
			"ID",
			automationNameValue,
			automationStatusValue,
			automationScheduleValue,
			automationAgentValue,
			"Evidence",
		},
		"automation_suggestions",
		[]string{
			"id",
			automationNameKey,
			automationStatusKey,
			automationScheduleKey,
			automationAgentNameKey,
			cliEvidenceKey,
		},
		func(item contract.AutomationSuggestionPayload) []string {
			return []string{
				stringOrDash(
					item.ID,
				),
				stringOrDash(item.Payload.Name),
				stringOrDash(humanAutomationValue(string(item.Status))),
				stringOrDash(humanAutomationSchedule(item.Payload.Schedule)),
				stringOrDash(item.Payload.AgentName), stringOrDash(suggestionEvidence(&item)),
			}
		},
		func(item contract.AutomationSuggestionPayload) []string {
			return []string{
				item.ID, item.Payload.Name, string(item.Status),
				formatAutomationSchedule(item.Payload.Schedule), item.Payload.AgentName, suggestionEvidence(&item),
			}
		},
	)
}

func automationSuggestionAcceptanceBundle(response *AutomationSuggestionAcceptanceRecord) outputBundle {
	return outputBundle{
		jsonValue: response,
		human: func() (string, error) {
			return renderHumanBlocks(
				renderHumanSection("Accepted Automation Suggestion", []keyValue{
					{Label: "ID", Value: response.Suggestion.ID},
					{Label: automationNameValue, Value: response.Suggestion.Payload.Name},
					{Label: automationStatusValue, Value: humanAutomationValue(string(response.Suggestion.Status))},
				}),
				renderHumanSection("Created Job", []keyValue{
					{Label: "ID", Value: response.Job.ID},
					{Label: automationNameValue, Value: response.Job.Name},
					{Label: automationEnabledValue, Value: humanBool(response.Job.Enabled)},
				}),
			), nil
		},
		toon: func() (string, error) {
			return renderToonObject("automation_suggestion_acceptance", []string{
				"suggestion_id", "suggestion_status", "job_id", "job_name", "job_enabled",
			}, []string{
				response.Suggestion.ID, string(response.Suggestion.Status), response.Job.ID,
				response.Job.Name, strconv.FormatBool(response.Job.Enabled),
			}), nil
		},
	}
}

func suggestionEvidence(item *contract.AutomationSuggestionPayload) string {
	links := make([]string, 0, len(item.Evidence))
	for _, e := range item.Evidence {
		links = append(links, e.SessionID+"/"+e.MessageID)
	}
	return strings.Join(links, ", ")
}
