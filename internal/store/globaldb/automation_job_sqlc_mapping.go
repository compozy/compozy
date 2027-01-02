package globaldb

import (
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"strings"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func automationJobParams(job automation.Job) (sqlcgen.InsertAutomationJobParams, error) {
	scheduleJSON, taskJSON, retryJSON, fireLimitJSON, loopTarget, err := encodeJobRecord(job)
	if err != nil {
		return sqlcgen.InsertAutomationJobParams{}, err
	}
	task := sql.NullString{}
	if taskJSON != nil {
		taskText, ok := taskJSON.(string)
		if !ok {
			return sqlcgen.InsertAutomationJobParams{}, fmt.Errorf(
				"store: job.task encoded as %T, want string",
				taskJSON,
			)
		}
		task = nullableAutomationString(taskText)
	}
	loopInputs, err := nullableAutomationJSON(loopTarget.inputsJSON, "job.loop_inputs")
	if err != nil {
		return sqlcgen.InsertAutomationJobParams{}, err
	}
	loopInputMapping, err := nullableAutomationJSON(loopTarget.inputMappingJSON, "job.loop_input_mapping")
	if err != nil {
		return sqlcgen.InsertAutomationJobParams{}, err
	}
	check, err := json.Marshal(job.Precheck)
	if err != nil {
		return sqlcgen.InsertAutomationJobParams{}, fmt.Errorf("encode precheck: %w", err)
	}
	reads, err := json.Marshal(job.RequiredReads)
	if err != nil {
		return sqlcgen.InsertAutomationJobParams{}, err
	}
	return sqlcgen.InsertAutomationJobParams{
		PrecheckJson: string(check), RequiredReads: string(reads),
		FailureLimit:        int64(job.FailureLimit),
		TargetInstanceScope: job.TargetInstanceScope,
		ExpiresAt:           nullableAutomationTime(job.ExpiresAt),
		AuthorInstanceID:    job.AuthorInstanceID,
		ActionID:            job.ActionID, ActionLinkedBy: job.ActionLinkedBy,
		AuthoredBy:         job.AuthoredBy,
		AuthorLevel:        job.AuthorLevel,
		AuthorWordsJson:    job.AuthorWordsJSON,
		DeliveryMode:       job.EffectiveDeliveryMode(),
		RespectQuietWindow: boolInt64(job.RespectsQuietWindow()),
		GrantCeiling:       job.GrantCeiling,
		ProfileID:          job.ProfileID,
		ID:                 job.ID,
		Scope:              string(job.Scope),
		Name:               job.Name,
		AgentName:          job.AgentName,
		WorkspaceID:        nullableAutomationString(job.WorkspaceID),
		Prompt:             job.Prompt,
		Schedule:           nullableAutomationString(scheduleJSON),
		Task:               task,
		Enabled:            job.Enabled,
		Retry:              retryJSON,
		FireLimit:          fireLimitJSON,
		Source:             string(job.Source),
		TargetKind:         string(job.TargetKind),
		LoopWorkspaceID: nullableAutomationString(
			loopTarget.workspaceID,
		),
		LoopName:         nullableAutomationString(loopTarget.loopName),
		LoopInputs:       loopInputs,
		LoopInputMapping: loopInputMapping,
		LoopInputCommand: nullableAutomationString(loopTarget.inputCommand),
		CreatedAt:        store.FormatTimestamp(job.CreatedAt),
		UpdatedAt:        store.FormatTimestamp(job.UpdatedAt),
	}, nil
}

func automationJobUpdateParams(job automation.Job) (sqlcgen.UpdateAutomationJobParams, error) {
	insert, err := automationJobParams(job)
	if err != nil {
		return sqlcgen.UpdateAutomationJobParams{}, err
	}
	return sqlcgen.UpdateAutomationJobParams{
		TargetInstanceScope: insert.TargetInstanceScope,
		ExpiresAt:           insert.ExpiresAt,
		AuthorInstanceID:    insert.AuthorInstanceID,
		ActionID:            insert.ActionID, ActionLinkedBy: insert.ActionLinkedBy,
		AuthoredBy:         insert.AuthoredBy,
		AuthorLevel:        insert.AuthorLevel,
		AuthorWordsJson:    insert.AuthorWordsJson,
		DeliveryMode:       insert.DeliveryMode,
		RespectQuietWindow: insert.RespectQuietWindow,
		PrecheckJson:       insert.PrecheckJson, RequiredReads: insert.RequiredReads,
		FailureLimit:     insert.FailureLimit,
		GrantCeiling:     insert.GrantCeiling,
		Scope:            insert.Scope,
		Name:             insert.Name,
		AgentName:        insert.AgentName,
		WorkspaceID:      insert.WorkspaceID,
		Prompt:           insert.Prompt,
		Schedule:         insert.Schedule,
		Task:             insert.Task,
		Enabled:          insert.Enabled,
		Retry:            insert.Retry,
		FireLimit:        insert.FireLimit,
		Source:           insert.Source,
		TargetKind:       insert.TargetKind,
		LoopWorkspaceID:  insert.LoopWorkspaceID,
		LoopName:         insert.LoopName,
		LoopInputs:       insert.LoopInputs,
		LoopInputMapping: insert.LoopInputMapping,
		LoopInputCommand: insert.LoopInputCommand,
		UpdatedAt:        insert.UpdatedAt,
		ID:               job.ID,
	}, nil
}

func automationJobFromGenerated(row *sqlcgen.AutomationJob) (automation.Job, error) {
	expiry, err := parseNullableAutomationTime(row.ExpiresAt)
	if err != nil {
		return automation.Job{}, err
	}
	job := automation.Job{
		AuthorInstanceID: row.AuthorInstanceID,
		ActionID:         row.ActionID, ActionLinkedBy: row.ActionLinkedBy,
		AuthoredBy:          row.AuthoredBy,
		AuthorLevel:         row.AuthorLevel,
		AuthorWordsJSON:     row.AuthorWordsJson,
		TargetInstanceScope: row.TargetInstanceScope,
		ExpiresAt:           expiry,
		FailureLimit:        int(row.FailureLimit),
		GrantCeiling:        row.GrantCeiling,
		ID:                  row.ID,
		ProfileID:           row.ProfileID,
		Scope:               automation.Scope(strings.TrimSpace(row.Scope)),
		Name:                row.Name,
		AgentName:           row.AgentName,
		WorkspaceID:         automationNullStringValue(row.WorkspaceID),
		Prompt:              row.Prompt,
		Enabled:             row.Enabled,
		Source:              automation.JobSource(strings.TrimSpace(row.Source)),
		TargetKind:          automation.TargetKind(strings.TrimSpace(row.TargetKind)),
	}
	if err := decodeAutomationJSON(row.PrecheckJson, &job.Precheck, "job.precheck"); err != nil {
		return automation.Job{}, err
	}
	if job.TargetKind == automation.TargetKindAgentInstance {
		if err := json.Unmarshal([]byte(row.RequiredReads), &job.RequiredReads); err != nil {
			return automation.Job{}, err
		}
		job.DeliveryMode = row.DeliveryMode
		job.RespectQuietWindow = new(row.RespectQuietWindow != 0)
	}
	if err := decodeAutomationSchedule(row.Schedule, &job.Schedule); err != nil {
		return automation.Job{}, err
	}
	if err := decodeAutomationTaskConfig(row.Task, &job.Task); err != nil {
		return automation.Job{}, err
	}
	if err := decodeAutomationJSON(row.Retry, &job.Retry, "job.retry"); err != nil {
		return automation.Job{}, err
	}
	if err := decodeAutomationJSON(row.FireLimit, &job.FireLimit, "job.fire_limit"); err != nil {
		return automation.Job{}, err
	}
	loopTarget := automationLoopTargetRecord{
		workspaceID: row.LoopWorkspaceID, loopName: row.LoopName,
		inputCommand: row.LoopInputCommand,
		inputsRaw:    row.LoopInputs, inputMappingRaw: row.LoopInputMapping,
	}
	if err := decodeAutomationLoopTarget(loopTarget, job.TargetKind, &job.LoopTarget, "job.loop_target"); err != nil {
		return automation.Job{}, err
	}
	createdAt, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return automation.Job{}, err
	}
	updatedAt, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return automation.Job{}, err
	}
	job.CreatedAt, job.UpdatedAt = createdAt, updatedAt
	return job, nil
}

