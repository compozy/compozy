package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) browserToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	availability := n.dependencyAvailability(func() bool { return n.deps.Browser != nil && n.deps.Browser() != nil })
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDBrowserRequestLogin:   {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserProfiles:       {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserJournal:        {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserStatus:         {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserOpen:           {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserList:           {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserGet:            {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserClose:          {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserReopen:         {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserNavigate:       {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserControl:        {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserSnapshot:       {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserSaveScreenshot: {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserAct:            {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserWait:           {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserLogs:           {call: n.browserCall, availability: availability},
		toolspkg.ToolIDBrowserEvaluate:       {call: n.browserCall, availability: availability},
	}
}

// Preserve the original error code. An uncertain write must never invite a retry.
func browserToolFailure(err error, phase string, mutating bool) *browser.Error {
	failure := browser.Error{Code: "browser_failed", Message: "The browser operation failed.", Err: err}
	if original, ok := errors.AsType[*browser.Error](err); ok {
		failure = *original
	}
	committed := phase != "validate" && mutating
	retry := false
	switch failure.Code {
	case browser.ErrorCodeStaleRef, browser.ErrorCodeEngineInstalling:
		committed = false
		retry = true
	case browser.ErrorCodeDisabled, browser.ErrorCodeInvalidRequest, browser.ErrorCodePermissionDenied,
		browser.ErrorCodeControlAgentConflict, browser.ErrorCodeControlHuman, browser.ErrorCodeLoginRequestPending,
		browser.ErrorCodeAnnotating, browser.ErrorCodeDevToolsOpen, browser.ErrorCodeTabNotFound,
		browser.ErrorCodeTabNotReopenable,
		browser.ErrorCodeTabLimitReached, browser.ErrorCodeNoFileChooser,
		browser.ErrorCodeProfileRuntimeConflict, browser.ErrorCodeLoginRemovalPending,
		browser.ErrorCodeSecretOriginMismatch:
		committed = false
	case browser.ErrorCodeTimeout:
		retry = !committed
	}
	if failure.EffectMayHaveCommitted != nil {
		committed = *failure.EffectMayHaveCommitted
	}
	if failure.Retryable != nil {
		retry = *failure.Retryable
	}
	retry = retry && !committed
	if failure.Phase == "" {
		failure.Phase = phase
	}
	failure.Retryable = &retry
	failure.EffectMayHaveCommitted = &committed
	return &failure
}

func browserToolMutates(id toolspkg.ToolID) bool {
	switch id {
	case toolspkg.ToolIDBrowserStatus,
		toolspkg.ToolIDBrowserProfiles,
		toolspkg.ToolIDBrowserJournal,
		toolspkg.ToolIDBrowserList,
		toolspkg.ToolIDBrowserGet,
		toolspkg.ToolIDBrowserSnapshot,
		toolspkg.ToolIDBrowserLogs,
		toolspkg.ToolIDBrowserWait:
		return false
	default:
		return true
	}
}

// Native tools preserve domain errors through ToolError. Keep false flags in
// the structured result, including on clients that omit zero-valued fields.
func browserNativeError(id toolspkg.ToolID, phase string, err error) error {
	failure := browserToolFailure(err, phase, browserToolMutates(id))
	refusal := toolspkg.NewToolError(toolspkg.ErrorCode(failure.Code), id, failure.Message, failure)
	refusal.HTTPStatus = browser.HTTPStatus(failure.Code)
	refusal.PublicMessage = failure.Message
	refusal.Retryable = *failure.Retryable
	details := map[string]any{
		logKeyPhase:                 failure.Phase,
		"retryable":                 refusal.Retryable,
		"effect_may_have_committed": *failure.EffectMayHaveCommitted,
	}
	if failure.Reason != "" {
		details["reason"] = failure.Reason
	}
	if failure.Limit > 0 {
		details["limit"] = failure.Limit
		details["scope"] = failure.Scope
		details["own_tab_ids"] = failure.OwnTabIDs
	}
	if failure.Awake != nil {
		details["awake"] = *failure.Awake
	}
	if failure.ReleaseAfterSeconds > 0 {
		details["release_after_seconds"] = failure.ReleaseAfterSeconds
	}
	if failure.HeldBy != "" {
		details["held_by"] = failure.HeldBy
	}
	if failure.Cover != nil {
		details["cover"] = failure.Cover
	}
	if failure.Cause != "" {
		details["cause"] = failure.Cause
	}
	partial, encodeErr := structuredResult(details, string(failure.Code))
	if encodeErr != nil {
		return errors.Join(refusal, encodeErr)
	}
	if err := json.Unmarshal(partial.Structured, &refusal.RemoteDetails); err != nil {
		return errors.Join(refusal, err)
	}
	return refusal.WithPartialResult(partial)
}

func (n *daemonNativeTools) browserCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (result toolspkg.ToolResult, err error) {
	phase := "validate"
	defer func() {
		if err != nil {
			err = browserNativeError(req.ToolID, phase, err)
		}
	}()
	var empty toolspkg.ToolResult
	if n.deps.Browser == nil || n.deps.Browser() == nil {
		return empty, &browser.Error{Code: browser.ErrorCodeDisabled, Message: "The browser service is disabled."}
	}
	a, err := n.browserActor(ctx, scope, req)
	if err != nil {
		return empty, err
	}
	ws, id, raw, err := browser.SplitInput(req.Input)
	if err != nil {
		return empty, err
	}
	if ws != "" && ws != a.WorkspaceID {
		return empty, browserSessionDenied()
	}
	op, raw, err := browserToolOperation(req.ToolID, raw)
	if err != nil {
		return empty, err
	}
	phase = "execute"
	value, err := n.deps.Browser().Execute(ctx, a, op, id, raw)
	if err != nil {
		return empty, err
	}
	phase = "result"
	var image json.RawMessage
	if snap, ok := value.(browser.SnapshotResult); ok && len(snap.Image) > 0 {
		image, err = json.Marshal(snap.Image)
		if err != nil {
			return empty, err
		}
		snap.Image = nil
		value = snap
	}
	result, err = structuredResult(value, "Browser "+op)
	result.Trust = toolspkg.ResultTrustUntrustedModel
	if image != nil {
		result.Content = append(result.Content, toolspkg.ToolContent{Type: "image", Data: image, MIMEType: "image/png"})
	}
	return result, err
}

func browserSessionDenied() error {
	return &browser.Error{
		Code:    browser.ErrorCodePermissionDenied,
		Message: "This operation requires a matching active session.",
	}
}

func (n *daemonNativeTools) browserActor(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (browser.Actor, error) {
	if scope.AllProfiles || scope.ProfileID == "" {
		return browser.Actor{}, browserSessionDenied()
	}
	a := browser.Actor{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
	if a.WorkspaceID == "" {
		a.WorkspaceID = workspaceaccess.UserSelector
	}
	if remote := scope.RemoteCaller; remote != nil {
		// The end of a remote turn is not reported here. One identity lets the agent keep its own tab
		// in the next turn, and the idle limit releases it for others.
		a.Kind, a.ID = browser.ActorAgent, remote.SenderKey()
		a.RunID, a.RunGeneration = a.ID, 1
		return a, nil
	}
	if scope.HumanOperator() && req.SessionID == "" {
		a.Kind, a.ID, a.IsOperator = browser.ActorHuman, nativeOperatorActor, true
		return a, nil
	}
	if req.SessionID == "" || n.deps.Sessions == nil {
		return browser.Actor{}, browserSessionDenied()
	}
	if held := heldRunFor(ctx, &req); held != nil {
		return n.heldBrowserActor(ctx, scope, held, a)
	}
	generation := req.Generation
	if generation <= 0 || req.RunID == "" {
		return browser.Actor{}, browserSessionDenied()
	}
	run, err := n.deps.Sessions.ActivePromptRun(ctx, req.SessionID)
	if err != nil || run.SessionID != req.SessionID || run.ProfileID != scope.ProfileID ||
		run.WorkspaceID != scope.WorkspaceID || run.RunID != req.RunID || run.Generation != generation ||
		scope.SessionID != "" && scope.SessionID != req.SessionID {
		return browser.Actor{}, browserSessionDenied()
	}
	a.LoopRunID = run.LoopRunID
	a.TurnStartedAt = run.StartedAt
	a.Kind, a.ID, a.RunID, a.RunGeneration = browser.ActorAgent, run.SessionID, run.RunID, uint64(generation)
	return a, nil
}

const browserControlOperation = "control"

func browserToolOperation(toolID toolspkg.ToolID, raw []byte) (string, []byte, error) {
	op := strings.TrimPrefix(toolID.String(), "compozy__browser_")
	switch op {
	case "request_login":
		return "request-login", raw, nil
	case "journal", browserControlOperation:
	default:
		return op, raw, nil
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		return "", nil, err
	}
	var action string
	if err := json.Unmarshal(params["action"], &action); err != nil {
		return "", nil, browserSessionDenied()
	}
	switch {
	case op == browserControlOperation && action == "switch_runtime":
		op = "runtime"
	case op == browserControlOperation:
		return op, raw, nil
	case action == nativeListAction:
		op = "journal-list"
	case action == "export":
		op = "journal-export"
	default:
		return "", nil, browserSessionDenied()
	}
	delete(params, "action")
	body, err := json.Marshal(params)
	return op, body, err
}

func (n *daemonNativeTools) heldBrowserActor(
	ctx context.Context,
	scope toolspkg.Scope,
	held *heldNativeRun,
	a browser.Actor,
) (browser.Actor, error) {
	info, err := n.deps.Sessions.Status(ctx, held.sessionID)
	if err != nil || scope.SessionID != held.sessionID || scope.WorkspaceID != held.workspace ||
		scope.ProfileID != held.profile {
		return browser.Actor{}, browserSessionDenied()
	}
	run, err := held.identity(info)
	generation := run.Generation
	if err != nil || generation <= 0 {
		return browser.Actor{}, browserSessionDenied()
	}
	a.Kind, a.ID, a.RunID, a.RunGeneration = browser.ActorAgent, run.SessionID, run.RunID, uint64(generation)
	return a, nil
}
