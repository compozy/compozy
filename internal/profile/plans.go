package profile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/vault"
)

func (m *Manager) PrepareRename(ctx context.Context, name, newName string) (RenamePlan, error) {
	if err := requireContext(ctx, "prepare rename"); err != nil {
		return RenamePlan{}, err
	}
	name = strings.TrimSpace(name)
	newName, err := normalizeName(newName)
	if err != nil {
		return RenamePlan{}, err
	}
	profile, err := getProfileByName(ctx, m.store.ReadDB(), name)
	if err != nil {
		return RenamePlan{}, err
	}
	if err := rejectPermanent(profile, "rename"); err != nil {
		return RenamePlan{}, err
	}
	if err := validateRenameTarget(profile.Name, newName); err != nil {
		return RenamePlan{}, err
	}
	if err := ensureAvailable(ctx, m.store.ReadDB(), profile, false); err != nil {
		return RenamePlan{}, err
	}
	if err := ensureNameAvailable(ctx, m.store.ReadDB(), newName, profile.ID); err != nil {
		return RenamePlan{}, err
	}
	return m.renamePlan(ctx, m.store.ReadDB(), profile, newName)
}

func (m *Manager) renamePlan(
	ctx context.Context,
	q queryer,
	profile Profile,
	newName string,
) (RenamePlan, error) {
	plan := RenamePlan{
		MachineFolders:    make([]string, 0),
		RepoCandidates:    make([]RepoFolderRef, 0),
		DormantPlacements: make([]PlacementRef, 0),
	}
	oldDir := m.profileDir(profile.Name)
	if _, err := os.Stat(oldDir); err == nil {
		plan.MachineFolders = []string{oldDir}
	} else if !errors.Is(err, os.ErrNotExist) {
		return RenamePlan{}, fmt.Errorf("profile: inspect profile directory %q: %w", oldDir, err)
	}
	repoCandidates, err := profileRepoFolderCandidates(ctx, q, profile.Name)
	if err != nil {
		return RenamePlan{}, err
	}
	plan.RepoCandidates = repoCandidates
	vaultRefRewrites, err := vault.ListProfileRefRewrites(ctx, q, profile.Name, newName)
	if err != nil {
		return RenamePlan{}, fmt.Errorf("profile: list vault ref rewrites: %w", err)
	}
	fileRefRewrites, err := compozyconfig.CountProfileSecretRefRewrites(oldDir, profile.Name, newName)
	if err != nil {
		return RenamePlan{}, fmt.Errorf("profile: inspect configured secret refs: %w", err)
	}
	plan.VaultRefRewrites = len(vaultRefRewrites) + fileRefRewrites
	if m.placements != nil {
		plan.DormantPlacements, err = m.placements.PlacementsForProfile(ctx, profile.Name)
		if err != nil {
			return RenamePlan{}, fmt.Errorf("profile: list extension placements: %w", err)
		}
		slices.SortFunc(plan.DormantPlacements, func(a, b PlacementRef) int {
			return cmp.Or(
				cmp.Compare(a.Extension, b.Extension),
				cmp.Compare(a.Resource, b.Resource),
				cmp.Compare(a.ProfileName, b.ProfileName),
			)
		})
	}
	dirDigest, err := directoryDigest(oldDir)
	if err != nil {
		return RenamePlan{}, err
	}
	plan.Revision, err = fingerprint(struct {
		Profile         Profile
		NewName         string
		DirectoryDigest string
		Repos           []RepoFolderRef
		Dormant         []PlacementRef
		Vault           int
	}{profile, newName, dirDigest, plan.RepoCandidates, plan.DormantPlacements, plan.VaultRefRewrites})
	if err != nil {
		return RenamePlan{}, err
	}
	return plan, nil
}

func profileRepoFolderCandidates(ctx context.Context, q queryer, profileName string) ([]RepoFolderRef, error) {
	folders, err := profileRepoFolderPaths(ctx, q, profileName)
	if err != nil {
		return nil, err
	}
	candidates := make([]RepoFolderRef, 0, len(folders))
	for _, folder := range folders {
		if _, err := os.Stat(folder.Path); err == nil {
			candidates = append(candidates, folder)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("profile: inspect repository profile folder %q: %w", folder.Path, err)
		}
	}
	return candidates, nil
}

