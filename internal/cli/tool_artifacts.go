package cli

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

type toolArtifactReadFlags struct {
	workspaceID string
	offset      int64
	limit       int64
}

func newToolArtifactCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "artifact",
		Short: "Read retained oversized tool results",
	}
	cmd.AddCommand(newToolArtifactReadCommand(deps))
	return cmd
}

func newToolArtifactReadCommand(deps commandDeps) *cobra.Command {
	var flags toolArtifactReadFlags
	cmd := &cobra.Command{
		Use:   "read <artifact_uri>",
		Short: "Read one retained artifact page",
		Example: `  # Emit one page as structured JSON
  compozy tool artifact read compozy://tool-artifacts/art_<sha256> --workspace ws-1 -o json

  # Decode page bytes directly to stdout
  compozy tool artifact read compozy://tool-artifacts/art_<sha256> --workspace ws-1 --offset 32768`,
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			uri := strings.TrimSpace(args[0])
			if _, parseErr := toolspkg.ParseToolArtifactURI(uri); parseErr != nil {
				return writeToolCommandError(cmd, toolArtifactCommandError("artifact URI is invalid", parseErr))
			}
			if flags.offset < 0 || flags.limit < 0 || flags.limit > toolspkg.MaxToolArtifactPageBytes {
				return writeToolCommandError(cmd, toolArtifactCommandError(
					"artifact range is invalid",
					toolspkg.NewValidationError(
						"offset",
						toolspkg.ReasonSchemaInvalid,
						"offset and limit must be within supported bounds",
					),
				))
			}
			return runToolArtifactCommand(cmd, deps, func(client toolArtifactClient) error {
				resolution, err := resolveCommandWorkspace(
					cmd.Context(),
					cmd,
					deps,
					client,
					workspaceResolutionRequest{FlagRef: flags.workspaceID},
				)
				if err != nil {
					return err
				}
				page, err := client.ReadToolArtifact(
					cmd.Context(),
					resolution.ID,
					uri,
					flags.offset,
					flags.limit,
				)
				if err != nil {
					return err
				}
				return writeToolArtifactPage(cmd, page)
			})
		},
	}
	cmd.Flags().StringVar(&flags.workspaceID, "workspace", "", "Override workspace (ID, name, or path)")
	cmd.Flags().Int64Var(&flags.offset, "offset", 0, "Zero-based byte offset")
	cmd.Flags().Int64Var(&flags.limit, "limit", 0, fmt.Sprintf(
		"Page size in bytes (default %d, maximum %d)",
		toolspkg.DefaultToolArtifactPageBytes, toolspkg.MaxToolArtifactPageBytes,
	))
	return cmd
}

func toolArtifactCommandError(message string, err error) *toolCommandError {
	return toolValidationCommandError(toolspkg.ToolIDToolArtifactRead, message, err)
}

func writeToolArtifactPage(cmd *cobra.Command, page ToolArtifactPageRecord) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode != OutputHuman {
		return writeCommandOutput(cmd, toolArtifactPageBundle(page))
	}
	decoded, err := base64.StdEncoding.DecodeString(page.DataBase64)
	if err != nil {
		return wrapCLIError("cli: decode tool artifact page", err)
	}
	if int64(len(decoded)) != page.Bytes {
		got, want := len(decoded), page.Bytes
		return &cliContextError{render: func(format OutputFormat) string {
			return fmt.Sprintf(format.label("cli: decoded tool artifact page has %s bytes, expected %s"),
				format.count(got), format.number(want))
		}}
	}
	if _, copyErr := io.Copy(cmd.OutOrStdout(), bytes.NewReader(decoded)); copyErr != nil {
		return wrapCLIError("cli: write tool artifact page", copyErr)
	}
	return nil
}

func toolArtifactPageBundle(page ToolArtifactPageRecord) outputBundle {
	return outputBundle{
		jsonValue: page,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, page)
		},
		human: func() (string, error) {
			return "", cliErrorf("cli: tool artifact human output is handled as exact bytes")
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool_artifact_page",
				[]string{"artifact_uri", "offset", cliBytesKey, "total_bytes", "data_base64", "next_offset", "eof"},
				[]string{
					page.Artifact.URI,
					fmt.Sprintf("%d", page.Offset),
					fmt.Sprintf("%d", page.Bytes),
					fmt.Sprintf("%d", page.TotalBytes),
					page.DataBase64,
					fmt.Sprintf("%d", page.NextOffset),
					formatBool(page.EOF),
				},
			), nil
		},
	}
}
