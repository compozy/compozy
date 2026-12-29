package automation

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// ErrActQuietWindow keeps a waiting receipt until the next permitted window.
var ErrActQuietWindow = errors.New("automation: quiet window")

func actRefusalStatus(err error) RunStatus {
	switch {
	case errors.Is(err, agentinstance.ErrPaused), errors.Is(err, agentinstance.ErrStarting),
		errors.Is(err, store.ErrDailyBudgetTurnBlocked), errors.Is(err, store.ErrDailyBudgetRecoveryPending),
		errors.Is(err, ErrActQuietWindow), errors.Is(err, ErrRunReservationConflict),
		errors.Is(err, ErrJobExpired), errors.Is(err, errActScheduleChanged):
		return RunCancelled
	default:
		return RunFailed
	}
}

// ActRuntime binds a schedule to a specific instance lineage and synthetic turn.
type ActRuntime interface {
	SelectActSession(context.Context, Job, string) (string, string, error)
	AdmitAct(context.Context, Job, Run) error
	EnqueueAutomationAct(context.Context, string, string, string) (store.SessionInputQueueEntry, error)
	AutomationActReceipt(context.Context, string, string) (string, string, error)
	TurnResult(context.Context, string, string) (session.TurnResult, error)
	EndAct(context.Context, Run) error
}

type actStore interface {
	GetRun(context.Context, string) (Run, error)
	StartAct(context.Context, Run) error
	ActByTurn(context.Context, string, string) (Run, error)
	FinishAct(context.Context, Run, map[string]any) (bool, error)
}

func (m *Manager) BindActRuntime(runtime ActRuntime) {
	m.dispatcher.act = runtime
}

func actRevision(job Job) string {
	if job.EffectiveDeliveryMode() != DeliveryModeAct {
		return ""
	}
	// Bind authorization and the instruction together. Projection timestamps can change on boot.
	data, err := json.Marshal(struct {
		Profile, Workspace, Agent, Author, Level, Grant, Words, Prompt string
		Reads                                                          any
		AuthorInstance                                                 string `json:",omitzero"`
	}{
		Profile: job.ProfileID, Workspace: job.WorkspaceID, Agent: job.AgentName,
		Author: job.AuthoredBy, Level: job.AuthorLevel, Grant: job.GrantCeiling,
		AuthorInstance: job.AuthorInstanceID, Words: job.AuthorWordsJSON, Prompt: job.Prompt, Reads: job.RequiredReads,
	}, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func isActRun(run Run) bool {
	revision, ok := run.Metadata["act_revision"].(string)
	return (ok && revision != "") || run.QueueMessageID != ""
}

func (d *Dispatcher) dispatchAct(ctx context.Context, req DispatchRequest, run *Run, attempt int) (*Run, error) {
	repo, ok := d.runs.(actStore)
	if !ok || d.act == nil {
		return d.finishRun(ctx, run, RunFailed, errors.New("automation: Act runtime unavailable"))
	}
	job := *req.Job
	if !isActRun(*run) || run.Metadata["act_revision"] != actRevision(job) {
		return d.finishRun(ctx, run, RunCancelled, errors.New("automation: schedule changed before dispatch"))
	}
	prompt, err := req.prompt()
	if err != nil {
		return d.finishRun(ctx, run, RunFailed, err)
	}
	prompt, canceled, err := d.dispatchPreFireHook(ctx, req, prompt, attempt)
	if err != nil {
		return d.finishRun(ctx, run, RunFailed, err)
	}
	if canceled {
		return d.finishRun(ctx, run, RunCancelled, nil)
	}
	sessionID, mainID, err := d.act.SelectActSession(ctx, job, run.ID)
	if err != nil {
		return d.finishRun(ctx, run, actRefusalStatus(err), err)
	}
	run.SessionID = sessionID
	run.Metadata["act_main_session"] = mainID
	run.Metadata["delivery_mode"] = DeliveryModeAct
	run.Metadata["actions"] = []any{}
	run.Metadata["act_prompt"] = prompt
	run.Metadata["required_reads"] = job.RequiredReads

	if err := repo.StartAct(ctx, *run); err != nil {
		current, readErr := repo.GetRun(ctx, run.ID)
		if readErr == nil && current.SessionID != "" {
			visible := publicRun(current)
			return &visible, nil
		}
		cleanup, cancel := persistenceContext(ctx)
		defer cancel()
		childErr := d.act.EndAct(cleanup, *run)
		delete(run.Metadata, "act_prompt")
		return d.finishRun(cleanup, run, actRefusalStatus(err), errors.Join(err, readErr, childErr))
	}
	run.Status = RunRunning
	updated, err := d.enqueueAct(ctx, repo, *run)
	if err != nil {
		visible := publicRun(updated)
		return &visible, err
	}
	if req.onAdmitted != nil {
		req.onAdmitted(publicRun(updated))
	}
	d.dispatchPostFireHook(ctx, req, publicRun(updated))
	visible := publicRun(updated)
	return &visible, nil
}

func (d *Dispatcher) enqueueAct(ctx context.Context, repo actStore, run Run) (Run, error) {
	prompt, ok := run.Metadata["act_prompt"].(string)
	if !ok || prompt == "" {
		return run, errors.New("automation: missing Act prompt")
	}
	prompt, err := actPrompt(run, prompt)
	if err != nil {
		return run, err
	}
	_, err = d.act.EnqueueAutomationAct(ctx, run.SessionID, run.ID, prompt)
	persisted, cancel := persistenceContext(ctx)
	defer cancel()
	current, readErr := repo.GetRun(persisted, run.ID)
	if readErr != nil {
		return run, readErr
	}
	if err != nil && current.QueueMessageID == "" && ctx.Err() == nil {
		current.Status, current.Error, current.EndedAt = RunFailed, err.Error(), new(d.now())
		_, finishErr := repo.FinishAct(persisted, current, nil)
		return current, errors.Join(err, finishErr, d.act.EndAct(persisted, current))
	}
	// A durable receipt owns this run even when delivery returns a late error.
	return current, nil
}
