package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/spf13/cobra"
)

func newDaemonProfileListCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   agentListKey,
		Short: "List automatic captures in the local CompozyOS home",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if deps.computerTarget != nil {
				if _, selected := deps.computerTarget(); selected {
					return cliErrorf("cli: profiling requires a local Unix socket connection")
				}
			}
			home, err := deps.resolveHome()
			if err != nil {
				return err
			}
			items, err := profiling.ListCaptures(home.HomeDir)
			if err != nil {
				return cliErrorf("cli: cannot list automatic captures")
			}
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: items,
				human: func() (string, error) {
					if len(items) == 0 {
						return humanLabel("No automatic captures.") + "\n", nil
					}
					var out strings.Builder
					for _, item := range items {
						fmt.Fprintf(
							&out,
							"%s  %s  %s\n",
							humanTimestamp(item.CreatedAt),
							item.Name,
							humanBytes(item.Bytes),
						)
					}
					return out.String(), nil
				},
			})
		},
	}
}
