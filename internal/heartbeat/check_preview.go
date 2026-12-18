package heartbeat

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
)

const (
	CheckModeRun         = "run"
	CheckModeDryRun      = "dry_run"
	CheckModeReadPreview = "read_preview"
)

var (
	ErrConflictingCheckMode = errors.New("conflicting_check_mode")
	ErrInvalidCheckMode     = errors.New("invalid_check_mode")
	ErrPreviewFields        = errors.New("preview_fields_require_read_preview")
)

type CheckRequest struct {
	InstanceID         string
	Mode               string
	DryRun, CallerIsOp bool
	Instruction        string
	RequiredReads      []RequiredReadSpec
}

func (req *CheckRequest) Normalize() error {
	if req.DryRun {
		if req.Mode != "" && req.Mode != CheckModeDryRun {
			return ErrConflictingCheckMode
		}
		req.Mode = CheckModeDryRun
	}
	if req.Mode == "" {
		req.Mode = CheckModeRun
	}
	switch req.Mode {
	case CheckModeReadPreview:
		return model.ValidateRequiredReads(req.RequiredReads)
	case CheckModeDryRun, CheckModeRun:
		if req.Instruction != "" || req.RequiredReads != nil {
			return ErrPreviewFields
		}
		return nil
	default:
		return ErrInvalidCheckMode
	}
}

type CheckPreviewRecord struct {
	InstanceID, OccurrenceID, TriageSessionID string
	RequiredReads                             []RequiredReadSpec
	CallerIsOp                                bool
	CreatedAt, ExpiresAt                      time.Time
}

type CheckPreviewStore interface {
	CheckPreviewGate(context.Context, string, bool, int) (string, error)
	AdmitCheckPreview(context.Context, CheckPreviewRecord, int) (string, error)
	BindCheckPreviewSession(context.Context, string, string, string) (bool, error)
	CompleteCheckPreview(context.Context, *FinishRequest) error
	ListRunningCheckPreviews(context.Context) ([]CheckPreviewRecord, error)
}

func (s *CheckService) CheckWithOptions(ctx context.Context, req CheckRequest) (CheckResult, error) {
	if err := req.Normalize(); err != nil {
		return CheckResult{}, err
	}
	if req.Mode == CheckModeReadPreview {
		return s.preview(ctx, req)
	}
	state, err := s.store.WakeState(ctx, req.InstanceID)
	if err != nil {
		return CheckResult{}, err
	}
	return s.check(ctx, state, true, req.Mode == CheckModeDryRun)
}

func (s *CheckService) preview(ctx context.Context, req CheckRequest) (CheckResult, error) {
	repo, ok := s.store.(CheckPreviewStore)
	if !ok {
		return CheckResult{}, errors.New("heartbeat: preview storage is unavailable")
	}
	gate, err := repo.CheckPreviewGate(ctx, req.InstanceID, req.CallerIsOp, s.config.MaxConcurrent)
	if err != nil || gate != "" {
		return CheckResult{Gate: gate}, err
	}
	target, err := s.environment.ResolveCheck(ctx, req.InstanceID)
	if err != nil {
		return CheckResult{}, err
	}
	now := s.now()
	gate, err = s.checkGate(&target, true, now)
	if err != nil || gate != "" {
		return CheckResult{Gate: gate}, err
	}
	target.Preview = true
	target.RequiredReads = req.RequiredReads
	reason, err := s.environment.BeforeCheck(ctx, &target, checkManualSource)
	if err != nil {
		return CheckResult{}, err
	}
	if reason != "" {
		return CheckResult{Gate: checkHookCancelled}, nil
	}
	occurrence, err := store.NewID("read_preview")
	if err != nil {
		return CheckResult{}, err
	}
	record := CheckPreviewRecord{InstanceID: req.InstanceID, OccurrenceID: occurrence, CallerIsOp: req.CallerIsOp,
		RequiredReads: req.RequiredReads, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
	// Use the check lifetime and cancellation owner, without collecting or binding pending events.
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.closed {
		return CheckResult{}, errors.New("heartbeat: checks are not running")
	}
	if s.collecting[req.InstanceID] != nil {
		return CheckResult{Gate: checkNoSlot}, nil
	}
	gate, err = repo.AdmitCheckPreview(ctx, record, s.config.MaxConcurrent)
	if err != nil || gate != "" {
		return CheckResult{Gate: gate}, err
	}
	digest := CheckDigest{ReadPreview: true, Items: []DigestItem{{Key: "preview", Instruction: req.Instruction}}}
	dispatchCtx, cancel := context.WithTimeout(s.ctx, s.config.Timeout)
	s.running[req.InstanceID] = checkRun{preview: true, occurrence: occurrence, cancel: cancel}
	s.wg.Go(func() { s.dispatch(dispatchCtx, &target, digest, occurrence, checkManualSource) })
	return CheckResult{OccurrenceID: occurrence, State: "running", Preview: true}, nil
}

func (s *CheckService) recoverPreviews(ctx context.Context) error {
	repo, ok := s.store.(CheckPreviewStore)
	if !ok {
		return nil
	}
	rows, err := repo.ListRunningCheckPreviews(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.TriageSessionID != "" {
			if err := s.dispatcher.Stop(ctx, row.TriageSessionID); err != nil {
				return err
			}
		}
		req := &FinishRequest{InstanceID: row.InstanceID, OccurrenceID: row.OccurrenceID, Preview: true,
			Result: string(WakeResultFailed), Reason: string(WakeReasonTriageInterrupted), Now: s.now(),
			ReadStatus: string(WakeResultFailed)}
		if err := repo.CompleteCheckPreview(ctx, req); err != nil {
			return err
		}
	}
	return nil
}

func (s *CheckService) finishPreview(ctx context.Context, req *FinishRequest) error {
	repo, ok := s.store.(CheckPreviewStore)
	if !ok {
		return errors.New("heartbeat: preview storage is unavailable")
	}
	if err := repo.CompleteCheckPreview(ctx, req); err != nil {
		return err
	}
	total, failures := 0, 0
	if reader, ok := s.store.(callReader); ok {
		calls, err := reader.CheckInToolCalls(ctx, req.InstanceID, req.OccurrenceID)
		if err != nil {
			slog.WarnContext(
				ctx,
				"instance.check.preview_audit_unavailable",
				"occurrence_id",
				req.OccurrenceID,
				"error",
				err,
			)
			return nil
		}
		total = len(calls)
		for _, call := range calls {
			if call.Decision == checkInCallAllowed && call.Outcome == "error" {
				failures++
			}
		}
	}
	slog.InfoContext(ctx, "instance.check.read_preview_finished", "instance_id", req.InstanceID,
		"occurrence_id", req.OccurrenceID, "read_status", req.ReadStatus,
		"tool_calls", total, "error_calls", failures, "duration_ms", req.Duration.Milliseconds())
	return nil
}
