package mcp

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolCallLimitError is the cause of a tool call that ended at its own limit.
type toolCallLimitError struct {
	server string
	limit  time.Duration
}

func (e *toolCallLimitError) Error() string {
	return fmt.Sprintf(
		"MCP server %q did not answer the tool call in %s. The call may still run on the server. "+
			"To allow more time, set tool_timeout for this server or [mcp].tool_call_timeout.",
		e.server, e.limit,
	)
}

func (e *toolCallLimitError) toolError(id toolspkg.ToolID) *toolspkg.ToolError {
	return mcpTimeoutError(id, e.Error(), toolspkg.ErrToolTimedOut)
}

// mcpTimeoutError explains a limit that CompozyOS applies. The message goes to the agent, so it contains
// only the configured server name, the limit and the setting that changes it.
func mcpTimeoutError(id toolspkg.ToolID, message string, cause error) *toolspkg.ToolError {
	failure := toolspkg.NewToolError(
		toolspkg.ErrorCodeTimedOut, id, message, cause, toolspkg.ReasonCallTimedOut,
	)
	failure.PublicMessage = message
	return failure
}

// toolCallBudget limits one tool call. The limit starts when the request goes out, and each progress
// notification of the server starts it again.
type toolCallBudget struct {
	limit  time.Duration
	end    time.Time
	cancel context.CancelCauseFunc

	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
}

func startToolCallBudget(
	ctx context.Context, server string, limit time.Duration,
) (context.Context, *toolCallBudget) {
	ctx, cancel := context.WithCancelCause(ctx)
	budget := &toolCallBudget{
		limit: limit, end: time.Now().Add(compozyconfig.MaxMCPToolCallTimeout), cancel: cancel,
	}
	expired := &toolCallLimitError{server: server, limit: limit}
	budget.timer = time.AfterFunc(limit, func() { cancel(expired) })
	return ctx, budget
}

// restart gives the server a new limit, but never more than the longest limit in total.
func (b *toolCallBudget) restart() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.stopped && b.timer.Stop() {
		b.timer.Reset(min(b.limit, time.Until(b.end)))
	}
}

func (b *toolCallBudget) stop() {
	b.mu.Lock()
	b.stopped = true
	b.timer.Stop()
	b.mu.Unlock()
	b.cancel(nil)
}

// toolProgressRouter connects the progress notifications of one MCP session to the calls that run on it.
type toolProgressRouter struct {
	mu      sync.Mutex
	last    uint64
	budgets map[string]*toolCallBudget
}

// track asks the server for progress on a call. The returned function ends the tracking.
func (r *toolProgressRouter) track(params *mcpsdk.CallToolParams, budget *toolCallBudget) func() {
	if r == nil {
		return func() {}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last++
	token := "compozy-" + strconv.FormatUint(r.last, 10)
	if r.budgets == nil {
		r.budgets = make(map[string]*toolCallBudget)
	}
	r.budgets[token] = budget
	params.SetProgressToken(token)
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.budgets, token)
	}
}

func (r *toolProgressRouter) receive(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, request mcpsdk.Request) (mcpsdk.Result, error) {
		if progress, ok := request.(*mcpsdk.ProgressNotificationClientRequest); ok && progress.Params != nil {
			r.restart(progress.Params.ProgressToken)
		}
		return next(ctx, method, request)
	}
}

func (r *toolProgressRouter) restart(token any) {
	name, ok := token.(string)
	if !ok {
		return
	}
	r.mu.Lock()
	budget := r.budgets[name]
	r.mu.Unlock()
	if budget != nil {
		budget.restart()
	}
}
