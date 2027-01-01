package cli

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/update"
)

func (r *cliUpdateRuntime) PreflightSwap(ctx context.Context, binary, id string) error {
	return daemon.PreflightVerifiedReplacement(ctx, binary, id)
}

func (r *cliUpdateRuntime) ScheduledSwap(ctx context.Context, req update.SwapRequest) (update.SwapReply, error) {
	target, err := resolveLocalClientTarget(r.deps, r.homePaths)
	if err != nil {
		return update.SwapReply{}, err
	}
	client, err := newClientForTarget(r.deps, target)
	if err != nil {
		return update.SwapReply{}, err
	}
	local, ok := client.(*daemonClient)
	if !ok {
		return update.SwapReply{}, update.ErrExecutorFenced
	}
	var reply update.SwapReply
	err = local.doJSON(ctx, http.MethodPost, update.ScheduledSwapPath, nil, req, &reply)
	return reply, err
}
