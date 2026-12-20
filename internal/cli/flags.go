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

// Cobra reports required and conflicting flags after its flag parser returns.
// Confirm the error against the selected command before translating any text.
func commandFlagValidationError(cmd *cobra.Command, err error) error {
	if cmd == nil || err == nil || !usePortuguese() {
		return err
	}
	message := err.Error()
	if names, found := strings.CutPrefix(message, "required flag(s) "); found {
		if required := cmd.ValidateRequiredFlags(); required == nil || required.Error() != message {
			return err
		}
		names = strings.TrimSuffix(names, " not set")
		if strings.Contains(names, "\", \"") {
			return commandValidationMessage(err, "required flag(s) %s not set", names)
		}
		return commandValidationMessage(err, "required flag %s not set", names)
	}
	const groupPrefix = "if any flags in the group "
	detail, found := strings.CutPrefix(message, groupPrefix)
	if !found {
		return err
	}
	if group := cmd.ValidateFlagGroups(); group == nil || group.Error() != message {
		return err
	}
	if names, missing, ok := strings.Cut(detail, " are set they must all be set; missing "); ok {
		const pattern = groupPrefix + "%s are set they must all be set; missing %s"
		return commandValidationMessage(err, pattern, names, missing)
	}
	if names, provided, ok := strings.Cut(detail, " are set none of the others can be; "); ok {
		const pattern = groupPrefix + "%s are set none of the others can be; %s were all set"
		return commandValidationMessage(err, pattern, names, strings.TrimSuffix(provided, " were all set"))
	}
	return err
}

func commandValidationMessage(cause error, pattern string, values ...any) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		if format != OutputHuman || !usePortuguese() {
			return cause.Error()
		}
		return fmt.Sprintf(format.label(pattern), values...)
	}}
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
