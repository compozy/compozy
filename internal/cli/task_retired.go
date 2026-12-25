package cli

import (
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/retired"
	"github.com/spf13/cobra"
)

const (
	retiredTaskCommandKey     = "task"
	taskSurfaceRemovedErrCode = "task_surface_removed"
)

type retiredTaskCommandError string

func (e retiredTaskCommandError) Error() string {
	return fmt.Sprintf(string(e), retired.RemovalVersion)
}

func (retiredTaskCommandError) cliExitCode() int { return 1 }

func (e retiredTaskCommandError) errorPayload() contract.ErrorPayload {
	return contract.ErrorPayload{
		Code:  taskSurfaceRemovedErrCode,
		Error: e.Error(),
	}
}

func renderRetiredTaskExecutionError(err error) (string, bool) {
	removed, ok := errors.AsType[retiredTaskCommandError](err)
	if !ok || !usePortuguese() || removed.Error() != err.Error() {
		return "", false
	}
	message := fmt.Sprintf(humanLabel(string(removed)), retired.RemovalVersion)
	return humanLabel(humanErrorPrefix) + message, true
}

func newTaskCommand() *cobra.Command {
	return &cobra.Command{
		Use: retiredTaskCommandKey,
		Short: "Retired in " + retired.RemovalVersion +
			" (use compozy loop executions or compozy session)",
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return retiredTaskCommandError(
				`Tasks were removed in %s. Use "compozy loop executions" for Loop work or ` +
					`"compozy session" for agent work. Old data: "compozy tasks-archive export".`,
			)
		},
	}
}
