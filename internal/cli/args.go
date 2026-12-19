package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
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
