package core

import (
	"context"
	"errors"
	"sync"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/backgroundmodel"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/operations"
)

const actionReviewProbeID = "runtime.action_review"

// InstanceDiagnostics resolves the live account and memory scope without starting a turn.
type InstanceDiagnostics struct {
	MonthlyBudgetPending func() bool
	ReviewerLevel        func(context.Context, string) (string, error)
	CheckModelRole       func(context.Context, agentinstance.Instance, backgroundmodel.Role) error
	MemoryKey            func(context.Context, agentinstance.Instance) (agentmemory.Key, error)
}

func (h *BaseHandlers) registerInstanceDoctorProbes(registry *doctor.Registry, operator bool) error {
	api := h.AgentInstances
	if api == nil || api.Store == nil {
		return nil
	}
	// Doctor is machine-wide. Share one inventory per request and never read it for a scoped caller.
	var once sync.Once
	var owners []agentinstance.Instance
	var loadErr error
	for _, check := range []struct {
		id, category, code, title, message string
		count                              func(context.Context, agentinstance.Instance) (int, error)
	}{
		{actionReviewProbeID, contract.CategoryProvider, contract.CodeModelUnavailable,
			"No action reviewer model", "Check roles.action_review and the provider for this agent.", api.missingReviewer},
		{"runtime.background", contract.CategoryProvider, contract.CodeModelUnavailable,
			"Native Antigravity cannot block all tools",
			"Set roles.background.provider to a provider that can block all tools.", api.blockedBackground},
		{"runtime.uncertain_operations", contract.CategoryDaemon, contract.CodeDaemonHealthUnavailable,
			"Uncertain operations", "Check the external result before you repeat an operation.", api.uncertainOperations},
		{"runtime.follow_up_sources", contract.CategoryDaemon, contract.CodeDaemonHealthUnavailable,
			"Follow-up source failed", "Check access to the source before the next check-in.", api.failedFollowUpSources},
		{"runtime.memory_index", contract.CategoryDaemon, contract.CodeDaemonHealthUnavailable,
			"Stale memory index", "Search the agent memory to rebuild the index.", h.staleMemoryIndex},
	} {
		if err := registry.Register(&doctor.ProbeFunc{
			ProbeID: check.id, ProbeCategory: check.category,
			RunFunc: func(ctx context.Context, _ *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
				if !operator {
					return nil, nil
				}
				once.Do(func() { owners, loadErr = api.doctorInstances(ctx) })
				if loadErr != nil {
					return nil, loadErr
				}
				var items []contract.DiagnosticItem
				for _, owner := range owners {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					n, err := check.count(ctx, owner)
					if err == nil && n == 0 {
						continue
					}
					spec := diagnostics.ItemSpec{
						ID: check.id + "." + owner.ID, Category: check.category, Code: check.code,
						Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
						Title: check.title, Message: check.message,
					}
					items = append(items, instanceDoctorItem(spec, owner, n, err))
				}
				return items, nil
			},
		}); err != nil {
			return err
		}
	}
	return registry.Register(monthlyBudgetProbe(operator, api.Diagnostics.MonthlyBudgetPending))
}

func monthlyBudgetProbe(operator bool, pending func() bool) *doctor.ProbeFunc {
	const id = "runtime.monthly_budget"
	return &doctor.ProbeFunc{
		ProbeID: id, ProbeCategory: contract.CategoryDaemon,
		RunFunc: func(context.Context, *doctor.ProbeEnv) ([]contract.DiagnosticItem, error) {
			if !operator || pending == nil || !pending() {
				return nil, nil
			}
			return []contract.DiagnosticItem{diagnostics.NewItem(diagnostics.ItemSpec{
				ID:            id,
				Category:      contract.CategoryDaemon,
				Code:          contract.CodeDaemonHealthUnavailable,
				Severity:      contract.SeverityWarn,
				DataFreshness: contract.FreshnessLive,
				Title:         "Shared monthly limit pending",
				Message:       "Usage history is incomplete. The daemon kept the previous limits and will try again next month.",
			})}, nil
		},
	}
}

