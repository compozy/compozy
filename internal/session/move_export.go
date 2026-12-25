package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type MovePart struct {
	Name         string `json:"name"`
	Bytes        int64  `json:"bytes"`
	SHA256       string `json:"sha256"`
	Items        int    `json:"items,omitzero"`
	OmittedCount int    `json:"omitted_count,omitzero"`
	FileName     string `json:"file_name,omitempty"`
}

type MoveGit struct {
	Branch          string   `json:"branch"`
	TargetBranch    string   `json:"target_branch"`
	Head            string   `json:"head"`
	Index           string   `json:"index"`
	Worktree        string   `json:"worktree"`
	Prerequisites   []string `json:"prerequisites"`
	SelfContained   bool     `json:"self_contained"`
	UnpushedCommits int      `json:"unpushed_commits"`
	Staged          int      `json:"staged"`
	Unstaged        int      `json:"unstaged"`
}

type MoveManifest struct {
	Protocol           string               `json:"protocol"`
	MoveID             string               `json:"move_id"`
	AccountID          string               `json:"account_id"`
	Attempt            int64                `json:"attempt"`
	Generation         int64                `json:"generation"`
	ChainRoot          MoveIdentity         `json:"chain_root"`
	Source             MoveIdentity         `json:"source"`
	Target             MoveTarget           `json:"target"`
	SourceSigningKID   string               `json:"source_signing_kid"`
	Session            MoveSessionSummary   `json:"session"`
	RepositoryKey      string               `json:"repository_key"`
	OriginURL          string               `json:"origin_url"`
	Git                MoveGit              `json:"git"`
	Parts              []MovePart           `json:"parts"`
	Monitors           []MoveMonitor        `json:"monitors"`
	ContinuationPrompt string               `json:"continuation_prompt"`
	StoppedWriters     []MoveWriter         `json:"stopped_writers"`
	ReleaseRetained    *MoveReleaseRetained `json:"release_retained,omitempty"`
	SetupAllowanceMS   int64                `json:"setup_allowance_ms"`
	PolicyDigest       string               `json:"policy_digest"`
}

type moveExport struct {
	Manifest            MoveManifest
	Digest              string
	ForcedSelfContained bool
}

