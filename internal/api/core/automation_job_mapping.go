package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

func updateAutomationJob(
	ctx context.Context,
	manager AutomationManager,
	current automationpkg.Job,
	req contract.UpdateJobRequest,
) (automationpkg.Job, error) {
	if current.Source == automationpkg.JobSourceConfig || current.Source == automationpkg.JobSourcePackage {
		if err := contract.ValidateAutomationManagedJobUpdate(req); err != nil {
			return automationpkg.Job{}, NewAutomationValidationError(err)
		}
		return manager.SetJobEnabled(ctx, current.ID, *req.Enabled)
	}

	next, err := contract.ApplyAutomationJobPatch(current, req)
	if err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	if err := next.Validate("job"); err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	if err := automationpkg.ValidateJobAgentName(next, "job"); err != nil {
		return automationpkg.Job{}, NewAutomationValidationError(err)
	}
	return manager.UpdateJob(ctx, next)
}
