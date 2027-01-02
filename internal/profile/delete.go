package profile

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/vault"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func (m *Manager) Delete(
	ctx context.Context,
	name, planRevision string,
) (DeleteResult, error) {
	if err := requireContext(ctx, "delete"); err != nil {
		return DeleteResult{}, err
	}
	name, planRevision = strings.TrimSpace(name), strings.TrimSpace(planRevision)
	if planRevision == "" {
		return DeleteResult{}, fmt.Errorf("%w: delete plan revision is required", ErrInvalidInput)
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	opID, err := m.newOperationID()
	if err != nil {
		return DeleteResult{}, err
	}
	prepared, inventory, err := m.readDeleteInventory(ctx, name)
	if err != nil {
		return DeleteResult{}, err
	}
	var result DeleteResult
	var deleted Profile
	err = m.write(ctx, "delete profile", func(exec globaldb.ProfileWriteExecutor) error {
		profile, err := getProfileByName(ctx, exec, name)
		if err != nil {
			return err
		}
		if err := rejectPermanent(profile, "delete"); err != nil {
			return err
		}
		if err := ensureAvailable(ctx, exec, profile, false); err != nil {
			return err
		}
		deleted = profile
		if profile.ID != prepared.ID || profile.Name != prepared.Name {
			return stalePlanError("delete")
		}
		plan, err := deletePlan(ctx, exec, profile, inventory)
		if err != nil {
			return err
		}
		if err := m.validateDeletePlan(ctx, exec, profile, plan, name, planRevision); err != nil {
			return err
		}
		if err := m.insertOperation(
			ctx, exec, opID, "delete", profile.ID, profile.Name, "", plan.Revision,
			[]lifecycleStep{
				{Seq: 0, Action: stepRemoveProfile, PathOld: m.profileDir(profile.Name)},
				{Seq: 1, Action: stepRemoveDesktopPartitions},
				{Seq: 2, Action: stepRemoveUserJournal},
				{Seq: 3, Action: stepRemoveAgentMemory},
				{Seq: 4, Action: stepRemoveUserToolArtifacts},
			},
		); err != nil {
			return err
		}
		if err := deleteProfileOwnedRows(ctx, exec, profile); err != nil {
			return err
		}
		result = DeleteResult{Removed: plan.Removed, SweptSelections: plan.SelectionsToSweep}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrPlanStale) {
			m.recordEvent(eventspkg.ProfilePlanStale, deleted, opID)
		}
		return DeleteResult{}, err
	}
	if err := m.finalizeOperation(context.WithoutCancel(ctx), opID, false); err != nil {
		return DeleteResult{}, err
	}
	m.recordEvent(eventspkg.ProfileDeleted, deleted, opID)
	return result, nil
}

func (m *Manager) validateDeletePlan(
	ctx context.Context,
	exec globaldb.ProfileWriteExecutor,
	profile Profile,
	plan DeletePlan,
	name string,
	planRevision string,
) error {
	if plan.Revision != planRevision {
		return stalePlanError("delete")
	}

	if len(plan.ApprovalBlockers) > 0 {
		return approvalsPendingError(plan.ApprovalBlockers)
	}
	counts, err := m.profileCounts(ctx, exec, profile.ID)
	if err != nil {
		return err
	}
	var preparingMoves int
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_moves
		WHERE profile_id = ? AND role = 'target' AND session_id <> '' AND phase IN ('preparing', 'prepared')`, profile.ID).
		Scan(&preparingMoves); err != nil {
		return fmt.Errorf("profile: check session moves for %q: %w", name, err)
	}
	if preparingMoves > 0 {
		return domainError("profile_owns_work", fmt.Sprintf("profile %q owns a prepared session move", name),
			"finish or abort the move before deleting the profile", ErrOwnsWork)
	}
	if counts.workItems == 0 {
		return nil
	}
	return domainError(
		"profile_owns_work",
		fmt.Sprintf("profile %q owns %d work items", name, counts.workItems),
		"archive the profile or remove its work first",
		ErrOwnsWork,
	)
}

func deleteProfileOwnedRows(
	ctx context.Context,
	exec globaldb.ProfileWriteExecutor,
	profile Profile,
) error {
	for _, cleanup := range []struct {
		label     string
		statement string
	}{
		{label: "notice pushes", statement: `DELETE FROM notice_pushes WHERE profile_id = ?`},
		{label: "linked Goals", statement: `DELETE FROM agent_instance_goals WHERE instance_id IN
            (SELECT id FROM agent_instances WHERE profile_id = ? AND archived_at IS NOT NULL)`},
		{label: "agent moves", statement: `DELETE FROM agent_instance_moves WHERE profile_id = ?`},
		{label: "carried agent usage", statement: `DELETE FROM agent_instance_carried_usage WHERE instance_id IN
            (SELECT id FROM agent_instances WHERE profile_id = ? AND archived_at IS NOT NULL)`},
		{label: "archived agent instances", statement: `DELETE FROM agent_instances WHERE profile_id = ? AND archived_at IS NOT NULL`},
		{label: "command palette usage", statement: `DELETE FROM cmd_palette_usage WHERE profile_lens_id = ?`},
		{label: "command palette query hits", statement: `DELETE FROM cmd_palette_query_hits WHERE profile_lens_id = ?`},
		{label: "command palette pins", statement: `DELETE FROM cmd_palette_pins WHERE profile_lens_id = ?`},
		{label: "tool approval history", statement: `DELETE FROM tool_approval_pending WHERE profile_id = ?`},
		{label: "delivery sources", statement: `DELETE FROM agent_delivery_sources WHERE profile_id = ?`},
		{label: "first tasks", statement: `DELETE FROM first_task_runs WHERE profile_id = ?`},
		{label: "request reminders", statement: `DELETE FROM request_reminders WHERE profile_id = ?`},
		{label: "monthly budget state", statement: `DELETE FROM monthly_budget_state WHERE profile_id = ?`},
		{label: "agent memory extra sources", statement: `DELETE FROM agent_memory_extra_sources WHERE profile_id = ?`},
		{label: "agent memory changes", statement: `DELETE FROM agent_memory_changes WHERE profile_id = ?`},
		{label: "agent memory tidy", statement: `DELETE FROM agent_memory_tidy WHERE profile_id = ?`},
		{label: "agent memory origins", statement: `DELETE FROM agent_memory_origins WHERE profile_id = ?`},
		{label: "agent memory removals", statement: `DELETE FROM agent_memory_removed WHERE profile_id = ?`},
		{label: "attention receipts", statement: `DELETE FROM attention_acknowledgements WHERE profile_id = ?`},
		{label: "attention snapshots", statement: `DELETE FROM attention_snapshots WHERE profile_id = ?`},
		{label: "loop_config", statement: `DELETE FROM loop_config WHERE profile_id = ?`},
		{label: "loop_definition_snapshots", statement: `DELETE FROM loop_definition_snapshots WHERE workspace_id = '' AND profile_id = ?`},
		{label: "loop_ui_annotations", statement: `DELETE FROM loop_ui_annotations WHERE profile_id = ?`},
		{label: "loop_admission_claims", statement: `DELETE FROM loop_admission_claims WHERE profile_id = ?`},
		{label: "credential source token", statement: `DELETE FROM vault_secrets WHERE ref = 'vault:credentials/' || ? || '/onepassword'`},
		{label: "credential requirements", statement: `DELETE FROM profile_credential_requirements WHERE profile_id = ?`},
		{label: "desktop input stops", statement: `DELETE FROM native_app_stops WHERE session_id IN
            (SELECT id FROM sessions WHERE profile_id = ?)`},
		{label: "desktop apps", statement: `DELETE FROM native_app_grants WHERE profile_id = ?`},
		{label: "browser profiles", statement: `DELETE FROM browser_profiles WHERE profile_id = ?`},
		{label: "browser retirements", statement: `DELETE FROM browser_profile_retirements WHERE profile_id = ?`},
		{label: "browser visits", statement: `DELETE FROM browser_recent_urls WHERE profile_id = ?`},
		{label: "browser resets", statement: `DELETE FROM browser_profile_resets WHERE profile_id = ?`},
		{label: "browser login records", statement: `DELETE FROM browser_login_records WHERE profile_id = ?`},
		{label: "browser login sites", statement: `DELETE FROM browser_login_import_sites WHERE profile_id = ?`},
		{label: "browser login imports", statement: `DELETE FROM browser_login_imports WHERE profile_id = ?`},
		// Keep pending purges until Chromium cleanup completes or Electron acknowledges the partition.
		{label: "browser Vault policies", statement: `DELETE FROM vault_browser_policies WHERE profile_id = ?`},
		{label: "profile selections", statement: `DELETE FROM profile_selections WHERE profile_id = ?`},
	} {
		if _, err := exec.ExecContext(ctx, cleanup.statement, profile.ID); err != nil {
			return fmt.Errorf("profile: remove %s for %q: %w", cleanup.label, profile.Name, err)
		}
	}
	if err := deleteMCPAuthProfileRecords(ctx, exec, profile.Name); err != nil {
		return err
	}
	prefixes, err := vault.ListProfileSecretPrefixes(ctx, exec, profile.Name)
	if err != nil {
		return err
	}
	for _, prefix := range prefixes {
		if _, err := exec.ExecContext(ctx,
			`DELETE FROM vault_secrets WHERE SUBSTR(ref, 1, LENGTH(?)) = ?`, prefix, prefix,
		); err != nil {
			return fmt.Errorf("profile: remove credential overrides for %q: %w", profile.Name, err)
		}
	}
	if err := globaldb.DeleteProfileArchivedTaskRecordsWithExecutor(ctx, exec, profile.ID); err != nil {
		return fmt.Errorf("profile: remove archived task records for %q: %w", profile.Name, err)
	}
	if _, err := exec.ExecContext(ctx, `DELETE FROM profiles WHERE id = ?`, profile.ID); err != nil {
		return fmt.Errorf("profile: delete %q: %w", profile.Name, err)
	}
	return nil
}
