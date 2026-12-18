package daemon

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/browser"
	toolspkg "github.com/compozy/compozy/internal/tools"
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

func (n *daemonNativeTools) browserCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var empty toolspkg.ToolResult
	if n.deps.Browser == nil || n.deps.Browser() == nil {
		return empty, &browser.Error{Code: browser.ErrorCodeDisabled, Message: "The browser service is disabled."}
	}
	denied := &browser.Error{
		Code:    browser.ErrorCodePermissionDenied,
		Message: "This operation requires a matching active session.",
	}
	if scope.AllProfiles || scope.ProfileID == "" {
		return empty, denied
	}
	a := browser.Actor{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID}
	if a.WorkspaceID == "" {
		a.WorkspaceID = "@user"
	}
	switch {
	case scope.Operator && req.SessionID == "":
		a.Kind, a.ID, a.IsOperator = browser.ActorHuman, "operator", true
	case req.SessionID != "" && req.RunID != "" && req.Generation > 0 && n.deps.Sessions != nil:
		run, err := n.deps.Sessions.ActivePromptRun(ctx, req.SessionID)
		if err != nil || run.SessionID != req.SessionID || run.ProfileID != scope.ProfileID ||
			run.WorkspaceID != scope.WorkspaceID ||
			run.RunID != req.RunID ||
			run.Generation != req.Generation ||
			scope.SessionID != "" && scope.SessionID != req.SessionID {
			return empty, denied
		}
		a.LoopRunID = run.LoopRunID
		a.Kind, a.ID, a.RunID, a.RunGeneration = browser.ActorAgent, run.SessionID, run.RunID, uint64(run.Generation)
	default:
		return empty, denied
	}
	ws, id, raw, err := browser.SplitInput(req.Input)
	if err != nil {
		return empty, err
	}
	if ws != "" && ws != a.WorkspaceID {
		return empty, denied
	}
	op := strings.TrimPrefix(req.ToolID.String(), "compozy__browser_")
	if op == "request_login" {
		op = "request-login"
	}
	if op == "journal" || op == "control" {
		var params map[string]json.RawMessage
		if err := json.Unmarshal(raw, &params); err != nil {
			return empty, err
		}
		var action string
		if err := json.Unmarshal(params["action"], &action); err != nil {
			return empty, denied
		}
		switch {
		case op == "control" && action == "switch_runtime":
			op = "runtime"
		case op == "control":
		case action == "list":
			op = "journal-list"
		case action == "export":
			op = "journal-export"
		default:
			return empty, denied
		}
		if op != "control" {
			delete(params, "action")
			raw, err = json.Marshal(params)
			if err != nil {
				return empty, err
			}
		}
	}
	value, err := n.deps.Browser().Execute(ctx, a, op, id, raw)
	if err != nil {
		return empty, err
	}
	var image json.RawMessage
	if snap, ok := value.(browser.SnapshotResult); ok && len(snap.Image) > 0 {
		image, err = json.Marshal(snap.Image)
		if err != nil {
			return empty, err
		}
		snap.Image = nil
		value = snap
	}
	result, err := structuredResult(value, "Browser "+op)
	result.Trust = toolspkg.ResultTrustUntrustedModel
	if image != nil {
		result.Content = append(result.Content, toolspkg.ToolContent{Type: "image", Data: image, MIMEType: "image/png"})
	}
	return result, err
}
