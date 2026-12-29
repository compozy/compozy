package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

func (s *MoveService) materializeMoveTarget(
	ctx context.Context, row *store.SessionMove, ws worktree.Workspace, manifest *MoveManifest, open MovePartReader,
) (MovePreparedReceipt, error) {
	dir := filepath.Join(s.manager.homePaths.SessionsDir, row.SessionID)
	stage := filepath.Join(dir, "move-prepare")
	var copied movedTranscript
	data, err := stageMoveTarget(ctx, open, dir, stage, manifest, &copied)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	// All payload bytes are verified. The target owns import and setup from here.
	// A disconnected controller cannot activate the resulting prepared session.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx),
		s.options.PhaseTimeout+time.Duration(manifest.SetupAllowanceMS)*time.Millisecond)
	defer cancel()
	stop := context.AfterFunc(s.manager.fallbackLifecycleContext(), cancel)
	defer stop()
	resources := moveTargetResources{
		WorktreeID: "wt_" + row.MoveID[3:] + "_" + row.SessionID,
	}
	if err := s.prepareRetainedCheckout(ctx, row, &resources, ws, manifest); err != nil {
		return MovePreparedReceipt{}, err
	}
	item, err := s.worktrees.ImportMove(ctx, ws, worktree.ImportInput{
		Capture: worktree.MoveCapture{
			MoveID:         row.MoveID,
			Branch:         manifest.Git.Branch,
			Head:           manifest.Git.Head,
			IndexCommit:    manifest.Git.Index,
			WorktreeCommit: manifest.Git.Worktree,
			BundlePath:     filepath.Join(stage, "bundle"),
			BundleBytes:    manifest.Parts[0].Bytes,
			BundleSHA256:   manifest.Parts[0].SHA256,
			MaxBundleBytes: s.options.MaxBundleBytes,
			SelfContained:  manifest.Git.SelfContained,
			Prerequisites:  manifest.Git.Prerequisites,
		},
		TargetBranch: manifest.Git.TargetBranch,
		BranchKey:    moveBranchKey(manifest.Source),
		Create: worktree.CreateOptions{
			ID:        resources.WorktreeID,
			ProfileID: row.ProfileID,
			Name:      manifest.Git.TargetBranch,
		},
		OnStep: func(ctx context.Context, step string) error {
			row.PrepareStep = step
			return s.update(ctx, row, false)
		},
		BeforeBranchUpdate: func(ctx context.Context, update worktree.MoveBranchUpdate) error {
			resources.BranchUpdate = &update
			return s.writeMoveTargetResources(ctx, row, &resources)
		},
	})
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	resources.SetupError, resources.SetupState, resources.CheckoutPath = item.SetupError, item.SetupState, item.Path
	if err := s.writeMoveTargetResources(ctx, row, &resources); err != nil {
		return MovePreparedReceipt{}, err
	}
	if err := s.installMovedAttachments(ctx, row, &resources, &copied, manifest.Parts[2:], stage); err != nil {
		return MovePreparedReceipt{}, err
	}
	if err := fileutil.AtomicWriteFile(filepath.Join(dir, movedTranscriptFile), data, 0o600); err != nil {
		return MovePreparedReceipt{}, err
	}
	permissionWarnings, err := s.registerPreparedSession(ctx, row, manifest, copied, item, ws.AdditionalDirs)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	if len(permissionWarnings) > 0 {
		// The prepare-time resolution is authoritative for the stored policy and
		// launch roots. Record the drift in logs; the signed receipt shape is kept
		// unchanged so an older coordinator relaying it cannot break its digest.
		s.manager.logger.Warn("session move prepared with unavailable additional directories",
			"move_id", row.MoveID, "warnings", permissionWarnings)
	}
	if err := os.RemoveAll(stage); err != nil {
		return MovePreparedReceipt{}, err
	}
	return s.recordPreparedTarget(ctx, row, manifest.PolicyDigest)
}

func (s *MoveService) recordPreparedTarget(
	ctx context.Context, row *store.SessionMove, policyDigest string,
) (MovePreparedReceipt, error) {
	receipt := MovePreparedReceipt{
		MoveID: row.MoveID, ComputerID: row.TargetComputerID, SessionID: row.SessionID, Attempt: row.Attempt,
		ManifestDigest: row.PayloadDigest, SourceSigningKID: row.SourceSigningKID, ProfileID: row.ProfileID,
		PolicyDigest: policyDigest,
	}
	data, err := moveJSONText(receipt)
	if err != nil {
		return MovePreparedReceipt{}, err
	}
	row.PreparedReceiptJSON = data
	row.Phase, row.PhaseEnteredAt = store.MovePrepared, s.manager.now()
	if err := s.update(ctx, row, false); err != nil {
		row.Phase, row.PreparedReceiptJSON = store.MovePreparing, ""
		return MovePreparedReceipt{}, err
	}
	return receipt, nil
}

