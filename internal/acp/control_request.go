package acp

import (
	"context"
	"errors"
	"fmt"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
)

var errSessionNewTimeout = errors.New("acp: session/new control deadline exceeded")

func (process *AgentProcess) sendControlRequest[T any](ctx context.Context, method string, params any) (T, error) {
	rpcCtx, span := startRPCSpan(ctx, process.providerName, method)
	budget := process.controlRequestTimeout(method)
	requestCtx, cancel := context.WithTimeout(rpcCtx, budget)
	defer cancel()
	response, err := acpsdk.SendRequest[T](process.conn, requestCtx, method, params)
	err = process.redactSessionMCPError(err)
	endRPCSpan(ctx, span, err)
	if err != nil {
		cause := errors.Join(requestCtx.Err(), err)
		cause = classifyLoadSessionTimeout(ctx, requestCtx, method, cause)
		if errors.Is(requestCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			cause = fmt.Errorf("control timeout after %s: %w", budget, cause)
		}
		if method == acpsdk.AgentMethodInitialize && isNPX(process.Command) && adapterLease(process) == nil &&
			errors.Is(requestCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil && !IsAuthRequiredError(cause) {
			cause = npxDiagnostic("initialize", cause)
		}
		if method == acpsdk.AgentMethodSessionNew && errors.Is(requestCtx.Err(), context.DeadlineExceeded) &&
			ctx.Err() == nil {
			cause = errors.Join(errSessionNewTimeout, cause)
		}
		return response, fmt.Errorf(
			"acp: %s for provider %q agent %q: %w",
			method,
			process.providerName,
			process.AgentName,
			cause,
		)
	}
	return response, nil
}

// Session creation loads provider plugins, hooks and MCP servers before replying.
const defaultSessionNewTimeout = 90 * time.Second

// Loading a stored transcript can take as long as creating a provider session.
const defaultSessionLoadTimeout = 90 * time.Second

func classifyLoadSessionTimeout(
	callerCtx context.Context,
	requestCtx context.Context,
	method string,
	err error,
) error {
	if method != acpsdk.AgentMethodSessionLoad && method != acpsdk.AgentMethodSessionResume {
		return err
	}
	if callerCtx.Err() != nil {
		return err
	}
	if !errors.Is(requestCtx.Err(), context.DeadlineExceeded) && !requestErrorIndicatesDeadline(err) {
		return err
	}
	if requestErrorIndicatesProviderMismatch(err) || requestErrorIndicatesMissingSession(err) {
		return err
	}
	return errors.Join(ErrLoadSessionTimeout, err)
}

func (process *AgentProcess) controlRequestTimeout(method string) time.Duration {
	if process.controlTimeout > 0 {
		return process.controlTimeout
	}
	switch method {
	case acpsdk.AgentMethodSessionNew:
		return defaultSessionNewTimeout
	case acpsdk.AgentMethodSessionLoad, acpsdk.AgentMethodSessionResume:
		return defaultSessionLoadTimeout
	default:
		return defaultControlTimeout
	}
}
