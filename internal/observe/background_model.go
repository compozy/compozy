package observe

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
)

// ChargeBackgroundModel attributes a separate provider turn to the main session of its instance.
// The observer uses the same receipt, daily totals and cost estimator as a user turn.
func (o *Observer) ChargeBackgroundModel(
	ctx context.Context,
	instance *agentinstance.Instance,
	agent *config.ResolvedAgent,
	role string,
	terminal acp.AgentEvent,
) error {
	o.budgetAdmissionMu.Lock()
	defer o.budgetAdmissionMu.Unlock()
	snapshot := observedSession{
		backgroundRole: role,
		profileID:      instance.ProfileID, workspaceID: instance.WorkspaceID, agentName: instance.AgentName,
		provider: agent.Provider, model: agent.Model, authMode: agent.AuthMode,
	}
	if terminal.Type == "" && terminal.HasProviderUsageMissing() {
		// The provider accepted the prompt. There is no completion or transcript to replay.
		receipts, ok := o.registry.(dailyBudgetReceiptRecovery)
		if !ok {
			return errors.New("observe: background usage receipts are unavailable")
		}
		stats, daily := o.observedUsageUpdates(ctx, instance.MainSessionID, snapshot, terminal,
			observedEventTimestamp(terminal, o.now))
		return receipts.BackfillDailyBudgetReceipt(ctx, stats, daily, false)
	}
	return o.aggregateObservedUsage(
		ctx,
		instance.MainSessionID,
		snapshot,
		terminal,
		observedEventTimestamp(terminal, o.now),
	)
}
