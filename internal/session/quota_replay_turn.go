package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// replayedTurn returns the last turn that sent the input of turnID to the provider.
// A quota replay sends the input of a refused turn in a new turn and records no second input event.
// The wait row is thus the only durable link: its message ID names the refused turn, and its turn ID
// names the replay. Without a sent replay, the result is turnID.
func (m *Manager) replayedTurn(ctx context.Context, sessionID, turnID string) (string, error) {
	sent := strings.TrimSpace(turnID)
	if m == nil || m.inputQueue == nil {
		return sent, nil
	}
	seen := make(map[string]struct{})
	for current := sent; current != ""; {
		if _, repeated := seen[current]; repeated {
			break
		}
		seen[current] = struct{}{}
		entry, found, err := m.inputQueue.QuotaWaitForSourceTurn(ctx, sessionID, current)
		if err != nil {
			return "", fmt.Errorf("session: read quota replay of turn %q: %w", current, err)
		}
		// A continuation records its own input event, so it does not extend the chain.
		if !found || entry.QuotaWait == nil || entry.QuotaWait.Mode != store.SessionInputQuotaWaitModeReplay {
			break
		}
		switch entry.Status {
		case store.SessionInputQueueStatusSent:
			current = strings.TrimSpace(entry.TurnID)
			if current != "" {
				sent = current
			}
		case store.SessionInputQueueStatusCanceled:
			// A failed dispatch cancels its row and puts a new row behind the turn ID that did not start.
			current = strings.TrimSpace(entry.TurnID)
		default:
			// A queued row did not run. A claimed or failed row does not prove that its turn ran.
			return sent, nil
		}
	}
	return sent, nil
}
