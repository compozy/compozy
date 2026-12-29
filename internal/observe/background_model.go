package observe

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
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
	terminal.Timestamp = observedEventTimestamp(terminal, o.now)
	charge := func() error { return o.recordBackgroundReceipt(ctx, instance.MainSessionID, snapshot, terminal) }
	err := charge()
	// Only canonical receipts can safely repeat a write after an ambiguous commit.
	if _, ok := o.registry.(interface {
		RecordTokenUsageOnce(context.Context, store.TokenStatsUpdate, store.TokenUsageDailyUpdate) (bool, error)
	}); !ok || terminal.TurnID == "" {
		return err
	}
	for delay := 25 * time.Millisecond; err != nil && delay <= 100*time.Millisecond; delay *= 2 {
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(delay):
			err = charge()
		}
	}
	return err
}

func (o *Observer) recordBackgroundReceipt(
	ctx context.Context,
	sessionID string,
	snapshot observedSession,
	terminal acp.AgentEvent,
) error {
	if terminal.Type == "" && terminal.HasProviderUsageMissing() {
		// The provider accepted the prompt. There is no completion or transcript to replay.
		receipts, ok := o.registry.(dailyBudgetReceiptRecovery)
		if !ok {
			return errors.New("observe: background usage receipts are unavailable")
		}
		stats, daily := o.observedUsageUpdates(ctx, sessionID, snapshot, terminal,
			terminal.Timestamp)
		return receipts.BackfillDailyBudgetReceipt(ctx, stats, daily, false)
	}
	return o.aggregateObservedUsage(
		ctx,
		sessionID,
		snapshot,
		terminal,
		terminal.Timestamp,
	)
}
