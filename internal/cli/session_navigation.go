package cli

import (
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/spf13/cobra"
)

const sessionRoleKey = "role"

func newSessionOutlineCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use: "outline <id>", Short: "List operator messages and reply previews from retained session history",
		Example: "  compozy session outline sess_1234 -o json",
		Args:    exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			result, err := client.GetSessionOutline(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionOutlineBundle(result))
		},
	}
}

func sessionOutlineBundle(result contract.SessionTranscriptOutlineResponse) outputBundle {
	return listBundle(
		result,
		result.Entries,
		"Session Outline",
		[]string{sessionSequenceLabel, sessionTurnLabel, "At", "Message", "Reply"},
		"entries",
		[]string{sessionSequenceKey, sessionTurnIDKey, "at", "preview", "reply_preview"},
		OutputHuman.sessionOutlineRow,
		OutputToon.sessionOutlineRow,
	)
}

func (format OutputFormat) sessionOutlineRow(entry transcript.OutlineEntry) []string {
	timestamp := formatTime
	if format == OutputHuman {
		timestamp = humanTime
	}
	return []string{
		strconv.FormatInt(entry.Sequence, 10),
		entry.TurnID,
		timestamp(entry.At),
		entry.Preview,
		entry.ReplyPreview,
	}
}
