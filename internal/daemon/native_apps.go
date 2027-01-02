package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const nativeAppToolPrefix = "compozy__native_app_"

const nativeAppActivityLabel = "desktop app activity"

func (s *bootState) operatorMessage(ctx context.Context, id string) {
	s.actions.observer.clear(ctx, id)
	if s.nativeApps != nil {
		if err := s.nativeApps.OperatorMessage(ctx, id); err != nil && s.logger != nil {
			s.logger.WarnContext(ctx, "Cannot resume desktop input.", "session_id", id, "error", err)
		}
	}
}

func attachNativeAppActivity(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	apps := state.nativeApps
	manager, ok := state.sessions.(interface {
		sessionCatalogChangePublisher
		SetPromptRunObserver(func(string, string, bool))
	})
	if apps == nil || !ok {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	worker := newOwnedWorkerGroup(func() {
		cancel()
		manager.SetPromptRunObserver(nil)
		apps.SetActivityObserver(nil)
	})
	state.runtimeWorkers.nativeAppActivity = worker
	cleanup.add(func(cleanupCtx context.Context) error {
		return stopOwnedWorker(cleanupCtx, nativeAppActivityLabel, worker)
	})
	manager.SetPromptRunObserver(apps.PromptRunChanged)
	apps.SetActivityObserver(func(id string) {
		// The service holds its lock. Read the session and publish outside that lock.
		complete, ok := worker.Begin()
		if !ok {
			return
		}
		go func() {
			defer complete()
			manager.PublishSessionCatalogChanged(workerCtx, id)
		}()
	})
}

type nativeAppSessionObserver struct{ apps *nativeapps.Service }

func (nativeAppSessionObserver) OnSessionCreated(context.Context, *session.Session) {}

func (o nativeAppSessionObserver) OnSessionStopped(_ context.Context, stopped *session.Session) {
	if stopped != nil && sessionStopEndsTerminals(stopped.Info()) {
		o.apps.EndSession(stopped.ID)
	}
}

func newNativeApps(state *bootState, db nativeapps.Store, desktop *browserDesktop) *nativeapps.Service {
	return nativeapps.New(db, runtime.GOOS, func() nativeapps.Config {
		cfg := state.currentConfig().NativeApps
		return nativeapps.Config{
			Enabled:       cfg.Enabled,
			OperatorQuiet: cfg.OperatorQuiet,
			ActionTimeout: cfg.ActionTimeout,
		}
	}, desktop.Connected)
}

func (n *daemonNativeTools) nativeAppBindings() map[toolspkg.ToolID]nativeToolBinding {
	availability := n.dependencyAvailability(func() bool { return n.deps.NativeApps != nil })
	bindings := make(map[toolspkg.ToolID]nativeToolBinding)
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDNativeAppStatus, toolspkg.ToolIDNativeAppList,
		toolspkg.ToolIDNativeAppWindows, toolspkg.ToolIDNativeAppSnapshot,
		toolspkg.ToolIDNativeAppOpen, toolspkg.ToolIDNativeAppAct} {
		bindings[id] = nativeToolBinding{call: n.nativeAppCall, availability: availability}
	}
	return bindings
}

func nativeAppRequest(ctx context.Context, svc *nativeapps.Service, sessions core.SessionManager,
	scope toolspkg.Scope, req toolspkg.CallRequest) (nativeapps.Scope, string, nativeapps.Input, error) {
	var in nativeapps.Input
	actor := nativeapps.Scope{Remote: scope.RemoteCaller != nil, ProfileID: scope.ProfileID,
		WorkspaceID: scope.WorkspaceID, SessionID: scope.SessionID, AgentName: scope.AgentName}
	op := strings.TrimPrefix(req.ToolID.String(), nativeAppToolPrefix)
	fail := func(err error) (nativeapps.Scope, string, nativeapps.Input, error) {
		return actor, op, in, nativeAppError(req.ToolID, err)
	}
	if actor.Remote {
		return fail(nativeapps.Disabled("remote_session"))
	}
	if svc == nil {
		return fail(nativeapps.Disabled("desktop_app_required"))
	}
	if scope.AllProfiles || scope.Operator || actor.SessionID == "" || sessions == nil ||
		req.SessionID != actor.SessionID || req.ForwardComputer != "" {
		return fail(nativeapps.Denied())
	}
	if !bindNativeAppRun(ctx, sessions, &actor, &req) {
		return fail(nativeapps.Denied())
	}
	if err := json.Unmarshal(req.Input, &in); err != nil {
		return fail(nativeapps.Denied())
	}
	in.PersonApproved = req.PersonApproved
	if err := svc.Authorize(ctx, actor, op, in); err != nil {
		return fail(err)
	}
	return actor, op, in, nil
}

func bindNativeAppRun(ctx context.Context, sessions core.SessionManager, actor *nativeapps.Scope,
	req *toolspkg.CallRequest) bool {
	info, err := sessions.Status(ctx, actor.SessionID)
	if err != nil || info == nil || info.ProfileID == "" || info.AgentName == "" || info.ID != actor.SessionID ||
		actor.ProfileID != "" && actor.ProfileID != info.ProfileID ||
		actor.AgentName != "" && actor.AgentName != info.AgentName || actor.WorkspaceID != info.WorkspaceID {
		return false
	}
	actor.ProfileID, actor.AgentName = info.ProfileID, info.AgentName
	run, err := sessions.ActivePromptRun(ctx, info.ID)
	if err != nil || run.SessionID != info.ID || run.RunID == "" || run.RunID != req.RunID ||
		run.Generation <= 0 || run.Generation != req.Generation || run.ProfileID != actor.ProfileID ||
		run.WorkspaceID != actor.WorkspaceID {
		return false
	}
	actor.RunID = run.RunID
	return true
}

func (n *daemonNativeTools) nativeAppCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	a, op, in, err := nativeAppRequest(ctx, n.deps.NativeApps, n.deps.Sessions, scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	out, err := n.deps.NativeApps.Execute(ctx, a, op, in)
	if err != nil {
		return toolspkg.ToolResult{}, nativeAppError(req.ToolID, err)
	}
	result, err := structuredResult(out, "Desktop app "+op)
	result.Trust = toolspkg.ResultTrustUntrustedModel
	return result, err
}

func nativeAppError(id toolspkg.ToolID, err error) error {
	failure := nativeapps.Failure(err)
	refusal := toolspkg.NewToolError(toolspkg.ErrorCode(failure.Code), id, failure.Message, failure)
	refusal.HTTPStatus = failure.HTTPStatus()
	refusal.PublicMessage = failure.Message
	refusal.Retryable = failure.Retryable
	partial, encodeErr := structuredResult(failure, failure.Code)
	if encodeErr != nil {
		return errors.Join(refusal, encodeErr)
	}
	if err := json.Unmarshal(partial.Structured, &refusal.RemoteDetails); err != nil {
		return errors.Join(refusal, err)
	}
	return refusal.WithPartialResult(partial)
}
