package globaldb

import (
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func requireAutomationAffected(affected int64, notFound error, id string, label string) error {
	if affected == 0 {
		return fmt.Errorf("store: %s %q: %w", label, id, notFound)
	}
	return nil
}

func nullableAutomationString(value string) sql.NullString {
	return store.SQLNullString(value)
}

func nullableAutomationTime(value *time.Time) sql.NullString {
	if value == nil || value.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: store.FormatTimestamp(*value), Valid: true}
}

func nullableAutomationJSON(value any, label string) (sql.NullString, error) {
	if value == nil {
		return sql.NullString{}, nil
	}
	text, ok := value.(string)
	if !ok {
		return sql.NullString{}, fmt.Errorf("store: %s encoded as %T, want string", label, value)
	}
	return nullableAutomationString(text), nil
}

func automationRunParams(
	run automation.Run,
	metadataJSON string,
) sqlcgen.InsertAutomationRunParams {
	workspace := sql.NullString{}
	if run.WorkspaceID != nil {
		workspace = sql.NullString{String: *run.WorkspaceID, Valid: true}
	}
	attribution := run.Attribution
	if attribution == "" {
		attribution = goalContextStateUnknown
	}
	return sqlcgen.InsertAutomationRunParams{
		WorkspaceID: workspace, Attribution: attribution,
		ID:            run.ID,
		ProfileID:     nullableAutomationString(run.ProfileID),
		JobID:         nullableAutomationString(run.JobID),
		TriggerID:     nullableAutomationString(run.TriggerID),
		SessionID:     nullableAutomationString(run.SessionID),
		TaskID:        nullableAutomationString(run.TaskID),
		TaskRunID:     nullableAutomationString(run.TaskRunID),
		FireID:        nullableAutomationString(run.FireID),
		Status:        string(run.Status),
		Attempt:       int64(run.Attempt),
		ScheduledAt:   nullableAutomationTime(run.ScheduledAt),
		StartedAt:     nullableAutomationTime(run.StartedAt),
		EndedAt:       nullableAutomationTime(run.EndedAt),
		Error:         nullableAutomationString(run.Error),
		DeliveryError: nullableAutomationString(run.DeliveryError),
		DeliveryErrorAt: nullableAutomationTime(
			run.DeliveryErrorAt,
		),
		LoopRunID: nullableAutomationString(run.LoopRunID),

		MetadataJson: metadataJSON,
	}
}

func automationRunUpdateParams(
	run automation.Run,
	metadataJSON string,
) sqlcgen.UpdateAutomationRunParams {
	insert := automationRunParams(run, metadataJSON)
	return sqlcgen.UpdateAutomationRunParams{
		JobID: insert.JobID, TriggerID: insert.TriggerID, SessionID: insert.SessionID,
		TaskID: insert.TaskID, TaskRunID: insert.TaskRunID, FireID: insert.FireID,
		Status: insert.Status, Attempt: insert.Attempt, ScheduledAt: insert.ScheduledAt,
		StartedAt: insert.StartedAt, EndedAt: insert.EndedAt, Error: insert.Error,
		DeliveryError: insert.DeliveryError, DeliveryErrorAt: insert.DeliveryErrorAt,
		LoopRunID:    insert.LoopRunID,
		MetadataJson: metadataJSON, ID: run.ID,
	}
}

