package cli

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func automationRunBundle(item RunRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanSection("Automation Run", []keyValue{
				{Label: "ID", Value: stringOrDash(item.ID)},
				{Label: sessionProfileValue, Value: stringOrDash(item.ProfileName)},
				{Label: automationTargetValue, Value: stringOrDash(OutputHuman.automationRunTarget(item))},
				{Label: "Job ID", Value: stringOrDash(item.JobID)},
				{Label: "Trigger ID", Value: stringOrDash(item.TriggerID)},
				{Label: sessionIDLabel, Value: stringOrDash(item.SessionID)},
				{Label: "Loop Run ID", Value: stringOrDash(item.LoopRunID)},
				{Label: "Fire ID", Value: stringOrDash(item.FireID)},
				{Label: automationStatusValue, Value: stringOrDash(humanAutomationValue(string(item.Status)))},
				{Label: automationAttemptValue, Value: OutputHuman.count(item.Attempt)},
				{Label: "Scheduled", Value: stringOrDash(humanTimePtr(item.ScheduledAt))},
				{Label: automationStartedValue, Value: stringOrDash(humanTimePtr(item.StartedAt))},
				{Label: automationEndedValue, Value: stringOrDash(humanTimePtr(item.EndedAt))},
				{Label: automationErrorValue, Value: stringOrDash(item.Error)},
				{Label: cliReasonValue, Value: stringOrDash(automationRunReason(item))},
				{Label: "Delivery Error", Value: stringOrDash(item.DeliveryError)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("automation_run", []string{
				"id",
				profileNameOutputKey,
				automationTargetKey,
				"job_id",
				"trigger_id",
				automationSessionIDKey,
				"loop_run_id",
				"fire_id",
				automationStatusKey,
				automationAttemptKey,
				"scheduled_at",
				automationStartedAtKey,
				automationEndedAtKey,
				automationErrorKey,
				cliReasonKey,
				"delivery_error",
			}, []string{
				item.ID,
				item.ProfileName,
				displayRunTarget(item),
				item.JobID,
				item.TriggerID,
				item.SessionID,
				item.LoopRunID,
				item.FireID,
				string(item.Status),
				strconv.Itoa(item.Attempt),
				formatOptionalTime(item.ScheduledAt),
				formatOptionalTime(item.StartedAt),
				formatOptionalTime(item.EndedAt),
				item.Error,
				automationRunMetadataString(item.Metadata, cliReasonKey),
				item.DeliveryError,
			}), nil
		},
	}
}

// automationRunAggregateTable renders All projects runs with their source project.
func automationRunAggregateTable(runs []RunRecord, labels map[string]string) func() (string, error) {
	return func() (string, error) {
		rows := make([][]string, 0, len(runs))
		for index := range runs {
			run := &runs[index]
			project := humanLabel("Unknown project")
			if run.WorkspaceID != nil {
				project = aggregateProjectName(labels, *run.WorkspaceID)
			}
			rows = append(
				rows,
				[]string{project, run.ID, humanAutomationValue(string(run.Status)), humanTimePtr(run.StartedAt)},
			)
		}
		return renderHumanTable(
			"Automation Runs",
			[]string{cliProjectHeader, "ID", "STATUS", cliStartedHeader},
			rows,
		), nil
	}
}

func automationRunListBundle(page AutomationRunListRecord) outputBundle {
	items := page.Runs
	headers := []string{
		"ID", sessionProfileValue, automationTargetValue, automationStatusValue, automationAttemptValue,
		automationSessionValue, "Scheduled", automationStartedValue, automationEndedValue, automationErrorValue,
		"Delivery Error", cliReasonValue,
	}
	showAction := false
	for i := range items {
		if automationRunMetadataString(items[i].Metadata, "action_id") != "" {
			showAction = true
			headers = append(headers, "Action")
			break
		}
	}
	bundle := listBundle(
		page,
		items,
		"Automation Runs",
		headers,
		"automation_runs",
		[]string{
			"id",
			profileNameOutputKey,
			automationTargetKey,
			automationStatusKey,
			automationAttemptKey,
			automationSessionIDKey,
			"scheduled_at",
			automationStartedAtKey,
			automationEndedAtKey,
			automationErrorKey,
			"delivery_error",
		},
		func(item RunRecord) []string {
			row := []string{
				stringOrDash(item.ID),
				stringOrDash(item.ProfileName),
				stringOrDash(OutputHuman.automationRunTarget(item)),
				stringOrDash(humanAutomationValue(string(item.Status))),
				OutputHuman.count(item.Attempt),
				stringOrDash(item.SessionID),
				stringOrDash(humanTimePtr(item.ScheduledAt)),
				stringOrDash(humanTimePtr(item.StartedAt)),
				stringOrDash(humanTimePtr(item.EndedAt)),
				stringOrDash(item.Error),
				stringOrDash(item.DeliveryError), stringOrDash(automationRunReason(item)),
			}
			if showAction {
				row = append(row, stringOrDash(automationRunAction(item.Metadata)))
			}
			return row
		},
		func(item RunRecord) []string {
			return []string{
				item.ID,
				item.ProfileName,
				displayRunTarget(item),
				string(item.Status),
				strconv.Itoa(item.Attempt),
				item.SessionID,
				formatOptionalTime(item.ScheduledAt),
				formatOptionalTime(item.StartedAt),
				formatOptionalTime(item.EndedAt),
				item.Error,
				item.DeliveryError,
			}
		},
	)
	if page.Page == nil {
		return bundle
	}
	return withListPageOutput(
		bundle,
		page.Page,
		automationRunPageRows(page.Page),
		[]string{listReturnedField, listLimitField, listHasMoreField, listNextCursorField},
		[]string{
			strconv.Itoa(len(items)),
			strconv.Itoa(page.Page.Limit),
			strconv.FormatBool(page.Page.HasMore),
			page.Page.NextCursor,
		},
	)
}

func automationRunAction(metadata map[string]any) string {
	id := automationRunMetadataString(metadata, "action_id")
	if id == "" {
		return ""
	}
	state := humanState("automation.", automationRunMetadataString(metadata, "action_state"))
	reason := humanState("auto_accept.", automationRunMetadataString(metadata, "action_reason"))
	if reason != "" {
		state = strings.TrimSpace(state + " (" + strings.ReplaceAll(reason, "_", " ") + ")")
	}
	return strings.TrimSpace(id + " " + state)
}

func automationRunPageRows(page *contract.CursorPagePayload) []keyValue {
	return []keyValue{
		{Label: listLimitLabel, Value: OutputHuman.count(page.Limit)},
		{Label: listHasMoreLabel, Value: humanBool(page.HasMore)},
		{Label: listNextCursorLabel, Value: stringOrDash(page.NextCursor)},
	}
}

func automationJobLastScheduledAt(item JobRecord) *time.Time {
	if item.Scheduler == nil {
		return nil
	}
	return item.Scheduler.LastScheduledAt
}

func automationJobLastFireID(item JobRecord) string {
	if item.Scheduler == nil {
		return ""
	}
	return item.Scheduler.LastFireID
}

func automationJobCatchUpPolicy(item JobRecord) string {
	if item.Scheduler == nil {
		return ""
	}
	return string(item.Scheduler.CatchUpPolicy)
}

func automationJobMisfireCount(item JobRecord) int {
	if item.Scheduler == nil {
		return 0
	}
	return item.Scheduler.MisfireCount
}

func automationFilterRows(filter map[string]string) [][]string {
	if len(filter) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(filter))

	rows := make([][]string, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, []string{key, filter[key]})
	}
	return rows
}

func automationRunMetadataString(metadata map[string]any, key string) string {
	if len(metadata) == 0 {
		return ""
	}
	value, ok := metadata[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}
