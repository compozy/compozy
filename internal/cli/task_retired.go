package cli

import (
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

func (e retiredTaskCommandError) Error() string { return string(e) }

func (retiredTaskCommandError) cliExitCode() int { return 1 }

func (e retiredTaskCommandError) errorPayload() contract.ErrorPayload {
	return contract.ErrorPayload{
		Code:  taskSurfaceRemovedErrCode,
		Error: string(e),
	}
}

func retiredTaskCommandMessage() string {
	return fmt.Sprintf(
		`Tasks were removed in %s. Use "compozy loop executions" for Loop work or `+
			`"compozy session" for agent work. Old data: "compozy tasks-archive export".`,
		retired.RemovalVersion,
	)
}

func newTaskCommand() *cobra.Command {
	return &cobra.Command{
		Use: retiredTaskCommandKey,
		Short: "Retired in " + retired.RemovalVersion +
			" (use compozy loop executions or compozy session)",
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, _ []string) error {
			return retiredTaskCommandError(retiredTaskCommandMessage())
		},
	}
}
