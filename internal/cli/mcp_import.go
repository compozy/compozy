package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/spf13/cobra"
)

type runtimeMCPImportClient interface {
	ImportRuntimeMCPServer(
		context.Context,
		string,
		string,
		contract.RuntimeMCPImportRequest,
	) (contract.RuntimeMCPImportResponse, error)
}

func (c *daemonClient) ImportRuntimeMCPServer(
	ctx context.Context,
	runtime, name string,
	body contract.RuntimeMCPImportRequest,
) (contract.RuntimeMCPImportResponse, error) {
	var result contract.RuntimeMCPImportResponse
	path := "/api/settings/runtime-mcp-servers/" + url.PathEscape(
		runtime,
	) + "/" + strings.ReplaceAll(
		url.PathEscape(name),
		":",
		"%3A",
	) + "/import"
	err := c.doJSON(ctx, http.MethodPost, path, nil, body, &result)
	if apiErr, ok := errors.AsType[*daemonAPIError](err); ok && apiErr.payload.Code != "" {
		hint := ""
		switch apiErr.payload.Code {
		case "mcp_import_name_taken":
			hint = ". Use --name to copy it under another name"
		case "mcp_import_unsupported_definition":
			hint = ". Add it by hand in Settings"
		}
		cause := err
		code := apiErr.payload.Code
		err = &cliContextError{cause: cause, render: func(format OutputFormat) string {
			message := cause.Error()
			if format == OutputHuman && usePortuguese() {
				message = mcpImportMessage(message, name, body.Name, code)
			}
			return fmt.Sprintf("%s%s (%s)", message, format.label(hint), code)
		}}
		if strings.HasPrefix(apiErr.payload.Code, "mcp_import_") || apiErr.payload.Code == "mcp_server_not_found" {
			err = withCommandExitCode(1, err)
		}
	}
	return result, err
}

const mcpTransportKey = "transport"

func newMCPImportCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, scope, name string
	cmd := &cobra.Command{
		Use:   "import <runtime>/<server>",
		Short: "Copy a runtime MCP server into CompozyOS",
		Args:  exactOneNonBlankArg(),
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		runtime, server, found := strings.Cut(args[0], "/")
		if !found || runtime == "" || server == "" {
			return cliErrorf("cli: expected <runtime>/<server>")
		}
		client, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		importer, ok := client.(runtimeMCPImportClient)
		if !ok {
			return cliErrorf("cli: runtime MCP copy unavailable")
		}
		body := contract.RuntimeMCPImportRequest{Scope: contract.SettingsScopeKind(scope), Name: name}
		if workspaceRef != "" || scope == workspaceSkillSource {
			resolved, err := resolveCommandWorkspace(
				cmd.Context(),
				cmd,
				deps,
				client,
				workspaceResolutionRequest{FlagRef: workspaceRef},
			)
			if err != nil {
				return err
			}
			body.WorkspaceID = resolved.ID
		}
		if scope == profileFlagName {
			profiles, _, err := profileResolutionClientFromDeps(deps)
			if err != nil {
				return err
			}
			lens, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
			if err != nil {
				return err
			}
			body.Profile = lens.Profile.Name
		}
		result, err := importer.ImportRuntimeMCPServer(cmd.Context(), runtime, server, body)
		if err != nil {
			return err
		}
		return writeCommandOutput(cmd, outputBundle{jsonValue: result,
			jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
			toon: func() (string, error) {
				return renderToonObject(
					"mcp_server",
					[]string{automationNameKey, automationScopeKey, mcpTransportKey, loopRuntimeKey, cliSourceKey},
					[]string{
						result.MCPServer.Name,
						string(result.MCPServer.Scope),
						result.MCPServer.Transport,
						result.Source.Runtime,
						result.Source.SourceLabel,
					},
				), nil
			}, human: func() (string, error) {
				return runtimeMCPImportOutput(runtime, scope, &result), nil
			}})
	}
	cmd.Flags().StringVar(&scope, "scope", "user", "Target scope (user, profile, workspace)")
	cmd.Flags().StringVar(&workspaceRef, workspaceSkillSource, "", "Workspace ID, name, or path")
	cmd.Flags().StringVar(&name, automationNameKey, "", "Name of the copied CompozyOS server")
	return cmd
}

