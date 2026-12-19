package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/spf13/cobra"
)

const (
	experimentalExtensionComponents = "Experimental: names and output may change in the next release."
	extensionComponentPropsFlag     = "props"
	extensionComponentsKey          = "components"
)

func newExtensionComponentsCommand(deps commandDeps) *cobra.Command {
	var workspace string
	cmd := &cobra.Command{
		Use:   "components [extension]",
		Short: "List transcript components",
		Long:  experimentalExtensionComponents + "\n\nList transcript components and their status.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := extensionComponentClient(cmd, deps, workspace)
			if err != nil {
				return err
			}
			response, err := client.ListExtensionComponents(
				cmd.Context(),
				strings.TrimSpace(firstArg(args)),
				workspaceID,
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, extensionComponentsBundle(response))
		},
	}
	cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Select the workspace extension context")
	return cmd
}

func newExtensionComponentCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   cliComponentKey,
		Short: "Preview transcript components",
		Long:  experimentalExtensionComponents + "\n\nPreview transcript components.",
	}
	cmd.AddCommand(newExtensionComponentRenderCommand(deps))
	return cmd
}

func newExtensionComponentRenderCommand(deps commandDeps) *cobra.Command {
	var propsArg, workspace string
	cmd := &cobra.Command{
		Use:   "render <component-id>",
		Short: "Preview a transcript component",
		Long:  experimentalExtensionComponents + "\n\nRender and validate a transcript component preview.",
		Args:  exactOneNonBlankArg(),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if !cmd.Flags().Changed(extensionComponentPropsFlag) {
				return cliErrorf("cli: --props is required")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			props, err := readExtensionComponentProps(propsArg)
			if err != nil {
				return err
			}
			client, workspaceID, err := extensionComponentClient(cmd, deps, workspace)
			if err != nil {
				return err
			}
			response, err := client.RenderExtensionComponent(cmd.Context(), contract.RenderExtensionComponentRequest{
				Component: strings.TrimSpace(args[0]), Props: props, Workspace: workspaceID,
			})
			if err != nil {
				if apiErr, ok := errors.AsType[*daemonAPIError](
					err,
				); ok &&
					strings.HasPrefix(apiErr.payload.Code, "component_") {
					return extensionComponentRenderError{err}
				}
				return err
			}
			return writeCommandOutput(cmd, extensionComponentRenderBundle(response))
		},
	}
	cmd.Flags().StringVar(&propsArg, extensionComponentPropsFlag, "", "Component props as JSON or @file")
	cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Select the workspace extension context")
	return cmd
}

type extensionComponentRenderError struct{ error }

func (extensionComponentRenderError) cliExitCode() int { return 1 }
func (e extensionComponentRenderError) Unwrap() error  { return e.error }

func extensionComponentClient(
	cmd *cobra.Command, deps commandDeps, workspace string,
) (extensionCommandClient, string, error) {
	client, err := requireExtensionDaemonClient(cmd.Context(), deps)
	if err != nil {
		return nil, "", err
	}
	if err := prepareExtensionProfileRead(cmd, deps, client); err != nil {
		return nil, "", err
	}
	if !cmd.Flags().Changed(workspaceFlagName) {
		return client, "", nil
	}
	if strings.TrimSpace(workspace) == "" {
		return nil, "", errWorkspaceReferenceRequired
	}
	workspaceID, err := resolveCLIWorkspaceRouteRef(cmd, deps, client, workspace)
	return client, workspaceID, err
}

func readExtensionComponentProps(arg string) (json.RawMessage, error) {
	data := []byte(arg)
	if path, fromFile := strings.CutPrefix(arg, "@"); fromFile {
		file, err := os.Open(path) // #nosec G304 -- the operator supplies the props file path.
		if err != nil {
			return nil, wrapCLIError("cli: open component props", err)
		}
		data, err = io.ReadAll(io.LimitReader(file, transcriptblock.MaxPropsSize+1))
		if err := errors.Join(err, file.Close()); err != nil {
			return nil, wrapCLIError("cli: read component props", err)
		}
	}
	if len(data) > transcriptblock.MaxPropsSize {
		return nil, fmt.Errorf("%w: /: exceeds 64 KiB", extensionpkg.ErrComponentPropsInvalid)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("%w: /: expected valid JSON", extensionpkg.ErrComponentPropsInvalid)
	}
	return data, nil
}

