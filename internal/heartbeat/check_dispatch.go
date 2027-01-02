package heartbeat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
)

type TriageOutcome struct {
	agentinstance.ReadAudit
	ToolsStatus            string
	Result, Reason, Detail string
	DeniedCalls            int64
	Report                 *agentinstance.ReportInput
	// NoSession reports that the bound session ID has no session.
	NoSession bool
}

// ErrTriageSessionNotFound reports that a bound session ID has no session.
var ErrTriageSessionNotFound = errors.New("heartbeat: triage session not found")

type TriageDispatcher interface {
	// Dispatch calls bind twice for the same ID. Reserve before session creation.
	// Confirm after startup and before the first prompt. Stop on either error.
	Dispatch(context.Context, *CheckTarget, CheckDigest, func(string) error) (TriageOutcome, error)
	// Stop returns ErrTriageSessionNotFound when the ID has no session.
	Stop(context.Context, string) error
}

func (s *CheckService) dispatch(
	ctx context.Context,
	target *CheckTarget,
	digest CheckDigest,
	occurrence, source string,
) {
	defer s.releaseCheck(target.Instance.ID, occurrence)
	started := s.now()
	target.FollowUpReads = newFollowUpReads(digest.FollowUps)
	target.FollowUpReads.bind(ctx, s.config.FollowUpTools, &target.Instance)
	// Reserve the session for tool policy first. Only the confirmation after startup
	// can claim the release, in the same transaction that checks cancellation.
	var releaseID string
	outcome, err := s.dispatcher.Dispatch(ctx, target, digest, func(sessionID string) error {
		if err := s.bindCheckSession(ctx, target, releaseID, occurrence, sessionID); err != nil {
			return err
		}
		releaseID = digest.releaseID
		return nil
	})
	if err != nil || ctx.Err() != nil {
		outcome = dispatchFailure(ctx, err, outcome)
	}
	now := s.now()
	authorityDigest, digestErr := AuthorityDigest(
		target.Policy.Frontmatter.CheckIns,
		AuthorityActions(target.Policy.Frontmatter.Actions), target.ReadOnlyTools,
	)
	if digestErr != nil && outcome.Result != string(WakeResultFailed) {
		outcome = failedTriage("triage_failed")
	}
	settleCtx, settleCancel := context.WithTimeout(context.WithoutCancel(s.ctx), s.config.Timeout)
	defer settleCancel()
	outcome = s.auditReads(settleCtx, target, occurrence, outcome)
	outcome = digest.alertReport(outcome)
	req := &FinishRequest{
		ObservedReadFailure: len(outcome.UnsatisfiedReads) > 0 && outcome.UnsatisfiedReads[0].Observed,
		FollowUps:           s.followUpChecks(settleCtx, target, occurrence, digest.FollowUps, outcome),
		DigestItemKeys:      digest.itemKeys(),
		SourceFailure:       digest.sourceFailureReport(),
		Preview:             target.Preview,
		Duration:            now.Sub(started),
		ReadAudit:           outcome.ReadAudit,
		Preferences:         target.Policy.Preferences,
		Scheduled:           target.Scheduled != nil,
		DeliveryMode:        digest.DeliveryMode,
		Actions:             target.Policy.Frontmatter.Actions,
		AuthorityDigest:     authorityDigest,
		DefinitionDir:       target.DefinitionDir,
		AutoAcceptPerDay:    s.config.AutoAcceptPerDay,
		QueueCap:            s.config.QueueCap,
		HasSources:          len(target.Policy.Preferences.Context.Sources) > 0,
		SourceMore:          digest.SourceMore,
		MinInterval:         s.config.MinInterval,
		UnattendedTurnLimit: s.config.UnattendedTurnLimit,
		QuietBackoffCap:     s.config.QuietBackoffCap,
		FatigueLimit:        int64(s.config.FatigueLimit),
		Interval:            s.checkInterval(&target.Policy),
		MaxInterval:         s.config.MaxInterval,
		InstanceID:          target.Instance.ID,
		OccurrenceID:        occurrence,
		Source:              source,
		Result:              outcome.Result,
		Reason:              outcome.Reason,
		Detail:              outcome.Detail,
		ToolsStatus:         outcome.ToolsStatus,
		DeniedCalls:         outcome.DeniedCalls,
		Digest:              digest.Fingerprint,
		AutomationCursor:    digest.AutomationCursor,
		Now:                 now,
		ExpiresAt:           now.Add(s.config.Retention),
		Report:              outcome.Report,
		NoSession:           outcome.NoSession,
	}
	if err := s.finish(settleCtx, req); err != nil {
		s.retainFinish(req)
	}
}

func (s *CheckService) bindCheckSession(
	ctx context.Context, target *CheckTarget, releaseID, occurrence, sessionID string,
) error {
	bind := s.store.BindTriage
	if releaseID != "" {
		repo, ok := s.store.(contentStore)
		if !ok || target.Preview {
			return errors.New("heartbeat: invalid content release")
		}
		bind = func(ctx context.Context, id, occurrence, sessionID string) (bool, error) {
			return repo.BindContentTriage(ctx, id, occurrence, sessionID, releaseID)
		}
	}
	if target.Preview {
		repo, ok := s.store.(CheckPreviewStore)
		if !ok {
			return errors.New("heartbeat: preview storage is unavailable")
		}
		bind = repo.BindCheckPreviewSession
	}
	bound, err := bind(ctx, target.Instance.ID, occurrence, sessionID)
	if err != nil {
		return err
	}
	if !bound {
		return errors.New("heartbeat: triage occurrence canceled before dispatch")
	}
	return nil
}