func automationTriggerParams(trigger automation.Trigger) (sqlcgen.InsertAutomationTriggerParams, error) {
	filterJSON, retryJSON, fireLimitJSON, loopTarget, err := encodeTriggerRecord(trigger)
	if err != nil {
		return sqlcgen.InsertAutomationTriggerParams{}, err
	}
	filter := sql.NullString{}
	if filterJSON != nil {
		filterText, ok := filterJSON.(string)
		if !ok {
			return sqlcgen.InsertAutomationTriggerParams{}, fmt.Errorf(
				"store: trigger.filter encoded as %T, want string",
				filterJSON,
			)
		}
		filter = nullableAutomationString(filterText)
	}
	loopInputs, err := nullableAutomationJSON(loopTarget.inputsJSON, "trigger.loop_inputs")
	if err != nil {
		return sqlcgen.InsertAutomationTriggerParams{}, err
	}
	loopInputMapping, err := nullableAutomationJSON(loopTarget.inputMappingJSON, "trigger.loop_input_mapping")
	if err != nil {
		return sqlcgen.InsertAutomationTriggerParams{}, err
	}
	rules, err := json.Marshal(trigger.FilterRules)
	if err != nil {
		return sqlcgen.InsertAutomationTriggerParams{}, fmt.Errorf("encode filter rules: %w", err)
	}
	return sqlcgen.InsertAutomationTriggerParams{
		FilterRulesJson: string(
			rules,
		),
		TemplateID:         trigger.TemplateID,
		TemplateConfigJson: string(trigger.TemplateConfig),
		GrantCeiling:       trigger.GrantCeiling,
		ProfileID:          trigger.ProfileID,
		ID:                 trigger.ID,
		Scope:              string(trigger.Scope),
		Name:               trigger.Name,
		AgentName:          trigger.AgentName,
		WorkspaceID:        nullableAutomationString(trigger.WorkspaceID),
		Prompt:             trigger.Prompt,
		Event:              trigger.Event,
		Filter:             filter,
		Enabled:            trigger.Enabled,
		Retry:              retryJSON,
		FireLimit:          fireLimitJSON,
		Source:             string(trigger.Source),
		WebhookID:          nullableAutomationString(trigger.WebhookID),
		EndpointSlug: nullableAutomationString(
			trigger.EndpointSlug,
		),
		WebhookSecretRef:    nullableAutomationString(trigger.WebhookSecretRef),
		TargetKind:          string(trigger.TargetKind),
		TargetInstanceScope: trigger.TargetInstanceScope,
		LoopWorkspaceID:     nullableAutomationString(loopTarget.workspaceID),
		LoopName:            nullableAutomationString(loopTarget.loopName),
		LoopInputs:          loopInputs,
		LoopInputMapping:    loopInputMapping,
		LoopInputCommand:    nullableAutomationString(loopTarget.inputCommand),
		CreatedAt:           store.FormatTimestamp(trigger.CreatedAt),
		UpdatedAt:           store.FormatTimestamp(trigger.UpdatedAt),
	}, nil
}

func automationTriggerUpdateParams(trigger automation.Trigger) (sqlcgen.UpdateAutomationTriggerParams, error) {
	insert, err := automationTriggerParams(trigger)
	if err != nil {
		return sqlcgen.UpdateAutomationTriggerParams{}, err
	}
	return sqlcgen.UpdateAutomationTriggerParams{
		FilterRulesJson:     insert.FilterRulesJson,
		TemplateID:          insert.TemplateID,
		TemplateConfigJson:  insert.TemplateConfigJson,
		GrantCeiling:        insert.GrantCeiling,
		Scope:               insert.Scope,
		Name:                insert.Name,
		AgentName:           insert.AgentName,
		WorkspaceID:         insert.WorkspaceID,
		Prompt:              insert.Prompt,
		Event:               insert.Event,
		Filter:              insert.Filter,
		Enabled:             insert.Enabled,
		Retry:               insert.Retry,
		FireLimit:           insert.FireLimit,
		Source:              insert.Source,
		WebhookID:           insert.WebhookID,
		EndpointSlug:        insert.EndpointSlug,
		WebhookSecretRef:    insert.WebhookSecretRef,
		TargetKind:          insert.TargetKind,
		TargetInstanceScope: insert.TargetInstanceScope,
		LoopWorkspaceID:     insert.LoopWorkspaceID,
		LoopName:            insert.LoopName,
		LoopInputs:          insert.LoopInputs,
		LoopInputMapping:    insert.LoopInputMapping,
		LoopInputCommand:    insert.LoopInputCommand,
		UpdatedAt:           insert.UpdatedAt,
		ID:                  trigger.ID,
	}, nil
}

// An empty non-nil JSON value cannot be encoded, so a trigger without a template has no value.
func storedTemplateConfig(raw string) jsontext.Value {
	if raw == "" {
		return nil
	}
	return jsontext.Value(raw)
}

