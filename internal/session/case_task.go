package session

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// pickMessagePrefix starts the message id of a queued proposal pick.
const pickMessagePrefix = "pick:"

// CaseTaskNotifier answers the line that a picked task of a case gets before its text, or nothing.
type CaseTaskNotifier interface {
	CaseTaskLine(context.Context, string, string) string
}

// WithSubagentCaseLine adds a line before the task of a delegation that belongs to a case.
func WithSubagentCaseLine(line func(context.Context, *store.SessionSubagent) string) SubagentOption {
	return func(s *subagentService) { s.caseLine = line }
}

func (s *subagentService) firstPrompt(ctx context.Context, row *store.SessionSubagent, task string) string {
	text := subagentFirstPrompt(row, task)
	if s.caseLine == nil {
		return text
	}
	if line := s.caseLine(ctx, row); line != "" {
		return line + "\n\n" + text
	}
	return text
}

// withCaseTaskLine tells the agent about the case in what it receives, and keeps the queued text as authored.
func (m *Manager) withCaseTaskLine(ctx context.Context, sessionID string, entry *queuedInput, message string) string {
	notifier, ok := m.notifier.(CaseTaskNotifier)
	if !ok || !strings.HasPrefix(entry.messageID, pickMessagePrefix) {
		return message
	}
	if line := notifier.CaseTaskLine(ctx, sessionID, entry.id); line != "" {
		return line + "\n\n" + message
	}
	return message
}
