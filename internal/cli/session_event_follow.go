package cli

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/spf13/cobra"
)

func streamSessionEvents(
	cmd *cobra.Command,
	client sessionEventStreamClient,
	pollInterval time.Duration,
	id string,
	query SessionEventQuery,
) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}

	lastEventID := ""
	open := func(handler SSEHandler) error {
		return client.StreamSessionEvents(cmd.Context(), id, query, lastEventID, handler)
	}
	return followStream(cmd, pollInterval, open, func(event SSEEvent) error {
		var payload SessionEventRecord
		if len(event.Data) > 0 {
			if err := json.Unmarshal(event.Data, &payload); err != nil {
				return wrapCLIError("cli: decode session stream event", err)
			}
		}
		if payload.Type == "" {
			payload.Type = event.Event
		}
		if err := writeSessionStreamEvent(cmd, mode, &payload); err != nil {
			return err
		}
		lastEventID = cmp.Or(event.ID, lastEventID)
		if payload.Type == session.EventTypeSessionStopped {
			return errStopSSE
		}
		return nil
	})
}

func writeSessionStreamEvent(cmd *cobra.Command, mode OutputFormat, event *SessionEventRecord) error {
	switch mode {
	case OutputJSON, OutputJSONL:
		return writeJSONLineWithoutWorkspaceResolution(cmd, event)
	case OutputToon:
		return writeRawCommandOutput(cmd, renderToonObject("event", []string{
			sessionSequenceKey,
			extensionTypeKey,
			sessionAgentNameKey,
			sessionTurnIDKey,
			cliOutputTimestampKey,
			cliContentKey,
		}, []string{
			strconv.FormatInt(event.Sequence, 10),
			event.Type,
			event.AgentName,
			event.TurnID,
			formatTime(event.Timestamp),
			compactJSON(event.Content),
		}))
	default:
		return writeRawCommandOutput(cmd, strings.Join([]string{
			stringOrDash(formatTime(event.Timestamp)),
			stringOrDash(event.Type),
			stringOrDash(event.AgentName),
			stringOrDash(compactJSON(event.Content)),
		}, "  "))
	}
}