func automationTriggerFromGenerated(row *sqlcgen.AutomationTrigger) (automation.Trigger, error) {
	trigger := automation.Trigger{
		TemplateID: row.TemplateID, TemplateConfig: storedTemplateConfig(row.TemplateConfigJson),
		GrantCeiling:        row.GrantCeiling,
		TargetInstanceScope: row.TargetInstanceScope,
		ID:                  row.ID,
		ProfileID:           row.ProfileID,
		Scope:               automation.Scope(strings.TrimSpace(row.Scope)),
		Name:                row.Name,
		AgentName:           row.AgentName,
		WorkspaceID:         automationNullStringValue(row.WorkspaceID),
		Prompt:              row.Prompt,
		Event:               row.Event,
		Enabled:             row.Enabled,
		Source:              automation.JobSource(strings.TrimSpace(row.Source)),
		WebhookID:           automationNullStringValue(row.WebhookID),
		EndpointSlug:        automationNullStringValue(row.EndpointSlug),
		WebhookSecretRef:    automationNullStringValue(row.WebhookSecretRef),
		TargetKind:          automation.TargetKind(strings.TrimSpace(row.TargetKind)),
	}
	if err := decodeAutomationJSON(row.FilterRulesJson, &trigger.FilterRules, "trigger.filter_rules"); err != nil {
		return automation.Trigger{}, err
	}
	if err := decodeAutomationFilter(row.Filter, &trigger.Filter); err != nil {
		return automation.Trigger{}, err
	}
	if err := decodeAutomationJSON(row.Retry, &trigger.Retry, "trigger.retry"); err != nil {
		return automation.Trigger{}, err
	}
	if err := decodeAutomationJSON(row.FireLimit, &trigger.FireLimit, "trigger.fire_limit"); err != nil {
		return automation.Trigger{}, err
	}
	loopTarget := automationLoopTargetRecord{
		workspaceID: row.LoopWorkspaceID, loopName: row.LoopName,
		inputCommand: row.LoopInputCommand,
		inputsRaw:    row.LoopInputs, inputMappingRaw: row.LoopInputMapping,
	}
	if err := decodeAutomationLoopTarget(
		loopTarget,
		trigger.TargetKind,
		&trigger.LoopTarget,
		"trigger.loop_target",
	); err != nil {
		return automation.Trigger{}, err
	}
	if err := assignAutomationTriggerTimestamps(&trigger, row.CreatedAt, row.UpdatedAt); err != nil {
		return automation.Trigger{}, err
	}
	return trigger, nil
}

func automationJobOverlayFromGenerated(row sqlcgen.AutomationJobOverlay) (automation.JobEnabledOverlay, error) {
	updatedAt, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return automation.JobEnabledOverlay{}, err
	}
	return automation.JobEnabledOverlay{
		JobID:           row.JobID,
		EnabledOverride: row.EnabledOverride,
		UpdatedAt:       updatedAt,
	}, nil
}

func automationTriggerOverlayFromGenerated(
	row sqlcgen.AutomationTriggerOverlay,
) (automation.TriggerEnabledOverlay, error) {
	updatedAt, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return automation.TriggerEnabledOverlay{}, err
	}
	return automation.TriggerEnabledOverlay{
		TriggerID:       row.TriggerID,
		EnabledOverride: row.EnabledOverride,
		UpdatedAt:       updatedAt,
	}, nil
}

func automationSchedulerParams(state automation.SchedulerState) sqlcgen.UpsertAutomationSchedulerStateParams {
	return sqlcgen.UpsertAutomationSchedulerStateParams{
		HeldForSignIn: boolInt64(state.HeldForSignIn),
		DeferredUntil: nullableAutomationTime(state.DeferredUntil),
		JobID:         state.JobID,
		NextRunAt:     nullableAutomationTime(state.NextRunAt),
		LastRunAt: nullableAutomationTime(
			state.LastRunAt,
		),
		LastScheduledAt:           nullableAutomationTime(state.LastScheduledAt),
		LastFireID:                state.LastFireID,
		ScheduleHash:              state.ScheduleHash,
		CatchUpPolicy:             string(state.CatchUpPolicy),
		MisfireGraceSeconds:       int64(state.MisfireGraceSeconds),
		ConsecutiveResumeFailures: int64(state.ConsecutiveResumeFailures),
		LastMisfireAt:             nullableAutomationTime(state.LastMisfireAt),
		MisfireCount:              int64(state.MisfireCount),
		UpdatedAt:                 store.FormatTimestamp(state.UpdatedAt),
	}
}

