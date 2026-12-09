package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

type MoveTargetCheck struct {
	ChainRoot        MoveIdentity       `json:"chain_root,omitzero"`
	MoveID           string             `json:"move_id"`
	AccountID        string             `json:"account_id"`
	Source           MoveIdentity       `json:"source"`
	SourceSigningKID string             `json:"source_signing_kid"`
	Target           MoveComputer       `json:"target"`
	RepositoryKey    string             `json:"repository_key"`
	OriginURL        string             `json:"origin_url,omitempty"`
	ProfileID        string             `json:"profile_id"`
	Branch           string             `json:"branch"`
	Head             string             `json:"head,omitempty"`
	KnownCandidates  []string           `json:"known_candidates"`
	Session          MoveSessionSummary `json:"session"`
}

type MoveTargetInspection struct {
	ReleasePreview   *worktree.ReleasePreview `json:"release_preview,omitempty"`
	Target           MoveTarget
	TargetBranch     string
	BranchState      string
	ProfileName      string
	Prerequisites    worktree.MovePrerequisites
	SetupAllowanceMS int64
	Runtime          MoveRuntime
	PolicyDigest     string
	MissingProject   bool `json:"missing_project,omitzero"`
}

func moveBranchKey(source MoveIdentity) string {
	return source.ComputerID + "\x00" + source.SessionID
}

func (s *MoveService) CheckTarget(ctx context.Context, in MoveTargetCheck) (MoveTargetInspection, error) {
	if err := s.checkTargetAvailable(ctx); err != nil {
		return MoveTargetInspection{}, err
	}
	ws, profile, err := s.env.ResolveTarget(ctx, in.RepositoryKey, in.ProfileID)
	if MoveErrorCode(err) == "move_project_not_found" && in.OriginURL != "" && s.env.ResolveProjectProfile != nil {
		return s.inspectMissingProject(ctx, in)
	}
	if err != nil {
		return MoveTargetInspection{}, err
	}
	if _, err := s.readMoveKey(ctx, in.Source.ComputerID, in.AccountID, in.SourceSigningKID); err != nil {
		return MoveTargetInspection{}, err
	}
	target := MoveTarget{MoveComputer: in.Target, WorkspaceID: ws.ID, WorkspacePath: ws.Root, ProfileID: profile}
	runtime, err := s.resolveMoveRuntime(
		ctx,
		target,
		in.Session.AgentName,
		in.Session.PermissionPolicy,
		in.Session.Runtime,
	)
	if err != nil {
		return MoveTargetInspection{}, err
	}
	branch, err := s.worktrees.PlanMoveBranch(ctx, ws, in.Branch, moveBranchKey(in.Source))
	var preview *worktree.ReleasePreview
	if err != nil {
		prior, snapshot, err := s.findRetainedCheckout(ctx, ws, in.ChainRoot, in.Branch, err)
		if err != nil {
			if held, ok := errors.AsType[*worktree.ErrMoveBranchHeld](err); ok {
				return MoveTargetInspection{}, &MoveError{Code: moveBranchHeldCode,
					Cause: fmt.Errorf("local %s, incoming %s", held.Local, in.Head)}
			}
			return MoveTargetInspection{}, err
		}
		value, err := s.worktrees.PreviewRelease(ctx, snapshot.Checkout, s.checkoutExpectation(&prior, &snapshot))
		if err != nil {
			return MoveTargetInspection{}, err
		}
		branch, preview = in.Branch, &value
	}
	prerequisites, err := s.worktrees.CheckMovePrerequisites(ctx, ws, in.KnownCandidates)
	if err != nil {
		return MoveTargetInspection{}, err
	}
	state := "absent"
	if branch != in.Branch {
		state = "derived"
	} else if planner, ok := s.worktrees.(interface {
		MoveBranchState(context.Context, worktree.Workspace, string, string) (string, error)
	}); ok {
		state, err = planner.MoveBranchState(ctx, ws, branch, in.Head)
		if err != nil {
			return MoveTargetInspection{}, err
		}
	}
	if preview != nil {
		state = "held_by_retained_worktree"
	}
	profileName := profile
	if s.env.ProfileName != nil {
		profileName = s.env.ProfileName(ctx, profile)
	}
	policyDigest, err := MovePolicyDigest(in.Session)
	return MoveTargetInspection{
		Target:           target,
		TargetBranch:     branch,
		ReleasePreview:   preview,
		Prerequisites:    prerequisites,
		SetupAllowanceMS: ws.Worktrees.SetupTimeout.Milliseconds(),
		Runtime:          runtime,
		PolicyDigest:     policyDigest,
		BranchState:      state,
		ProfileName:      profileName,
	}, err
}

