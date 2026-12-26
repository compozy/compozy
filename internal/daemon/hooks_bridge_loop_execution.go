package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/hooks"
)

func (n *hooksNotifier) DispatchLoopExecutionEnqueued(
	ctx context.Context,
	payload hooks.LoopExecutionEnqueuedPayload,
) (hooks.LoopExecutionEnqueuedPayload, error) {
	result, err := n.ObserveLoopExecutionEnqueued(ctx, payload)
	n.notifyLoopExecutionEnqueuedObservers(ctx, result)
	return result, err
}

// ObserveLoopExecutionEnqueued delivers public hooks without activating an already scheduled worker twice.
func (n *hooksNotifier) ObserveLoopExecutionEnqueued(
	ctx context.Context,
	payload hooks.LoopExecutionEnqueuedPayload,
) (hooks.LoopExecutionEnqueuedPayload, error) {
	return n.dispatchRuntime(ctx, hooks.HookLoopExecutionEnqueued, payload, hookRuntime.DispatchLoopExecutionEnqueued)
}

func (n *hooksNotifier) DispatchLoopExecutionPreClaim(
	ctx context.Context,
	payload hooks.LoopExecutionPreClaimPayload,
) (hooks.LoopExecutionPreClaimPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionPreClaim,
		payload,
		hookRuntime.DispatchLoopExecutionPreClaim,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionClaimed(
	ctx context.Context,
	payload hooks.LoopExecutionClaimedPayload,
) (hooks.LoopExecutionClaimedPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionClaimed,
		payload,
		hookRuntime.DispatchLoopExecutionClaimed,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionLeaseExtended(
	ctx context.Context,
	payload hooks.LoopExecutionLeaseExtendedPayload,
) (hooks.LoopExecutionLeaseExtendedPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionLeaseExtended,
		payload,
		hookRuntime.DispatchLoopExecutionLeaseExtended,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionLeaseExpired(
	ctx context.Context,
	payload hooks.LoopExecutionLeaseExpiredPayload,
) (hooks.LoopExecutionLeaseExpiredPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionLeaseExpired,
		payload,
		hookRuntime.DispatchLoopExecutionLeaseExpired,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionLeaseRecovered(
	ctx context.Context,
	payload hooks.LoopExecutionLeaseRecoveredPayload,
) (hooks.LoopExecutionLeaseRecoveredPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionLeaseRecovered,
		payload,
		hookRuntime.DispatchLoopExecutionLeaseRecovered,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionReleased(
	ctx context.Context,
	payload hooks.LoopExecutionReleasedPayload,
) (hooks.LoopExecutionReleasedPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionReleased,
		payload,
		hookRuntime.DispatchLoopExecutionReleased,
	)
}

func (n *hooksNotifier) DispatchLoopExecutionCompleted(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) (hooks.LoopExecutionTerminalPayload, error) {
	result, err := n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionCompleted,
		payload,
		hookRuntime.DispatchLoopExecutionCompleted,
	)
	n.notifyLoopExecutionTerminalObservers(ctx, result)
	return result, err
}

func (n *hooksNotifier) DispatchLoopExecutionFailed(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) (hooks.LoopExecutionTerminalPayload, error) {
	result, err := n.dispatchRuntime(
		ctx,
		hooks.HookLoopExecutionFailed,
		payload,
		hookRuntime.DispatchLoopExecutionFailed,
	)
	n.notifyLoopExecutionTerminalObservers(ctx, result)
	return result, err
}

func (n *hooksNotifier) DispatchLoopStarted(
	ctx context.Context,
	payload hooks.LoopStartedPayload,
) (hooks.LoopStartedPayload, error) {
	result, err := n.dispatchRuntime(
		ctx,
		hooks.HookLoopStarted,
		payload,
		hookRuntime.DispatchLoopStarted,
	)
	if err != nil {
		return result, err
	}
	n.notifyLoopStartedObservers(ctx, result)
	return result, nil
}

func (n *hooksNotifier) DispatchLoopGenerationPre(
	ctx context.Context,
	payload hooks.LoopGenerationPrePayload,
) (hooks.LoopGenerationPrePayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopGenerationPre,
		payload,
		hookRuntime.DispatchLoopGenerationPre,
	)
}

func (n *hooksNotifier) DispatchLoopGenerationPost(
	ctx context.Context,
	payload hooks.LoopGenerationPostPayload,
) (hooks.LoopGenerationPostPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopGenerationPost,
		payload,
		hookRuntime.DispatchLoopGenerationPost,
	)
}

func (n *hooksNotifier) DispatchLoopGatePre(
	ctx context.Context,
	payload hooks.LoopGatePrePayload,
) (hooks.LoopGatePrePayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopGatePre,
		payload,
		hookRuntime.DispatchLoopGatePre,
	)
}

func (n *hooksNotifier) DispatchLoopGatePost(
	ctx context.Context,
	payload hooks.LoopGatePostPayload,
) (hooks.LoopGatePostPayload, error) {
	return n.dispatchRuntime(
		ctx,
		hooks.HookLoopGatePost,
		payload,
		hookRuntime.DispatchLoopGatePost,
	)
}

func (n *hooksNotifier) DispatchLoopNodeTerminal(
	ctx context.Context,
	payload hooks.LoopNodeTerminalPayload,
) (hooks.LoopNodeTerminalPayload, error) {
	return dispatchLoopNodeTerminalWithWatchObservers(ctx, n, payload)
}

func (n *hooksNotifier) DispatchLoopTerminal(
	ctx context.Context,
	payload hooks.LoopTerminalPayload,
) (hooks.LoopTerminalPayload, error) {
	result, err := n.dispatchRuntime(
		ctx,
		hooks.HookLoopTerminal,
		payload,
		hookRuntime.DispatchLoopTerminal,
	)
	n.notifyLoopTerminalObservers(ctx, result)
	return result, err
}
