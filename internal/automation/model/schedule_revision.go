package model

import (
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
)

type ScheduleAction struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Instructions string `json:"instructions"`
	AutoAccept   bool   `json:"auto_accept"`
}

// ScheduleRevision excludes labels and runtime timestamps. Empty link fields preserve Act receipts.
func ScheduleRevision(job *Job, action *ScheduleAction) string {
	// Preserve the target fields of existing Act receipts. Check verifies the target against the instance.
	type actTarget struct {
		Profile, Workspace, Agent string
	}
	var target *actTarget
	if job.EffectiveDeliveryMode() == DeliveryModeAct {
		target = &actTarget{Profile: job.ProfileID, Workspace: job.WorkspaceID, Agent: job.AgentName}
	}
	data, err := json.Marshal(struct {
		Target                              *actTarget `json:",inline"`
		Author, Level, Grant, Words, Prompt string
		Reads                               []RequiredReadSpec
		ActionID, LinkedBy                  string          `json:",omitzero"`
		Action                              *ScheduleAction `json:",omitzero"`
		AuthorInstance                      string          `json:",omitzero"`
	}{
		ActionID: job.ActionID, LinkedBy: job.ActionLinkedBy, Action: action,
		Target: target,
		Author: job.AuthoredBy, Level: job.AuthorLevel, Grant: job.GrantCeiling,
		AuthorInstance: job.AuthorInstanceID(), Words: job.AuthorWordsJSON(),
		Prompt: job.Prompt, Reads: job.RequiredReads,
	}, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
