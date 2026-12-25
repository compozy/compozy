package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

const (
	unknownCommandPattern = "unknown command %q for %q"
	commandSuggestions    = "\n\nDid you mean this?\n"
)

func exactOneNonBlankArg() cobra.PositionalArgs { return exactNonBlankArgs(1) }

func exactTwoNonBlankArgs() cobra.PositionalArgs { return exactNonBlankArgs(2) }

func exactNonBlankArgs(required int) cobra.PositionalArgs {
	validate := cobra.ExactArgs(required)
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			received := len(args)
			return &cliContextError{cause: err, render: func(format OutputFormat) string {
				if format != OutputHuman || !usePortuguese() {
					return err.Error()
				}
				if required == 1 {
					return fmt.Sprintf(format.label("accepts 1 arg(s), received %s"), format.count(received))
				}
				return fmt.Sprintf(
					format.label("accepts %s arg(s), received %s"), format.count(required), format.count(received),
				)
			}}
		}
		for i, arg := range args {
			if strings.TrimSpace(arg) == "" {
				return cliErrorf("cli: argument %d for %q cannot be blank", i+1, cmd.CommandPath())
			}
		}
		return nil
	}
}

// Cobra reports positional failures outside its flag error hook. Match only
// the selected command's own validation result, never an arbitrary server error.
func commandValidationError(cmd *cobra.Command, err error) error {
	if cmd == nil || err == nil || !usePortuguese() {
		return err
	}
	message := err.Error()
	unknown := strings.HasPrefix(message, "unknown command ")
	if unknown && cmd.CalledAs() == "" {
		return unknownCommandError(cmd, err)
	}
	if !strings.HasPrefix(message, "accepts ") && !strings.HasPrefix(message, "requires at least ") && !unknown {
		return commandFlagValidationError(cmd, err)
	}
	if cmd.Args == nil || cmd.DisableFlagParsing {
		return err
	}
	args := cmd.Flags().Args()
	if validation := cmd.ValidateArgs(args); validation == nil || validation.Error() != message {
		return err
	}
	if unknown {
		return unknownCommandError(cmd, err)
	}
	return positionalCountError(err, len(args))
}

func unknownCommandError(cmd *cobra.Command, err error) error {
	var name, path string
	n, scanErr := fmt.Sscanf(err.Error(), unknownCommandPattern, &name, &path)
	if scanErr != nil || n != 2 || path != cmd.CommandPath() {
		return err
	}
	rest, found := strings.CutPrefix(err.Error(), fmt.Sprintf(unknownCommandPattern, name, path))
	if !found {
		return err
	}
	if rest == "" {
		return commandValidationMessage(err, unknownCommandPattern, name, path)
	}
	if choices, ok := strings.CutPrefix(rest, commandSuggestions); ok {
		return commandValidationMessage(err, unknownCommandPattern+commandSuggestions+"%s", name, path, choices)
	}
	return err
}

func positionalCountError(err error, received int) error {
	message := err.Error()
	got := OutputHuman.count(received)
	var minArgs, maxArgs, actual int
	switch {
	case strings.HasPrefix(message, "accepts between "):
		const pattern = "accepts between %d and %d arg(s), received %d"
		n, scanErr := fmt.Sscanf(message, pattern, &minArgs, &maxArgs, &actual)
		if scanErr == nil && n == 3 && actual == received {
			return commandValidationMessage(err, "accepts between %s and %s arg(s), received %s",
				OutputHuman.count(minArgs), OutputHuman.count(maxArgs), got)
		}
	case message == fmt.Sprintf("requires at least 1 arg(s), only received %d", received):
		return commandValidationMessage(err, "requires at least 1 arg(s), only received %s", got)
	case message == fmt.Sprintf("accepts at most 1 arg(s), received %d", received):
		return commandValidationMessage(err, "accepts at most 1 arg(s), received %s", got)
	default:
		const pattern = "accepts %d arg(s), received %d"
		n, scanErr := fmt.Sscanf(message, pattern, &minArgs, &actual)
		if scanErr == nil && n == 2 && actual == received {
			if minArgs == 1 {
				return commandValidationMessage(err, "accepts 1 arg(s), received %s", got)
			}
			return commandValidationMessage(err, "accepts %s arg(s), received %s", OutputHuman.count(minArgs), got)
		}
	}
	return err
}
