package cli

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newSessionSearchIndexCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search-index",
		Short: "Inspect or rebuild the text index of every session",
		Example: `  # Show how many sessions the text search covers
  compozy session search-index status -o json

  # Delete the index and build it again in the background
  compozy session search-index rebuild`,
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(
		newSessionSearchIndexActionCommand(deps, "status", "Show the state and the size of the text index",
			sessionClientAPI.GetSessionSearchIndex),
		newSessionSearchIndexActionCommand(deps, "rebuild",
			"Delete only the text index and build it again in the background",
			sessionClientAPI.RebuildSessionSearchIndex),
	)
	return cmd
}

func newSessionSearchIndexActionCommand(
	deps commandDeps,
	use, short string,
	call func(sessionClientAPI, context.Context) (contract.SessionSearchIndexStatus, error),
) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			status, err := call(client, cmd.Context())
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionSearchIndexBundle(status))
		},
	}
}

func sessionSearchIndexBundle(status contract.SessionSearchIndexStatus) outputBundle {
	return outputBundle{
		jsonValue: status,
		human: func() (string, error) {
			return renderHumanSection("Session Search Index", []keyValue{
				{Label: sessionStateValue, Value: humanLabel(string(status.State))},
				{Label: "Indexed Sessions", Value: humanNumber(status.IndexedSessions)},
				{Label: "Total Sessions", Value: humanNumber(status.TotalSessions)},
				{Label: "Failed Sessions", Value: humanNumber(status.FailedSessions)},
				{Label: cliSizeValue, Value: humanBytes(status.SizeBytes)},
				{Label: cliLastErrorValue, Value: stringOrDash(status.LastErrorCode)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("search_index", []string{
				sessionStateKey, "indexed_sessions", "total_sessions", "failed_sessions",
				supportSizeBytesKey, "last_error_code",
			}, []string{
				string(status.State),
				OutputToon.number(status.IndexedSessions),
				OutputToon.number(status.TotalSessions),
				OutputToon.number(status.FailedSessions),
				OutputToon.number(status.SizeBytes),
				status.LastErrorCode,
			}), nil
		},
	}
}