func (s *MoveService) readMoveKey(ctx context.Context, source, account, expectedKid string) (remoteproto.JWK, error) {
	item, err := s.env.AccountComputer(ctx, remoteproto.ComputerID(source))
	if errors.Is(err, ErrMoveSourceKeyInvalid) {
		return remoteproto.JWK{}, err
	}
	if err != nil {
		return remoteproto.JWK{}, fmt.Errorf("%w: %w", ErrMoveSourceKeyUnavailable, err)
	}
	if string(item.ID) == source && item.AccountID == account && item.SigningJWK == nil && item.SigningKID == "" {
		return remoteproto.JWK{}, ErrMoveSourceKeyUnavailable
	}
	if string(item.ID) != source || item.AccountID != account || item.SigningJWK == nil || item.SigningKID == "" ||
		(expectedKid != "" && item.SigningKID != expectedKid) {
		return remoteproto.JWK{}, ErrMoveSourceKeyInvalid
	}
	jwk := *item.SigningJWK
	kid, err := jwk.Thumbprint()
	if err != nil || jwk.D != "" || jwk.Kty != "OKP" || jwk.Crv != "Ed25519" || kid != item.SigningKID ||
		(jwk.Kid != "" && jwk.Kid != kid) {
		return remoteproto.JWK{}, ErrMoveSourceKeyInvalid
	}
	if _, err := jwk.PublicKey(); err != nil {
		return remoteproto.JWK{}, ErrMoveSourceKeyInvalid
	}
	return jwk, nil
}

// MovePartReader consumes parts in manifest order. Each returned reader is closed by Prepare.
type MovePartReader func(context.Context, MovePart) (io.ReadCloser, error)

type moveTargetResources struct {
	RetainedCheckout  *moveRetainedCheckout `json:",omitempty"`
	WorktreeID        string
	BranchUpdate      *worktree.MoveBranchUpdate
	AttachmentIDs     []string
	SetupError        string
	SetupState        worktree.SetupState
	MonitorsRecreated []string
	MonitorsCancelled []string
	CheckoutPath      string
	ArrivalPrompt     string
	ArrivalSettled    bool `json:"arrival_settled,omitempty"`
}