func runtimeMCPImportOutput(runtime, scope string, result *contract.RuntimeMCPImportResponse) string {
	display := runtime
	for _, descriptor := range runtimemcp.Descriptors() {
		if descriptor.Runtime == runtime {
			display = descriptor.DisplayName
		}
	}
	label := map[string]string{"user": "Personal", workspaceSkillSource: "Project", profileFlagName: "Profile"}[scope]
	var output strings.Builder
	fmt.Fprintf(&output,
		humanLabel("Copied %s from %s (%s) to CompozyOS (%s).\n"),
		result.MCPServer.Name,
		display,
		result.Source.SourceLabel,
		humanLabel(label),
	)
	if result.MCPServer.AuthStatus != nil && result.MCPServer.AuthStatus.Status == "needs_login" {
		fmt.Fprintf(&output,
			humanLabel("%s uses OAuth: sign in with `compozy mcp auth login %s`.\n"),
			result.MCPServer.Name,
			result.MCPServer.Name,
		)
	}
	for _, note := range result.Notes {
		if note == display+" still loads its own copy" {
			note = fmt.Sprintf(humanLabel("%s still loads its own copy"), display)
		}
		for _, descriptor := range runtimemcp.Descriptors() {
			if descriptor.Runtime == runtime && descriptor.CanDisableRuntimeMCP {
				note += fmt.Sprintf(humanLabel("; turn off \"Use %s's own MCP servers\" to avoid duplicates"), display)
			}
		}
		output.WriteString(note + ".\n")
	}
	for _, warning := range result.Warnings {
		output.WriteString(mcpImportWarning(result.MCPServer.Name, warning) + "\n")
	}
	return output.String()
}

func mcpImportWarning(name, warning string) string {
	if !usePortuguese() {
		return warning
	}
	const cleanup = "%s was copied, but CompozyOS couldn't confirm its secrets were cleaned up. " +
		"Check Settings → MCP servers → %s."
	if warning == fmt.Sprintf(cleanup, name, name) {
		return fmt.Sprintf(humanLabel(cleanup), name, name)
	}
	if translated, ok := portugueseOutput()["mcp_warning."+warning]; ok {
		return translated
	}
	return warning
}

func mcpImportMessage(message, name, target, code string) string {
	switch code {
	case "mcp_import_name_taken":
		name = cmp.Or(strings.TrimSpace(target), name)
		if scope, ok := strings.CutPrefix(message, "A CompozyOS server named "+name+" already exists in "); ok {
			const pattern = "A CompozyOS server named %s already exists in %s"
			return fmt.Sprintf(humanLabel(pattern), name, humanLabel(scope))
		}
	case "mcp_server_not_found":
		if runtime, ok := strings.CutPrefix(message, "No MCP server named "+name+" in "); ok {
			return fmt.Sprintf(humanLabel("No MCP server named %s in %s"), name, runtime)
		}
		if source, ok := strings.CutPrefix(message, "The server "+name+" is no longer in "); ok {
			return fmt.Sprintf(humanLabel("The server %s is no longer in %s"), name, source)
		}
		if tail, ok := strings.CutPrefix(message, "The server "+name+" changed in "); ok {
			if source, found := strings.CutSuffix(tail, ". List it again before copying"); found {
				const pattern = "The server %s changed in %s. List it again before copying"
				return fmt.Sprintf(humanLabel(pattern), name, source)
			}
		}
	case "mcp_import_unsupported_transport":
		if transport, ok := strings.CutPrefix(message, "CompozyOS runs stdio and HTTP servers; "+name+" uses "); ok {
			const pattern = "CompozyOS runs stdio and HTTP servers; %s uses %s"
			return fmt.Sprintf(humanLabel(pattern), name, transport)
		}
	case "mcp_import_unsupported_definition", "mcp_import_unsupported_source":
		return mcpImportDefinitionMessage(message, name)
	}
	return message
}

func mcpImportDefinitionMessage(message, name string) string {
	detail, ok := strings.CutPrefix(message, name+" ")
	if !ok {
		return message
	}
	if translated, known := portugueseOutput()["mcp_import."+detail]; known {
		return fmt.Sprintf(translated, name)
	}
	if tail, found := strings.CutPrefix(detail, "uses runtime-specific settings ("); found {
		if key, match := strings.CutSuffix(tail, "), which CompozyOS servers can't keep"); match {
			const pattern = "%s uses runtime-specific settings (%s), which CompozyOS servers can't keep"
			return fmt.Sprintf(humanLabel(pattern), name, key)
		}
	}
	return message
}