func instanceDoctorItem(
	spec diagnostics.ItemSpec, owner agentinstance.Instance, count int, err error,
) contract.DiagnosticItem {
	evidence := map[string]any{
		"instance_id": owner.ID, "profile_id": owner.ProfileID, "workspace_id": owner.WorkspaceID,
	}
	if errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) && spec.ID == actionReviewProbeID+"."+owner.ID {
		spec.Title = "Native Antigravity cannot block all tools"
		spec.Message = "You decide these actions. Set roles.action_review.provider to a provider that can block all tools."
		err = nil
	}
	if err == nil {
		evidence["count"] = count
	} else {
		if spec.Category == contract.CategoryDaemon {
			spec.Code = contract.CodeProbeFailed
		}
		spec.Title = "Instance check failed"
		spec.Message = "Check the agent definition and workspace for this instance."
	}
	return diagnostics.NewItem(spec, diagnostics.WithEvidence(evidence))
}

func (api *AgentInstanceAPI) doctorInstances(ctx context.Context) ([]agentinstance.Instance, error) {
	q := agentinstance.ListQuery{AllProfiles: true, AllWorkspaces: true, Limit: 100}
	var owners []agentinstance.Instance
	for {
		page, err := api.Store.List(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, owner := range page {
			if owner.ArchivedAt == nil {
				owners = append(owners, owner)
			}
		}
		if len(page) < q.Limit {
			return owners, nil
		}
		q.AfterID = page[len(page)-1].ID
	}
}

func (api *AgentInstanceAPI) missingReviewer(ctx context.Context, owner agentinstance.Instance) (int, error) {
	d := api.Diagnostics
	if owner.State != queryFilterActiveValue || owner.MainSessionID == "" || d.ReviewerLevel == nil ||
		d.CheckModelRole == nil {
		return 0, nil
	}
	level, err := d.ReviewerLevel(ctx, owner.MainSessionID)
	if err != nil {
		return 0, err
	}
	if level != string(compozyconfig.PermissionModeAuto) {
		return 0, nil
	}
	if err := d.CheckModelRole(ctx, owner, backgroundmodel.RoleActionReview); err != nil {
		if errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
			return 1, err
		}
		return 1, nil
	}
	return 0, nil
}

func (api *AgentInstanceAPI) blockedBackground(ctx context.Context, owner agentinstance.Instance) (int, error) {
	check := api.Diagnostics.CheckModelRole
	if owner.State != queryFilterActiveValue || owner.MainSessionID == "" || check == nil {
		return 0, nil
	}
	if err := check(ctx, owner, backgroundmodel.RoleBackground); errors.Is(err, acp.ErrNativeAgyToolPolicyUnsupported) {
		return 1, nil
	}
	return 0, nil
}

func (api *AgentInstanceAPI) uncertainOperations(ctx context.Context, owner agentinstance.Instance) (int, error) {
	if api.Operations == nil {
		return 0, nil
	}
	rows, err := api.Operations.List(ctx, owner.ID, operations.Uncertain)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		if row.InstanceID == owner.ID && row.State == operations.Uncertain {
			count++
		}
	}
	return count, nil
}

func (api *AgentInstanceAPI) failedFollowUpSources(ctx context.Context, owner agentinstance.Instance) (int, error) {
	if api.FollowUps == nil {
		return 0, nil
	}
	rows, err := api.FollowUps.List(ctx, followups.Filter{InstanceID: owner.ID})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		if row.InstanceID == owner.ID && (row.State == openState || row.State == "snoozed") &&
			row.SourceFailed() {
			count++
		}
	}
	return count, nil
}

func (h *BaseHandlers) staleMemoryIndex(ctx context.Context, owner agentinstance.Instance) (int, error) {
	lookup := h.AgentInstances.Diagnostics.MemoryKey
	if lookup == nil || h.AgentMemory == nil {
		return 0, nil
	}
	key, err := lookup(ctx, owner)
	if err != nil {
		return 0, err
	}
	if key.ProfileID != owner.ProfileID || key.Agent != owner.AgentName {
		return 0, agentinstance.ErrScopeMismatch
	}
	if !h.AgentMemory.SearchReady(ctx, key) {
		return 1, nil
	}
	return 0, nil
}
