package daemon

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	taskpkg "github.com/compozy/compozy/internal/task"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) extensionInventory(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionNameInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	name, err := requiredNativeExtensionName(req.ToolID, input.Name, input.Owner)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := nativeExtensionScopedActorContext(scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	payload, err := n.extensionCoreService().InventoryScoped(ctx, name, actor)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	return structuredResult(payload, payload.Extension)
}

func (n *daemonNativeTools) extensionList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		Owner string `json:"owner"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	owner := strings.TrimSpace(input.Owner)
	if owner != "" {
		if _, err := requiredNativeExtensionName(
			req.ToolID,
			strings.TrimPrefix(owner, "extension:"),
			owner,
		); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	service := n.extensionService()
	actor, err := nativeExtensionScopedActorContext(scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	var items []contract.ExtensionPayload
	if nativeExtensionDefaultRead(actor) {
		items, err = service.List(ctx)
	} else {
		items, err = service.ListScoped(ctx, actor)
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	if err := service.addNativeExtensionComponents(ctx, actor, items); err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	if owner != "" {
		selected := make([]contract.ExtensionPayload, 0, 1)
		for itemIndex := range items {
			if "extension:"+
				items[itemIndex].Name == owner {
				selected = append(selected, items[itemIndex])
			}
		}
		items = selected
	}
	return (resultViews[[]contract.ExtensionPayload]{
		Compact: compactExtensionList,
		Full:    func(p []contract.ExtensionPayload) any { return map[string]any{"extensions": p} },
		Preview: func(p []contract.ExtensionPayload) string { return fmt.Sprintf("%d installed extensions", len(p)) },
	}).result(req.View, items)
}

func (n *daemonNativeTools) extensionInfo(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionNameInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	name, err := requiredNativeExtensionName(req.ToolID, input.Name, input.Owner)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := nativeExtensionScopedActorContext(scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	service := n.extensionService()
	items := make([]contract.ExtensionPayload, 1)
	item := &items[0]
	if nativeExtensionDefaultRead(actor) {
		*item, err = service.Status(ctx, name)
	} else {
		*item, err = service.StatusScoped(ctx, name, actor)
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	if err := service.addNativeExtensionComponents(ctx, actor, items); err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	return (resultViews[*contract.InstallExtensionResponse]{
		Compact: compactExtensionRecord,
		Preview: func(*contract.InstallExtensionResponse) string { return item.Name },
	}).result(req.View, &contract.InstallExtensionResponse{Extension: *item})
}

func nativeExtensionDefaultRead(actor taskpkg.ActorContext) bool {
	profileID := strings.TrimSpace(actor.ReadScope.ProfileID)
	return strings.TrimSpace(actor.Scope.WorkspaceID) == "" && (profileID == "" || profileID == store.DefaultProfileID)
}
