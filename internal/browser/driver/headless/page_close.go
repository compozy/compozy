package headless

import (
	"context"
	"log/slog"
	"time"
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
	trace, _ := ctx.Value(closeTraceKey{}).(func(string, string, bool, error))
	run := func(method string, timeout time.Duration, call func(context.Context) error) error {
		work, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if trace != nil {
			trace(sid, method, true, nil)
		}
		err := call(work)
		if trace != nil {
			trace(sid, method, false, err)
		}
		return err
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
	}
	return run("Target.closeTarget", 3*time.Second, closeTarget)
}