func profileRepoFolderPaths(ctx context.Context, q queryer, profileName string) ([]RepoFolderRef, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, root_dir FROM workspaces ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("profile: list repository candidates: %w", err)
	}
	candidates := make([]RepoFolderRef, 0)
	for rows.Next() {
		var workspaceID, workspaceName, rootDir string
		if err := rows.Scan(&workspaceID, &workspaceName, &rootDir); err != nil {
			return nil, errors.Join(fmt.Errorf("profile: scan repository candidate: %w", err), rows.Close())
		}
		candidates = append(candidates, RepoFolderRef{
			WorkspaceID:   workspaceID,
			WorkspaceName: workspaceName,
			Path:          filepath.Join(rootDir, ".compozy", "profiles", profileName),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Join(fmt.Errorf("profile: iterate repository candidates: %w", err), rows.Close())
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("profile: close repository candidate rows: %w", err)
	}
	return candidates, nil
}

func (m *Manager) PrepareArchive(ctx context.Context, name string) (ArchivePlan, error) {
	if err := requireContext(ctx, "prepare archive"); err != nil {
		return ArchivePlan{}, err
	}
	profile, err := getProfileByName(ctx, m.store.ReadDB(), strings.TrimSpace(name))
	if err != nil {
		return ArchivePlan{}, err
	}
	if err := rejectPermanent(profile, "archive"); err != nil {
		return ArchivePlan{}, err
	}
	if err := ensureAvailable(ctx, m.store.ReadDB(), profile, false); err != nil {
		return ArchivePlan{}, err
	}
	if profile.State == StateArchived {
		plan := ArchivePlan{
			RunningSessions:    make([]string, 0),
			ApprovalBlockers:   make([]string, 0),
			AutomationsToPause: make([]string, 0),
		}
		plan.Revision, err = fingerprint(profile)
		return plan, err
	}
	return m.archivePlan(ctx, m.store.ReadDB(), profile)
}

func (m *Manager) archivePlan(ctx context.Context, q queryer, profile Profile) (ArchivePlan, error) {
	plan := ArchivePlan{
		RunningSessions:    make([]string, 0),
		ApprovalBlockers:   make([]string, 0),
		AutomationsToPause: make([]string, 0),
	}
	var err error
	plan.RunningSessions, err = stringColumn(
		ctx,
		q,
		"running session listing",
		`SELECT COALESCE(NULLIF(name, ''), id) FROM sessions WHERE profile_id = ? AND state <> 'stopped' ORDER BY id`,
		profile.ID,
	)
	if err != nil {
		return ArchivePlan{}, err
	}
	plan.ApprovalBlockers, err = executableApprovals(ctx, q, profile.ID)
	if err != nil {
		return ArchivePlan{}, err
	}
	if err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM loop_executions
		WHERE profile_id = ? AND status IN ('claimed','starting','running')`, profile.ID).
		Scan(&plan.LeasedRuns); err != nil {
		return ArchivePlan{}, fmt.Errorf("profile: count leased runs: %w", err)
	}
	if err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM loop_executions
		WHERE profile_id = ? AND status = 'queued'`, profile.ID).
		Scan(&plan.QueuedRunsToFreeze); err != nil {
		return ArchivePlan{}, fmt.Errorf("profile: count queued runs to freeze: %w", err)
	}
	plan.AutomationsToPause, err = enabledProfileAutomations(ctx, q, profile.ID)
	if err != nil {
		return ArchivePlan{}, err
	}

	plan.Revision, err = fingerprint(struct {
		Profile Profile
		Plan    ArchivePlan
	}{profile, plan})
	if err != nil {
		return ArchivePlan{}, err
	}
	return plan, nil
}

func (m *Manager) PrepareDelete(ctx context.Context, name string) (DeletePlan, error) {
	if err := requireContext(ctx, "prepare delete"); err != nil {
		return DeletePlan{}, err
	}
	profile, inventory, err := m.readDeleteInventory(ctx, strings.TrimSpace(name))
	if err != nil {
		return DeletePlan{}, err
	}
	return deletePlan(ctx, m.store.ReadDB(), profile, inventory)
}

// Sample the other stores before reserving the catalog writer. The transaction
// checks the profile identity and reads the complete catalog inventory again.
func (m *Manager) readDeleteInventory(ctx context.Context, name string) (Profile, RemovalSummary, error) {
	profile, err := getProfileByName(ctx, m.store.ReadDB(), name)
	if err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	if err := rejectPermanent(profile, "delete"); err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	if err := ensureAvailable(ctx, m.store.ReadDB(), profile, false); err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	removed, err := profileFileRemovalSummary(m.profileDir(profile.Name))
	if err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	removed.AgentMemoryFiles, err = countFiles(filepath.Join(m.home.HomeDir, "agent-memory", profile.ID))
	if err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	removed.DesktopPartitions, err = m.countDesktopPartitions(ctx, profile.ID)
	if err != nil {
		return Profile{}, RemovalSummary{}, err
	}
	removed.EventSummaries, err = m.store.CountProfileEventSummaries(ctx, profile.ID)
	if err != nil {
		return Profile{}, RemovalSummary{}, fmt.Errorf("profile: count event summaries for removal: %w", err)
	}
	return profile, removed, nil
}