func automationJobFromHydrated(row *sqlcgen.HydrateAutomationJobCatalogRow) (automation.Job, error) {
	enabled, err := automationSQLiteBool(row.Enabled)
	if err != nil {
		return automation.Job{}, err
	}
	return automationJobFromGenerated(&sqlcgen.AutomationJob{
		AuthorInstanceID: row.AuthorInstanceID,
		ActionID:         row.ActionID, ActionLinkedBy: row.ActionLinkedBy,
		AuthoredBy:          row.AuthoredBy,
		AuthorLevel:         row.AuthorLevel,
		AuthorWordsJson:     row.AuthorWordsJson,
		TargetInstanceScope: row.TargetInstanceScope,
		ExpiresAt:           row.ExpiresAt,
		PrecheckJson:        row.PrecheckJson, RequiredReads: row.RequiredReads,
		DeliveryMode:       row.DeliveryMode,
		RespectQuietWindow: row.RespectQuietWindow,
		FailureLimit:       row.FailureLimit,
		GrantCeiling:       row.GrantCeiling,
		ProfileID:          row.ProfileID,
		ID:                 row.ID,
		Scope:              row.Scope,
		Name:               row.Name,
		AgentName:          row.AgentName,
		WorkspaceID:        row.WorkspaceID,
		Prompt:             row.Prompt,
		Schedule:           row.Schedule,
		Task:               row.Task,
		Enabled:            enabled,
		Retry:              row.Retry,
		FireLimit:          row.FireLimit,
		Source:             row.Source,
		TargetKind:         row.TargetKind,
		LoopWorkspaceID:    row.LoopWorkspaceID,
		LoopName:           row.LoopName,
		LoopInputs:         row.LoopInputs,
		LoopInputMapping:   row.LoopInputMapping,
		LoopInputCommand:   row.LoopInputCommand,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	})
}
