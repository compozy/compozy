package profile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func (m *Manager) Rename(
	ctx context.Context,
	name string,
	opts RenameOptions,
) (RenameResult, error) {
	name = strings.TrimSpace(name)
	newName, err := normalizeName(opts.NewName)
	if err != nil {
		return RenameResult{}, err
	}
	if err := validateRenameTarget(name, newName); err != nil {
		return RenameResult{}, err
	}
	if err := opts.Repos.Validate(); err != nil {
		return RenameResult{}, err
	}
	if strings.TrimSpace(opts.PlanRevision) == "" {
		return RenameResult{}, fmt.Errorf("%w: rename plan revision is required", ErrInvalidInput)
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	opID, err := m.newOperationID()
	if err != nil {
		return RenameResult{}, err
	}
	var plan RenamePlan
	var renamed Profile
	// The write side of nameMu spans the database update and the filesystem move. A reader that
	// resolves the remembered profile must never observe the new name while the profile's config
	// layer still lives under the previous directory name: it would read an empty layer and keep
	// that view as if it were final.
	m.nameMu.Lock()
	err = m.write(ctx, "rename profile", func(exec globaldb.ProfileWriteExecutor) error {
		return m.renameProfileWrite(ctx, exec, name, newName, opts.PlanRevision, opID, &plan, &renamed)
	})
	if err != nil {
		m.nameMu.Unlock()
		if errors.Is(err, ErrPlanStale) {
			m.recordEvent(eventspkg.ProfilePlanStale, renamed, opID)
		}
		return RenameResult{}, err
	}
	// The window the lock protects: the database already carries the new name, and the
	// directory that carries the profile's config layer has not moved yet.
	if hook := m.renameWindowHook; hook != nil {
		hook()
	}
	// The finalize runs the journaled step that moves the directory carrying the profile's
	// config layer, so it stays inside the same write lock.
	if err := m.finalizeOperationSteps(context.WithoutCancel(ctx), opID, false); err != nil {
		m.nameMu.Unlock()
		return RenameResult{}, err
	}
	m.nameMu.Unlock()
	result := RenameResult{DormantPlacements: plan.DormantPlacements}
	result.RepoResults = m.applyRepoRenames(plan.RepoCandidates, name, newName, opts.Repos)
	m.recordEventWithPreviousName(eventspkg.ProfileRenamed, renamed, name, opID)
	return result, nil
}

func (m *Manager) renameProfileWrite(
	ctx context.Context,
	exec globaldb.ProfileWriteExecutor,
	name string,
	newName string,
	planRevision string,
	opID string,
	plan *RenamePlan,
	renamed *Profile,
) error {
	profile, err := getProfileByName(ctx, exec, name)
	if err != nil {
		return err
	}
	if err := rejectPermanent(profile, "rename"); err != nil {
		return err
	}
	if err := ensureAvailable(ctx, exec, profile, false); err != nil {
		return err
	}
	if err := ensureNameAvailable(ctx, exec, newName, profile.ID); err != nil {
		return err
	}
	*renamed = profile
	renamed.Name = newName
	*plan, err = m.renamePlan(ctx, exec, profile, newName)
	if err != nil {
		return err
	}
	if plan.Revision != strings.TrimSpace(planRevision) {
		return stalePlanError("rename")
	}
	if _, err := exec.ExecContext(ctx, `UPDATE profiles SET name = ? WHERE id = ?`, newName, profile.ID); err != nil {
		return mapNameConstraint(err, newName)
	}
	if err := m.vaultRefs.RewriteProfileRefs(
		ctx, exec, profile.Name, newName, formatTimestamp(m.now()),
	); err != nil {
		return fmt.Errorf("profile: rewrite vault refs: %w", err)
	}
	return m.insertOperation(
		ctx, exec, opID, "rename", profile.ID, profile.Name, newName, plan.Revision,
		[]lifecycleStep{{
			Seq: 0, Action: stepRenameProfile, PathOld: m.profileDir(profile.Name), PathNew: m.profileDir(newName),
		}},
	)
}

func (m *Manager) applyRepoRenames(
	candidates []RepoFolderRef,
	oldName, newName string,
	choice RepoChoice,
) []RepoRenameOutcome {
	selected := make(map[string]struct{}, len(choice.WorkspaceIDs))
	for _, workspaceID := range choice.WorkspaceIDs {
		selected[strings.TrimSpace(workspaceID)] = struct{}{}
	}
	results := make([]RepoRenameOutcome, 0, len(candidates))
	for _, candidate := range candidates {
		_, explicitlySelected := selected[candidate.WorkspaceID]
		if choice.None || (!choice.All && !explicitlySelected) {
			results = append(results, RepoRenameOutcome{
				WorkspaceID: candidate.WorkspaceID, Reason: "not_selected",
			})
			continue
		}
		newPath := filepath.Join(filepath.Dir(candidate.Path), newName)
		if err := os.Rename(candidate.Path, newPath); err != nil {
			m.logger.Warn("profile repository folder rename deferred",
				"workspace_id", candidate.WorkspaceID,
				"old_name", oldName,
				"new_name", newName,
				"error", err,
			)
			results = append(results, RepoRenameOutcome{
				WorkspaceID: candidate.WorkspaceID, Reason: err.Error(),
			})
			continue
		}
		outcome := RepoRenameOutcome{WorkspaceID: candidate.WorkspaceID, Renamed: true}
		if err := compozyconfig.RewriteProfileSecretRefs(newPath, oldName, newName); err != nil {
			outcome.Reason = fmt.Sprintf(
				"profile folder renamed; configured credential references require repair: %v", err,
			)
		}
		results = append(results, outcome)
	}
	slices.SortFunc(results, func(a, b RepoRenameOutcome) int {
		return cmp.Compare(a.WorkspaceID, b.WorkspaceID)
	})
	return results
}

func validateRenameTarget(currentName, newName string) error {
	if strings.TrimSpace(currentName) == newName {
		return fmt.Errorf("%w: new profile name must differ from current name", ErrInvalidInput)
	}
	return nil
}
