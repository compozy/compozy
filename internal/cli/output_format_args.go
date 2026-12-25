package cli

import (
	"errors"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const outputFlagShorthand = "o"

func isStructuredAgentCommandError(err error) bool {
	agentErr, ok := errors.AsType[*agentidentity.Error](err)
	return ok && agentErr != nil
}

func resolveOutputFormatFlagName(cmd *cobra.Command) string {
	if cmd != nil {
		if flag := cmd.Flags().ShorthandLookup(outputFlagShorthand); flag != nil {
			return flag.Name
		}
	}
	return outputFlagName
}

// validateOutputFormat refuses an unknown format before the command changes something. Each
// PersistentPreRunE must call it, because Cobra runs only the hook of the nearest command.
func validateOutputFormat(cmd *cobra.Command) error {
	if cmd.Flags().ShorthandLookup(outputFlagShorthand) == nil {
		// The command replaces --output with a file path.
		return nil
	}
	_, err := resolveOutputFormat(cmd)
	return withCommandExitCode(2, err)
}

// requestedOutputFormat reads the format from the arguments, because a command can fail before or
// during the parse of its flags. It accepts each form that pflag accepts.
func requestedOutputFormat(args []string) OutputFormat {
	cmd, _, err := newRootCommand(commandDeps{}).Find(args)
	if err != nil {
		cmd = cmd.Root()
	}
	flags := cmd.Flags()
	formatFlag, jsonFlag := flags.ShorthandLookup(outputFlagShorthand), flags.Lookup(jsonFlagName)
	format, jsonEnabled := OutputHuman, false
	for index := 0; index < len(args) && args[index] != "--"; index++ {
		flag, value, found := argumentFlag(flags, args[index])
		if flag == nil {
			continue
		}
		if !found {
			index++
			if index == len(args) {
				break
			}
			value = args[index]
		}
		switch flag {
		case jsonFlag:
			if enabled, parseErr := strconv.ParseBool(value); parseErr == nil {
				jsonEnabled = enabled
			}
		case formatFlag:
			format = OutputFormat(strings.ToLower(strings.TrimSpace(value)))
		}
	}
	if jsonEnabled {
		return OutputJSON
	}
	return format
}

// argumentFlag finds the flag of one argument and its value. A flag without a value in the same
// argument takes the next argument, and the result reports that the value is not found.
func argumentFlag(flags *pflag.FlagSet, arg string) (flag *pflag.Flag, value string, found bool) {
	if name, long := strings.CutPrefix(arg, "--"); long {
		name, value, found = strings.Cut(name, "=")
		flag = flags.Lookup(name)
		if flag != nil && !found && flag.NoOptDefVal != "" {
			return flag, flag.NoOptDefVal, true
		}
		return flag, value, found
	}
	group, short := strings.CutPrefix(arg, "-")
	for short && group != "" {
		flag = flags.ShorthandLookup(group[:1])
		if flag == nil {
			return nil, "", false
		}
		group = group[1:]
		if value, found = strings.CutPrefix(group, "="); found {
			return flag, value, true
		}
		if flag.NoOptDefVal == "" {
			return flag, group, group != ""
		}
		value = flag.NoOptDefVal
	}
	return flag, value, flag != nil
}