func automationSchedulerFromGenerated(row sqlcgen.AutomationSchedulerState) (automation.SchedulerState, error) {
	state := automation.SchedulerState{
		HeldForSignIn:             row.HeldForSignIn != 0,
		JobID:                     row.JobID,
		LastFireID:                strings.TrimSpace(row.LastFireID),
		ScheduleHash:              strings.TrimSpace(row.ScheduleHash),
		CatchUpPolicy:             automation.SchedulerCatchUpPolicy(strings.TrimSpace(row.CatchUpPolicy)),
		MisfireGraceSeconds:       int(row.MisfireGraceSeconds),
		ConsecutiveResumeFailures: int(row.ConsecutiveResumeFailures),
		MisfireCount:              int(row.MisfireCount),
	}
	var err error
	if state.DeferredUntil, err = parseNullableAutomationTime(row.DeferredUntil); err != nil {
		return automation.SchedulerState{}, err
	}
	if state.NextRunAt, err = parseNullableAutomationTime(row.NextRunAt); err != nil {
		return automation.SchedulerState{}, err
	}
	if state.LastRunAt, err = parseNullableAutomationTime(row.LastRunAt); err != nil {
		return automation.SchedulerState{}, err
	}
	if state.LastScheduledAt, err = parseNullableAutomationTime(row.LastScheduledAt); err != nil {
		return automation.SchedulerState{}, err
	}
	if state.LastMisfireAt, err = parseNullableAutomationTime(row.LastMisfireAt); err != nil {
		return automation.SchedulerState{}, err
	}
	state.UpdatedAt, err = store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return automation.SchedulerState{}, err
	}
	if err := state.Validate("scheduler_state"); err != nil {
		return automation.SchedulerState{}, err
	}
	return state, nil
}

func automationSQLiteBool(value any) (bool, error) {
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case int64:
		return typed != 0, nil
	case nil:
		return false, nil
	default:
		return false, fmt.Errorf("store: automation enabled value has SQLite type %T", value)
	}
}

func automationTriggerFromHydrated(row *sqlcgen.HydrateAutomationTriggerCatalogRow) (automation.Trigger, error) {
	enabled, err := automationSQLiteBool(row.Enabled)
	if err != nil {
		return automation.Trigger{}, err
	}
	return automationTriggerFromGenerated(&sqlcgen.AutomationTrigger{
		TemplateID: row.TemplateID, TemplateConfigJson: row.TemplateConfigJson, FilterRulesJson: row.FilterRulesJson,
		TargetInstanceScope: row.TargetInstanceScope,
		GrantCeiling:        row.GrantCeiling, ProfileID: row.ProfileID,
		ID: row.ID, Scope: row.Scope, Name: row.Name, AgentName: row.AgentName,
		WorkspaceID: row.WorkspaceID, Prompt: row.Prompt, Event: row.Event, Filter: row.Filter,
		Enabled: enabled, Retry: row.Retry, FireLimit: row.FireLimit, Source: row.Source,
		WebhookID: row.WebhookID, EndpointSlug: row.EndpointSlug, WebhookSecretRef: row.WebhookSecretRef,
		TargetKind: row.TargetKind, LoopWorkspaceID: row.LoopWorkspaceID, LoopName: row.LoopName,
		LoopInputs: row.LoopInputs, LoopInputMapping: row.LoopInputMapping,
		LoopInputCommand: row.LoopInputCommand,
		CreatedAt:        row.CreatedAt, UpdatedAt: row.UpdatedAt,
	})
}
