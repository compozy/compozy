package cli

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

const cliMessageHeader = "MESSAGE"

func sessionReplyWatchesHuman(watches []contract.ReplyWatchPayload) string {
	if len(watches) == 0 {
		return ""
	}
	rows := make([][]string, 0, len(watches))
	for _, w := range watches {
		rows = append(
			rows,
			[]string{w.ID, w.TargetSessionID, w.MessageID, humanLabel(w.State), w.CreatedAt.UTC().Format("15:04:05")},
		)
	}
	return renderHumanTable(
		"Waiting for replies",
		[]string{"WATCH", "TARGET", cliMessageHeader, cliStateHeader, "SINCE"},
		rows,
	)
}

func sessionReplyWatchesToon(watches []contract.ReplyWatchPayload) string {
	var rows []string
	for _, w := range watches {
		rows = append(
			rows,
			renderToonObject(
				"reply_watch",
				[]string{"id", "target_session_id", cliOutputMessageIDKey, stateKey, automationCreatedAtKey},
				[]string{w.ID, w.TargetSessionID, w.MessageID, w.State, formatTime(w.CreatedAt)},
			),
		)
	}
	return strings.Join(rows, "\n")
}
