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
	// Bind authorization and the instruction together. Projection timestamps can change on boot.
	data, err := json.Marshal(struct {
		Profile, Workspace, Agent, Author, Level, Grant, Words, Prompt string
		Reads                                                          any
		ActionID, LinkedBy                                             string          `json:",omitzero"`
		Action                                                         *ScheduleAction `json:",omitzero"`
		AuthorInstance                                                 string          `json:",omitzero"`
	}{
		ActionID: job.ActionID, LinkedBy: job.ActionLinkedBy, Action: action,
		Profile: job.ProfileID, Workspace: job.WorkspaceID, Agent: job.AgentName,
		Author: job.AuthoredBy, Level: job.AuthorLevel, Grant: job.GrantCeiling,
		AuthorInstance: job.AuthorInstanceID, Words: job.AuthorWordsJSON, Prompt: job.Prompt, Reads: job.RequiredReads,
	}, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
