package automation

import (
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func TestSyncManagedDefinitionsSkipsRetiredTaskJobInLegacyStore(t *testing.T) {
	t.Parallel()

	h := newManagerHarness(t)
	manager := h.newManager(t, compozyconfig.AutomationConfig{})

	retiredJob := testJob(AutomationScopeWorkspace, "retired-task-job", h.workspace.ID)
	retiredJob.AgentName = ""
	retiredJob.Prompt = ""
	retiredJob.Retry = RetryConfig{Strategy: RetryStrategyNone}
	retiredJob.Task = &JobTaskConfig{
		Title:       "Legacy task job",
		Description: "Must stay inert without calling strict store.CreateJob",
	}

	healthyJob := testJob(AutomationScopeWorkspace, "healthy-agent-job", h.workspace.ID)

	stats, err := manager.SyncManagedDefinitions(
		t.Context(),
		JobSourceConfig,
		[]Job{retiredJob, healthyJob},
		nil,
	)
	if err != nil {
		t.Fatalf("SyncManagedDefinitions() error = %v", err)
	}
	if stats.JobsSynced != 1 {
		t.Fatalf("SyncManagedDefinitions() JobsSynced = %d, want 1", stats.JobsSynced)
	}
	if _, err := manager.GetJob(t.Context(), healthyJob.ID); err != nil {
		t.Fatalf("GetJob(healthy) error = %v", err)
	}
}