func stageMoveTarget(
	ctx context.Context, open MovePartReader, dir, stage string, manifest *MoveManifest, copied *movedTranscript,
) ([]byte, error) {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(stage, "attachment"), 0o700); err != nil {
		return nil, err
	}
	for _, part := range manifest.Parts {
		if err := stageMovePart(ctx, open, stage, part); err != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(filepath.Join(stage, "transcript"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, copied); err != nil {
		return nil, err
	}
	if copied.Generation != manifest.Generation || copied.ChainRoot != manifest.ChainRoot {
		return nil, ErrMoveConflict
	}
	return data, nil
}

func (s *MoveService) registerPreparedSession(
	ctx context.Context,
	row *store.SessionMove,
	manifest *MoveManifest,
	copied movedTranscript,
	checkout worktree.Worktree,
	additionalDirs []string,
) ([]MovePermissionWarning, error) {
	runtime := manifest.Session.Runtime
	policy, permissionWarnings := resolveTargetMovePermissionPolicy(
		manifest.Session.PermissionPolicy, manifest.Target.WorkspacePath, additionalDirs,
	)
	meta := store.SessionMeta{
		ID:              row.SessionID,
		ProfileID:       row.ProfileID,
		WorkspaceID:     row.WorkspaceID,
		Name:            manifest.Session.Title,
		AgentName:       manifest.Session.AgentName,
		Provider:        runtime.Provider,
		Model:           runtime.Model,
		ReasoningEffort: runtime.ReasoningEffort,
		Speed:           runtime.Speed,
		RuntimeStatus:   store.SessionRuntimeUnbound,
		SessionType: string(
			SessionTypeUser,
		),
		State:     string(StateStopped),
		CreatedAt: row.CreatedAt,
		UpdatedAt: s.manager.now(),
		SessionProviderExecutionState: &store.SessionProviderExecutionState{
			EffectivePermissions: string(manifest.Session.PermissionMode),
		},
		Lineage: store.NormalizeSessionLineage(row.SessionID, &store.SessionLineage{
			Kind:             store.LineageKindMove,
			PermissionPolicy: store.FreezePermissionPolicy(policy),
		}),
		SessionExecutionLocationState: &store.SessionExecutionLocationState{
			WorktreeID: checkout.ID,
			CWD:        checkout.Path,
		},
	}
	resolved, err := resolveStoredSessionWorkspace(ctx, &meta, s.manager.workspace, s.manager.profileNames)
	if err != nil {
		return nil, err
	}
	meta.ImportedContext, err = s.manager.importMoveReplay(copied, manifest, s.manager.deriveBudget(&resolved))
	if err != nil {
		return nil, err
	}
	meta.Derivation = &store.SessionDerivation{
		Kind: store.LineageKindMove, SourceSessionID: manifest.Source.SessionID,
		Seed: store.SessionDerivationSeedReplay, CreatedAt: meta.CreatedAt,
		History: &store.SessionDerivedHistory{
			MessageCount: len(copied.Items), ReplayMessageCount: meta.ImportedContext.MessageCount,
			ReplayOmittedCount: meta.ImportedContext.OmittedCount, CopyOmittedCount: new(copied.OmittedCount),
		},
	}
	meta.SetPendingResumeReplay(composeImportedContextBlock(*meta.ImportedContext))
	if err := s.writeMovedSessionFiles(ctx, &meta); err != nil {
		return nil, err
	}
	info := sessionCatalogInfoFromRuntime(sessionInfoFromMeta(&meta))
	if err := s.manager.sessionCatalog.RegisterSession(ctx, &info); err != nil {
		return nil, err
	}
	if err := s.manager.placeMovedSession(ctx, &meta, manifest.Session.Folder); err != nil {
		return nil, err
	}
	s.manager.markSearchPending(ctx, row.SessionID)
	return permissionWarnings, nil
}

// writeMovedSessionFiles creates the metadata and the empty event store that a catalog row points to.
func (s *MoveService) writeMovedSessionFiles(ctx context.Context, meta *store.SessionMeta) error {
	dir := filepath.Join(s.manager.homePaths.SessionsDir, meta.ID)
	if err := store.WriteSessionMeta(store.SessionMetaFile(dir), meta); err != nil {
		return err
	}
	owner := store.SessionDBOwner{SessionID: meta.ID, WorkspaceID: meta.WorkspaceID}
	recorder, err := s.manager.openStore(ctx, owner, store.SessionDBFile(dir))
	if err != nil {
		return err
	}
	return recorder.Close(ctx)
}

func (s *MoveService) writeMoveTargetResources(
	ctx context.Context,
	row *store.SessionMove,
	resources *moveTargetResources,
) error {
	data, err := moveJSONText(resources)
	if err != nil {
		return err
	}
	row.OwnedResourcesJSON = data
	return s.update(ctx, row, false)
}

func readMoveTargetResources(row *store.SessionMove) (moveTargetResources, error) {
	var resources moveTargetResources
	if row.OwnedResourcesJSON == "" {
		return resources, nil
	}
	err := json.Unmarshal([]byte(row.OwnedResourcesJSON), &resources)
	return resources, err
}

func (s *MoveService) installMovedAttachments(
	ctx context.Context,
	row *store.SessionMove,
	resources *moveTargetResources,
	copied *movedTranscript,
	parts []MovePart,
	stage string,
) error {
	if len(parts) == 0 {
		return nil
	}
	if s.env.Attachments == nil {
		return &MoveError{Code: movePolicyUnsupportedCode, Cause: ErrMoveAttachmentsUnavailable}
	}
	names := make(map[string]string, len(copied.Attachments))
	for _, item := range copied.Attachments {
		if item.Copied {
			names[item.ID] = item.Name
		}
	}
	if len(names) != len(parts) {
		return ErrMoveConflict
	}
	for _, part := range parts {
		id := filepath.Base(part.Name)
		name, ok := names[id]
		if !ok {
			return ErrMoveConflict
		}
		data, err := os.ReadFile(filepath.Join(stage, filepath.FromSlash(part.Name)))
		if err != nil {
			return err
		}
		resources.AttachmentIDs = append(resources.AttachmentIDs, id)
		if err := s.writeMoveTargetResources(ctx, row, resources); err != nil {
			return err
		}
		ref, err := s.env.Attachments.Put(ctx, attachments.PutRequest{
			WorkspaceID: row.WorkspaceID, SessionID: row.SessionID, Name: name, Data: data,
		})
		if err != nil {
			return err
		}
		if ref.ID != id {
			return errors.Join(ErrMoveConflict, s.env.Attachments.Delete(ctx, row.WorkspaceID, row.SessionID, ref.ID))
		}
	}
	return nil
}

func (s *MoveService) rollbackMoveTarget(ctx context.Context, row *store.SessionMove, ws worktree.Workspace) error {
	resources, err := readMoveTargetResources(row)
	if err != nil {
		return err
	}
	if row.SessionID != "" {
		if err := s.manager.sessionCatalog.DeleteSession(
			ctx,
			row.SessionID,
		); err != nil &&
			!errors.Is(err, store.ErrSessionNotFound) {
			return err
		}
		s.manager.removeFromSearch(ctx, row.SessionID)
	}
	if resources.BranchUpdate != nil {
		err = s.worktrees.RollbackMoveImport(ctx, ws, *resources.BranchUpdate)
	}
	if err == nil && resources.RetainedCheckout != nil {
		err = s.restoreRetainedCheckout(ctx, resources.RetainedCheckout)
	}
	if s.env.Attachments != nil {
		for _, id := range resources.AttachmentIDs {
			deleteErr := s.env.Attachments.Delete(ctx, row.WorkspaceID, row.SessionID, id)
			if !errors.Is(deleteErr, attachments.ErrNotFound) {
				err = errors.Join(err, deleteErr)
			}
		}
	}
	if row.SessionID != "" {
		err = errors.Join(err, os.RemoveAll(filepath.Join(s.manager.homePaths.SessionsDir, row.SessionID)))
	}
	return err
}

func (s *MoveService) failMovePrepare(
	ctx context.Context,
	row *store.SessionMove,
	ws worktree.Workspace,
	code string,
) error {
	if err := s.rollbackMoveTarget(ctx, row, ws); err != nil {
		return err
	}
	row.ErrorCode, row.SessionID, row.TargetSessionID, row.OwnedResourcesJSON = code, "", "", ""
	row.Phase, row.PreparedReceiptJSON = store.MovePreparing, ""
	return s.update(ctx, row, false)
}

func (m *Manager) placeMovedSession(ctx context.Context, meta *store.SessionMeta, name string) error {
	if name == "" {
		return nil
	}
	scope := store.SessionLayoutScope{ProfileID: meta.ProfileID, WorkspaceID: meta.WorkspaceID}
	layout, err := m.sessionLayoutStore()
	if errors.Is(err, ErrSessionLayoutUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	folders, err := layout.ListSessionFolders(ctx, scope)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if folder.Name == name {
			return layout.MoveSession(ctx, scope, meta.ID, folder.ID)
		}
	}
	return nil
}
