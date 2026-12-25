package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

const helpCommandKey = "help"

// unknownSubcommand refuses a word after a command group. Cobra prints the help of the group for
// that word and reports success, so a script continues after a command that does not exist.
func unknownSubcommand(root *cobra.Command, args []string) error {
	group, name, found := groupWithExtraWord(root, args)
	if !found {
		return nil
	}
	if group.SuggestionsMinimumDistance <= 0 {
		group.SuggestionsMinimumDistance = 2
	}
	path := group.CommandPath()
	choices := strings.Join(group.SuggestionsFor(name), "\n\t")
	return withCommandExitCode(2, &cliContextError{render: func(format OutputFormat) string {
		text := fmt.Sprintf(format.label(unknownCommandPattern), name, path)
		if choices != "" {
			text = fmt.Sprintf(format.label(unknownCommandPattern+commandSuggestions+"%s"), name, path, "\t"+choices)
		}
		return text + "\n\n" + fmt.Sprintf(format.label("Run '%s --help' for usage."), path)
	}})
}

// groupWithExtraWord leaves each other problem of the command line to Cobra.
func groupWithExtraWord(root *cobra.Command, args []string) (*cobra.Command, string, bool) {
	root.InitDefaultHelpCmd()
	group, rest, err := root.Find(args)
	if err != nil || group.Runnable() {
		return nil, "", false
	}
	group.InitDefaultHelpFlag()
	parseErr := group.ParseFlags(rest)
	help, helpErr := group.Flags().GetBool(helpCommandKey)
	if parseErr != nil || helpErr != nil || help {
		return nil, "", false
	}
	words := group.Flags().Args()
	if len(words) == 0 || words[0] == helpCommandKey {
		return nil, "", false
	}
	return group, words[0], true
}
