package headless

import (
	"context"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const resumeDebugger = "Runtime.runIfWaitingForDebugger"

// FetchRequestPatterns holds each request before Chromium sends it.
func FetchRequestPatterns() []map[string]string {
	return []map[string]string{{"urlPattern": "*", "requestStage": "Request"}}
}

type pageCaller interface {
	Call(context.Context, string, uint64, string, any, any) error
}

type closeTraceKey struct{}

// WithCloseTrace observes only command names and outcomes. It never exposes page data.
func WithCloseTrace(ctx context.Context, trace func(sid, method string, start bool, err error)) context.Context {
	return context.WithValue(ctx, closeTraceKey{}, trace)
}

func traceCloseCommand(ctx context.Context, id, method string, call func(context.Context) error) error {
	trace, ok := ctx.Value(closeTraceKey{}).(func(string, string, bool, error))
	if !ok || trace == nil {
		return call(ctx)
	}
	trace(id, method, true, nil)
	err := call(ctx)
	trace(id, method, false, err)
	return err
}

// ClosePageTarget handles a detach that the driver has not processed yet.
// Chromium also reports invalid parameters for a target that refuses to close.
// Confirm absence on the browser connection within the original deadline.
func ClosePageTarget(ctx context.Context, page pageCaller, id string) error {
	const closeMethod, infoMethod = "Target.closeTarget", "Target.getTargetInfo"
	params := map[string]string{"targetId": id}
	call := func(method string) error {
		return traceCloseCommand(ctx, id, method, func(work context.Context) error {
			return page.Call(work, "", 0, method, params, nil)
		})
	}
	err := call(closeMethod)
	if cdp.IsInvalidParams(err, closeMethod) && cdp.IsInvalidParams(call(infoMethod), infoMethod) {
		return nil
	}
	return err
}

// ReleaseForClose resumes only a session that this driver owns.
func (d *Driver) ReleaseForClose(ctx context.Context, sid string) error {
	session, err := d.session(sid)
	if err != nil {
		return err
	}
	return d.control.ReleaseForClose(ctx, session)
}

// ClosePausedPage isolates the child before releasing the shared renderer.
// A failed guard forbids release. Neither a missing reply nor a failed guard
// may consume the deadline for the browser's close command.
func ClosePausedPage(ctx context.Context, page pageCaller, sid string, closeTarget func(context.Context) error) error {
	run := func(method string, timeout time.Duration, call func(context.Context) error) error {
		work, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return traceCloseCommand(work, sid, method, call)
	}
	guard := func(method string, params any) error {
		return run(method, time.Second, func(work context.Context) error {
			return page.Call(work, sid, 0, method, params, nil)
		})
	}
	err := guard("Fetch.enable", map[string]any{"patterns": FetchRequestPatterns()})
	if err == nil {
		err = guard("Emulation.setScriptExecutionDisabled", map[string]bool{"value": true})
	}
	if err == nil {
		err = run(resumeDebugger, 500*time.Millisecond, func(work context.Context) error {
			if releaser, ok := page.(interface {
				ReleaseForClose(context.Context, string) error
			}); ok {
				return releaser.ReleaseForClose(work, sid)
			}
			return page.Call(work, sid, 0, resumeDebugger, nil, nil)
		})
	}
	if err != nil {
		slog.DebugContext(ctx, "A rejected browser page did not finish its guarded release.")
		// A blank popup can have no Fetch event. If the release timed out
		// or cancellation failed, stop any navigation before dropping Fetch.
		stopErr := run("Page.stopLoading", time.Second, func(work context.Context) error {
			return cdp.CallOnActivePage(work, func(attempt context.Context) error {
				return page.Call(attempt, sid, 0, "Page.stopLoading", nil, nil)
			}, nil)
		})
		if stopErr != nil {
			slog.DebugContext(ctx, "Cannot stop the rejected browser page before close.")
		}
	}
	closeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return closeTarget(closeCtx)
}
