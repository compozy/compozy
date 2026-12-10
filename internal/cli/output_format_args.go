package cli

import (
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/spf13/cobra"
)

func isStructuredAgentCommandError(err error) bool {
	agentErr, ok := errors.AsType[*agentidentity.Error](err)
	return ok && agentErr != nil
}

func resolveOutputFormatFlagName(cmd *cobra.Command) string {
	if cmd != nil {
		if flag := cmd.Flags().ShorthandLookup("o"); flag != nil {
			return flag.Name
		}
	}
	return outputFlagName
}

func requestedOutputFormat(args []string) OutputFormat {
	formatArg := outputFlagArg
	if cmd, _, err := newRootCommand(commandDeps{}).Find(args); err == nil {
		if flag := cmd.Flags().ShorthandLookup("o"); flag != nil {
			formatArg = "--" + flag.Name
		}
	}
	mode := OutputHuman
	for i := 0; i < len(args); i++ {
		switch arg := strings.TrimSpace(args[i]); {
		case arg == jsonFlagArg:
			mode = OutputJSON
		case arg == "-o" || arg == formatArg:
			if i+1 < len(args) {
				mode = OutputFormat(strings.ToLower(strings.TrimSpace(args[i+1])))
				i++
			}
		case strings.HasPrefix(arg, formatArg+"="):
			mode = OutputFormat(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, formatArg+"="))))
		case strings.HasPrefix(arg, "-o="):
			mode = OutputFormat(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "-o="))))
		}
	}
	return mode
}