func (s *MoveService) freeze(ctx context.Context, id string) error {
	ctx, row, release, err := s.sourceLock(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	if row.Phase != store.MoveFreezing {
		return nil
	}
	freezeCtx, cancel := context.WithTimeout(ctx, max(0, row.DeadlineAt.Sub(s.manager.now())))
	defer cancel()
	if err := s.freezeSource(freezeCtx, &row); err != nil {
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer done()
		code, message := moveFailureCode(err), err.Error()
		if freezeCtx.Err() == context.DeadlineExceeded || !s.manager.now().Before(row.DeadlineAt) {
			code = moveTimeoutCode
			message = "The source computer did not finish in the time limit of session.move.phase_timeout. " + message
		}
		row.ErrorMessage = diagnostics.RedactAndBound(message, 2048)
		_, abortErr := s.decideSource(
			cleanup,
			&row,
			MoveDecisionInput{Decision: moveDecisionAbort, ErrorCode: code},
			true,
		)
		return errors.Join(err, abortErr)
	}
	return nil
}

func (s *MoveService) freezeSource(ctx context.Context, row *store.SessionMove) error {
	snapshot, admission, err := decodeMoveSource(row)
	if err != nil {
		return err
	}
	info, err := s.manager.Status(ctx, row.SessionID)
	if err != nil {
		return err
	}
	releaseWriters, err := s.manager.lockMoveWriters(ctx, row.SessionID)
	if err != nil {
		return err
	}
	defer releaseWriters()
	current, err := s.env.ListWriters(ctx, info)
	if err != nil {
		return &MoveError{Code: moveWriterStopFailedCode, Cause: err}
	}
	if err := s.checkSourceEligibility(ctx, info); err != nil {
		return err
	}
	writers, err := readMoveWriters(row)
	if err != nil {
		return err
	}
	if !moveWritersCovered(current, writers.Confirmed) {
		return s.askMoveWriters(ctx, row, writers, current)
	}
	if err := s.worktrees.CheckMoveHistory(ctx, snapshot.Checkout, admission.KnownCommits); err != nil {
		return fmt.Errorf("recheck Git history before stopping the session: %w", err)
	}
	snapshot.WasActive = info.State == StateActive
	if snapshot.WasActive {
		if err := s.stopMoveSourceProvider(ctx, row, &snapshot); err != nil {
			return err
		}
	}
	if err := s.stopMoveWriters(ctx, row, info, &writers, current); err != nil {
		return err
	}
	monitors, err := s.env.ListMonitors(ctx, row.SessionID)
	if err != nil {
		return err
	}
	row.MonitorsJSON, err = moveJSONText(monitors)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.moveDirectory(row), 0o700); err != nil {
		return err
	}
	capture, err := s.worktrees.CaptureForMove(ctx, snapshot.Checkout, worktree.CaptureOptions{
		MoveID: row.MoveID, BundlePath: s.bundlePath(row, 1), MaxBundleBytes: s.options.MaxBundleBytes,
		KnownCommits: admission.KnownCommits,
		BeforeSnapshotRefs: func(ctx context.Context, capture worktree.MoveCapture) error {
			snapshot.Capture = capture
			return s.persistMoveSnapshot(ctx, row, &snapshot)
		},
	})
	if err != nil {
		return err
	}
	snapshot.Capture = capture
	if err := s.persistMoveSnapshot(ctx, row, &snapshot); err != nil {
		return err
	}
	parts, err := s.exportMoveTranscript(ctx, row)
	if err != nil {
		return err
	}
	manifest := moveManifest(row, &snapshot, admission, writers, monitors, parts)
	manifest.Attempt = 1
	_, err = s.recordExport(ctx, row, &snapshot, &manifest, false)
	return err
}

func (s *MoveService) persistMoveSnapshot(
	ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot,
) error {
	data, err := moveJSONText(snapshot)
	if err != nil {
		return fmt.Errorf("encode move snapshot: %w", err)
	}
	row.SnapshotJSON = data
	if err := s.update(ctx, row, false); err != nil {
		return fmt.Errorf("persist move snapshot: %w", err)
	}
	return nil
}

func (s *MoveService) stopMoveSourceProvider(
	ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot,
) error {
	snapshot.ProviderStopRequested = true
	if err := s.persistMoveSnapshot(ctx, row, snapshot); err != nil {
		return err
	}
	return s.manager.StopWithCause(ctx, row.SessionID, CauseMove, "")
}

func (s *MoveService) stopMoveWriters(
	ctx context.Context, row *store.SessionMove, info *Info, writers *moveWriters, current []MoveWriter,
) error {
	stopCtx, cancelStop := context.WithTimeout(ctx, s.options.WriterStopTimeout)
	defer cancelStop()
	for _, writer := range current {
		if err := s.env.StopWriter(stopCtx, info, writer); err != nil {
			return &ErrMoveWriterStopFailed{Writer: writer, Cause: err}
		}
		writers.Stopped = append(writers.Stopped, writer)
		data, err := moveJSONText(writers)
		if err != nil {
			return err
		}
		row.WritersJSON = data
		if err := s.update(ctx, row, false); err != nil {
			return err
		}
	}
	// A child terminal could have started another process before it exited.
	// Never capture over an unreviewed writer or stop it without consent.
	if slices.ContainsFunc(current, func(w MoveWriter) bool {
		return w.OwnerSessionID != "" && w.OwnerSessionID != info.ID
	}) {
		remaining, err := s.env.ListWriters(ctx, info)
		if err != nil {
			return &MoveError{Code: moveWriterStopFailedCode, Cause: err}
		}
		if len(remaining) != 0 {
			return &ErrMoveWritersChanged{Current: remaining, Revision: row.WritersRevision}
		}
	}
	return nil
}

type ErrMoveWritersChanged struct {
	Current  []MoveWriter
	Revision int64
}

func (*ErrMoveWritersChanged) Error() string { return moveWritersChangedCode }