func (d CheckDigest) sourceFailureReport() *agentinstance.ReportInput {
	if len(d.failedSources) == 0 {
		return nil
	}
	payload, err := json.Marshal(
		map[string]string{
			"reason": "source_failed",
			"detail": "Could not read " + strings.Join(d.failedSources, ", ") + ".",
		},
	)
	if err != nil {
		return failedTriage("triage_failed").Report
	}
	return &agentinstance.ReportInput{Kind: reportKindFailure, Payload: payload}
}

func dispatchFailure(ctx context.Context, err error, outcome TriageOutcome) TriageOutcome {
	reason := "triage_failed"
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = "triage_timeout"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		reason = string(WakeReasonTriageInterrupted)
	}
	failure := failedTriage(reason)
	failure.DeniedCalls = outcome.DeniedCalls
	failure.NoSession = outcome.NoSession
	failure.ToolsStatus = outcome.ToolsStatus
	return failure
}

// ReasonTriageConfigUnavailable marks a check whose provider rejected the configured
// triage model or runtime options. It is a configuration diagnostic, not a check failure,
// so it never advances the failure streak that pauses an instance.
const ReasonTriageConfigUnavailable = "triage_config_unavailable"

const maxConfigUnavailableDetailRunes = 2000

// ConfigUnavailableTriage reports a provider configuration rejection with its diagnostic.
func ConfigUnavailableTriage(detail string) TriageOutcome {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "The provider rejected the heartbeat model or runtime options."
	}
	// Reports are capped at 64 KiB; a provider can list many choices or echo a long error.
	if runes := []rune(detail); len(runes) > maxConfigUnavailableDetailRunes {
		detail = string(runes[:maxConfigUnavailableDetailRunes]) + " (truncated)"
	}
	payload, err := json.Marshal(struct {
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}{Reason: ReasonTriageConfigUnavailable, Detail: detail})
	if err != nil {
		return failedTriage("triage_failed")
	}
	return TriageOutcome{
		Result: string(WakeResultFailed),
		Reason: ReasonTriageConfigUnavailable,
		Detail: detail,
		Report: &agentinstance.ReportInput{Kind: reportKindFailure, Payload: payload},
	}
}

func failedTriage(reason string) TriageOutcome {
	payload := `{"reason":"triage_failed","detail":"The proactive check failed."}`
	switch reason {
	case "triage_output_invalid":
		payload = `{"reason":"triage_output_invalid","detail":"The proactive check returned an invalid response."}`
	case "triage_unsupported":
		payload = `{"reason":"triage_unsupported","detail":"The provider does not support read-only triage."}`
	case "triage_timeout":
		payload = `{"reason":"triage_timeout","detail":"The proactive check timed out."}`
	case string(WakeReasonTriageInterrupted):
		payload = `{"reason":"triage_interrupted","detail":"The proactive check was interrupted."}`
	}
	return TriageOutcome{
		Result: string(WakeResultFailed),
		Reason: reason,
		Report: &agentinstance.ReportInput{Kind: reportKindFailure, Payload: []byte(payload)},
	}
}

func (s *CheckService) admitCheck(
	ctx context.Context,
	target *CheckTarget,
	digest CheckDigest,
	request AdmitRequest,
	source string,
) (CheckResult, error) {
	occurrence, err := store.NewID(source)
	if err != nil {
		return CheckResult{}, err
	}
	if request.Day == "" {
		loc, err := target.Policy.Preferences.DayLocation()
		if err != nil {
			return CheckResult{}, err
		}
		request.Day, request.TimeZone = request.Now.In(loc).Format(time.DateOnly), loc.String()
	}
	request.OccurrenceID = occurrence
	request.ExpiresAt = request.Now.Add(s.config.Retention)
	request.EventIDs = digest.EventIDs
	request.Scheduled = target.Scheduled != nil
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return CheckResult{}, errors.New("heartbeat: checks are stopped")
	}
	admitted, err := s.store.Admit(ctx, request)
	if err != nil {
		return CheckResult{}, err
	}
	if !admitted {
		return CheckResult{Gate: checkNoSlot}, nil
	}
	dispatchCtx, cancel := context.WithTimeout(s.ctx, s.config.Timeout)
	s.running[target.Instance.ID] = checkRun{occurrence: occurrence, cancel: cancel}
	s.wg.Go(func() { s.dispatch(dispatchCtx, target, digest, occurrence, source) })
	return CheckResult{OccurrenceID: occurrence}, nil
}

// CancelInstance stops the check owned by the instance after its pause commits.
func (s *CheckService) CancelInstance(ctx context.Context, id string) error {
	s.mu.Lock()
	if run := s.running[id]; run.preview {
		run.cancel()
	}
	if cancel := s.collecting[id]; cancel != nil {
		cancel()
	}
	s.mu.Unlock()
	state, err := s.store.WakeState(ctx, id)
	if err != nil {
		return err
	}
	if !state.Canceled || state.OccurrenceID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if run, ok := s.running[id]; ok && run.occurrence == state.OccurrenceID {
		run.cancel()
	}
	return nil
}

func (s *CheckService) releaseCheck(instanceID, occurrence string) {
	s.mu.Lock()
	run := s.running[instanceID]
	if run.occurrence == occurrence {
		run.cancel()
		delete(s.running, instanceID)
	}
	s.mu.Unlock()
}
