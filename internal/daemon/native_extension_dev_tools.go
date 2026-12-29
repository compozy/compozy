package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type extensionInitInput struct {
	Name      string `json:"name"`
	Template  string `json:"template"`
	Directory string `json:"directory"`
}

type extensionBuildInput struct {
	SourceDir    string   `json:"source_dir"`
	OutputDir    string   `json:"output_dir"`
	BuildCommand []string `json:"build_command"`
	TimeoutMS    int64    `json:"timeout_ms"`
}

type extensionValidateInput struct {
	Path string `json:"path"`
}

type extensionDevInput struct {
	OriginPath     string `json:"origin_path"`
	GenerationHash string `json:"generation_hash"`
}

type extensionReloadInput struct {
	Owner          string `json:"owner"`
	Name           string `json:"name"`
	GenerationHash string `json:"generation_hash"`
}

type extensionLogsInput struct {
	Owner       string `json:"owner"`
	Name        string `json:"name"`
	After       int64  `json:"after"`
	StreamEpoch string `json:"stream_epoch"`
}

func (n *daemonNativeTools) extensionInit(
	_ context.Context,
	_ toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionInitInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	template := extensionpkg.ScaffoldTemplate(strings.TrimSpace(input.Template))
	if template == "" {
		template = extensionpkg.ScaffoldTemplateToolProviderTS
	}
	result, err := extensionpkg.ScaffoldExtension(extensionpkg.ScaffoldRequest{
		Name:      input.Name,
		Template:  template,
		Directory: input.Directory,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionValidationError(req.ToolID, err)
	}
	return structuredResult(map[string]any{"scaffold": result}, result.Directory)
}

func (n *daemonNativeTools) extensionBuild(
	ctx context.Context,
	_ toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionBuildInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	timeout := time.Duration(input.TimeoutMS) * time.Millisecond
	result, err := extensionpkg.BuildBundle(ctx, extensionpkg.BuildRequest{
		SourceDir: strings.TrimSpace(input.SourceDir),
		OutputDir: strings.TrimSpace(input.OutputDir),
		BuildCmd:  append([]string(nil), input.BuildCommand...),
		Timeout:   timeout,
	})
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionValidationError(req.ToolID, err)
	}
	return (resultViews[extensionpkg.BuildResult]{
		Compact: compactExtensionBuild,
		Full:    func(p extensionpkg.BuildResult) any { return map[string]any{"build": p} },
		Preview: func(p extensionpkg.BuildResult) string { return p.GenerationHash },
	}).result(req.View, *result)
}

func (n *daemonNativeTools) extensionValidate(
	_ context.Context,
	_ toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionValidateInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	report, err := extensionpkg.ValidateBundleReport(strings.TrimSpace(input.Path))
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionValidationError(req.ToolID, err)
	}
	return structuredResult(report, "extension validation complete")
}

func (n *daemonNativeTools) extensionDev(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionDevInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := nativeExtensionScopedActorContext(scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	item, err := n.extensionService().Dev(ctx, contract.DevLinkExtensionRequest{
		OriginPath:     input.OriginPath,
		GenerationHash: input.GenerationHash,
	}, actor)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	return (resultViews[*contract.InstallExtensionResponse]{
		Compact: compactExtensionRecord,
		Preview: func(*contract.InstallExtensionResponse) string { return item.Name },
	}).result(req.View, &contract.InstallExtensionResponse{Extension: item})
}

func (n *daemonNativeTools) extensionReload(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionReloadInput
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
	item, err := n.extensionService().ReloadDev(ctx, name, contract.ReloadExtensionRequest{
		GenerationHash: input.GenerationHash,
	}, actor)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	return (resultViews[*contract.InstallExtensionResponse]{
		Compact: compactExtensionRecord,
		Preview: func(*contract.InstallExtensionResponse) string { return item.Name },
	}).result(req.View, &contract.InstallExtensionResponse{Extension: item})
}

func (n *daemonNativeTools) extensionLogs(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input extensionLogsInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.After > 0 && strings.TrimSpace(input.StreamEpoch) == "" {
		return toolspkg.ToolResult{}, nativeExtensionValidationError(
			req.ToolID,
			errors.New("stream_epoch is required when after is greater than zero"),
		)
	}
	name, err := requiredNativeExtensionName(req.ToolID, input.Name, input.Owner)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor, err := nativeExtensionScopedActorContext(scope, req)
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	logs, err := n.extensionService().ExtensionLogs(
		ctx, name, input.After, input.StreamEpoch, actor,
	)
	if errors.Is(err, extensionpkg.ErrExtensionNotDevLinked) {
		const message = "No extension log stream is available in this workspace. " +
			"Global and bundled logs require operator scope."
		failure := toolspkg.NewToolError("extension_logs_scope_unavailable", req.ToolID, message,
			fmt.Errorf("%w: %w", toolspkg.ErrToolConflict, err))
		failure.HTTPStatus = http.StatusConflict
		failure.PublicMessage = message
		return toolspkg.ToolResult{}, failure
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeExtensionToolError(req.ToolID, err)
	}
	return structuredResult(logs, "extension logs")
}

func nativeExtensionScopedActorContext(
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (actorpkg.Context, error) {
	workspaceID := strings.TrimSpace(scope.WorkspaceID)
	if reqWorkspace := strings.TrimSpace(req.WorkspaceID); reqWorkspace != "" && reqWorkspace != workspaceID {
		return actorpkg.Context{}, extensionpkg.ErrExtensionWorkspaceDenied
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if scopeSessionID := strings.TrimSpace(scope.SessionID); sessionID == "" {
		sessionID = scopeSessionID
	} else if scopeSessionID != "" && scopeSessionID != sessionID {
		return actorpkg.Context{}, extensionpkg.ErrExtensionWorkspaceDenied
	}
	if scope.RemoteCaller != nil {
		return actorContextFromScope(scope)
	}
	if sessionID != "" {
		if workspaceID == "" {
			return actorpkg.Context{}, extensionpkg.ErrExtensionWorkspaceDenied
		}
		if strings.TrimSpace(scope.ProfileID) == "" {
			return actorpkg.Context{}, errors.New("daemon: extension actor profile is required")
		}
		actor, err := actorpkg.DeriveAgentSessionContextForOrigin(
			sessionID,
			workspaceID,
			actorpkg.OriginKindAgentSession,
			strings.TrimSpace(string(req.ToolID)),
		)
		if err != nil {
			return actorpkg.Context{}, err
		}
		actor.ReadScope = store.ReadScope{ProfileID: strings.TrimSpace(scope.ProfileID)}
		return actor, actor.Validate()
	}
	if scope.HumanOperator() {
		actor, err := actorpkg.DeriveHumanContextForWorkspace(
			"native-tools",
			workspaceID,
			actorpkg.OriginKindCLI,
			strings.TrimSpace(string(req.ToolID)),
		)
		if err != nil {
			return actorpkg.Context{}, err
		}
		actor.ReadScope = store.ReadScope{ProfileID: strings.TrimSpace(scope.ProfileID)}
		return actor, actor.Validate()
	}
	actor, err := actorpkg.DeriveDaemonContext("native-tools", strings.TrimSpace(string(req.ToolID)))
	if err != nil {
		return actorpkg.Context{}, err
	}
	actor.Scope.WorkspaceID = workspaceID
	actor.ReadScope = store.ReadScope{ProfileID: strings.TrimSpace(scope.ProfileID)}
	if err := actor.Validate(); err != nil {
		return actorpkg.Context{}, errors.Join(err, extensionpkg.ErrExtensionWorkspaceDenied)
	}
	return actor, nil
}
