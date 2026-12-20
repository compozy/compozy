package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// mustMarkFlagRequired makes command-construction bugs fail loudly at startup.
func mustMarkFlagRequired(cmd *cobra.Command, name string) {
	if err := cmd.MarkFlagRequired(name); err != nil {
		panic(fmt.Sprintf("cli: mark required flag %q: %v", name, err))
	}
}

// mustMarkFlagHidden makes command-construction bugs fail loudly at startup.
func mustMarkFlagHidden(cmd *cobra.Command, name string) {
	if err := cmd.Flags().MarkHidden(name); err != nil {
		panic(fmt.Sprintf("cli: mark hidden flag %q: %v", name, err))
	}
}

// mustMarkFlagsMutuallyExclusive makes command-construction bugs fail loudly at startup.
func mustMarkFlagsMutuallyExclusive(cmd *cobra.Command, names ...string) {
	cmd.MarkFlagsMutuallyExclusive(names...)
}

func commandFlagUsageError(_ *cobra.Command, err error) error {
	return commandFlagError(newCLIUsageError(err.Error()))
}

// Only match errors from Cobra's flag parser. Argument values can contain arbitrary text.
func commandFlagError(err error) error {
	if !usePortuguese() {
		return err
	}
	message := err.Error()
	for _, prefix := range []string{"unknown flag: ", "flag needs an argument: ", "unknown shorthand flag: "} {
		if detail, ok := strings.CutPrefix(message, prefix); ok {
			return &cliContextError{cause: err, render: func(format OutputFormat) string {
				if prefix == "unknown shorthand flag: " {
					if name, group, found := strings.Cut(detail, " in -"); found {
						return fmt.Sprintf(format.label("unknown shorthand flag: %s in -%s"), name, group)
					}
				}
				return format.label(prefix) + detail
			}}
		}
	}
	const pattern = "invalid argument %q for %q flag: "
	var value, flag string
	if n, scanErr := fmt.Sscanf(message, pattern, &value, &flag); scanErr != nil || n != 2 {
		return err
	}
	reason, ok := strings.CutPrefix(message, fmt.Sprintf(pattern, value, flag))
	if !ok {
		return err
	}
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		return fmt.Sprintf(format.label(pattern), value, flag) + reason
	}}
}