type ErrMoveWriterStopFailed struct {
	Writer MoveWriter
	Cause  error
}

func (e *ErrMoveWriterStopFailed) Error() string { return "move_writer_stop_failed: " + e.Writer.Name }
func (e *ErrMoveWriterStopFailed) Unwrap() error { return e.Cause }

func moveFailureCode(err error) string {
	if coded, ok := errors.AsType[*MoveError](err); ok {
		return coded.Code
	}
	if _, ok := errors.AsType[*ErrMoveWritersChanged](err); ok {
		return moveWritersChangedCode
	}
	if _, ok := errors.AsType[*ErrMoveWriterStopFailed](err); ok {
		return "move_writer_stop_failed"
	}
	if _, ok := errors.AsType[*worktree.ErrMoveBundleTooLarge](err); ok {
		return "move_bundle_too_large"
	}
	if errors.Is(err, worktree.ErrMoveShallowRepository) {
		return worktree.ErrMoveShallowRepository.Error()
	}
	if errors.Is(err, worktree.ErrMoveOperationInProgress) {
		return worktree.ErrMoveOperationInProgress.Error()
	}
	if errors.Is(err, worktree.ErrMoveCaptureUnstable) {
		return "move_capture_unstable"
	}
	return "move_prepare_interrupted"
}

func moveManifest(
	row *store.SessionMove, snapshot *moveSourceSnapshot, admission MoveAdmission, writers moveWriters,
	monitors []MoveMonitor, parts []MovePart,
) MoveManifest {
	capture := snapshot.Capture
	session := snapshot.Session
	session.Runtime = admission.Runtime
	return MoveManifest{
		Protocol:   row.Protocol,
		MoveID:     row.MoveID,
		AccountID:  snapshot.AccountID,
		Generation: row.Generation,
		Source: MoveIdentity{
			MoveComputer: MoveComputer{ComputerID: row.SourceComputerID, Name: row.SourceComputerName},
			SessionID:    row.SourceSessionID,
		},
		ChainRoot: MoveIdentity{
			MoveComputer: MoveComputer{ComputerID: row.ChainRootComputerID},
			SessionID:    row.ChainRootSessionID,
		},
		Target:           admission.Target,
		SourceSigningKID: row.SourceSigningKID,
		Session:          session,
		RepositoryKey:    snapshot.RepositoryKey,
		OriginURL:        snapshot.OriginURL,
		Git: MoveGit{
			Branch:          capture.Branch,
			TargetBranch:    admission.TargetBranch,
			Head:            capture.Head,
			Index:           capture.IndexCommit,
			Worktree:        capture.WorktreeCommit,
			Prerequisites:   capture.Prerequisites,
			SelfContained:   capture.SelfContained,
			UnpushedCommits: capture.UnpushedCommits,
			Staged:          capture.Staged,
			Unstaged:        capture.Unstaged,
		},
		Parts:              append([]MovePart{moveBundlePart(capture)}, parts...),
		Monitors:           monitors,
		ContinuationPrompt: admission.ContinuationPrompt,
		StoppedWriters:     writers.Stopped,
		ReleaseRetained:    admission.ReleaseRetained,
		SetupAllowanceMS:   admission.SetupAllowanceMS,
		PolicyDigest:       admission.PolicyDigest,
	}
}

func moveBundlePart(c worktree.MoveCapture) MovePart {
	return MovePart{Name: moveBundlePartName, Bytes: c.BundleBytes, SHA256: c.BundleSHA256}
}

func (s *MoveService) bundlePath(row *store.SessionMove, attempt int64) string {
	return filepath.Join(filepath.Dir(s.moveDirectory(row)), row.MoveID+"."+strconv.FormatInt(attempt, 10)+".bundle")
}

