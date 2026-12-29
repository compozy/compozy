package automation

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const jobAuthorOperator = "operator"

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

func (m *Manager) setJobAuthor(ctx context.Context, job *Job, operatorInstruction bool) error {
	job.AuthoredBy, job.AuthorLevel, job.AuthorWordsJSON, job.Warning = "", "", "", ""
	job.AuthorInstanceID = ""
	origin := workspaceaccess.OriginFromContext(ctx)
	if job.DeliveryMode != DeliveryModeAct && !(operatorInstruction && origin.Kind == workspaceaccess.ActorHuman &&
		job.TargetKind.Normalize() == TargetKindAgentInstance && job.Source == JobSourceDynamic) {
		return nil
	}
	words := []string{}
	switch {
	case job.Source == JobSourcePackage || job.Source == JobSourceConfig:
		job.AuthoredBy = string(job.Source)
	case origin.Kind == workspaceaccess.ActorExtension || origin.Kind == workspaceaccess.ActorApp:
		job.AuthoredBy = "package"
	case origin.Kind == workspaceaccess.ActorHuman:
		job.AuthoredBy = jobAuthorOperator
		if operatorInstruction {
			words = append(words, job.Prompt)
		}
	case origin.Kind == workspaceaccess.ActorAgentSession || origin.Kind == workspaceaccess.ActorRemoteAgent:
		job.AuthoredBy, job.AuthorLevel = "agent", origin.Level
		if err := config.PermissionMode(origin.Level).Validate("author_level"); err != nil {
			return err
		}
		prompt, author := m.operatorInstruction(origin)
		job.AuthorInstanceID = author
		if prompt != "" {
			words = append(words, prompt)
		}
	default:
		return errors.New("automation: Act mode requires a verified author")
	}
	encoded, err := json.Marshal(words)
	if err != nil {
		return err
	}
	job.AuthorWordsJSON = string(encoded)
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
