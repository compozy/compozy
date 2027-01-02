package automation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	jobAuthorOperator = "operator"
	jobAuthorAgent    = "agent"
)

// DeliveryModeWarning applies only to new instance jobs through v0.9.
const DeliveryModeWarning = "Warning: this schedule only checks and reports. " +
	"Use --delivery-mode act to run the instruction.\n" +
	"The default changes to act in v0.10.0."

// WithDeliveryDefault reports the compatibility default on the creation response only.
func WithDeliveryDefault(input, created Job) Job {
	if input.TargetKind.Normalize() == TargetKindAgentInstance && input.DeliveryMode == "" {
		created.DeliveryMode = input.EffectiveDeliveryMode()
		created.Warning = DeliveryModeWarning
	}
	return created
}

func (m *Manager) setJobAuthor(ctx context.Context, job *Job, previous *Job) error {
	if err := job.ValidateActionLink(); err != nil {
		return err
	}
	if err := authorizePrecheck(ctx, job, previous); err != nil {
		return err
	}
	newInstruction := previous == nil || previous.Prompt != job.Prompt
	prior := ""
	if !newInstruction && previous.AuthorWordsJSON() != "[]" {
		prior = previous.AuthorWordsJSON()
	}
	job.AuthoredBy, job.AuthorLevel, job.Warning = "", "", ""
	job.SetAuthorEvidence("", "")
	origin := workspaceaccess.OriginFromContext(ctx)
	if err := m.setActionAuthor(ctx, job, previous, origin); err != nil {
		return err
	}
	if job.DeliveryMode != DeliveryModeAct && ((!newInstruction && prior == "") ||
		origin.Kind != workspaceaccess.ActorHuman ||
		job.TargetKind.Normalize() != TargetKindAgentInstance || job.Source != JobSourceDynamic) {
		return nil
	}
	// Preserve verified evidence for the same instruction. A mode or timing change
	// does not prove that the operator wrote the text of an older schedule.
	words := []string{}
	if prior != "" && (origin.Kind == workspaceaccess.ActorHuman || origin.Kind == workspaceaccess.ActorAgentSession ||
		origin.Kind == workspaceaccess.ActorRemoteAgent) {
		if err := json.Unmarshal([]byte(prior), &words); err != nil {
			return err
		}
	}
	return m.applyJobAuthor(job, origin, newInstruction, words)
}

func (m *Manager) applyJobAuthor(job *Job, origin workspaceaccess.Origin, newInstruction bool, words []string) error {
	var instanceID string
	switch {
	case job.Source == JobSourcePackage || job.Source == JobSourceConfig:
		job.AuthoredBy = string(job.Source)
	case origin.Kind == workspaceaccess.ActorExtension || origin.Kind == workspaceaccess.ActorApp:
		job.AuthoredBy = "package"
	case origin.Kind == workspaceaccess.ActorHuman:
		job.AuthoredBy = jobAuthorOperator
		if newInstruction {
			words = append(words, job.Prompt)
		}
	case origin.Kind == workspaceaccess.ActorAgentSession || origin.Kind == workspaceaccess.ActorRemoteAgent:
		job.AuthoredBy, job.AuthorLevel = jobAuthorAgent, origin.Level
		if err := config.PermissionMode(origin.Level).Validate("author_level"); err != nil {
			return err
		}
		prompt, author := m.operatorInstruction(origin)
		instanceID = author
		if prompt != "" && !slices.Contains(words, prompt) {
			words = append(words, prompt)
		}
	default:
		return errors.New("automation: Act mode requires a verified author")
	}
	encoded, err := json.Marshal(words)
	if err != nil {
		return err
	}
	job.SetAuthorEvidence(instanceID, string(encoded))
	return nil
}

func (m *Manager) operatorInstruction(origin workspaceaccess.Origin) (string, string) {
	if origin.Kind != workspaceaccess.ActorAgentSession {
		return "", ""
	}
	sessions, ok := m.sessions.(interface {
		Get(string) (*session.Session, bool)
	})
	if !ok {
		return "", ""
	}
	active, ok := sessions.Get(origin.ID)
	if !ok {
		return "", ""
	}
	info := active.Info()
	if info.Lineage != nil && info.Lineage.ParentSessionID != "" {
		return active.CurrentOperatorInstruction(), ""
	}
	return active.CurrentOperatorInstruction(), info.InstanceID
}

func (m *Manager) setActionAuthor(ctx context.Context, job, previous *Job, origin workspaceaccess.Origin) error {
	job.ActionLinkedBy = ""
	if job.ActionID != "" {
		if err := m.validateAction(ctx, job); err != nil {
			return err
		}
		switch {
		case job.Source == JobSourceConfig || job.Source == JobSourcePackage:
			job.ActionLinkedBy = string(job.Source)
		case origin.Kind == workspaceaccess.ActorHuman:
			job.ActionLinkedBy = jobAuthorOperator
		case origin.Kind == workspaceaccess.ActorExtension || origin.Kind == workspaceaccess.ActorApp:
			job.ActionLinkedBy = "package"
		default:
			job.ActionLinkedBy = jobAuthorAgent
		}
		// Only an explicit link gives consent. A different caller who edits the schedule cannot inherit it.
		if previous != nil && previous.ActionID == job.ActionID && origin.Kind == workspaceaccess.ActorHuman {
			job.ActionLinkedBy = previous.ActionLinkedBy
		}
	}
	return nil
}
