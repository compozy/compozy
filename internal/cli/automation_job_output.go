package cli

import (
	"strconv"
	"time"
)

func automationJobBundle(item JobRecord) outputBundle {
	return outputBundle{
		jsonValue: item,
		human: func() (string, error) {
			return renderHumanBlocks(
				renderHumanSection("Automation Job", automationJobHumanValues(item)),
				renderHumanSection(
					"Prompt",
					[]keyValue{{Label: automationBodyValue, Value: stringOrDash(item.Prompt)}},
				),
			), nil
		},
		toon: func() (string, error) {
			return renderToonObject("automation_job", automationJobToonFields(), automationJobToonValues(item)), nil
		},
	}
}

func automationJobHumanValues(item JobRecord) []keyValue {
	values := []keyValue{
		{Label: "ID", Value: stringOrDash(item.ID)},
		{Label: sessionProfileValue, Value: stringOrDash(item.ProfileName)},
		{Label: automationNameValue, Value: stringOrDash(item.Name)},
		{Label: automationScopeValue, Value: stringOrDash(humanAutomationValue(string(item.Scope)))},
		{Label: automationWorkspaceValue, Value: stringOrDash(item.WorkspaceID)},
		{Label: automationAgentValue, Value: stringOrDash(item.AgentName)},
		{Label: automationEnabledValue, Value: humanBool(item.Enabled)},
		{Label: automationSourceValue, Value: stringOrDash(humanAutomationValue(string(item.Source)))},
		{Label: automationScheduleValue, Value: stringOrDash(humanAutomationSchedule(item.Schedule))},
		{Label: "Retry", Value: stringOrDash(humanAutomationRetry(item.Retry))},
		{Label: "Fire Limit", Value: stringOrDash(humanAutomationFireLimit(item.FireLimit))},
		{Label: "Next Run", Value: stringOrDash(humanTimePtr(item.NextRun))},
		{Label: "Last Scheduled", Value: stringOrDash(humanTimePtr(automationJobLastScheduledAt(item)))},
		{Label: "Last Fire ID", Value: stringOrDash(automationJobLastFireID(item))},
		{Label: "Catch-up Policy", Value: stringOrDash(humanAutomationValue(automationJobCatchUpPolicy(item)))},
		{Label: "Misfires", Value: OutputHuman.count(automationJobMisfireCount(item))},
		{Label: automationCreatedValue, Value: stringOrDash(humanTime(item.CreatedAt))},
		{Label: automationUpdatedValue, Value: stringOrDash(humanTime(item.UpdatedAt))},
	}
	if item.Precheck != nil {
		values = append(values, keyValue{Label: "Precheck", Value: item.Precheck.Kind})
	}
	if item.Schedule != nil && item.Schedule.Timezone != "" {
		values = append(values, keyValue{Label: "Time zone", Value: item.Schedule.Timezone})
	}
	if item.ExpiresAt != nil {
		values = append(values, keyValue{Label: "Expires", Value: humanTimePtr(item.ExpiresAt)})
	}
	if item.FailureLimit > 0 {
		values = append(values, keyValue{Label: "Failure limit", Value: OutputHuman.count(item.FailureLimit)})
	}
	if !item.Enabled && item.LastRun != nil && item.LastRun.PausedJob {
		values = append(
			values, keyValue{Label: "Paused after failed runs", Value: OutputHuman.count(item.LastRun.FailureStreak)},
		)
	}
	if item.ActionID != "" {
		values = append(values, keyValue{Label: "Action", Value: item.ActionID})
	}
	for _, rule := range item.RequiredReads {
		values = append(values, keyValue{Label: "Required read", Value: rule.ID + " " + rule.Tool})
	}
	if item.LastReadStatus != nil {
		values = append(values, keyValue{Label: "Last read", Value: humanCheckResult(item.LastReadStatus.ReadStatus)})
	}
	if item.RespectQuietWindow != nil {
		values = append(
			values,
			keyValue{Label: "Delivery mode", Value: humanAutomationValue(item.DeliveryMode)},
			keyValue{Label: "Respect quiet window", Value: humanBool(*item.RespectQuietWindow)},
		)
	}
	return values
}

