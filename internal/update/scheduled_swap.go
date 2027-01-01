package update

import (
	"context"
	"errors"
	"time"
)

// ScheduledSwapPath is local to the detached coordinator and the daemon's Unix socket.
const ScheduledSwapPath = "/api/daemon/scheduled-swap"

type SwapRequest struct {
	OperationID   string `json:"operation_id"`
	CorrelationID string `json:"correlation_id"`
	Generation    string `json:"generation"`
	Step          string `json:"step"`
}

type SwapReply struct {
	Result string `json:"result"`
}

type scheduledRuntime interface {
	ScheduledSwap(context.Context, SwapRequest) (SwapReply, error)
	PreflightSwap(context.Context, string, string) error
}

// Keep the verified binary in its private extraction directory throughout the wait.
// The daemon receives the outcome, never a caller-supplied executable path.
func (c *Coordinator) awaitScheduledSwap(ctx context.Context, state *coordinatorState, binary string) error {
	runtime, ok := c.runtime.(scheduledRuntime)
	if !ok {
		return errors.New("update: scheduled swap requires a local daemon")
	}
	for {
		op := state.snapshot()
		req := SwapRequest{
			OperationID:   op.ID,
			CorrelationID: op.CorrelationID,
			Generation:    op.Holder.ExecutorGeneration,
			Step:          "prepare",
		}
		reply, err := runtime.ScheduledSwap(ctx, req)
		if err != nil {
			return err
		}
		if reply.Result == "preflight" {
			if err := runtime.PreflightSwap(ctx, binary, op.ID); err != nil {
				req.Step = "abort"
				_, abortErr := runtime.ScheduledSwap(ctx, req)
				return errors.Join(err, abortErr)
			}
			req.Step = "commit"
			reply, err = runtime.ScheduledSwap(ctx, req)
			if err != nil {
				return err
			}
		}
		switch reply.Result {
		case "committed":
			return nil
		case "refused":
			// A generation receives one final answer. A new attempt fences delayed requests.
			if _, err := state.transition(
				ctx,
				Transition{Kind: transitionRetrySwap, Actor: op.Holder.Surface, Target: TargetRuntime, Percent: -1},
			); err != nil {
				return err
			}
		case "waiting":
		default:
			return ErrExecutorFenced
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

const transitionRetrySwap TransitionKind = "retry-scheduled-swap"

func retrySwap(op *Operation) error {
	if op.CorrelationID == "" || op.Runtime == nil || op.Runtime.Phase != PhaseVerifying || op.Holder == nil {
		return ErrExecutorFenced
	}
	generation, err := NewExecutorGeneration()
	if err != nil {
		return err
	}
	op.Holder.ExecutorGeneration = generation
	return nil
}
