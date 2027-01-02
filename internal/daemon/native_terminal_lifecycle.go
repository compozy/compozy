package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) terminalRunAgain(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	id := terminalpkg.ID(input.TerminalID)
	manager, actor, workspace, err := n.nativeTerminalContext(ctx, scope, req, nativeTerminalTarget{id: id})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	runs, ok := manager.(terminalpkg.RunManager)
	if !ok {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, terminalpkg.ErrServiceUnavailable)
	}
	info, err := runs.Relaunch(
		ctx,
		terminalpkg.RunRef{ID: id, Run: input.Run, WorkspaceID: workspace, ProfileID: actor.ProfileID},
		actor,
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	items, err := n.terminalToolInfos(ctx, []terminalpkg.Info{info})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(items[0], "Terminal started again.")
}

func (n *daemonNativeTools) terminalClose(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	actor.TerminalRun = input.Run
	exit, err := manager.Close(ctx, workspaceID, terminalpkg.ID(input.TerminalID), actor, terminalpkg.SignalHUP)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	preview := "terminal closed"
	if exit != nil && exit.BackgroundCleanupFailed {
		preview = "terminal closed with incomplete background cleanup"
	}
	return untrustedTerminalResult(map[string]any{"exit": exit}, preview)
}

func (n *daemonNativeTools) terminalList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input := terminalListInput{Scope: nativeToolsSessionKey, State: daemonRuntimeStatusRunning}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{workspace: input.Workspace},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	if (input.Scope != nativeToolsSessionKey && input.Scope != "project") ||
		(input.State != daemonRuntimeStatusRunning && input.State != "exited" && input.State != nativeFilterAllValue) ||
		(input.Limit != nil && *input.Limit < 1) {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			"Specify a valid terminal scope, state and positive limit.",
			toolspkg.ErrToolInvalidInput,
			toolspkg.ReasonSchemaInvalid,
		)
	}
	readScope := store.ReadScope{ProfileID: actor.ProfileID}
	if scope.AllProfiles {
		readScope = store.ReadScope{AllProfiles: true}
	}
	items, err := manager.List(ctx, workspaceID, readScope)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	selected, omitted := input.selectTerminals(items, actor)
	projected, err := n.terminalToolInfos(ctx, selected)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return terminalListResult(req.View, projected, omitted)
}

type terminalListInput struct {
	Workspace string `json:"workspace,omitempty"`
	Scope     string `json:"scope"`
	State     string `json:"state"`
	Limit     *int   `json:"limit"`
}

type terminalListOmissions struct {
	Scope int `json:"scope"`
	State int `json:"state"`
	Limit int `json:"limit"`
}

func (input terminalListInput) selectTerminals(
	items []terminalpkg.Info,
	actor terminalpkg.Actor,
) ([]terminalpkg.Info, terminalListOmissions) {
	var omitted terminalListOmissions
	var selected []terminalpkg.Info
	for _, item := range items {
		switch {
		case item.Ended != nil && !item.CanReadRecord(actor):
			continue
		case input.Scope == nativeToolsSessionKey && !item.Owner.BelongsTo(actor):
			omitted.Scope++
		case input.State != nativeFilterAllValue && item.State != input.State:
			omitted.State++
		case input.Limit != nil && len(selected) >= *input.Limit:
			omitted.Limit++
		default:
			selected = append(selected, item)
		}
	}
	return selected, omitted
}

func terminalListResult(
	view toolspkg.ResultView,
	items []terminalToolInfo,
	omitted terminalListOmissions,
) (toolspkg.ToolResult, error) {
	type fullRow struct {
		terminalToolInfo
		TitlePreview string `json:"title_preview,omitempty"`
	}
	rows := make([]any, 0, len(items))
	for _, item := range items {
		// Keep compact fields identical to their full counterparts, including long titles.
		var preview string
		if title := []rune(item.Title); len(title) > 80 {
			preview = string(title[:80])
		}
		if view == toolspkg.ResultViewFull {
			rows = append(rows, fullRow{terminalToolInfo: item, TitlePreview: preview})
			continue
		}
		row := map[string]any{"id": item.ID, "cwd": item.Cwd, "mode": item.Mode, "state": item.State}
		row["run"] = item.Run
		if item.Restartable != nil {
			row["restartable"] = *item.Restartable
		}
		if item.Relaunch != nil {
			row["relaunch"] = item.Relaunch
		}
		if item.Ended != nil {
			row["ended"] = item.Ended
		}
		if preview == "" {
			row["title"] = item.Title
		} else {
			row["title_preview"] = preview
		}
		if item.Owner != nil {
			owner := map[string]any{watchEventsPayloadSessionIDKey: item.Owner.SessionID}
			if item.Owner.Remote != nil {
				owner["remote"] = item.Owner.Remote
			}
			row["owner"] = owner
		}
		if item.Exit != nil && item.Exit.Code != nil {
			row["exit"] = map[string]any{"code": *item.Exit.Code}
		}
		rows = append(rows, row)
	}
	return untrustedTerminalResult(
		map[string]any{"terminals": rows, "omitted": omitted},
		fmt.Sprintf("%d terminals", len(rows)),
	)
}

func (n *daemonNativeTools) terminalRequestInput(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input terminalInputRequestInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, actor, workspaceID, err := n.nativeTerminalContext(
		ctx,
		scope,
		req,
		nativeTerminalTarget{id: terminalpkg.ID(input.TerminalID)},
	)
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	handle, err := manager.Handle(ctx, workspaceID, actor.ProfileID, terminalpkg.ID(input.TerminalID))
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	outcome, err := handle.RequestInput(ctx, actor, terminalpkg.InputRequest{
		Reason: input.Reason, PromptExcerpt: input.PromptExcerpt, Redact: input.Redact,
	})
	if err != nil {
		return toolspkg.ToolResult{}, terminalToolError(req.ToolID, err)
	}
	return untrustedTerminalResult(outcome, "terminal input request resolved")
}
