package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcript/historycache"
)

// TranscriptToolDetail pairs the stored revision with the epoch of the same history.
func (m *Manager) TranscriptToolDetail(
	ctx context.Context,
	id, entryID, toolCallID string,
) (transcript.ToolDetail, bool, error) {
	var detail transcript.ToolDetail
	var found bool
	err := m.withTranscriptHistory(
		ctx,
		strings.TrimSpace(id),
		func(reader transcript.Reader, history historycache.Read) error {
			calls, ok := reader.(transcript.ToolDetailReader)
			if !ok {
				return fmt.Errorf("%w: tool detail reads", errTranscriptProjectionUnavailable)
			}
			var readErr error
			detail, found, readErr = calls.TranscriptToolDetail(ctx, entryID, toolCallID)
			if found {
				detail.Epoch = history.Epoch
			}
			return readErr
		},
	)
	if err != nil {
		return transcript.ToolDetail{}, false, err
	}
	return detail, found, nil
}