func (s *MoveService) recordExport(
	ctx context.Context, row *store.SessionMove, snapshot *moveSourceSnapshot, manifest *MoveManifest, forced bool,
) (MoveManifest, error) {
	_, digest, err := moveJSON(manifest)
	if err != nil {
		return MoveManifest{}, err
	}
	snapshot.Attempts = append(
		snapshot.Attempts,
		moveExport{Manifest: *manifest, Digest: digest, ForcedSelfContained: forced},
	)
	row.SnapshotJSON, err = moveJSONText(snapshot)
	if err != nil {
		return MoveManifest{}, err
	}
	now := s.manager.now()
	row.Phase, row.PhaseEnteredAt = store.MoveExporting, now
	row.DeadlineAt, row.SetupStartedAt = now.Add(s.options.PhaseTimeout), time.Time{}
	row.Attempt, row.PayloadDigest, row.BundlePath = manifest.Attempt, digest, s.bundlePath(row, manifest.Attempt)
	return *manifest, s.update(ctx, row, false)
}

func (s *MoveService) Export(
	ctx context.Context,
	id, controller string,
	attempt int64,
	selfContained bool,
) (MoveManifest, error) {
	ctx, row, release, err := s.sourceLock(ctx, id)
	if err != nil {
		return MoveManifest{}, err
	}
	defer release()
	if row.Phase != store.MoveExporting || attempt < 1 || attempt > maxMoveAttempts {
		return MoveManifest{}, ErrMoveConflict
	}
	if !s.manager.now().Before(row.DeadlineAt) {
		return MoveManifest{}, moveError("move_timeout")
	}
	snapshot, admission, err := decodeMoveSource(&row)
	if err != nil {
		return MoveManifest{}, err
	}
	setMoveController(&row, controller, s.manager.now())
	if attempt <= row.Attempt {
		exported := snapshot.Attempts[attempt-1]
		if attempt > 1 && exported.ForcedSelfContained != selfContained {
			return MoveManifest{}, ErrMoveConflict
		}
		return exported.Manifest, s.update(ctx, &row, false)
	}
	if attempt != row.Attempt+1 {
		return MoveManifest{}, ErrMoveConflict
	}
	previous := snapshot.Attempts[row.Attempt-1].Manifest
	known := admission.KnownCommits
	if selfContained || previous.Git.SelfContained {
		known = nil
	}
	capture := snapshot.Capture
	capture.BundlePath = s.bundlePath(&row, attempt)
	exportCtx, cancel := context.WithTimeout(ctx, max(0, row.DeadlineAt.Sub(s.manager.now())))
	defer cancel()
	rebundled, err := s.worktrees.RebundleForMove(exportCtx, snapshot.Checkout, capture, known)
	if err != nil {
		return MoveManifest{}, err
	}
	previous.Attempt = attempt
	previous.Git.Prerequisites, previous.Git.SelfContained = rebundled.Prerequisites, rebundled.SelfContained
	previous.Parts = slices.Clone(previous.Parts)
	previous.Parts[0] = moveBundlePart(rebundled)
	manifest, err := s.recordExport(ctx, &row, &snapshot, &previous, selfContained)
	if err != nil {
		err = errors.Join(err, removeMoveFile(capture.BundlePath))
	}
	return manifest, err
}

// Payload returns a manifest and private paths to stream in the order of its parts.
func (s *MoveService) Payload(ctx context.Context, id string, attempt int64) (MoveManifest, []string, error) {
	row, err := s.Journal(ctx, id)
	if err != nil {
		return MoveManifest{}, nil, err
	}
	if row.Role != store.MoveRoleSource || row.Phase != store.MoveExporting || attempt < 1 || attempt > row.Attempt {
		return MoveManifest{}, nil, ErrMoveConflict
	}
	var snapshot moveSourceSnapshot
	if err := json.Unmarshal([]byte(row.SnapshotJSON), &snapshot); err != nil {
		return MoveManifest{}, nil, err
	}
	manifest := snapshot.Attempts[attempt-1].Manifest
	paths := []string{s.bundlePath(&row, attempt)}
	for _, part := range manifest.Parts[1:] {
		paths = append(paths, filepath.Join(s.moveDirectory(&row), filepath.FromSlash(part.Name)))
	}
	return manifest, paths, nil
}

func removeMoveFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove move file: %w", err)
	}
	return nil
}
