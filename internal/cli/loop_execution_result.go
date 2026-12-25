package cli

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/spf13/cobra"
)

const loopExecutionOffsetKey = "offset"

type loopExecutionResultOptions struct {
	workspaceRef string
	runID        string
	executionID  string
	outputPath   string
	offset       int64
	limit        int64
}

func newLoopExecutionResultCommand(deps commandDeps) *cobra.Command {
	opts := loopExecutionResultOptions{}
	cmd := &cobra.Command{
		Use:   clientResultKey,
		Short: "Read or save a Loop execution result",
		Args:  cobra.NoArgs,
		Example: `  # Output example
  compozy loop execution result --workspace <workspace> --run-id <run> --execution <execution>`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runLoopExecutionResultCommand(cmd, deps, opts)
		},
	}
	configureExecutionIdentityFlags(cmd, deps, &opts.workspaceRef, &opts.runID, &opts.executionID)
	cmd.Flags().Int64Var(&opts.offset, loopExecutionOffsetKey, 0, "First byte to read")
	cmd.Flags().Int64Var(&opts.limit, listLimitField, 0, "Bytes per page (0 uses 65536; maximum 65536)")
	cmd.Flags().StringVar(&opts.outputPath, outputFlagName, "", "Save all remaining bytes to a new file")
	cmd.Flags().StringP(cliFormatKey, "o", string(OutputHuman), "Output format: human, json, jsonl, or toon")
	return cmd
}

func runLoopExecutionResultCommand(
	cmd *cobra.Command,
	deps commandDeps,
	opts loopExecutionResultOptions,
) error {
	if err := validateExecutionIDs(opts.runID, opts.executionID); err != nil {
		return err
	}
	if opts.offset < 0 || opts.limit < 0 || opts.limit > execution.MaxResultPageBytes {
		return cliErrorf("offset must be nonnegative and limit must be between 0 and %d",
			execution.MaxResultPageBytes,
		)
	}
	if cmd.Flags().Changed(outputFlagName) && strings.TrimSpace(opts.outputPath) == "" {
		return cliErrorf("output path must not be blank")
	}
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	client, workspaceID, err := loopExecutionsClient(cmd, deps, opts.workspaceRef, false)
	if err != nil {
		return err
	}
	readPage := func(pageOffset int64) (execution.ResultPage, []byte, error) {
		page, readErr := client.ReadLoopExecutionResult(
			cmd.Context(),
			workspaceID,
			strings.TrimSpace(opts.runID),
			strings.TrimSpace(opts.executionID),
			pageOffset,
			opts.limit,
		)
		if readErr != nil {
			return page, nil, normalizeExecutionReadError(opts.runID, opts.executionID, readErr)
		}
		data, decodeErr := decodeLoopExecutionResultPage(page, pageOffset, opts.limit)
		return page, data, decodeErr
	}
	page, data, err := readPage(opts.offset)
	if err != nil {
		return err
	}
	if opts.outputPath == "" {
		return writeLoopExecutionResultPage(cmd, mode, page, data)
	}
	written, err := downloadLoopExecutionResult(cmd.Context(), opts.outputPath, page, data, readPage)
	if err != nil {
		return err
	}
	receipt := loopExecutionResultReceipt{
		Path:         opts.outputPath,
		BytesWritten: written,
		Offset:       opts.offset,
		NextOffset:   opts.offset + written,
		TotalBytes:   page.TotalBytes,
		EOF:          true,
	}
	bundle := loopOutputBundle(receipt, fmt.Sprintf(humanLabel("Wrote %s to %s"), humanBytes(written), opts.outputPath))
	bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLine(cmd, receipt) }
	return writeCommandOutput(cmd, bundle)
}

type loopExecutionResultReceipt struct {
	Path         string `json:"path"`
	BytesWritten int64  `json:"bytes_written"`
	Offset       int64  `json:"offset"`
	NextOffset   int64  `json:"next_offset"`
	TotalBytes   int64  `json:"total_bytes"`
	EOF          bool   `json:"eof"`
}

func writeLoopExecutionResultPage(
	cmd *cobra.Command,
	mode OutputFormat,
	page execution.ResultPage,
	data []byte,
) error {
	if mode == OutputHuman {
		n, err := cmd.OutOrStdout().Write(data)
		if err == nil && n != len(data) {
			return io.ErrShortWrite
		}
		return err
	}
	bundle := loopOutputBundle(page, "")
	bundle.jsonl = func(cmd *cobra.Command) error { return writeJSONLine(cmd, page) }
	return writeCommandOutput(cmd, bundle)
}

func decodeLoopExecutionResultPage(page execution.ResultPage, offset, limit int64) ([]byte, error) {
	if len(page.DataBase64) > base64.StdEncoding.EncodedLen(int(execution.MaxResultPageBytes)) {
		return nil, cliErrorf("execution result page exceeds the maximum size")
	}
	data, err := base64.StdEncoding.Strict().DecodeString(page.DataBase64)
	if err != nil {
		return nil, wrapCLIError("decode execution result page", err)
	}
	if limit == 0 {
		limit = execution.MaxResultPageBytes
	}
	if page.Offset != offset || page.NextOffset < offset || page.NextOffset > page.TotalBytes ||
		page.NextOffset-offset != int64(len(data)) || int64(len(data)) > limit ||
		page.EOF != (page.NextOffset == page.TotalBytes) || (!page.EOF && len(data) == 0) {
		return nil, cliErrorf("invalid execution result page offsets or EOF")
	}
	return data, nil
}

func downloadLoopExecutionResult(
	ctx context.Context,
	path string,
	page execution.ResultPage,
	data []byte,
	readPage func(int64) (execution.ResultPage, []byte, error),
) (written int64, err error) {
	cleanPath := filepath.Clean(path)
	file, err := os.OpenFile(cleanPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, wrapCLIError("create result file", err)
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			err = incompleteLoopResultError(path, written, err)
		}
	}()
	total := page.TotalBytes
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, writeErr := file.Write(data)
		written += int64(n)
		if writeErr != nil {
			return written, writeErr
		}
		if n != len(data) {
			return written, io.ErrShortWrite
		}
		if page.EOF {
			return written, file.Sync()
		}
		page, data, err = readPage(page.NextOffset)
		if err != nil {
			return written, err
		}
		if page.TotalBytes != total {
			return written, cliErrorf("execution result size changed during download")
		}
	}
}

func incompleteLoopResultError(path string, written int64, cause error) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		if format == OutputHuman {
			return fmt.Sprintf(
				humanLabel("incomplete result saved to %q (%s): %s"),
				path, humanBytes(written), humanCLIErrorText(cause),
			)
		}
		return fmt.Sprintf("incomplete result saved to %q (%d bytes): %s", path, written, cause.Error())
	}}
}
