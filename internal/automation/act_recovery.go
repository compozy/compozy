package automation

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// RecoverActRuns starts after the daemon restores the sessions and resource projections.
func (m *Manager) RecoverActRuns(ctx context.Context) error {
	m.mu.Lock()
	ids := m.pendingActs
	m.pendingActs = nil
	m.mu.Unlock()
	for _, id := range ids {
		run, err := m.store.GetRun(ctx, id)
		if errors.Is(err, ErrRunNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if run.Status != RunRunning && run.Status != RunScheduled {
			continue
		}
		if err := m.recoverAct(ctx, run); err != nil {
			return fmt.Errorf("automation: recover Act run %q: %w", id, err)
		}
	}
	return nil
}

func (m *Manager) recoverAct(ctx context.Context, run Run) error {
	runtime := m.dispatcher.act
	repo, ok := m.store.(actStore)
	if runtime == nil || !ok {
		return errors.New("automation: Act recovery unavailable")
	}
	if run.SessionID != "" {
		state, turn, err := runtime.AutomationActReceipt(ctx, run.SessionID, run.ID)
		if err != nil {
			return err
		}
		switch state {
		case "queued":
			return nil
		case "done":
			if turn == "" {
				return errors.New("automation: missing Act turn")
			}
			return m.SettleActTurn(ctx, session.PromptRunIdentity{SessionID: run.SessionID, TurnID: turn})
		case "due":
		default:
			return fmt.Errorf("automation: unexpected Act receipt %q", state)
		}
	}
	job, err := m.actJob(ctx, run)
	if err != nil {
		if run.SessionID != "" {
			return m.finishAct(ctx, run, RunCancelled, err.Error(), nil)
		}
		_, settleErr := m.store.SettleRun(ctx, run, RunCancelled, err.Error(), m.now())
		return settleErr
	}
	if run.SessionID != "" {
		if err := runtime.AdmitAct(ctx, job, run); err != nil {
			return m.finishAct(ctx, run, RunFailed, err.Error(), nil)
		}
		_, err = m.dispatcher.enqueueAct(ctx, repo, run)
	} else {
		req := DispatchRequest{Job: &job, Kind: DispatchKindSchedule, ReservedRun: &run}
		if run.FireID == "" {
			req.Kind = DispatchKindManual
		}
		if run.Status == RunScheduled && run.FireID != "" {
			_, err = m.dispatcher.Dispatch(ctx, req)
		} else {
			_, err = m.dispatcher.dispatchAct(ctx, req, &run, run.Attempt)
		}
	}
	if err != nil {
		current, lookupErr := repo.GetRun(ctx, run.ID)
		if lookupErr == nil && (current.Status == RunFailed || current.Status == RunCancelled) {
			return nil
		}
		return errors.Join(err, lookupErr)
	}
	return nil
}

func (m *Manager) actJob(ctx context.Context, run Run) (Job, error) {
	job, err := m.GetJob(ctx, run.JobID)
	if err != nil {
		return Job{}, err
	}
	if isJobExpired(job, m.now()) {
		return Job{}, ErrJobExpired
	}
	if job.ProfileID != run.ProfileID || run.Metadata["act_revision"] != actRevision(job) ||
		job.EffectiveDeliveryMode() != DeliveryModeAct || (!job.Enabled && run.FireID != "") {
		return Job{}, errors.New("automation: schedule changed before execution")
	}
	return job, nil
}

func (m *Manager) AdmitActTurn(ctx context.Context, sessionID, runID string) error {
	run, err := m.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if !isActRun(run) || run.Status != RunRunning || run.SessionID != sessionID || run.QueueSessionID != sessionID ||
		run.QueueMessageID != "job:"+runID {
		return ErrRunReservationConflict
	}
	job, err := m.actJob(ctx, run)
	if err == nil {
		err = m.dispatcher.act.AdmitAct(ctx, job, run)
	}
	if err != nil && ctx.Err() == nil {
		return errors.Join(err, m.finishAct(ctx, run, RunFailed, err.Error(), nil))
	}
	return err
}

func (m *Manager) SettleActTurn(ctx context.Context, identity session.PromptRunIdentity) error {
	return m.endActTurn(ctx, identity, "")
}

func (m *Manager) FailActInput(ctx context.Context, identity session.PromptRunIdentity, reason string) error {
	return m.endActTurn(ctx, identity, reason)
}

func (m *Manager) endActTurn(ctx context.Context, identity session.PromptRunIdentity, refusal string) error {
	repo, ok := m.store.(actStore)
	if !ok || identity.TurnID == "" {
		return nil
	}
	run, err := repo.ActByTurn(ctx, identity.SessionID, identity.TurnID)
	if errors.Is(err, ErrRunNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if refusal != "" {
		return m.finishAct(ctx, run, RunFailed, refusal, nil)
	}
	result, err := m.dispatcher.act.TurnResult(ctx, run.SessionID, run.TurnID)
	if err != nil {
		return err
	}
	details := map[string]any{"turn_id": run.TurnID}
	switch result.Outcome {
	case store.ReplyOutcomeCompleted:
		if err := verifyActReads(run, result.Text, details); err != nil {
			return m.finishAct(ctx, run, RunFailed, err.Error(), details)
		}
		return m.finishAct(ctx, run, RunCompleted, "", details)
	case store.ReplyOutcomeFailed:
		return m.finishAct(ctx, run, RunFailed, result.Error, details)
	case store.ReplyOutcomeCanceled:
		return m.finishAct(ctx, run, RunCancelled, result.Error, details)
	default:
		return nil
	}
}

func (m *Manager) finishAct(
	ctx context.Context,
	run Run,
	status RunStatus,
	reason string,
	details map[string]any,
) error {
	repo, ok := m.store.(actStore)
	if !ok {
		return errors.New("automation: missing Act store")
	}
	run.Status, run.Error, run.EndedAt = status, reason, new(m.now())
	changed, err := repo.FinishAct(ctx, run, details)
	if err != nil || !changed {
		return err
	}
	if done, ok := m.actWaiters.LoadAndDelete(run.ID); ok {
		if ready, valid := done.(chan struct{}); valid {
			close(ready)
		}
	}
	if run.FireID != "" && status == RunFailed {
		m.reviewFailedRun(ctx, run.ID)
	}
	if job, err := m.GetJob(ctx, run.JobID); err == nil {
		m.dispatcher.emitRunLifecycleHooks(ctx, DispatchRequest{Job: &job}, run, nil, false)
	}
	return m.dispatcher.act.EndAct(ctx, run)
}

func actPrompt(run Run, prompt string) (string, error) {
	raw, err := json.Marshal(run.Metadata["required_reads"])
	if err != nil {
		return "", err
	}
	if string(raw) == "[]" || string(raw) == "null" {
		return prompt, nil
	}
	return prompt + "\n\nComplete each required read. Count tool calls from 1. " +
		"Return a JSON object with read_evidence and answer. " +
		"Each read_evidence entry needs read_id, tool_id, call_seq, resource_ref, summary and complete.\n" +
		string(raw), nil
}

func verifyActReads(run Run, text string, details map[string]any) error {
	var record struct {
		Reads []model.RequiredReadSpec        `json:"required_reads"`
		Calls []agentinstance.CheckInToolCall `json:"actions"`
	}
	raw, err := json.Marshal(run.Metadata)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return err
	}
	if len(record.Reads) == 0 {
		return nil
	}
	var reply struct {
		Evidence []heartbeat.ReadEvidence `json:"read_evidence"`
	}
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		reply.Evidence = nil
	}
	var outcome heartbeat.TriageOutcome
	outcome.ReadEvidence = reply.Evidence
	out := heartbeat.VerifyRequiredReads(record.Reads, record.Calls, outcome)
	details["read_status"] = out.ReadStatus
	if len(out.UnsatisfiedReads) > 0 {
		details["unsatisfied_reads"] = out.UnsatisfiedReads
		return errors.New(heartbeat.ReasonIncompleteRead)
	}
	return nil
}