// Prepare verifies a whole payload and journals all external mutations before applying them.
func (s *MoveService) Prepare(
	ctx context.Context, manifest MoveManifest, controller string, open MovePartReader,
) (MovePreparedReceipt, error) {
	if open == nil {
		return MovePreparedReceipt{}, ErrMoveConflict
	}
	if err := s.validateMoveManifest(manifest); err != nil {
		return MovePreparedReceipt{}, err
	}
	data, digest, err := moveJSON(manifest)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	ctx, release, err := s.targetLock(ctx, manifest.MoveID)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	defer release()
	prior, found, err := s.journal.SessionMove(ctx, manifest.MoveID)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	if found && prior.Phase == store.MoveAbortUnverified {
		found, err = s.verifyPendingAbort(ctx, &prior)
		if err != nil {
			return MovePreparedReceipt{}, err
		}
	}
	if found {
		if prior.Role != store.MoveRoleTarget {
			return MovePreparedReceipt{}, ErrMoveConflict
		}
		if prior.Phase == store.MoveAborted {
			return MovePreparedReceipt{}, ErrMoveAborted
		}
		if prior.Attempt == manifest.Attempt {
			if prior.PayloadDigest != digest {
				return MovePreparedReceipt{}, ErrMoveConflict
			}
			if prior.Phase == store.MovePrepared || prior.Phase == store.MoveActive {
				var receipt MovePreparedReceipt
				if err := decodePreparedReceipt(&prior, &receipt); err != nil {
					return MovePreparedReceipt{}, err
				}
				for _, part := range manifest.Parts {
					if err := verifyMovePart(ctx, open, part, io.Discard); err != nil {
						return MovePreparedReceipt{}, err
					}
				}
				return receipt, s.touchMoveController(ctx, &prior, controller)
			}
			if prior.ErrorCode != "" {
				failure := &MoveError{Code: prior.ErrorCode}
				if prior.ErrorMessage != "" {
					failure.Cause = errors.New(prior.ErrorMessage)
				}
				return MovePreparedReceipt{}, failure
			}
			return MovePreparedReceipt{}, ErrMovePrepareInterrupted
		}
		if prior.Phase != store.MovePreparing || prior.ErrorCode == "" || manifest.Attempt != prior.Attempt+1 ||
			prior.SourceComputerID != manifest.Source.ComputerID || prior.SourceSessionID != manifest.Source.SessionID ||
			prior.TargetComputerID != manifest.Target.ComputerID || prior.Generation != manifest.Generation {
			return MovePreparedReceipt{}, ErrMoveConflict
		}
	} else if manifest.Attempt != 1 {
		return MovePreparedReceipt{}, ErrMoveConflict
	}
	ws, key, err := s.checkMovePrepare(ctx, manifest)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	id, err := s.manager.createSessionID("")
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	now := s.manager.now()
	row := store.SessionMove{
		MoveID:              manifest.MoveID,
		Role:                store.MoveRoleTarget,
		SessionID:           id,
		WorkspaceID:         ws.ID,
		ProfileID:           manifest.Target.ProfileID,
		Protocol:            manifest.Protocol,
		Phase:               store.MovePreparing,
		Attempt:             manifest.Attempt,
		PrepareStep:         "verifying",
		PayloadDigest:       digest,
		Generation:          manifest.Generation,
		ChainRootComputerID: manifest.ChainRoot.ComputerID,
		ChainRootSessionID:  manifest.ChainRoot.SessionID,
		SourceComputerID:    manifest.Source.ComputerID,
		SourceComputerName:  manifest.Source.Name,
		SourceSessionID:     manifest.Source.SessionID,
		TargetComputerID:    manifest.Target.ComputerID,
		TargetComputerName:  manifest.Target.Name,
		TargetSessionID:     id,
		SourceSigningKID:    manifest.SourceSigningKID,
		SourceSigningJWK:    key,
		SnapshotJSON:        string(data),
		CreatedAt:           now,
		UpdatedAt:           now,
		PhaseEnteredAt:      now,
	}
	setMoveController(&row, controller, now)
	if found {
		row.CreatedAt, row.UpdatedAt = prior.CreatedAt, prior.UpdatedAt
		err = s.update(ctx, &row, false)
	} else {
		err = s.journal.InsertSessionMove(ctx, row)
	}
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	receipt, err := s.materializeMoveTarget(ctx, &row, ws, manifest, open)
	if err == nil {
		return receipt, nil
	}
	if diverged, ok := errors.AsType[*worktree.ErrMoveBranchDiverged](err); ok {
		row.ErrorMessage = fmt.Sprintf("local %s, incoming %s", diverged.Local, diverged.Incoming)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	return MovePreparedReceipt{}, errors.Join(err, s.failMovePrepare(cleanup, &row, ws, targetPrepareFailure(err)))
}

func decodePreparedReceipt(row *store.SessionMove, receipt *MovePreparedReceipt) error {
	return json.Unmarshal([]byte(row.PreparedReceiptJSON), receipt)
}

func (s *MoveService) checkMovePrepare(ctx context.Context, manifest MoveManifest) (worktree.Workspace, string, error) {
	if err := s.checkTargetAvailable(ctx); err != nil {
		return worktree.Workspace{}, "", err
	}
	ws, profile, err := s.env.ResolveTarget(ctx, manifest.RepositoryKey, manifest.Target.ProfileID)
	if err != nil {
		return worktree.Workspace{}, "", err
	}
	if profile != manifest.Target.ProfileID {
		return worktree.Workspace{}, "", moveError("move_profile_unavailable")
	}
	if ws.ID != manifest.Target.WorkspaceID || ws.Root != manifest.Target.WorkspacePath ||
		ws.Worktrees.SetupTimeout.Milliseconds() != manifest.SetupAllowanceMS {
		return worktree.Workspace{}, "", ErrMoveConflict
	}
	runtime, err := s.resolveMoveRuntime(
		ctx,
		manifest.Target,
		manifest.Session.AgentName,
		manifest.Session.PermissionPolicy,
		manifest.Session.Runtime,
	)
	if err != nil {
		return worktree.Workspace{}, "", err
	}
	if runtime.Provider != manifest.Session.Runtime.Provider || runtime.Model != manifest.Session.Runtime.Model {
		return worktree.Workspace{}, "", ErrMoveConflict
	}
	jwk, err := s.readMoveKey(ctx, manifest.Source.ComputerID, manifest.AccountID, manifest.SourceSigningKID)
	if err != nil {
		return worktree.Workspace{}, "", err
	}
	key, err := moveJSONText(jwk)
	return ws, key, err
}

func (s *MoveService) validateMoveManifest(m MoveManifest) error {
	if _, err := remoteproto.MoveProtocol(m.Protocol); err != nil {
		return err
	}
	if !validMoveID(m.MoveID) || m.Attempt < 1 || m.Attempt > maxMoveAttempts || m.Generation < 1 ||
		m.AccountID == "" || m.Source.ComputerID == "" || m.Target.ComputerID == "" || m.Source.ComputerID == m.Target.ComputerID ||
		m.Source.SessionID == "" || m.Target.ProfileID == "" || m.SourceSigningKID == "" || m.Session.AgentName == "" ||
		m.ChainRoot.ComputerID == "" || m.ChainRoot.SessionID == "" || len(m.Parts) < 2 ||
		m.Parts[0].Name != moveBundlePart || m.Parts[1].Name != "transcript" {
		return ErrMoveConflict
	}
	policy, err := MovePolicyDigest(m.Session)
	if err != nil || policy != m.PolicyDigest {
		return errors.Join(moveError("move_policy_unsupported"), err)
	}
	remaining := s.options.MaxTranscriptBytes
	seen := make(map[string]bool, len(m.Parts))
	for i, part := range m.Parts {
		digest, err := hex.DecodeString(part.SHA256)
		if err != nil || len(digest) != sha256.Size || part.Bytes < 0 || seen[part.Name] {
			return ErrMoveConflict
		}
		seen[part.Name] = true
		if i == 0 {
			if part.Bytes > s.options.MaxBundleBytes {
				return moveError("move_bundle_too_large")
			}
			continue
		}
		if part.Bytes > remaining {
			return moveError("move_bundle_too_large")
		}
		remaining -= part.Bytes
		if i > 1 {
			id, ok := strings.CutPrefix(part.Name, "attachment/")
			if _, err := attachments.ParseAttachmentID(id); !ok || err != nil {
				return ErrMoveConflict
			}
		}
	}
	return nil
}

func stageMovePart(ctx context.Context, open MovePartReader, dir string, part MovePart) (err error) {
	path := filepath.Join(dir, filepath.FromSlash(part.Name))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := verifyMovePart(ctx, open, part, file); err != nil {
		return err
	}
	return file.Sync()
}

func verifyMovePart(ctx context.Context, open MovePartReader, part MovePart, dst io.Writer) (err error) {
	reader, err := open(ctx, part)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, digest), io.LimitReader(reader, part.Bytes+1))
	if err != nil {
		return err
	}
	if n != part.Bytes || hex.EncodeToString(digest.Sum(nil)) != part.SHA256 {
		return ErrMoveConflict
	}
	return nil
}

func targetPrepareFailure(err error) string {
	switch {
	case errors.Is(err, worktree.ErrMoveReleasePreviewStale):
		return "release_preview_stale"
	case errors.Is(err, worktree.ErrBranchHeld):
		return "move_branch_held"
	case errors.Is(err, worktree.ErrMoveCheckoutInUse):
		return "move_checkout_in_use"
	case errors.Is(err, worktree.ErrMoveBundlePrerequisiteMissing):
		return "move_bundle_prerequisite_missing"
	case errors.Is(err, ErrMoveConflict):
		return "move_conflict"
	}
	if code := MoveErrorCode(err); code != "" {
		return code
	}
	return moveFailureCode(err)
}
