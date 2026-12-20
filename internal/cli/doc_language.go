package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Validate the same commands as Cobra's Markdown generator. Check the English
// tree before translating it because children share persistent flag pointers.
func requireCommandTranslations(root *cobra.Command) error {
	var missing []error
	seen := make(map[*pflag.Flag]bool)
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		require := func(field, source string) {
			if source == "" {
				return
			}
			if strings.TrimSpace(portugueseCatalog()[source]) == "" {
				path := cmd.CommandPath()
				missing = append(missing, &cliContextError{render: func(format OutputFormat) string {
					const pattern = "doc: missing pt-BR translation for %s %s: %q"
					return fmt.Sprintf(format.label(pattern), path, format.domainLabel("doc_field.", field), source)
				}})
			}
		}
		require("description", cmd.Short)
		for line := range strings.SplitSeq(cmd.Long, "\n") {
			if !completionLiteral(cmd, line) {
				require("synopsis", strings.TrimSpace(line))
			}
		}
		// Only example comments are prose. Preserve the executable lines.
		for line := range strings.SplitSeq(cmd.Example, "\n") {
			if comment, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
				require("example", comment)
			}
		}
		// This also merges persistent and inherited flags. Cobra synthesizes
		// the help and version labels from the command name at runtime.
		cmd.InitDefaultHelpFlag()
		cmd.Flags().VisitAll(func(flag *pflag.Flag) {
			if seen[flag] || flag.Hidden {
				return
			}
			seen[flag] = true
			if _, generated := flag.Annotations[cobra.FlagSetByCobraAnnotation]; generated &&
				(flag.Name == "help" || flag.Name == versionKey) {
				return
			}
			require("--"+flag.Name, flag.Usage)
		})
		for _, child := range cmd.Commands() {
			if child.IsAvailableCommand() && !child.IsAdditionalHelpTopicCommand() {
				visit(child)
			}
		}
	}
	visit(root)
	return errors.Join(missing...)
}

// Cobra embeds executable shell lines and platform names in completion help.
func completionLiteral(cmd *cobra.Command, line string) bool {
	return cmd.Parent() != nil && cmd.Parent().Name() == "completion" &&
		(strings.HasPrefix(line, "\t") || line == "#### Linux:" || line == "#### macOS:")
}