func automationJobToonFields() []string {
	return []string{
		"id", profileNameOutputKey, automationNameKey, automationScopeKey, automationWorkspaceIDKey,
		automationAgentNameKey, automationEnabledKey, automationSourceKey, automationScheduleKey,
		automationRetryKey, "fire_limit", "next_run", "last_scheduled_at", "last_fire_id", "catch_up_policy",
		"misfire_count", automationCreatedAtKey, automationUpdatedAtKey, automationPromptKey,
		lastRunStatusKey, lastRunStartedAtKey,
	}
}

func automationJobToonValues(item JobRecord) []string {
	return []string{
		item.ID, item.ProfileName, item.Name, string(item.Scope), item.WorkspaceID, item.AgentName,
		strconv.FormatBool(item.Enabled), string(item.Source), formatAutomationSchedule(item.Schedule),
		formatAutomationRetry(item.Retry), formatAutomationFireLimit(item.FireLimit), formatOptionalTime(item.NextRun),
		formatOptionalTime(automationJobLastScheduledAt(item)), automationJobLastFireID(item),
		automationJobCatchUpPolicy(item), strconv.Itoa(automationJobMisfireCount(item)), formatTime(item.CreatedAt),
		formatTime(item.UpdatedAt), item.Prompt,
		automationLastRunStatus(item.LastRun), automationLastRunStartedAt(item.LastRun),
	}
}

func automationJobListBundle(
	page AutomationJobListRecord,
	now func() time.Time,
	projectLabels ...map[string]string,
) outputBundle {
	projectHeader := automationWorkspaceValue
	projectName := stringOrDash
	if len(projectLabels) > 0 {
		projectHeader = cliProjectHeader
		projectName = func(id string) string { return aggregateProjectName(projectLabels[0], id) }
	}
	items := page.Jobs
	return listBundle(
		page,
		items,
		"Automation Jobs",
		[]string{
			"ID",
			sessionProfileValue,
			automationNameValue,
			automationScopeValue,
			projectHeader,
			automationScheduleValue,
			automationAgentValue,
			automationEnabledValue,
			automationSourceValue,
			"Next Run",
			lastRunLabel,
		},
		"automation_jobs",
		[]string{
			"id",
			profileNameOutputKey,
			automationNameKey,
			automationScopeKey,
			automationWorkspaceIDKey,
			automationScheduleKey,
			automationAgentNameKey,
			automationEnabledKey,
			automationSourceKey,
			"next_run",
			lastRunStatusKey,
			lastRunStartedAtKey,
		},
		func(item JobRecord) []string {
			return []string{
				stringOrDash(item.ID),
				stringOrDash(item.ProfileName),
				stringOrDash(item.Name),
				stringOrDash(humanAutomationValue(string(item.Scope))),
				projectName(item.WorkspaceID),
				stringOrDash(humanAutomationSchedule(item.Schedule)),
				stringOrDash(item.AgentName),
				humanBool(item.Enabled),
				stringOrDash(humanAutomationValue(string(item.Source))),
				stringOrDash(humanTimePtr(item.NextRun)),
				formatAutomationLastRun(item.LastRun, now),
			}
		},
		func(item JobRecord) []string {
			return []string{
				item.ID,
				item.ProfileName,
				item.Name,
				string(item.Scope),
				item.WorkspaceID,
				formatAutomationSchedule(item.Schedule),
				item.AgentName,
				strconv.FormatBool(item.Enabled),
				string(item.Source),
				formatOptionalTime(item.NextRun),
				automationLastRunStatus(item.LastRun),
				automationLastRunStartedAt(item.LastRun),
			}
		},
	)
}