func (format OutputFormat) extensionComponentRow(component contract.ExtensionComponentListItem) []string {
	status := string(component.Status)
	if format == OutputHuman && component.Status != contract.ExtensionComponentOK {
		status = humanState("extension_component.", status)
	}
	return []string{
		component.ID, component.OpenUIName, component.Title, format.label(formatBool(component.Live)),
		strings.Join(component.Tools, ", "), status,
	}
}

func extensionComponentsBundle(response contract.ExtensionComponentsResponse) outputBundle {
	bundle := listBundle(response, response.Components, "Transcript Components",
		[]string{"COMPONENT", "OPENUI NAME", cliTitleHeader, "LIVE", "TOOLS", cliStatusHeader},
		extensionComponentsKey,
		[]string{"id", "openui_name", cliOutputTitleKey, cliLiveKey, cliToolsKey, automationStatusKey},
		OutputHuman.extensionComponentRow, OutputToon.extensionComponentRow,
	)
	bundle.json = func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, response) }
	return bundle
}

func extensionComponentRenderBundle(response contract.RenderExtensionComponentResponse) outputBundle {
	return outputBundle{
		json: func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, response) },
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, response)
		},
		toon: func() (string, error) {
			return renderToonObject("component_preview",
				[]string{cliComponentKey, "nodes", cliBytesKey, "root"},
				[]string{response.Component, strconv.Itoa(response.Nodes), strconv.Itoa(response.Bytes),
					string(response.Block.Root.Type)},
			), nil
		},
		human: func() (string, error) {
			var preview strings.Builder
			size := strconv.FormatFloat(float64(response.Bytes)/1024, 'f', 1, 64)
			if usePortuguese() {
				size = portugueseAmount(size)
			}
			fmt.Fprintf(
				&preview,
				"%s  %s  %s  %s KiB\n",
				response.Component,
				contract.ExtensionComponentOK,
				humanQuantity(int64(response.Nodes), "1 node", "%s nodes"),
				size,
			)
			describePreviewNode(&preview, &response.Block.Root, "")
			return preview.String(), nil
		},
	}
}

func describePreviewNode(output *strings.Builder, node *transcriptblock.Node, indent string) {
	output.WriteString(indent)
	output.WriteString(string(node.Type))
	output.WriteByte(' ')
	output.Write(node.Props)
	output.WriteByte('\n')
	for i := range node.Children {
		describePreviewNode(output, &node.Children[i], indent+"  ")
	}
}

func appendTranscriptComponentSummary(body string, components []contract.ExtensionComponentListItem) string {
	if len(components) == 0 {
		return body
	}
	var summary strings.Builder
	summary.WriteString(strings.TrimRight(body, "\n"))
	summary.WriteString(humanLabel("\n  transcript components:"))
	for _, component := range components {
		fmt.Fprintf(&summary, "\n    %s (%s)", component.ID, component.OpenUIName)
		if len(component.Tools) > 0 {
			names := make([]string, len(component.Tools))
			for i, tool := range component.Tools {
				_, name, _ := strings.Cut(strings.TrimPrefix(tool, "ext__"), "__")
				names[i] = name
			}
			summary.WriteString(" ← " + strings.Join(names, ", "))
		}
	}
	return summary.String()
}

func renderExtensionComponentExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	if _, ok := errors.AsType[extensionComponentRenderError](err); !ok &&
		!errors.Is(err, extensionpkg.ErrComponentPropsInvalid) {
		return "", false
	}
	code, detail, _ := strings.Cut(err.Error(), ": ")
	explanation, known := portugueseOutput()["component_error."+code]
	if !known {
		return "", false
	}
	message := humanLabel(humanErrorPrefix) + code + ": " + explanation
	if detail == "" {
		return message, true
	}
	if code == extensionpkg.ErrComponentPropsInvalid.Error() {
		detail = humanComponentPropsDetail(detail)
	}
	return message + ": " + detail, true
}

func humanComponentPropsDetail(detail string) string {
	path, reason, found := strings.Cut(detail, ": ")
	if !found || !strings.HasPrefix(path, "/") {
		return detail
	}
	if expected, ok := strings.CutPrefix(reason, "expected "); ok {
		if want, got, mismatch := strings.Cut(expected, ", got "); mismatch {
			return path + ": " + fmt.Sprintf(humanLabel("expected %s, got %s"), want, got)
		}
	}
	return path + ": " + OutputHuman.extensionErrorText(reason)
}
