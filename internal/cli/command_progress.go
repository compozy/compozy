package cli

import (
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

// restartProgressStep keeps the lines of one data upgrade readable. A migration reports each batch.
const restartProgressStep = 10

// commandProgress tells a person what a long command waits for. A script gets no line.
func commandProgress(cmd *cobra.Command) func(string, ...any) {
	if !humanOutput(cmd) {
		return nil
	}
	return stderrProgress(cmd)
}

// stderrProgress keeps stdout for the result of the command.
func stderrProgress(cmd *cobra.Command) func(string, ...any) {
	return func(pattern string, values ...any) {
		cmd.PrintErrln(fmt.Sprintf(commandLabel(cmd, pattern), values...))
	}
}

func (d commandDeps) reportProgress(pattern string, values ...any) {
	if d.progress != nil {
		d.progress(pattern, values...)
	}
}

// reportRestartProgress prints one line for each stage of a data upgrade and for each ten percent.
func (d commandDeps) reportRestartProgress() func(contract.RestartProgress) {
	stage, next := "", 0
	return func(progress contract.RestartProgress) {
		if progress.Stage != stage {
			stage, next = progress.Stage, 0
		}
		percent := restartProgressPercent(progress)
		if percent < next {
			return
		}
		next = percent - percent%restartProgressStep + restartProgressStep
		if progress.Total <= 0 {
			d.reportProgress("Upgrading CompozyOS data.")
			return
		}
		d.reportProgress("Upgrading CompozyOS data (%d%%).", percent)
	}
}
