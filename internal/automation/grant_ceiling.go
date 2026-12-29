package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (m *Manager) updateJobAuthor(ctx context.Context, current Job, job *Job) error {
	job.AuthoredBy, job.AuthorLevel, job.AuthorWordsJSON = current.AuthoredBy, current.AuthorLevel, current.AuthorWordsJSON
	job.AuthorInstanceID = current.AuthorInstanceID
	job.Warning, current.Warning = "", ""
	job.Source = current.Source
	next := *job
	ceiling := current.GrantCeiling
	current.GrantCeiling, next.GrantCeiling = "", ""
	current.Name, next.Name = "", ""
	current.Enabled, next.Enabled = false, false
	current.CreatedAt, next.CreatedAt = time.Time{}, time.Time{}
	current.UpdatedAt, next.UpdatedAt = time.Time{}, time.Time{}
	before, err := json.Marshal(current)
	if err != nil {
		return err
	}
	after, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		job.GrantCeiling = updatedGrant(ctx, ceiling, false)
		if job.DeliveryMode == DeliveryModeAct {
			job.GrantCeiling = ceiling
		}
		return nil
	}
	job.GrantCeiling = updatedGrant(ctx, ceiling, true)
	operatorInstruction := current.Prompt != next.Prompt ||
		(current.AuthoredBy == jobAuthorOperator && current.AuthorWordsJSON != "[]")
	return m.setJobAuthor(ctx, job, operatorInstruction)
}

func updatedTriggerGrant(ctx context.Context, current, next Trigger) (string, error) {
	ceiling := current.GrantCeiling
	current.GrantCeiling, next.GrantCeiling = "", ""
	current.Name, next.Name = "", ""
	current.Enabled, next.Enabled = false, false
	current.CreatedAt, next.CreatedAt = time.Time{}, time.Time{}
	current.UpdatedAt, next.UpdatedAt = time.Time{}, time.Time{}
	before, err := json.Marshal(current)
	if err != nil {
		return "", err
	}
	after, err := json.Marshal(next)
	if err != nil {
		return "", err
	}
	return updatedGrant(ctx, ceiling, !bytes.Equal(before, after)), nil
}

func updatedGrant(ctx context.Context, ceiling string, executableChanged bool) string {
	origin := workspaceaccess.OriginFromContext(ctx)
	if origin.Kind == workspaceaccess.ActorHuman {
		return workspaceaccess.Unrestricted
	}
	if !executableChanged {
		return ceiling
	}
	return workspaceaccess.NarrowGrant(ceiling, origin.Effective(workspaceaccess.Unrestricted))
}