func deletePlan(ctx context.Context, q queryer, profile Profile, inventory RemovalSummary) (DeletePlan, error) {
	plan := DeletePlan{Removed: inventory, ApprovalBlockers: make([]string, 0)}
	var err error
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_instances WHERE profile_id = ? AND archived_at IS NOT NULL`, profile.ID).
		Scan(&plan.Removed.AgentInstances); err != nil {
		return DeletePlan{}, err
	}
	plan.ApprovalBlockers, err = executableApprovals(ctx, q, profile.ID)
	if err != nil {
		return DeletePlan{}, err
	}
	if err := q.QueryRowContext(
		ctx, `SELECT COUNT(*) FROM profile_selections WHERE profile_id = ?`, profile.ID,
	).Scan(&plan.SelectionsToSweep); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count selections to sweep: %w", err)
	}
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM cmd_palette_usage WHERE profile_lens_id = ?`, profile.ID).
		Scan(&plan.Removed.PaletteUsage); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count command palette usage for removal: %w", err)
	}
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM cmd_palette_query_hits WHERE profile_lens_id = ?`, profile.ID).
		Scan(&plan.Removed.PaletteQueryHits); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count command palette query hits for removal: %w", err)
	}
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM cmd_palette_pins WHERE profile_lens_id = ?`, profile.ID).
		Scan(&plan.Removed.PalettePins); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count command palette pins for removal: %w", err)
	}
	plan.Removed.ArchivedTaskRecords, err = globaldb.CountProfileArchivedTaskRecordsWithQueryer(
		ctx, q, profile.ID,
	)
	if err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count archived task records for removal: %w", err)
	}
	if err := q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM tool_approval_pending
		WHERE profile_id = ? AND approval_status <> 'pending'
		  AND COALESCE(execution_status, '') NOT IN ('dispatching','uncertain')`, profile.ID).
		Scan(&plan.Removed.TerminalApprovals); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count terminal approvals for removal: %w", err)
	}
	plan.Removed.CredentialOverrides, err = countProfileCredentialRows(ctx, q, profile)
	if err != nil {
		return DeletePlan{}, err
	}
	return finalizeDeletePlan(ctx, q, profile, plan)
}

func finalizeDeletePlan(ctx context.Context, q queryer, profile Profile, plan DeletePlan) (DeletePlan, error) {
	var err error
	var catalogRevision, assignmentVersion int64
	if err := q.QueryRowContext(ctx, `
 SELECT (SELECT COUNT(*) FROM session_label_groups WHERE profile_id=?1),
 (SELECT COUNT(*) FROM session_labels WHERE profile_id=?1),
 (SELECT COUNT(*) FROM session_label_assignments WHERE profile_id=?1) +
 (SELECT COUNT(*) FROM session_label_detached_values WHERE profile_id=?1),
 COALESCE((SELECT revision FROM session_label_catalogs WHERE profile_id=?1),0),
 COALESCE((SELECT SUM(revision) FROM session_label_state WHERE profile_id=?1),0)`, profile.ID).
		Scan(&plan.Removed.SessionLabelGroups, &plan.Removed.SessionLabels, &plan.Removed.SessionLabelAssignments,
			&catalogRevision, &assignmentVersion); err != nil {
		return DeletePlan{}, fmt.Errorf("profile: count session labels for removal: %w", err)
	}
	// Live telemetry can change between preview and confirmation without a catalog change.
	revisionPlan := plan
	revisionPlan.Removed.EventSummaries = 0
	plan.Revision, err = fingerprint(struct {
		Profile                            Profile
		Plan                               DeletePlan
		CatalogRevision, AssignmentVersion int64
	}{profile, revisionPlan, catalogRevision, assignmentVersion})
	if err != nil {
		return DeletePlan{}, err
	}
	return plan, nil
}

func executableApprovals(ctx context.Context, q queryer, profileID string) ([]string, error) {
	return stringColumn(ctx, q, "executable approvals", `
		SELECT approval_id FROM tool_approval_pending
		WHERE profile_id = ? AND (
			approval_status = 'pending' OR execution_status IN ('dispatching','uncertain')
		) ORDER BY approval_id`, profileID)
}

func stringColumn(ctx context.Context, q queryer, label, statement string, args ...any) (values []string, err error) {
	values = make([]string, 0)
	rows, err := q.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("profile: %s query: %w", label, err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("profile: %s close rows: %w", label, closeErr))
		}
	}()
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("profile: %s scan row: %w", label, err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("profile: %s iterate rows: %w", label, err)
	}
	return values, nil
}

func stalePlanError(operation string) error {
	return domainError(
		"profile_plan_stale",
		fmt.Sprintf("the %s plan is stale", operation),
		"fetch the plan again and confirm it",
		ErrPlanStale,
	)
}

func directoryDigest(path string) (string, error) {
	entries := make([]string, 0)
	err := filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) && current == path {
				return fs.SkipAll
			}
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(path, current)
		if err != nil {
			return err
		}
		entries = append(entries, fmt.Sprintf("%s:%d:%d", relative, info.Size(), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("profile: fingerprint directory %q: %w", path, err)
	}
	slices.Sort(entries)
	return fingerprint(entries)
}

func countFiles(path string) (int, error) {
	count := 0
	err := filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) && current == path {
				return fs.SkipAll
			}
			return walkErr
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("profile: count files in %q: %w", path, err)
	}
	return count, nil
}

func rejectPermanent(profile Profile, action string) error {
	if profile.ID != defaultProfileID {
		return nil
	}
	return domainError(
		"profile_permanent", fmt.Sprintf("the default profile cannot be %sd", action), "", ErrPermanent,
	)
}
