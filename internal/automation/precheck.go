package automation

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

var (
	ErrPrecheckNotApproved    = errors.New("automation: the precheck requires operator approval")
	ErrPrecheckPrivateAddress = errors.New("automation: the precheck cannot use a private address")
	ErrDiscardedEventNotFound = model.ErrDiscardedEventNotFound
)

type PrecheckOwner struct {
	ScheduledAt                             *time.Time
	Current                                 func() bool
	ID, Kind, WorkspaceID, ProfileID, Agent string
	Precheck                                Precheck
	Interval                                time.Duration
}

type PrecheckTestResult struct {
	Result      string `json:"result"`
	Checked     string `json:"checked"`
	ChangeCount int    `json:"change_count"`
}

type PrecheckResult struct {
	PrecheckTestResult
	More          bool
	Items         []source.Item
	Continuation  string
	Generation    int64
	FilteredCount int
}

type Prechecker interface {
	Poll(context.Context, PrecheckOwner, string) (PrecheckResult, error)
	RetryContinuation(context.Context, string, string, int64) (string, error)
	Commit(context.Context, PrecheckOwner, string) error
	Drop(context.Context, PrecheckOwner, string) error
}

type TriggerTemplate struct {
	ID, Source, Needs, Reader string
	Fields, Operators         []string
	Sample                    jsontext.Value
}

func NeedsPrecheckApproval(p *Precheck) bool {
	if p == nil {
		return false
	}
	switch p.Kind {
	case "script", "mcp":
		return true
	case "http":
		var input struct {
			VaultRef string `json:"vault_ref"`
		}
		return json.Unmarshal(p.With, &input) != nil || input.VaultRef != ""
	}
	return false
}

func authorizePrecheck(ctx context.Context, job, previous *Job) error {
	if p := job.Precheck; p != nil {
		if err := source.ValidatePrecheck(p.Kind, p.With); err != nil {
			return precheckError(err)
		}
	}
	if !NeedsPrecheckApproval(job.Precheck) ||
		workspaceaccess.OriginFromContext(ctx).Kind == workspaceaccess.ActorHuman {
		return nil
	}
	if previous != nil && previous.AgentName == job.AgentName && previous.WorkspaceID == job.WorkspaceID &&
		previous.ProfileID == job.ProfileID && samePrecheck(previous.Precheck, job.Precheck) {
		return nil
	}
	return ErrPrecheckNotApproved
}

func precheckError(err error) error {
	if e, ok := errors.AsType[*source.Error](err); ok {
		switch e.DiagnosticCode() {
		case "precheck_not_approved":
			return errors.Join(ErrPrecheckNotApproved, err)
		case "precheck_private_address":
			return errors.Join(ErrPrecheckPrivateAddress, err)
		}
	}
	return err
}
