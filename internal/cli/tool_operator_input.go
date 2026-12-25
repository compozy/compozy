package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

const (
	toolInputStdin       = "-"
	toolInputNoticeDelay = 2 * time.Second
	toolInputNoticeText  = "Waiting for JSON input on stdin. Use --input '{}' for a tool that needs no input."
)

func runToolCatalogCommand(cmd *cobra.Command, deps commandDeps, run func(toolCatalogClient) error) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	cmd.SetContext(withClientAgentShell(cmd.Context(), deps))
	err = run(client)
	if err != nil {
		return writeToolCommandError(cmd, err)
	}
	return nil
}

func runToolApprovalCommand(cmd *cobra.Command, deps commandDeps, run func(toolApprovalClient) error) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	cmd.SetContext(withClientAgentShell(cmd.Context(), deps))
	if err := run(client); err != nil {
		return writeToolCommandError(cmd, err)
	}
	return nil
}

func runToolInvocationCommand(
	cmd *cobra.Command,
	deps commandDeps,
	run func(toolInvocationClient) error,
) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	cmd.SetContext(withClientAgentShell(cmd.Context(), deps))
	if err := run(client); err != nil {
		return writeToolCommandError(cmd, err)
	}
	return nil
}

func runToolArtifactCommand(cmd *cobra.Command, deps commandDeps, run func(toolArtifactClient) error) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	if err := run(client); err != nil {
		return writeToolCommandError(cmd, err)
	}
	return nil
}

func parseToolIDArg(raw string) (toolspkg.ToolID, error) {
	id := toolspkg.ToolID(strings.TrimSpace(raw))
	if err := id.Validate(); err != nil {
		return "", toolValidationCommandError("", "tool id is invalid", err)
	}
	return id, nil
}

func parseToolsetIDArg(raw string) (toolspkg.ToolsetID, error) {
	id := toolspkg.ToolsetID(strings.TrimSpace(raw))
	if err := id.Validate(); err != nil {
		return "", toolValidationCommandError("", "toolset id is invalid", err)
	}
	return id, nil
}

func resolveToolInvokeInput(cmd *cobra.Command, flags toolInvokeFlags) (json.RawMessage, error) {
	inlineChanged := cmd.Flags().Lookup("input") != nil && cmd.Flags().Lookup("input").Changed
	inputFile := strings.TrimSpace(flags.inputFile)
	if inlineChanged && inputFile != "" {
		return nil, toolspkg.NewValidationError(
			"input",
			toolspkg.ReasonSchemaInvalid,
			"provide --input or --input-file, not both",
		)
	}
	if inlineChanged {
		return resolveInlineToolInput(cmd, flags.input)
	}
	if inputFile != "" {
		return readToolInputFile(cmd, inputFile)
	}
	stdinContent, err := readOptionalCommandInput(cmd.Context(), cmd.InOrStdin(), toolInputNotice(cmd))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(stdinContent) != "" {
		return parseToolInputJSON("stdin", stdinContent)
	}
	return json.RawMessage(`{}`), nil
}

func resolveToolApprovalInput(cmd *cobra.Command, flags toolApprovalFlags) (json.RawMessage, error) {
	inlineChanged := cmd.Flags().Lookup("input") != nil && cmd.Flags().Lookup("input").Changed
	inputFile := strings.TrimSpace(flags.inputFile)
	if inlineChanged && inputFile != "" {
		return nil, toolspkg.NewValidationError(
			"input",
			toolspkg.ReasonSchemaInvalid,
			"provide --input or --input-file, not both",
		)
	}
	if inlineChanged {
		return resolveInlineToolInput(cmd, flags.input)
	}
	if inputFile != "" {
		return readToolInputFile(cmd, inputFile)
	}
	return nil, nil
}

func resolveInlineToolInput(cmd *cobra.Command, input string) (json.RawMessage, error) {
	if strings.TrimSpace(input) == toolInputStdin {
		return readToolInputFile(cmd, toolInputStdin)
	}
	return parseToolInputJSON("input", input)
}

// toolInputNotice explains why a command waits. A pipe that another process keeps open sends no end.
func toolInputNotice(cmd *cobra.Command) func() {
	return func() { cmd.PrintErrln(commandLabel(cmd, toolInputNoticeText)) }
}

func readToolInputFile(cmd *cobra.Command, path string) (json.RawMessage, error) {
	var payload []byte
	var err error
	if path == toolInputStdin {
		payload, err = readWithNotice(
			cmd.Context(),
			toolInputNoticeDelay,
			toolInputNotice(cmd),
			func() ([]byte, error) {
				return io.ReadAll(cmd.InOrStdin())
			},
		)
		if err != nil {
			return nil, promptReadError("cli: read tool input stdin", err)
		}
	} else {
		payload, err = os.ReadFile(path)
		if err != nil {
			return nil, wrapCLIError("cli: read tool input file", err)
		}
	}
	return parseToolInputJSON("input", string(payload))
}

func parseToolInputJSON(field string, raw string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, toolspkg.NewValidationError(field, toolspkg.ReasonSchemaInvalid, "input JSON is required")
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, []byte(trimmed)); err != nil {
		return nil, toolspkg.NewValidationError(field, toolspkg.ReasonSchemaInvalid, "input must be valid JSON")
	}
	return json.RawMessage(compacted.String()), nil
}

// readOptionalCommandInput reads standard input when it is not a terminal. A slow read calls notice.
func readOptionalCommandInput(ctx context.Context, reader io.Reader, notice func()) (string, error) {
	if reader == nil {
		return "", nil
	}
	if file, ok := reader.(*os.File); ok {
		info, err := file.Stat()
		if err != nil {
			return "", wrapCLIError("cli: stat stdin", err)
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return "", nil
		}
	}

	data, err := readWithNotice(ctx, toolInputNoticeDelay, notice, func() ([]byte, error) {
		return io.ReadAll(reader)
	})
	if err != nil {
		return "", promptReadError("cli: read stdin", err)
	}
	return string(data), nil
}
